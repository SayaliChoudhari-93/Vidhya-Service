// Package people is the school's directory of adults who are not teachers
// or students: finding and correcting parents and office staff, and the
// profile changes users ask the office to make for them.
//
// Why: the office must find a parent to link a child or fix a phone number,
// and families move and change numbers. A user cannot edit their own record
// directly (a typo, or someone else with the phone, would change where the
// school's messages go); they ask, and the office approves.
package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// Service implements the directory and profile changes.
type Service struct {
	db  *gorm.DB
	now func() time.Time
}

// NewService creates a people Service.
func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

// ChildRef is one child linked to a parent.
type ChildRef struct {
	StudentUserID   string `json:"studentUserId"`
	Name            string `json:"name"`
	AdmissionNumber string `json:"admissionNumber,omitempty"`
	ClassName       string `json:"className,omitempty"`
}

// PersonView is a parent or office user in the directory.
type PersonView struct {
	ID        string     `json:"id"`
	Role      model.Role `json:"role"`
	FirstName string     `json:"firstName"`
	LastName  string     `json:"lastName"`
	Email     string     `json:"email"`
	Phone     string     `json:"phone,omitempty"`
	IsActive  bool       `json:"isActive"`
	Children  []ChildRef `json:"children,omitempty"`
}

func viewOf(u model.User) PersonView {
	return PersonView{ID: u.ID, Role: u.Role, FirstName: u.FirstName, LastName: u.LastName,
		Email: u.Email, Phone: u.Phone, IsActive: u.IsActive}
}

// ListParents lists the school's parents with their linked children,
// optionally filtered by q (part of a name, email or phone number).
func (s *Service) ListParents(ctx context.Context, schoolID, q string, scope repository.DivisionScope, limit, offset int) ([]PersonView, error) {
	query := s.db.WithContext(ctx).Where("school_id = ? AND role = ? AND deleted_at IS NULL", schoolID, model.RoleParent)
	if !scope.All {
		// Only parents with a child in the caller's divisions.
		query = query.Where("id IN (SELECT ps.parent_user_id FROM parent_students ps JOIN students st ON st.user_id = ps.student_user_id "+
			"WHERE ps.school_id = ? AND st.class_id IN ?)", schoolID, nonEmpty(scope.ClassIDs))
	}
	if q = strings.TrimSpace(q); q != "" {
		if len(q) > 100 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "q must be at most 100 characters")
		}
		like := "%" + strings.ToLower(q) + "%"
		if digits := util.NormalizePhone(q); len(digits) >= 4 {
			query = query.Where("LOWER(first_name || ' ' || last_name) LIKE ? OR LOWER(email) LIKE ? OR phone LIKE ?", like, like, "%"+digits+"%")
		} else {
			query = query.Where("LOWER(first_name || ' ' || last_name) LIKE ? OR LOWER(email) LIKE ?", like, like)
		}
	}
	var users []model.User
	if err := query.Order("first_name, last_name").Limit(limit).Offset(offset).Find(&users).Error; err != nil {
		return nil, fmt.Errorf("people.ListParents: %w", err)
	}
	ids := make([]string, 0, len(users))
	for _, u := range users {
		ids = append(ids, u.ID)
	}
	kids, err := s.childrenOf(ctx, schoolID, ids, scope)
	if err != nil {
		return nil, err
	}
	out := make([]PersonView, 0, len(users))
	for _, u := range users {
		v := viewOf(u)
		v.Children = kids[u.ID]
		out = append(out, v)
	}
	return out, nil
}

// GetParent returns one parent of the school with their children.
func (s *Service) GetParent(ctx context.Context, schoolID, id string, scope repository.DivisionScope) (*PersonView, error) {
	u, err := s.user(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if u.Role != model.RoleParent {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "parent not found")
	}
	kids, err := s.childrenOf(ctx, schoolID, []string{id}, scope)
	if err != nil {
		return nil, err
	}
	if !scope.All && len(kids[id]) == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "your custom role does not cover this parent's children")
	}
	v := viewOf(*u)
	v.Children = kids[id]
	if v.Children == nil {
		v.Children = []ChildRef{}
	}
	return &v, nil
}

// childrenOf lists each parent's children; outside the scope's divisions a
// child is left out.
func (s *Service) childrenOf(ctx context.Context, schoolID string, parentIDs []string, scope repository.DivisionScope) (map[string][]ChildRef, error) {
	out := map[string][]ChildRef{}
	if len(parentIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		ParentUserID, StudentUserID, FirstName, LastName, AdmissionNumber, ClassName string
	}
	q := s.db.WithContext(ctx).Table("parent_students ps")
	if !scope.All {
		q = q.Where("st.class_id IN ?", nonEmpty(scope.ClassIDs))
	}
	err := q.
		Select("ps.parent_user_id, ps.student_user_id, u.first_name, u.last_name, COALESCE(st.admission_number, '') AS admission_number, "+
			"COALESCE(c.name, '') || CASE WHEN c.section IS NULL OR c.section = '' THEN '' ELSE '-' || c.section END AS class_name").
		Joins("JOIN users u ON u.id = ps.student_user_id").
		Joins("LEFT JOIN students st ON st.user_id = ps.student_user_id").
		Joins("LEFT JOIN classes c ON c.id = st.class_id").
		Where("ps.school_id = ? AND ps.parent_user_id IN ?", schoolID, parentIDs).
		Order("u.first_name").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("people.childrenOf: %w", err)
	}
	for _, r := range rows {
		out[r.ParentUserID] = append(out[r.ParentUserID], ChildRef{StudentUserID: r.StudentUserID,
			Name: strings.TrimSpace(r.FirstName + " " + r.LastName), AdmissionNumber: r.AdmissionNumber, ClassName: r.ClassName})
	}
	return out, nil
}

func (s *Service) user(ctx context.Context, schoolID, id string) (*model.User, error) {
	var u model.User
	err := s.db.WithContext(ctx).Where("id = ? AND school_id = ? AND deleted_at IS NULL", id, schoolID).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "user not found")
	}
	if err != nil {
		return nil, fmt.Errorf("people.user: %w", err)
	}
	return &u, nil
}

// ContactUpdate corrects a person's name or phone number. Email is the
// sign-in name and is not changed here.
type ContactUpdate struct {
	FirstName *string `json:"firstName,omitempty"`
	LastName  *string `json:"lastName,omitempty"`
	Phone     *string `json:"phone,omitempty"`
}

// UpdateContact corrects a parent's, accountant's, STAFF member's or (by
// the platform ADMIN only) a principal's name and phone. Teachers and
// students have their own edit endpoints. onlyRole, when set, refuses any
// other role (PUT .../parents/{id} edits parents only).
func (s *Service) UpdateContact(ctx context.Context, schoolID string, actor model.Role, id string, onlyRole model.Role, req ContactUpdate) (*PersonView, error) {
	u, err := s.user(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if onlyRole != "" && u.Role != onlyRole {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, strings.ToLower(string(onlyRole))+" not found")
	}
	// The office corrects a misspelt name or a wrong phone for anyone in the
	// school (teachers and students included); a principal's own details
	// only the platform administrator changes.
	switch u.Role {
	case model.RoleParent, model.RoleAccountant, model.RoleStaff, model.RoleTeacher, model.RoleStudent:
	case model.RolePrincipal:
		if actor != model.RoleAdmin {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the platform administrator edits a principal")
		}
	default:
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "this account is not edited here")
	}
	cols := map[string]interface{}{}
	for col, v := range map[string]*string{"first_name": req.FirstName, "last_name": req.LastName} {
		if v == nil {
			continue
		}
		name := strings.TrimSpace(*v)
		if name == "" || len(name) > 100 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "names must be 1 to 100 characters")
		}
		cols[col] = name
	}
	if req.Phone != nil {
		if !util.IsValidPhone(*req.Phone) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "phone is not a valid phone number")
		}
		cols["phone"] = util.NormalizePhone(*req.Phone)
	}
	if len(cols) == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "nothing to change: send firstName, lastName or phone")
	}
	if err := s.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(cols).Error; err != nil {
		return nil, fmt.Errorf("people.UpdateContact: %w", err)
	}
	u, err = s.user(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	v := viewOf(*u)
	return &v, nil
}

// nonEmpty keeps an IN list valid when a scope holds no division.
func nonEmpty(ids []string) []string {
	if len(ids) == 0 {
		return []string{""}
	}
	return ids
}
