package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// FeeRepository stores fee policies, plans, concessions, instalments and
// payments. Every query is filtered by school.
type FeeRepository struct {
	db *gorm.DB
}

// NewFeeRepository creates a FeeRepository.
func NewFeeRepository(db *gorm.DB) *FeeRepository { return &FeeRepository{db: db} }

// InTx runs fn in one database transaction. Everything fn does through the
// repository it receives is committed together or not at all.
func (r *FeeRepository) InTx(ctx context.Context, fn func(tx *FeeRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&FeeRepository{db: tx})
	})
}

func (r *FeeRepository) q(ctx context.Context) *gorm.DB { return r.db.WithContext(ctx) }

// GetInSchool loads a row of any school-owned table by id and school.
func (r *FeeRepository) GetInSchool(ctx context.Context, dest interface{}, id, schoolID string) error {
	if err := r.q(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(dest).Error; err != nil {
		return fmt.Errorf("FeeRepository.GetInSchool: %w", err)
	}
	return nil
}

// Create inserts a row.
func (r *FeeRepository) Create(ctx context.Context, row interface{}) error {
	if err := r.q(ctx).Create(row).Error; err != nil {
		return fmt.Errorf("FeeRepository.Create: %w", err)
	}
	return nil
}

// Save writes every column of a row.
func (r *FeeRepository) Save(ctx context.Context, row interface{}) error {
	if err := r.q(ctx).Save(row).Error; err != nil {
		return fmt.Errorf("FeeRepository.Save: %w", err)
	}
	return nil
}

// ------------------------------------------------------------- policy ---

// GetPolicy returns the school's policy for a year (gorm.ErrRecordNotFound
// when the school has not set one).
func (r *FeeRepository) GetPolicy(ctx context.Context, schoolID, yearID string) (*model.FeePolicy, error) {
	var p model.FeePolicy
	if err := r.q(ctx).Where("school_id = ? AND academic_year_id = ?", schoolID, yearID).First(&p).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.GetPolicy: %w", err)
	}
	return &p, nil
}

// YearOn returns the school's academic year that contains day.
func (r *FeeRepository) YearOn(ctx context.Context, schoolID string, day time.Time) (*model.AcademicYear, error) {
	var y model.AcademicYear
	if err := r.q(ctx).Where("school_id = ? AND start_date <= ? AND end_date >= ?", schoolID, day, day).
		Order("start_date DESC").First(&y).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.YearOn: %w", err)
	}
	return &y, nil
}

// --------------------------------------------------------------- plans ---

// CreatePlan inserts a plan and its classes.
func (r *FeeRepository) CreatePlan(ctx context.Context, p *model.FeePlan) error {
	if err := r.q(ctx).Create(p).Error; err != nil {
		return fmt.Errorf("FeeRepository.CreatePlan: %w", err)
	}
	for _, c := range p.ClassIDs {
		if err := r.q(ctx).Create(&model.FeePlanClass{FeePlanID: p.ID, ClassID: c}).Error; err != nil {
			return fmt.Errorf("FeeRepository.CreatePlan: class: %w", err)
		}
	}
	return nil
}

// PlanClasses returns the class ids of a plan.
func (r *FeeRepository) PlanClasses(ctx context.Context, planID string) ([]string, error) {
	var ids []string
	if err := r.q(ctx).Model(&model.FeePlanClass{}).Where("fee_plan_id = ?", planID).
		Order("class_id").Pluck("class_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.PlanClasses: %w", err)
	}
	return ids, nil
}

// ListPlans returns a school's plans, optionally for one year.
func (r *FeeRepository) ListPlans(ctx context.Context, schoolID, yearID string) ([]model.FeePlan, error) {
	var rows []model.FeePlan
	q := r.q(ctx).Where("school_id = ?", schoolID)
	if yearID != "" {
		q = q.Where("academic_year_id = ?", yearID)
	}
	if err := q.Order("created_at").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.ListPlans: %w", err)
	}
	for i := range rows {
		ids, err := r.PlanClasses(ctx, rows[i].ID)
		if err != nil {
			return nil, err
		}
		rows[i].ClassIDs = ids
	}
	return rows, nil
}

// DivisionsOfGrades returns the divisions of a school for the year (by
// name; divisions with no year count too) whose standard is one of levels.
func (r *FeeRepository) DivisionsOfGrades(ctx context.Context, schoolID, yearName string, levels []int) ([]model.Class, error) {
	var rows []model.Class
	if err := r.q(ctx).Where("school_id = ? AND (academic_year = ? OR academic_year = '') AND grade_level IN ?",
		schoolID, yearName, levels).Order("grade_level, section").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.DivisionsOfGrades: %w", err)
	}
	return rows, nil
}

// AddPlanClasses links more classes to a plan.
func (r *FeeRepository) AddPlanClasses(ctx context.Context, planID string, classIDs []string) error {
	for _, c := range classIDs {
		if err := r.q(ctx).Create(&model.FeePlanClass{FeePlanID: planID, ClassID: c}).Error; err != nil {
			return fmt.Errorf("FeeRepository.AddPlanClasses: %w", err)
		}
	}
	return nil
}

// UnbilledDivision is a division with active students that no fee plan of
// the year charges.
type UnbilledDivision struct {
	ClassID    string `json:"classId"`
	Name       string `json:"name"`
	Section    string `json:"section"`
	GradeLevel *int   `json:"gradeLevel,omitempty"`
	Students   int    `json:"students"`
	// PlansForStandard are the year's plans that charge another division of
	// the same standard: usually the plans this division was left out of.
	PlansForStandard []string `json:"plansForStandard"`
}

// UnbilledDivisions lists the year's divisions with active students that
// are in no plan of the year.
func (r *FeeRepository) UnbilledDivisions(ctx context.Context, schoolID, yearID, yearName string) ([]UnbilledDivision, error) {
	var rows []UnbilledDivision
	err := r.q(ctx).Table("classes c").
		Select("c.id AS class_id, c.name, c.section, c.grade_level, COUNT(s.user_id) AS students").
		Joins("JOIN students s ON s.class_id = c.id AND s.school_id = c.school_id").
		Joins("JOIN users u ON u.id = s.user_id AND u.is_active = ?", true).
		Where("c.school_id = ? AND (c.academic_year = ? OR c.academic_year = '')", schoolID, yearName).
		Where(`NOT EXISTS (SELECT 1 FROM fee_plan_classes pc JOIN fee_plans p ON p.id = pc.fee_plan_id
		        WHERE pc.class_id = c.id AND p.academic_year_id = ?)`, yearID).
		Group("c.id, c.name, c.section, c.grade_level").
		Order("c.grade_level, c.section").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FeeRepository.UnbilledDivisions: %w", err)
	}
	for i := range rows {
		rows[i].PlansForStandard = []string{}
		if rows[i].GradeLevel == nil {
			continue
		}
		var ids []string
		if err := r.q(ctx).Table("fee_plans p").Distinct("p.id").
			Joins("JOIN fee_plan_classes pc ON pc.fee_plan_id = p.id").
			Joins("JOIN classes c ON c.id = pc.class_id").
			Where("p.school_id = ? AND p.academic_year_id = ? AND c.grade_level = ?", schoolID, yearID, *rows[i].GradeLevel).
			Order("p.id").Pluck("p.id", &ids).Error; err != nil {
			return nil, fmt.Errorf("FeeRepository.UnbilledDivisions: plans: %w", err)
		}
		if ids != nil {
			rows[i].PlansForStandard = ids
		}
	}
	return rows, nil
}

// ClassesInOtherPlans returns which of classIDs another plan of the same fee
// item and year already charges.
func (r *FeeRepository) ClassesInOtherPlans(ctx context.Context, schoolID, yearID, feeItemID string, classIDs []string, exceptPlanID string) ([]string, error) {
	var ids []string
	err := r.q(ctx).Table("fee_plan_classes pc").Joins("JOIN fee_plans p ON p.id = pc.fee_plan_id").
		Where("p.school_id = ? AND p.academic_year_id = ? AND p.fee_item_id = ? AND p.id <> ? AND pc.class_id IN ?",
			schoolID, yearID, feeItemID, exceptPlanID, classIDs).
		Pluck("pc.class_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("FeeRepository.ClassesInOtherPlans: %w", err)
	}
	return ids, nil
}

// CountFeesForPlan returns how many instalments were generated from a plan.
func (r *FeeRepository) CountFeesForPlan(ctx context.Context, planID string) (int64, error) {
	var n int64
	if err := r.q(ctx).Model(&model.StudentFee{}).Where("fee_plan_id = ?", planID).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("FeeRepository.CountFeesForPlan: %w", err)
	}
	return n, nil
}

// DeletePlan deletes a plan and its class links.
func (r *FeeRepository) DeletePlan(ctx context.Context, schoolID, planID string) error {
	if err := r.q(ctx).Where("fee_plan_id = ?", planID).Delete(&model.FeePlanClass{}).Error; err != nil {
		return fmt.Errorf("FeeRepository.DeletePlan: %w", err)
	}
	if err := r.q(ctx).Where("id = ? AND school_id = ?", planID, schoolID).Delete(&model.FeePlan{}).Error; err != nil {
		return fmt.Errorf("FeeRepository.DeletePlan: %w", err)
	}
	return nil
}

// ActiveStudentsInClasses returns the user ids of active students of the
// school who are in one of the classes.
func (r *FeeRepository) ActiveStudentsInClasses(ctx context.Context, schoolID string, classIDs []string) ([]string, error) {
	var ids []string
	err := r.q(ctx).Table("students s").Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND s.class_id IN ? AND u.is_active = ?", schoolID, classIDs, true).
		Order("s.user_id").Pluck("s.user_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("FeeRepository.ActiveStudentsInClasses: %w", err)
	}
	return ids, nil
}

// PlanPeriodsOf returns "student|period" keys already generated for a plan.
func (r *FeeRepository) PlanPeriodsOf(ctx context.Context, planID string) (map[string]bool, error) {
	var rows []model.StudentFee
	if err := r.q(ctx).Select("student_user_id", "period").Where("fee_plan_id = ?", planID).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.PlanPeriodsOf: %w", err)
	}
	out := make(map[string]bool, len(rows))
	for _, sf := range rows {
		out[sf.StudentUserID+"|"+sf.Period] = true
	}
	return out, nil
}

// --------------------------------------------------------- concessions ---

// ListConcessionTypes returns a school's concession types.
func (r *FeeRepository) ListConcessionTypes(ctx context.Context, schoolID string) ([]model.FeeConcessionType, error) {
	var rows []model.FeeConcessionType
	if err := r.q(ctx).Where("school_id = ?", schoolID).Order("code").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.ListConcessionTypes: %w", err)
	}
	return rows, nil
}

// ExistsConcessionCode reports whether the school already has the code.
func (r *FeeRepository) ExistsConcessionCode(ctx context.Context, schoolID, code string) (bool, error) {
	var n int64
	if err := r.q(ctx).Model(&model.FeeConcessionType{}).Where("school_id = ? AND code = ?", schoolID, code).Count(&n).Error; err != nil {
		return false, fmt.Errorf("FeeRepository.ExistsConcessionCode: %w", err)
	}
	return n > 0, nil
}

// CountStudentConcessions returns how many students have a concession type.
func (r *FeeRepository) CountStudentConcessions(ctx context.Context, typeID string) (int64, error) {
	var n int64
	if err := r.q(ctx).Model(&model.StudentConcession{}).Where("concession_type_id = ?", typeID).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("FeeRepository.CountStudentConcessions: %w", err)
	}
	return n, nil
}

// DeleteInSchool deletes one school-owned row.
func (r *FeeRepository) DeleteInSchool(ctx context.Context, m interface{}, id, schoolID string) (bool, error) {
	res := r.q(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(m)
	if res.Error != nil {
		return false, fmt.Errorf("FeeRepository.DeleteInSchool: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// StudentConcessions returns a student's concessions.
func (r *FeeRepository) StudentConcessions(ctx context.Context, schoolID, studentID string) ([]model.StudentConcession, error) {
	var rows []model.StudentConcession
	if err := r.q(ctx).Where("school_id = ? AND student_user_id = ?", schoolID, studentID).Order("created_at").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.StudentConcessions: %w", err)
	}
	return rows, nil
}

// ExistsStudentConcession reports whether the student already has the type.
func (r *FeeRepository) ExistsStudentConcession(ctx context.Context, studentID, typeID string) (bool, error) {
	var n int64
	if err := r.q(ctx).Model(&model.StudentConcession{}).
		Where("student_user_id = ? AND concession_type_id = ?", studentID, typeID).Count(&n).Error; err != nil {
		return false, fmt.Errorf("FeeRepository.ExistsStudentConcession: %w", err)
	}
	return n > 0, nil
}

// ConcessionTypesOf returns the concession types given to each student, by
// student id.
func (r *FeeRepository) ConcessionTypesOf(ctx context.Context, schoolID string, studentIDs []string) (map[string][]model.FeeConcessionType, error) {
	type row struct {
		StudentUserID string
		model.FeeConcessionType
	}
	var rows []row
	err := r.q(ctx).Table("student_concessions sc").
		Select("sc.student_user_id, t.*").
		Joins("JOIN fee_concession_types t ON t.id = sc.concession_type_id").
		Where("sc.school_id = ? AND sc.student_user_id IN ?", schoolID, studentIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FeeRepository.ConcessionTypesOf: %w", err)
	}
	out := map[string][]model.FeeConcessionType{}
	for _, r := range rows {
		out[r.StudentUserID] = append(out[r.StudentUserID], r.FeeConcessionType)
	}
	return out, nil
}

// -------------------------------------------------------- student fees ---

// StudentFees returns a student's fee rows in the school, oldest due first.
// With ids, only those rows; with openOnly, only DUE and PARTIAL rows.
func (r *FeeRepository) StudentFees(ctx context.Context, schoolID, studentID string, ids []string, openOnly bool) ([]model.StudentFee, error) {
	var rows []model.StudentFee
	q := r.q(ctx).Where("school_id = ? AND student_user_id = ?", schoolID, studentID)
	if len(ids) > 0 {
		q = q.Where("id IN ?", ids)
	}
	if openOnly {
		q = q.Where("status IN ?", []string{model.FeeDue, model.FeePartial})
	}
	if err := q.Order("CASE WHEN due_date IS NULL THEN 1 ELSE 0 END, due_date, created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.StudentFees: %w", err)
	}
	return rows, nil
}

// OpenFees returns DUE and PARTIAL rows of the school, optionally only for
// students of one class, oldest due first.
func (r *FeeRepository) OpenFees(ctx context.Context, schoolID, classID string) ([]model.StudentFee, error) {
	var rows []model.StudentFee
	q := r.q(ctx).Where("school_id = ? AND status IN ?", schoolID, []string{model.FeeDue, model.FeePartial})
	if classID != "" {
		q = q.Where("student_user_id IN (?)", r.q(ctx).Table("students").Select("user_id").
			Where("school_id = ? AND class_id = ?", schoolID, classID))
	}
	if err := q.Order("student_user_id, CASE WHEN due_date IS NULL THEN 1 ELSE 0 END, due_date, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.OpenFees: %w", err)
	}
	return rows, nil
}

// --------------------------------------------------------------- payments ---

// NextReceiptNo returns the next receipt number of the series. Call it
// inside InTx: on Postgres the counter row stays locked until the payment
// commits, so numbers are unique and have no gaps.
func (r *FeeRepository) NextReceiptNo(ctx context.Context, schoolID, prefix string) (int64, error) {
	// Create the series on first use; a concurrent creator is not an error.
	if err := r.q(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.ReceiptCounter{SchoolID: schoolID, Prefix: prefix, LastNo: 0}).Error; err != nil {
		return 0, fmt.Errorf("FeeRepository.NextReceiptNo: %w", err)
	}
	if err := r.q(ctx).Model(&model.ReceiptCounter{}).Where("school_id = ? AND prefix = ?", schoolID, prefix).
		UpdateColumn("last_no", gorm.Expr("last_no + 1")).Error; err != nil {
		return 0, fmt.Errorf("FeeRepository.NextReceiptNo: %w", err)
	}
	var c model.ReceiptCounter
	if err := r.q(ctx).Where("school_id = ? AND prefix = ?", schoolID, prefix).First(&c).Error; err != nil {
		return 0, fmt.Errorf("FeeRepository.NextReceiptNo: %w", err)
	}
	return c.LastNo, nil
}

// Allocations returns the allocations of a payment.
func (r *FeeRepository) Allocations(ctx context.Context, paymentID string) ([]model.PaymentAllocation, error) {
	var rows []model.PaymentAllocation
	if err := r.q(ctx).Where("payment_id = ?", paymentID).Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.Allocations: %w", err)
	}
	return rows, nil
}

// PaymentFilter narrows ListPayments.
type PaymentFilter struct {
	StudentID   string
	From, To    *time.Time // paid_on, inclusive
	Mode        string
	CollectedBy string
	Status      string
	Limit       int
	Offset      int
}

// ListPayments returns a school's payments, newest first.
func (r *FeeRepository) ListPayments(ctx context.Context, schoolID string, f PaymentFilter) ([]model.FeePayment, error) {
	var rows []model.FeePayment
	q := r.q(ctx).Where("school_id = ?", schoolID)
	if f.StudentID != "" {
		q = q.Where("student_user_id = ?", f.StudentID)
	}
	if f.From != nil {
		q = q.Where("paid_on >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("paid_on <= ?", *f.To)
	}
	if f.Mode != "" {
		q = q.Where("mode = ?", f.Mode)
	}
	if f.CollectedBy != "" {
		q = q.Where("collected_by = ?", f.CollectedBy)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit).Offset(f.Offset)
	}
	if err := q.Order("paid_on DESC, created_at DESC, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.ListPayments: %w", err)
	}
	return rows, nil
}

// StudentInfo is what reports and receipts show about a student.
type StudentInfo struct {
	UserID          string  `json:"studentUserId"`
	FirstName       string  `json:"firstName"`
	LastName        string  `json:"lastName"`
	AdmissionNumber string  `json:"admissionNumber"`
	ClassID         *string `json:"classId,omitempty"`
	ClassName       string  `json:"className,omitempty"`
}

// StudentsInfo returns name, admission number and class of students of the
// school, by user id.
func (r *FeeRepository) StudentsInfo(ctx context.Context, schoolID string, ids []string) (map[string]StudentInfo, error) {
	var rows []StudentInfo
	err := r.q(ctx).Table("students s").
		Select("s.user_id, u.first_name, u.last_name, s.admission_number, s.class_id, "+
			"COALESCE(c.name, '') || CASE WHEN c.section IS NULL OR c.section = '' THEN '' ELSE '-' || c.section END AS class_name").
		Joins("JOIN users u ON u.id = s.user_id").
		Joins("LEFT JOIN classes c ON c.id = s.class_id").
		Where("s.school_id = ? AND s.user_id IN ?", schoolID, ids).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FeeRepository.StudentsInfo: %w", err)
	}
	out := make(map[string]StudentInfo, len(rows))
	for _, s := range rows {
		out[s.UserID] = s
	}
	return out, nil
}

// UserNames returns "First Last" by user id.
func (r *FeeRepository) UserNames(ctx context.Context, ids []string) (map[string]string, error) {
	var rows []model.User
	if err := r.q(ctx).Select("id", "first_name", "last_name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.UserNames: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, u := range rows {
		out[u.ID] = strings.TrimSpace(u.FirstName + " " + u.LastName)
	}
	return out, nil
}

// FeeItemNames returns fee item names by id for a school.
func (r *FeeRepository) FeeItemNames(ctx context.Context, schoolID string) (map[string]string, error) {
	var rows []model.FeeItem
	if err := r.q(ctx).Where("school_id = ?", schoolID).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("FeeRepository.FeeItemNames: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, f := range rows {
		out[f.ID] = f.Name
	}
	return out, nil
}

// GetByID loads a row by primary key.
func (r *FeeRepository) GetByID(ctx context.Context, dest interface{}, id string) error {
	if err := r.q(ctx).Where("id = ?", id).First(dest).Error; err != nil {
		return fmt.Errorf("FeeRepository.GetByID: %w", err)
	}
	return nil
}

// Approval returns the fee approval of a year, or gorm.ErrRecordNotFound.
func (r *FeeRepository) Approval(ctx context.Context, schoolID, yearID string) (*model.FeeApproval, error) {
	var a model.FeeApproval
	if err := r.q(ctx).Where("school_id = ? AND academic_year_id = ?", schoolID, yearID).Take(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// SaveApproval inserts or replaces a year's fee approval.
func (r *FeeRepository) SaveApproval(ctx context.Context, a *model.FeeApproval) error {
	err := r.q(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "academic_year_id"}}, UpdateAll: true}).Create(a).Error
	if err != nil {
		return fmt.Errorf("FeeRepository.SaveApproval: %w", err)
	}
	return nil
}
