// Package rolepolicy keeps each school's choices about what its fixed roles
// may do (model.RoleCapabilities) and answers, for a request, whether the
// caller's role has the permission the route needs.
//
// Who changes what: the principal sets teachers, accountants, parents and
// students; the platform admin sets those and the principal. A choice equal
// to the default is not stored, so a reset deletes the school's rows.
package rolepolicy

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// Service reads and writes role permissions.
type Service struct {
	db  *gorm.DB
	now func() time.Time
}

// NewService builds the service.
func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

// Capability is one permission as a school has it.
type Capability struct {
	Key         string `json:"key"`
	Group       string `json:"group"`
	Label       string `json:"label"`
	Description string `json:"description"`
	DefaultOn   bool   `json:"defaultOn"`
	On          bool   `json:"on"`
	// Changed is true where the school differs from the default.
	Changed bool `json:"changed"`
}

// RoleView is a role's permissions at a school.
type RoleView struct {
	Role model.Role `json:"role"`
	// Configurable says whether the caller may change them.
	Configurable bool         `json:"configurable"`
	Capabilities []Capability `json:"capabilities"`
}

// SetRequest switches permissions of one role: key -> on.
type SetRequest struct {
	Permissions map[string]bool `json:"permissions"`
}

// Change is one permission switched, for the audit log.
type Change struct {
	Key string `json:"key"`
	On  bool   `json:"on"`
}

func (s *Service) overrides(ctx context.Context, schoolID string, role model.Role) (map[string]bool, error) {
	var rows []model.RolePermissionOverride
	q := s.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if role != "" {
		q = q.Where("role = ?", role)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("rolepolicy.overrides: %w", err)
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[r.Capability] = r.Enabled
	}
	return out, nil
}

func view(role model.Role, actor model.Role, ov map[string]bool) RoleView {
	v := RoleView{Role: role, Configurable: model.CanConfigureRole(actor, role), Capabilities: []Capability{}}
	for _, c := range model.RoleCapabilities {
		if c.Role != role {
			continue
		}
		on, changed := c.DefaultOn, false
		if o, ok := ov[c.Key]; ok && o != c.DefaultOn {
			on, changed = o, true
		}
		v.Capabilities = append(v.Capabilities, Capability{Key: c.Key, Group: c.Group, Label: c.Label, Description: c.Description,
			DefaultOn: c.DefaultOn, On: on, Changed: changed})
	}
	return v
}

// List returns every configurable role's permissions at the school, as
// actor sees them: the principal sees their own role read-only.
func (s *Service) List(ctx context.Context, schoolID string, actor model.Role) ([]RoleView, error) {
	ov, err := s.overrides(ctx, schoolID, "")
	if err != nil {
		return nil, err
	}
	out := make([]RoleView, 0, len(model.ConfigurableRoles))
	for _, r := range model.ConfigurableRoles {
		out = append(out, view(r, actor, ov))
	}
	return out, nil
}

// Role returns one role's permissions.
func (s *Service) Role(ctx context.Context, schoolID string, role, actor model.Role) (*RoleView, error) {
	ov, err := s.overrides(ctx, schoolID, role)
	if err != nil {
		return nil, err
	}
	v := view(role, actor, ov)
	return &v, nil
}

func checkTarget(actor, role model.Role) error {
	if !model.CanConfigureRole(actor, role) {
		if role == model.RolePrincipal && actor == model.RolePrincipal {
			return apperrors.WithMessage(apperrors.ErrForbidden, "only the platform admin sets the principal's permissions")
		}
		return apperrors.WithMessage(apperrors.ErrForbidden, "the permissions of "+string(role)+" cannot be set here")
	}
	return nil
}

// ParseRole reads a role from the path (any letter case).
func ParseRole(raw string) (model.Role, error) {
	for _, r := range model.ConfigurableRoles {
		if strings.EqualFold(string(r), raw) {
			return r, nil
		}
	}
	return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "role must be TEACHER, ACCOUNTANT, PARENT, STUDENT or PRINCIPAL")
}

// Set switches some of a role's permissions. Unknown keys, or keys of
// another role, are refused and nothing changes.
func (s *Service) Set(ctx context.Context, schoolID, rawRole, actorID string, actor model.Role, req SetRequest) (*RoleView, []Change, error) {
	role, err := ParseRole(rawRole)
	if err != nil {
		return nil, nil, err
	}
	if err := checkTarget(actor, role); err != nil {
		return nil, nil, err
	}
	if len(req.Permissions) == 0 {
		return nil, nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "permissions is required: a map of permission key to true or false")
	}
	if len(req.Permissions) > 100 {
		return nil, nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "at most 100 permissions at a time")
	}
	keys := make([]string, 0, len(req.Permissions))
	for k := range req.Permissions {
		c, ok := model.RoleCapabilityByKey(k)
		if !ok || c.Role != role {
			return nil, nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%q is not a permission of %s", k, role))
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	before, err := s.overrides(ctx, schoolID, role)
	if err != nil {
		return nil, nil, err
	}
	var changes []Change
	now := s.now().UTC()
	by := actorID
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, k := range keys {
			c, _ := model.RoleCapabilityByKey(k)
			on := req.Permissions[k]
			was := c.DefaultOn
			if o, ok := before[k]; ok {
				was = o
			}
			if on == c.DefaultOn {
				if err := tx.Where("school_id = ? AND role = ? AND capability = ?", schoolID, role, k).
					Delete(&model.RolePermissionOverride{}).Error; err != nil {
					return err
				}
			} else {
				row := model.RolePermissionOverride{SchoolID: schoolID, Role: role, Capability: k, Enabled: on, UpdatedBy: &by, UpdatedAt: now}
				if err := tx.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "school_id"}, {Name: "role"}, {Name: "capability"}},
					DoUpdates: clause.AssignmentColumns([]string{"enabled", "updated_by", "updated_at"}),
				}).Create(&row).Error; err != nil {
					return err
				}
			}
			if was != on {
				changes = append(changes, Change{Key: k, On: on})
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("rolepolicy.Set: %w", err)
	}
	v, err := s.Role(ctx, schoolID, role, actor)
	return v, changes, err
}

// Reset puts a role back to its defaults.
func (s *Service) Reset(ctx context.Context, schoolID, rawRole string, actor model.Role) (*RoleView, int64, error) {
	role, err := ParseRole(rawRole)
	if err != nil {
		return nil, 0, err
	}
	if err := checkTarget(actor, role); err != nil {
		return nil, 0, err
	}
	res := s.db.WithContext(ctx).Where("school_id = ? AND role = ?", schoolID, role).Delete(&model.RolePermissionOverride{})
	if res.Error != nil {
		return nil, 0, fmt.Errorf("rolepolicy.Reset: %w", res.Error)
	}
	v, err := s.Role(ctx, schoolID, role, actor)
	return v, res.RowsAffected, err
}

// Allowed reports whether role has capability key at the school.
func (s *Service) Allowed(ctx context.Context, schoolID string, role model.Role, key string) (bool, error) {
	c, ok := model.RoleCapabilityByKey(key)
	if !ok {
		return false, nil
	}
	var rows []model.RolePermissionOverride
	if err := s.db.WithContext(ctx).Where("school_id = ? AND role = ? AND capability = ?", schoolID, role, key).
		Limit(1).Find(&rows).Error; err != nil {
		return false, fmt.Errorf("rolepolicy.Allowed: %w", err)
	}
	if len(rows) == 0 {
		return c.DefaultOn, nil
	}
	return rows[0].Enabled, nil
}

// Mine is what the caller's role may not do at the school: the switched-off
// permissions and the routes they gate (the UI hides those).
type Mine struct {
	Role          model.Role   `json:"role"`
	Off           []Capability `json:"off"`
	BlockedRoutes []string     `json:"blockedRoutes"`
}

// ForRole returns Mine for a role (empty for roles with no catalogue).
func (s *Service) ForRole(ctx context.Context, schoolID string, role model.Role) (*Mine, error) {
	out := &Mine{Role: role, Off: []Capability{}, BlockedRoutes: []string{}}
	known := false
	for _, r := range model.ConfigurableRoles {
		known = known || r == role
	}
	if !known {
		return out, nil
	}
	ov, err := s.overrides(ctx, schoolID, role)
	if err != nil {
		return nil, err
	}
	for _, c := range view(role, "", ov).Capabilities {
		if c.On {
			continue
		}
		out.Off = append(out.Off, c)
		def, _ := model.RoleCapabilityByKey(c.Key)
		out.BlockedRoutes = append(out.BlockedRoutes, def.Routes...)
	}
	return out, nil
}
