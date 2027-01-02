package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// ExamRepository persists exams and per-student exam results (marksheet).
type ExamRepository struct {
	db *gorm.DB
}

// NewExamRepository creates an ExamRepository.
func NewExamRepository(db *gorm.DB) *ExamRepository {
	return &ExamRepository{db: db}
}

// ------------------------------------------------------------------ exams ---

// CreateExam inserts a new exam.
func (r *ExamRepository) CreateExam(ctx context.Context, e *model.Exam) error {
	if err := r.db.WithContext(ctx).Create(e).Error; err != nil {
		return fmt.Errorf("ExamRepository.CreateExam: %w", err)
	}
	return nil
}

// StandardDivision is a division of a standard and whether it teaches a
// subject.
type StandardDivision struct {
	ClassID        string `json:"classId"`
	Name           string `json:"name"`
	Section        string `json:"section"`
	TeachesSubject bool   `json:"teachesSubject"`
}

// DivisionsOfStandard lists a school's divisions of one standard (optionally
// of one academic year), saying which teach the subject.
func (r *ExamRepository) DivisionsOfStandard(ctx context.Context, schoolID string, gradeLevel int, academicYear, subjectID string) ([]StandardDivision, error) {
	var rows []StandardDivision
	q := r.db.WithContext(ctx).Table("classes c").
		Select(`c.id AS class_id, c.name, c.section,
		        EXISTS (SELECT 1 FROM class_subjects cs WHERE cs.class_id = c.id AND cs.subject_id = ?) AS teaches_subject`, subjectID).
		Where("c.school_id = ? AND c.grade_level = ?", schoolID, gradeLevel)
	if academicYear != "" {
		q = q.Where("c.academic_year = ?", academicYear)
	}
	if err := q.Order("c.section").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ExamRepository.DivisionsOfStandard: %w", err)
	}
	return rows, nil
}

// CreateExams inserts exams all or nothing.
func (r *ExamRepository) CreateExams(ctx context.Context, exams []*model.Exam) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, e := range exams {
			if err := tx.Create(e).Error; err != nil {
				return fmt.Errorf("ExamRepository.CreateExams: %w", err)
			}
		}
		return nil
	})
}

// ExistsByClassSubjectTypeDate reports whether an exam of the same type,
// for the same class and subject, is already scheduled on this date -
// catches accidental double-entry of the same exam.
func (r *ExamRepository) ExistsByClassSubjectTypeDate(ctx context.Context, classID, subjectID, examType string, examDate time.Time) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.Exam{}).
		Where("class_id = ? AND subject_id = ? AND exam_type = ? AND exam_date = ?", classID, subjectID, examType, examDate).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("ExamRepository.ExistsByClassSubjectTypeDate: %w", err)
	}
	return count > 0, nil
}

// GetExamByID fetches an exam by ID.
func (r *ExamRepository) GetExamByID(ctx context.Context, id string) (*model.Exam, error) {
	var e model.Exam
	if err := r.db.WithContext(ctx).First(&e, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("ExamRepository.GetExamByID: %w", err)
	}
	return &e, nil
}

// ListExamsByClass lists exams scheduled for a class.
func (r *ExamRepository) ListExamsByClass(ctx context.Context, classID string, limit, offset int) ([]model.Exam, error) {
	var exams []model.Exam
	err := r.db.WithContext(ctx).Where("class_id = ?", classID).
		Order("exam_date desc").Limit(limit).Offset(offset).Find(&exams).Error
	if err != nil {
		return nil, fmt.Errorf("ExamRepository.ListExamsByClass: %w", err)
	}
	return exams, nil
}

// UpdateExam persists changes to an existing exam.
func (r *ExamRepository) UpdateExam(ctx context.Context, e *model.Exam) error {
	if err := r.db.WithContext(ctx).Model(&model.Exam{}).Where("id = ?", e.ID).Updates(e).Error; err != nil {
		return fmt.Errorf("ExamRepository.UpdateExam: %w", err)
	}
	return nil
}

// DeleteExam removes an exam by ID (results cascade via FK, see migration).
func (r *ExamRepository) DeleteExam(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.Exam{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("ExamRepository.DeleteExam: %w", err)
	}
	return nil
}

// ------------------------------------------------------------- exam_results ---

// UpsertResult inserts a student's exam result, or updates it if one already
// exists for the same (exam, student) pair.
func (r *ExamRepository) UpsertResult(ctx context.Context, res *model.ExamResult) error {
	var existing model.ExamResult
	err := r.db.WithContext(ctx).Where("exam_id = ? AND student_id = ?", res.ExamID, res.StudentID).First(&existing).Error
	switch {
	case err == nil:
		existing.MarksObtained = res.MarksObtained
		existing.Grade = res.Grade
		existing.Remarks = res.Remarks
		existing.EvaluatedBy = res.EvaluatedBy
		if err := r.db.WithContext(ctx).Save(&existing).Error; err != nil {
			return fmt.Errorf("ExamRepository.UpsertResult: update: %w", err)
		}
		*res = existing
		return nil
	case err == gorm.ErrRecordNotFound:
		if err := r.db.WithContext(ctx).Create(res).Error; err != nil {
			return fmt.Errorf("ExamRepository.UpsertResult: create: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("ExamRepository.UpsertResult: lookup: %w", err)
	}
}

// ListResultsForExam lists every student's result for an exam.
func (r *ExamRepository) ListResultsForExam(ctx context.Context, examID string) ([]model.ExamResult, error) {
	var rows []model.ExamResult
	if err := r.db.WithContext(ctx).Where("exam_id = ?", examID).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("ExamRepository.ListResultsForExam: %w", err)
	}
	return rows, nil
}

// ListResultsForStudent lists every exam result recorded for a student,
// joined with exam/subject metadata, to build a consolidated marksheet.
// With publishedOnly, results of exams not yet published are left out.
func (r *ExamRepository) ListResultsForStudent(ctx context.Context, studentID string, publishedOnly bool) ([]model.MarksheetEntry, error) {
	var rows []model.MarksheetEntry
	q := r.db.WithContext(ctx)
	if publishedOnly {
		q = q.Where("e.published_at IS NOT NULL")
	}
	err := q.
		Table("exam_results er").
		Select(`e.id as exam_id, e.name as exam_name, e.subject_id, sub.name as subject_name,
				e.exam_type, e.exam_date, e.max_marks, er.marks_obtained, er.grade`).
		Joins("JOIN exams e ON e.id = er.exam_id").
		Joins("JOIN subjects sub ON sub.id = e.subject_id").
		Where("er.student_id = ?", studentID).
		Order("e.exam_date desc").
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ExamRepository.ListResultsForStudent: %w", err)
	}
	return rows, nil
}

// ExistsOtherExam is ExistsByClassSubjectTypeDate ignoring one exam (the one
// being edited).
func (r *ExamRepository) ExistsOtherExam(ctx context.Context, classID, subjectID, examType string, examDate time.Time, exceptID string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.Exam{}).
		Where("class_id = ? AND subject_id = ? AND exam_type = ? AND exam_date = ? AND id <> ?",
			classID, subjectID, examType, examDate, exceptID).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("ExamRepository.ExistsOtherExam: %w", err)
	}
	return count > 0, nil
}

// SaveExam writes an exam's editable fields.
func (r *ExamRepository) SaveExam(ctx context.Context, e *model.Exam) error {
	if err := r.db.WithContext(ctx).Model(&model.Exam{}).Where("id = ?", e.ID).Updates(map[string]interface{}{
		"name": e.Name, "exam_type": e.ExamType, "exam_date": e.ExamDate, "max_marks": e.MaxMarks, "updated_at": time.Now(),
	}).Error; err != nil {
		return fmt.Errorf("ExamRepository.SaveExam: %w", err)
	}
	return nil
}

// MaxMarksRecorded returns the highest marks recorded for an exam (0 if none).
func (r *ExamRepository) MaxMarksRecorded(ctx context.Context, examID string) (float64, error) {
	var out struct{ M *float64 }
	if err := r.db.WithContext(ctx).Model(&model.ExamResult{}).Select("MAX(marks_obtained) AS m").
		Where("exam_id = ?", examID).Scan(&out).Error; err != nil {
		return 0, fmt.Errorf("ExamRepository.MaxMarksRecorded: %w", err)
	}
	if out.M == nil {
		return 0, nil
	}
	return *out.M, nil
}

// CountResults is how many students have marks for the exam.
func (r *ExamRepository) CountResults(ctx context.Context, examID string) (int64, error) {
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.ExamResult{}).Where("exam_id = ?", examID).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("ExamRepository.CountResults: %w", err)
	}
	return n, nil
}

// GetResultInExam loads a result only if it belongs to examID.
func (r *ExamRepository) GetResultInExam(ctx context.Context, resultID, examID string) (*model.ExamResult, error) {
	var res model.ExamResult
	if err := r.db.WithContext(ctx).Where("id = ? AND exam_id = ?", resultID, examID).First(&res).Error; err != nil {
		return nil, err
	}
	return &res, nil
}

// SaveResult writes a result's marks, grade, remarks and evaluator.
func (r *ExamRepository) SaveResult(ctx context.Context, res *model.ExamResult) error {
	if err := r.db.WithContext(ctx).Model(&model.ExamResult{}).Where("id = ?", res.ID).Updates(map[string]interface{}{
		"marks_obtained": res.MarksObtained, "grade": res.Grade, "remarks": res.Remarks,
		"evaluated_by": res.EvaluatedBy, "updated_at": time.Now(),
	}).Error; err != nil {
		return fmt.Errorf("ExamRepository.SaveResult: %w", err)
	}
	return nil
}

// DeleteResult deletes one exam result.
func (r *ExamRepository) DeleteResult(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.ExamResult{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("ExamRepository.DeleteResult: %w", err)
	}
	return nil
}

// GetRemark loads a student's report-card remark for an academic year.
func (r *ExamRepository) GetRemark(ctx context.Context, schoolID, studentID, yearID string) (*model.ReportCardRemark, error) {
	var m model.ReportCardRemark
	if err := r.db.WithContext(ctx).Where("school_id = ? AND student_user_id = ? AND academic_year_id = ?", schoolID, studentID, yearID).
		First(&m).Error; err != nil {
		return nil, fmt.Errorf("ExamRepository.GetRemark: %w", err)
	}
	return &m, nil
}

// SaveRemark creates or updates a remark.
func (r *ExamRepository) SaveRemark(ctx context.Context, m *model.ReportCardRemark) error {
	if err := r.db.WithContext(ctx).Save(m).Error; err != nil {
		return fmt.Errorf("ExamRepository.SaveRemark: %w", err)
	}
	return nil
}

// ReportCardHeader is what a report card shows about the school, year and
// student.
type ReportCardHeader struct {
	SchoolName    string
	SchoolAddress string
	Year          *model.AcademicYear
	Student       StudentInfo
}

// ReportCardHeaderOf loads the header. yearID empty means the school's
// current year, or the year containing today; Year stays nil if none.
func (r *ExamRepository) ReportCardHeaderOf(ctx context.Context, schoolID, studentID, yearID string, today time.Time) (*ReportCardHeader, error) {
	db := r.db.WithContext(ctx)
	var sch model.School
	if err := db.Where("id = ?", schoolID).First(&sch).Error; err != nil {
		return nil, fmt.Errorf("ExamRepository.ReportCardHeaderOf: school: %w", err)
	}
	h := &ReportCardHeader{SchoolName: sch.Name, SchoolAddress: sch.Address}
	var y model.AcademicYear
	q := db.Where("school_id = ?", schoolID)
	if yearID != "" {
		q = q.Where("id = ?", yearID)
	} else {
		q = q.Where("is_current = ? OR (start_date <= ? AND end_date >= ?)", true, today, today).Order("is_current DESC, start_date DESC")
	}
	switch err := q.First(&y).Error; {
	case err == nil:
		h.Year = &y
	case !errors.Is(err, gorm.ErrRecordNotFound) || yearID != "":
		return nil, fmt.Errorf("ExamRepository.ReportCardHeaderOf: year: %w", err)
	}
	info, err := NewFeeRepository(r.db).StudentsInfo(ctx, schoolID, []string{studentID})
	if err != nil {
		return nil, err
	}
	h.Student = info[studentID]
	h.Student.UserID = studentID
	return h, nil
}

// AttendanceDays returns days marked and days present (half days count as
// half) for a student between two dates, from daily attendance.
func (r *ExamRepository) AttendanceDays(ctx context.Context, schoolID, studentID string, from, to time.Time) (marked, present float64, err error) {
	counts, err := NewMeRepository(r.db).AttendanceCounts(ctx, schoolID, []string{studentID}, from, to)
	if err != nil {
		return 0, 0, err
	}
	c := counts[studentID]
	return c[0], c[1], nil
}

// UpdateMarksState sets the publish, correction-window and final columns.
func (r *ExamRepository) UpdateMarksState(ctx context.Context, examID string, fields map[string]interface{}) error {
	fields["updated_at"] = time.Now()
	if err := r.db.WithContext(ctx).Model(&model.Exam{}).Where("id = ?", examID).Updates(fields).Error; err != nil {
		return fmt.Errorf("ExamRepository.UpdateMarksState: %w", err)
	}
	return nil
}

// FindResult returns a student's result for an exam, or nil.
func (r *ExamRepository) FindResult(ctx context.Context, examID, studentID string) (*model.ExamResult, error) {
	var res model.ExamResult
	err := r.db.WithContext(ctx).Where("exam_id = ? AND student_id = ?", examID, studentID).First(&res).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ExamRepository.FindResult: %w", err)
	}
	return &res, nil
}

// SetPublished records whether an exam's results are published.
func (r *ExamRepository) SetPublished(ctx context.Context, examID string, at *time.Time, by *string) error {
	if err := r.db.WithContext(ctx).Model(&model.Exam{}).Where("id = ?", examID).Updates(map[string]interface{}{
		"published_at": at, "published_by": by, "updated_at": time.Now(),
	}).Error; err != nil {
		return fmt.Errorf("ExamRepository.SetPublished: %w", err)
	}
	return nil
}
