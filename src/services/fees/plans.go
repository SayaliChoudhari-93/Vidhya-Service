package fees

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// CreatePlanRequest charges a fee item to classes for a year. Amount is per
// instalment: ₹3,000 MONTHLY means ₹3,000 every month.
type CreatePlanRequest struct {
	AcademicYearID string   `json:"academicYearId"`
	FeeItemID      string   `json:"feeItemId"`
	Amount         float64  `json:"amount"`
	Frequency      string   `json:"frequency"`
	ClassIDs       []string `json:"classIds"`
}

// CreatePlan validates and saves a plan. The caller has checked that the
// year, fee item and classes belong to the school.
func (s *Service) CreatePlan(ctx context.Context, schoolID, actorID string, req CreatePlanRequest) (*model.FeePlan, error) {
	if req.AcademicYearID == "" || req.FeeItemID == "" {
		return nil, invalid("academicYearId and feeItemId are required")
	}
	if paise(req.Amount) <= 0 {
		return nil, invalid("amount must be greater than 0")
	}
	req.Frequency = strings.ToUpper(strings.TrimSpace(req.Frequency))
	if !contains(model.FeeFrequencies, req.Frequency) {
		return nil, invalid("frequency must be one of " + strings.Join(model.FeeFrequencies, ", "))
	}
	var classes []string
	for _, c := range req.ClassIDs {
		if c != "" && !contains(classes, c) {
			classes = append(classes, c)
		}
	}
	if len(classes) == 0 {
		return nil, invalid("classIds must list at least one class")
	}
	taken, err := s.fees.ClassesInOtherPlans(ctx, schoolID, req.AcademicYearID, req.FeeItemID, classes, "")
	if err != nil {
		return nil, fmt.Errorf("fees.CreatePlan: %w", err)
	}
	if len(taken) > 0 {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			"another plan already charges this fee item to class(es) "+strings.Join(taken, ", ")+" this year")
	}
	p := &model.FeePlan{
		ID: uuid.NewString(), SchoolID: schoolID, AcademicYearID: req.AcademicYearID, FeeItemID: req.FeeItemID,
		Amount: rupees(paise(req.Amount)), Frequency: req.Frequency, CreatedBy: &actorID, ClassIDs: classes, CreatedAt: s.now(),
	}
	if err := s.fees.InTx(ctx, func(tx *feeRepo) error { return tx.CreatePlan(ctx, p) }); err != nil {
		return nil, fmt.Errorf("fees.CreatePlan: %w", err)
	}
	return p, nil
}

// ListPlans returns the school's plans (for one year if yearID is set).
func (s *Service) ListPlans(ctx context.Context, schoolID, yearID string) ([]model.FeePlan, error) {
	return s.fees.ListPlans(ctx, schoolID, yearID)
}

func (s *Service) plan(ctx context.Context, schoolID, planID string) (*model.FeePlan, error) {
	var p model.FeePlan
	if err := s.fees.GetInSchool(ctx, &p, planID, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "fee plan not found")
		}
		return nil, fmt.Errorf("fees.plan: %w", err)
	}
	ids, err := s.fees.PlanClasses(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.ClassIDs = ids
	return &p, nil
}

// DeletePlan deletes a plan that has not been charged to anyone yet.
func (s *Service) DeletePlan(ctx context.Context, schoolID, planID string) error {
	p, err := s.plan(ctx, schoolID, planID)
	if err != nil {
		return err
	}
	n, err := s.fees.CountFeesForPlan(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("fees.DeletePlan: %w", err)
	}
	if n > 0 {
		return apperrors.WithMessage(apperrors.ErrConflict,
			fmt.Sprintf("%d instalment(s) were generated from this plan; it cannot be deleted", n))
	}
	return s.fees.InTx(ctx, func(tx *feeRepo) error { return tx.DeletePlan(ctx, schoolID, p.ID) })
}

// GenerateResult reports what GeneratePlan charged.
type GenerateResult struct {
	PlanID             string       `json:"planId"`
	Students           int          `json:"students"`
	InstalmentsCreated int          `json:"instalmentsCreated"`
	AlreadyExisted     int          `json:"alreadyExisted"`
	Schedule           []Instalment `json:"schedule"`
}

// GeneratePlan charges a plan's instalments to every active student of its
// classes, applying each student's concessions. It is safe to run again
// (e.g. after admissions): instalments that exist are skipped.
func (s *Service) GeneratePlan(ctx context.Context, schoolID, planID string) (*GenerateResult, error) {
	p, err := s.plan(ctx, schoolID, planID)
	if err != nil {
		return nil, err
	}
	var year model.AcademicYear
	if err := s.fees.GetInSchool(ctx, &year, p.AcademicYearID, schoolID); err != nil {
		return nil, fmt.Errorf("fees.GeneratePlan: year: %w", err)
	}
	policy, err := s.GetPolicy(ctx, schoolID, year.ID)
	if err != nil {
		return nil, err
	}
	schedule := Schedule(p.Frequency, year.StartDate, year.EndDate, policy.DueDay)
	res := &GenerateResult{PlanID: p.ID, Schedule: schedule}
	err = s.fees.InTx(ctx, func(tx *feeRepo) error {
		students, err := tx.ActiveStudentsInClasses(ctx, schoolID, p.ClassIDs)
		if err != nil || len(students) == 0 {
			return err
		}
		res.Students = len(students)
		existing, err := tx.PlanPeriodsOf(ctx, p.ID)
		if err != nil {
			return err
		}
		concessions, err := tx.ConcessionTypesOf(ctx, schoolID, students)
		if err != nil {
			return err
		}
		amount := paise(p.Amount)
		for _, st := range students {
			conc := concessionFor(concessions[st], p.FeeItemID, amount)
			for _, inst := range schedule {
				if existing[st+"|"+inst.Period] {
					res.AlreadyExisted++
					continue
				}
				due := inst.DueDate
				planID := p.ID
				sf := &model.StudentFee{
					ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: st, FeeItemID: p.FeeItemID,
					AmountDue: rupees(amount), ConcessionAmount: rupees(conc), DueDate: &due,
					FeePlanID: &planID, Period: inst.Period, CreatedAt: s.now(), UpdatedAt: s.now(),
				}
				settle(sf)
				if err := tx.Create(ctx, sf); err != nil {
					return err
				}
				res.InstalmentsCreated++
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("fees.GeneratePlan: %w", err)
	}
	return res, nil
}

// concessionFor adds up the percentages that apply to a fee item (at most
// 100%) and returns the discount on amount, in paise.
func concessionFor(types []model.FeeConcessionType, feeItemID string, amount int64) int64 {
	pct := 0.0
	for _, t := range types {
		if t.FeeItemID == nil || *t.FeeItemID == feeItemID {
			pct += t.Percent
		}
	}
	if pct > 100 {
		pct = 100
	}
	return paise(rupees(amount) * pct / 100)
}

// ------------------------------------------------------------ concessions ---

// ConcessionTypeRequest defines a concession a school offers.
type ConcessionTypeRequest struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Percent   float64 `json:"percent"`
	FeeItemID *string `json:"feeItemId,omitempty"`
}

var concessionCodeRe = regexp.MustCompile(`^[A-Z0-9_]{2,30}$`)

// CreateConcessionType saves a concession type (e.g. SIBLING 10% on tuition).
func (s *Service) CreateConcessionType(ctx context.Context, schoolID string, req ConcessionTypeRequest) (*model.FeeConcessionType, error) {
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	if !concessionCodeRe.MatchString(code) {
		return nil, invalid("code must be 2-30 capital letters, digits or _ (e.g. SIBLING)")
	}
	if name == "" || len(name) > 100 {
		return nil, invalid("name is required (at most 100 characters)")
	}
	if req.Percent <= 0 || req.Percent > 100 {
		return nil, invalid("percent must be more than 0 and at most 100")
	}
	if req.FeeItemID != nil && *req.FeeItemID == "" {
		req.FeeItemID = nil
	}
	dup, err := s.fees.ExistsConcessionCode(ctx, schoolID, code)
	if err != nil {
		return nil, fmt.Errorf("fees.CreateConcessionType: %w", err)
	}
	if dup {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a concession with this code already exists")
	}
	t := &model.FeeConcessionType{ID: uuid.NewString(), SchoolID: schoolID, Code: code, Name: name,
		Percent: req.Percent, FeeItemID: req.FeeItemID, CreatedAt: s.now()}
	if err := s.fees.Create(ctx, t); err != nil {
		return nil, fmt.Errorf("fees.CreateConcessionType: %w", err)
	}
	return t, nil
}

// ListConcessionTypes returns the school's concession types.
func (s *Service) ListConcessionTypes(ctx context.Context, schoolID string) ([]model.FeeConcessionType, error) {
	return s.fees.ListConcessionTypes(ctx, schoolID)
}

// DeleteConcessionType deletes a concession type no student has.
func (s *Service) DeleteConcessionType(ctx context.Context, schoolID, id string) error {
	var t model.FeeConcessionType
	if err := s.fees.GetInSchool(ctx, &t, id, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.WithMessage(apperrors.ErrNotFound, "concession type not found")
		}
		return fmt.Errorf("fees.DeleteConcessionType: %w", err)
	}
	n, err := s.fees.CountStudentConcessions(ctx, t.ID)
	if err != nil {
		return fmt.Errorf("fees.DeleteConcessionType: %w", err)
	}
	if n > 0 {
		return apperrors.WithMessage(apperrors.ErrConflict, fmt.Sprintf("%d student(s) have this concession; remove it from them first", n))
	}
	_, err = s.fees.DeleteInSchool(ctx, &model.FeeConcessionType{}, t.ID, schoolID)
	return err
}

// GrantConcessionRequest gives a concession type to a student.
type GrantConcessionRequest struct {
	ConcessionTypeID string `json:"concessionTypeId"`
	Reason           string `json:"reason"`
}

// GrantConcession gives a student a concession. It applies to instalments
// generated afterwards; instalments already charged keep their amounts.
func (s *Service) GrantConcession(ctx context.Context, schoolID, studentID, actorID string, req GrantConcessionRequest) (*model.StudentConcession, error) {
	var t model.FeeConcessionType
	if err := s.fees.GetInSchool(ctx, &t, req.ConcessionTypeID, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "concession type not found")
		}
		return nil, fmt.Errorf("fees.GrantConcession: %w", err)
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 500 {
		return nil, invalid("reason must be at most 500 characters")
	}
	dup, err := s.fees.ExistsStudentConcession(ctx, studentID, t.ID)
	if err != nil {
		return nil, fmt.Errorf("fees.GrantConcession: %w", err)
	}
	if dup {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the student already has this concession")
	}
	c := &model.StudentConcession{ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: studentID,
		ConcessionTypeID: t.ID, Reason: reason, GrantedBy: &actorID, CreatedAt: s.now()}
	if err := s.fees.Create(ctx, c); err != nil {
		return nil, fmt.Errorf("fees.GrantConcession: %w", err)
	}
	return c, nil
}

// StudentConcessions lists a student's concessions.
func (s *Service) StudentConcessions(ctx context.Context, schoolID, studentID string) ([]model.StudentConcession, error) {
	return s.fees.StudentConcessions(ctx, schoolID, studentID)
}

// RevokeConcession removes a student's concession (future instalments only).
func (s *Service) RevokeConcession(ctx context.Context, schoolID, studentID, id string) error {
	var c model.StudentConcession
	if err := s.fees.GetInSchool(ctx, &c, id, schoolID); err != nil || c.StudentUserID != studentID {
		if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.WithMessage(apperrors.ErrNotFound, "concession not found")
		}
		return fmt.Errorf("fees.RevokeConcession: %w", err)
	}
	_, err := s.fees.DeleteInSchool(ctx, &model.StudentConcession{}, c.ID, schoolID)
	return err
}
