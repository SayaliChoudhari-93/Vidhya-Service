package exam

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/pdf"
	"vidhya-service/src/repository"
)

// RemarkRequest is a report-card remark.
type RemarkRequest struct {
	Remark string `json:"remark"`
}

// SaveRemark writes (or rewrites) a student's remark for an academic year.
func (s *Service) SaveRemark(ctx context.Context, schoolID, studentID, yearID, actorID string, req RemarkRequest) (*model.ReportCardRemark, error) {
	text := strings.TrimSpace(req.Remark)
	if text == "" || len([]rune(text)) > 1000 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "remark must be 1-1000 characters")
	}
	m, err := s.repo.GetRemark(ctx, schoolID, studentID, yearID)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		m = &model.ReportCardRemark{ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: studentID, AcademicYearID: yearID, CreatedAt: time.Now()}
	case err != nil:
		return nil, fmt.Errorf("exam.SaveRemark: %w", err)
	}
	m.Remark, m.WrittenBy, m.UpdatedAt = text, &actorID, time.Now()
	if err := s.repo.SaveRemark(ctx, m); err != nil {
		return nil, fmt.Errorf("exam.SaveRemark: %w", err)
	}
	return m, nil
}

// ExamMark is one exam on a report card.
type ExamMark struct {
	ExamName      string    `json:"examName"`
	ExamType      string    `json:"examType"`
	ExamDate      time.Time `json:"examDate"`
	MaxMarks      float64   `json:"maxMarks"`
	MarksObtained float64   `json:"marksObtained"`
	Grade         string    `json:"grade,omitempty"`
}

// SubjectResult is one subject on a report card with its total.
type SubjectResult struct {
	Subject       string     `json:"subject"`
	Exams         []ExamMark `json:"exams"`
	MarksObtained float64    `json:"marksObtained"`
	MaxMarks      float64    `json:"maxMarks"`
	Percent       float64    `json:"percent"`
	Grade         string     `json:"grade,omitempty"`
}

// ReportCard is a student's results for an academic year.
type ReportCard struct {
	SchoolName        string                 `json:"schoolName"`
	SchoolAddress     string                 `json:"schoolAddress,omitempty"`
	AcademicYearID    string                 `json:"academicYearId,omitempty"`
	AcademicYear      string                 `json:"academicYear,omitempty"`
	Student           repository.StudentInfo `json:"student"`
	Subjects          []SubjectResult        `json:"subjects"`
	MarksObtained     float64                `json:"marksObtained"`
	MaxMarks          float64                `json:"maxMarks"`
	Percent           float64                `json:"percent"`
	Grade             string                 `json:"grade,omitempty"`
	DaysMarked        float64                `json:"daysMarked"`
	DaysPresent       float64                `json:"daysPresent"`
	AttendancePercent *float64               `json:"attendancePercent,omitempty"`
	Remark            string                 `json:"remark,omitempty"`
	// PublishedOnly is true when unpublished results were left out.
	PublishedOnly bool `json:"publishedOnly"`
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// ReportCard builds a student's report card for an academic year (empty
// yearID: the current one). With publishedOnly (students and parents),
// results of unpublished exams are left out.
func (s *Service) ReportCard(ctx context.Context, schoolID, studentID, yearID string, publishedOnly bool) (*ReportCard, error) {
	h, err := s.repo.ReportCardHeaderOf(ctx, schoolID, studentID, yearID, time.Now())
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "academic year not found")
		}
		return nil, fmt.Errorf("exam.ReportCard: %w", err)
	}
	entries, err := s.repo.ListResultsForStudent(ctx, studentID, publishedOnly)
	if err != nil {
		return nil, fmt.Errorf("exam.ReportCard: %w", err)
	}
	rc := &ReportCard{SchoolName: h.SchoolName, SchoolAddress: h.SchoolAddress, Student: h.Student, Subjects: []SubjectResult{}, PublishedOnly: publishedOnly}
	if h.Year != nil {
		rc.AcademicYearID, rc.AcademicYear = h.Year.ID, h.Year.Name
	}
	bySubject := map[string]*SubjectResult{}
	var order []string
	for _, e := range entries {
		if h.Year != nil && (e.ExamDate.Before(h.Year.StartDate) || e.ExamDate.After(h.Year.EndDate)) {
			continue
		}
		sr := bySubject[e.SubjectName]
		if sr == nil {
			sr = &SubjectResult{Subject: e.SubjectName}
			bySubject[e.SubjectName] = sr
			order = append(order, e.SubjectName)
		}
		sr.Exams = append(sr.Exams, ExamMark{ExamName: e.ExamName, ExamType: string(e.ExamType), ExamDate: e.ExamDate,
			MaxMarks: e.MaxMarks, MarksObtained: e.MarksObtained, Grade: e.Grade})
		sr.MarksObtained += e.MarksObtained
		sr.MaxMarks += e.MaxMarks
	}
	sort.Strings(order)
	for _, name := range order {
		sr := bySubject[name]
		sort.Slice(sr.Exams, func(i, j int) bool { return sr.Exams[i].ExamDate.Before(sr.Exams[j].ExamDate) })
		if sr.MaxMarks > 0 {
			sr.Percent = round1(sr.MarksObtained / sr.MaxMarks * 100)
			sr.Grade = s.resolveGrade(ctx, schoolID, sr.MarksObtained, sr.MaxMarks)
		}
		rc.MarksObtained += sr.MarksObtained
		rc.MaxMarks += sr.MaxMarks
		rc.Subjects = append(rc.Subjects, *sr)
	}
	if rc.MaxMarks > 0 {
		rc.Percent = round1(rc.MarksObtained / rc.MaxMarks * 100)
		rc.Grade = s.resolveGrade(ctx, schoolID, rc.MarksObtained, rc.MaxMarks)
	}
	if h.Year != nil {
		to := h.Year.EndDate
		if now := time.Now(); now.Before(to) {
			to = now
		}
		rc.DaysMarked, rc.DaysPresent, err = s.repo.AttendanceDays(ctx, schoolID, studentID, h.Year.StartDate, to)
		if err != nil {
			return nil, fmt.Errorf("exam.ReportCard: %w", err)
		}
		if rc.DaysMarked > 0 {
			p := round1(rc.DaysPresent / rc.DaysMarked * 100)
			rc.AttendancePercent = &p
		}
		m, err := s.repo.GetRemark(ctx, schoolID, studentID, h.Year.ID)
		if err == nil {
			rc.Remark = m.Remark
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("exam.ReportCard: %w", err)
		}
	}
	return rc, nil
}

// ReportCardPDF renders a report card as an A4 PDF.
func ReportCardPDF(rc *ReportCard) []byte {
	d := pdf.New("Report card " + strings.TrimSpace(rc.Student.FirstName+" "+rc.Student.LastName))
	const left, right, bottom = 50.0, 545.0, 790.0
	y := 60.0
	d.Text(left, y, pdf.Bold, 16, rc.SchoolName)
	if rc.SchoolAddress != "" {
		y += 16
		d.Text(left, y, pdf.Regular, 9, rc.SchoolAddress)
	}
	y += 28
	title := "REPORT CARD"
	if rc.AcademicYear != "" {
		title += "  " + rc.AcademicYear
	}
	d.Text(left, y, pdf.Bold, 13, title)
	y += 10
	d.Line(left, y, right, y, 0.8)
	y += 20
	d.Text(left, y, pdf.Regular, 10, "Student:")
	d.Text(left+80, y, pdf.Bold, 10, strings.TrimSpace(rc.Student.FirstName+" "+rc.Student.LastName))
	y += 15
	d.Text(left, y, pdf.Regular, 10, "Admission no.:")
	d.Text(left+80, y, pdf.Regular, 10, rc.Student.AdmissionNumber)
	if rc.Student.ClassName != "" {
		d.Text(left+260, y, pdf.Regular, 10, "Class: "+rc.Student.ClassName)
	}

	header := func() {
		y += 25
		d.Rect(left, y-13, right-left, 18, 0.5)
		d.Text(left+6, y, pdf.Bold, 10, "Subject / exam")
		d.Text(left+250, y, pdf.Bold, 10, "Date")
		d.TextRight(left+380, y, pdf.MonoBold, 10, "Marks")
		d.TextRight(left+430, y, pdf.MonoBold, 10, "Max")
		d.Text(left+450, y, pdf.Bold, 10, "Grade")
	}
	room := func(h float64) {
		if y+h > bottom {
			d.AddPage()
			y = 40
			header()
		}
	}
	num := func(v float64) string {
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.2f", v), "0"), ".0")
	}
	header()
	if len(rc.Subjects) == 0 {
		y += 20
		d.Text(left+6, y, pdf.Regular, 10, "No results yet.")
	}
	for _, sr := range rc.Subjects {
		room(18 * float64(len(sr.Exams)+2))
		y += 20
		d.Text(left+6, y, pdf.Bold, 10, sr.Subject)
		for _, e := range sr.Exams {
			y += 16
			d.Text(left+18, y, pdf.Regular, 9, e.ExamName)
			d.Text(left+250, y, pdf.Regular, 9, e.ExamDate.Format("02 Jan 2006"))
			d.TextRight(left+380, y, pdf.Mono, 9, num(e.MarksObtained))
			d.TextRight(left+430, y, pdf.Mono, 9, num(e.MaxMarks))
			d.Text(left+450, y, pdf.Regular, 9, e.Grade)
		}
		y += 16
		d.Text(left+18, y, pdf.Bold, 9, fmt.Sprintf("Total (%.1f%%)", sr.Percent))
		d.TextRight(left+380, y, pdf.MonoBold, 9, num(sr.MarksObtained))
		d.TextRight(left+430, y, pdf.MonoBold, 9, num(sr.MaxMarks))
		d.Text(left+450, y, pdf.Bold, 9, sr.Grade)
	}
	room(140)
	y += 12
	d.Line(left, y, right, y, 0.5)
	y += 18
	d.Text(left+6, y, pdf.Bold, 11, fmt.Sprintf("Overall: %s / %s  (%.1f%%)  Grade %s", num(rc.MarksObtained), num(rc.MaxMarks), rc.Percent, rc.Grade))
	y += 18
	att := "Attendance: not recorded"
	if rc.AttendancePercent != nil {
		att = fmt.Sprintf("Attendance: %s of %s days (%.1f%%)", num(rc.DaysPresent), num(rc.DaysMarked), *rc.AttendancePercent)
	}
	d.Text(left+6, y, pdf.Regular, 10, att)
	if rc.Remark != "" {
		y += 22
		d.Text(left+6, y, pdf.Bold, 10, "Remarks")
		for _, l := range pdf.Wrap(rc.Remark, 95) {
			room(14)
			y += 14
			d.Text(left+6, y, pdf.Regular, 10, l)
		}
	}
	room(60)
	y += 60
	d.Line(left, y, left+150, y, 0.5)
	d.Line(right-150, y, right, y, 0.5)
	y += 12
	d.Text(left, y, pdf.Regular, 9, "Class teacher")
	d.Text(right-150, y, pdf.Regular, 9, "Principal")
	return d.Bytes()
}
