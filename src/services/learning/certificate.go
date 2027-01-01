package learning

// Course completion certificates. When a student finishes the last lesson
// of a course (each lesson watched to the end), a certificate is issued at
// once with their name, the course and the date. It is kept even if the
// course changes later; the PDF can be downloaded by the student, their
// parents, their teachers, the principal and the admin.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/pdf"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
)

var ist = time.FixedZone("IST", 5*3600+1800)

// Certificate is a certificate as shown in lists.
type Certificate struct {
	model.LearningCertificate
	GradeName string `json:"gradeName,omitempty"`
	KindName  string `json:"kindName"`
}

var kindNames = map[string]string{model.CourseGeneral: "For everyone", model.CourseSyllabus: "Syllabus", model.CoursePremium: "Premium", model.CoursePremiumPro: "Premium Pro"}

func certView(c model.LearningCertificate) Certificate {
	v := Certificate{LearningCertificate: c, KindName: kindNames[c.CourseKind]}
	if c.GradeLevel != nil {
		v.GradeName = GradeName(*c.GradeLevel)
	}
	return v
}

// certify issues the certificate when the student has finished every
// ready lesson of the course. It returns the certificate (new or old) or
// nil when lessons remain.
func (s *Service) certify(ctx context.Context, schoolID string, c *model.LearningCourse, studentID string) (*model.LearningCertificate, error) {
	if old, err := s.repo.CertificateOf(ctx, schoolID, c.ID, studentID); err != nil || old != nil {
		return old, err
	}
	videos, err := s.repo.Videos(ctx, []string{c.ID})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, v := range videos {
		if v.Status == model.VideoReady {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	prog, err := s.repo.Progress(ctx, schoolID, studentID, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if p, ok := prog[id]; !ok || p.CompletedAt == nil {
			return nil, nil
		}
	}
	names, err := s.repo.Names(ctx, []string{studentID})
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 5)
	_, _ = rand.Read(raw)
	now := s.now().UTC()
	cert := &model.LearningCertificate{ID: uuid.NewString(), SchoolID: schoolID, CourseID: c.ID, StudentID: studentID,
		Serial:      fmt.Sprintf("VC-%s-%s", now.In(ist).Format("2006"), strings.ToUpper(hex.EncodeToString(raw))),
		StudentName: names[studentID], CourseTitle: c.Title, CourseKind: c.Kind, GradeLevel: c.GradeLevel,
		Lessons: len(ids), CompletedAt: now, CreatedAt: now}
	if err := s.repo.SaveCertificate(ctx, cert); err != nil {
		return nil, err
	}
	got, err := s.repo.CertificateOf(ctx, schoolID, c.ID, studentID)
	if err != nil || got == nil {
		return got, err
	}
	if got.ID == cert.ID && s.notify != nil {
		to := []repository.Recipient{}
		if st, err := s.repo.Recipient(ctx, schoolID, studentID); err == nil && st != nil {
			to = append(to, *st)
		}
		if ps, err := s.repo.ParentsOf(ctx, schoolID, studentID); err == nil {
			to = append(to, ps...)
		}
		_, _ = s.notify.People(ctx, schoolID, to, familynotify.Notice{Kind: model.NotifyEnrolmentDecided,
			Title: "Course completed: " + c.Title,
			Body: fmt.Sprintf("%s has completed the course \"%s\" (%d lessons). The certificate is ready to download under Learning.",
				got.StudentName, c.Title, got.Lessons),
			LinkType: "LEARNING_COURSE", LinkID: c.ID, InAppOnly: true})
	}
	return got, nil
}

// StudentCertificates lists a student's certificates. The caller has
// checked who may see the student.
func (s *Service) StudentCertificates(ctx context.Context, schoolID, studentID string) ([]Certificate, error) {
	rows, err := s.repo.Certificates(ctx, schoolID, []string{studentID})
	if err != nil {
		return nil, err
	}
	out := make([]Certificate, 0, len(rows))
	for _, r := range rows {
		out = append(out, certView(r))
	}
	return out, nil
}

// LoadCertificate is one certificate of the school.
func (s *Service) LoadCertificate(ctx context.Context, schoolID, id string) (*model.LearningCertificate, error) {
	c, err := s.repo.Certificate(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("certificate")
	}
	return c, err
}

// CertificatePDF draws the certificate (A4).
func (s *Service) CertificatePDF(ctx context.Context, c *model.LearningCertificate) ([]byte, error) {
	school, err := s.repo.SchoolName(ctx, c.SchoolID)
	if err != nil {
		return nil, err
	}
	d := pdf.New("Certificate of completion - " + c.StudentName)
	const left, right = 60.0, pdf.PageWidth - 60
	d.Rect(30, 30, pdf.PageWidth-60, pdf.PageHeight-60, 2)
	d.Rect(38, 38, pdf.PageWidth-76, pdf.PageHeight-76, 0.6)
	center := func(y float64, f pdf.Font, size float64, s string) {
		// Helvetica averages about 0.5 em per character.
		w := float64(len(s)) * size * 0.5
		d.Text((pdf.PageWidth-w)/2, y, f, size, s)
	}
	center(130, pdf.Bold, 20, school)
	center(210, pdf.Bold, 30, "Certificate of Completion")
	d.Line(left+80, 228, right-80, 228, 1)
	center(290, pdf.Regular, 14, "This is to certify that")
	center(345, pdf.Bold, 26, c.StudentName)
	d.Line(left+60, 358, right-60, 358, 0.5)
	center(405, pdf.Regular, 14, "has successfully completed the course")
	y := 455.0
	for _, line := range pdf.Wrap(c.CourseTitle, 44) {
		center(y, pdf.Bold, 20, line)
		y += 28
	}
	detail := kindNames[c.CourseKind]
	if c.GradeLevel != nil {
		detail += " - " + GradeName(*c.GradeLevel)
	}
	detail += fmt.Sprintf(" - %d lessons", c.Lessons)
	center(y+10, pdf.Regular, 12, detail)
	center(y+60, pdf.Regular, 14, "Completed on "+c.CompletedAt.In(ist).Format("2 January 2006"))
	d.Line(left, 720, left+170, 720, 0.5)
	d.Text(left, 738, pdf.Regular, 10, "Principal, "+school)
	d.Text(right-200, 738, pdf.Regular, 9, "Certificate no. "+c.Serial)
	d.Text(right-200, 752, pdf.Regular, 9, "Issued by Vidhya on "+c.CreatedAt.In(ist).Format("02 Jan 2006"))
	return d.Bytes(), nil
}
