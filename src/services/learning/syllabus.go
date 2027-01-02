package learning

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/media"
	"vidhya-service/src/repository"
)

// SyllabusRequest creates or changes a syllabus. On update, nil leaves a
// field as it is.
type SyllabusRequest struct {
	GradeLevel   *int    `json:"gradeLevel,omitempty"`
	AcademicYear *string `json:"academicYear,omitempty"`
	SubjectID    *string `json:"subjectId,omitempty"`
	Title        *string `json:"title,omitempty"`
	Content      *string `json:"content,omitempty"`
}

// Syllabus is a syllabus as shown.
type Syllabus struct {
	model.Syllabus
	GradeName   string `json:"gradeName"`
	SubjectName string `json:"subjectName,omitempty"`
	HasFile     bool   `json:"hasFile"`
}

// syllabusGrades returns which standards the viewer reads: every one. The
// syllabus is open to everyone in the school who may read syllabi (the
// route decides who): staff, every student and every parent read every
// standard's syllabus and its PDF. Only the videos follow the standard.
func (s *Service) syllabusGrades(ctx context.Context, schoolID string, v Viewer) (all bool, grades []int, err error) {
	return true, nil, nil
}

// ListSyllabi lists the syllabi the viewer may read, optionally of one
// standard or year.
func (s *Service) ListSyllabi(ctx context.Context, schoolID string, v Viewer, grade *int, year string) ([]Syllabus, error) {
	all, grades, err := s.syllabusGrades(ctx, schoolID, v)
	if err != nil {
		return nil, err
	}
	f := repository.SyllabusFilter{AllGrades: all, Grades: grades, AcademicYear: strings.TrimSpace(year)}
	if grade != nil {
		if !ValidGrade(*grade) {
			return nil, bad("gradeLevel must be -3 to 12, not 0")
		}
		if !all && !contains(grades, *grade) {
			return []Syllabus{}, nil
		}
		f.AllGrades, f.Grades = false, []int{*grade}
	}
	rows, err := s.repo.ListSyllabi(ctx, schoolID, f)
	if err != nil {
		return nil, err
	}
	return s.syllabusViews(ctx, schoolID, rows)
}

func (s *Service) syllabusViews(ctx context.Context, schoolID string, rows []model.Syllabus) ([]Syllabus, error) {
	subjects := []string{}
	for _, r := range rows {
		if r.SubjectID != nil {
			subjects = append(subjects, *r.SubjectID)
		}
	}
	names, err := s.repo.SubjectNames(ctx, schoolID, subjects)
	if err != nil {
		return nil, err
	}
	out := make([]Syllabus, 0, len(rows))
	for _, r := range rows {
		v := Syllabus{Syllabus: r, GradeName: GradeName(r.GradeLevel), HasFile: r.FileKey != nil}
		if r.SubjectID != nil {
			v.SubjectName = names[*r.SubjectID]
		}
		out = append(out, v)
	}
	return out, nil
}

// loadSyllabus returns a syllabus the viewer may read, or "not found".
func (s *Service) loadSyllabus(ctx context.Context, schoolID, id string, v Viewer) (*model.Syllabus, error) {
	row, err := s.repo.Syllabus(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("syllabus")
	}
	if err != nil {
		return nil, err
	}
	all, grades, err := s.syllabusGrades(ctx, schoolID, v)
	if err != nil {
		return nil, err
	}
	if !all && !contains(grades, row.GradeLevel) {
		return nil, notFound("syllabus")
	}
	return row, nil
}

// GetSyllabus returns one syllabus the viewer may read.
func (s *Service) GetSyllabus(ctx context.Context, schoolID, id string, v Viewer) (*Syllabus, error) {
	row, err := s.loadSyllabus(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	out, err := s.syllabusViews(ctx, schoolID, []model.Syllabus{*row})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func principalOnly(v Viewer) error {
	if v.Role != model.RolePrincipal {
		return apperrors.WithMessage(apperrors.ErrForbidden, "only the principal publishes the syllabus")
	}
	return nil
}

func (s *Service) applySyllabus(ctx context.Context, schoolID string, row *model.Syllabus, req SyllabusRequest, create bool) error {
	if create && (req.GradeLevel == nil || req.AcademicYear == nil || req.Title == nil) {
		return bad("gradeLevel, academicYear and title are required")
	}
	if req.GradeLevel != nil {
		if !ValidGrade(*req.GradeLevel) {
			return bad("gradeLevel must be a standard: -3 (Nursery), -2 (LKG), -1 (UKG) or 1 to 12")
		}
		row.GradeLevel = *req.GradeLevel
	}
	if req.AcademicYear != nil {
		y, err := text(*req.AcademicYear, "academicYear", 4, 20)
		if err != nil {
			return err
		}
		row.AcademicYear = y
	}
	if req.Title != nil {
		t, err := text(*req.Title, "title", 3, 200)
		if err != nil {
			return err
		}
		row.Title = t
	}
	if req.Content != nil {
		c, err := text(*req.Content, "content", 0, 20000)
		if err != nil {
			return err
		}
		row.Content = c
	}
	if req.SubjectID != nil {
		sub := strings.TrimSpace(*req.SubjectID)
		if sub == "" {
			row.SubjectID = nil
		} else {
			ok, err := s.repo.SubjectInSchool(ctx, schoolID, sub)
			if err != nil {
				return err
			}
			if !ok {
				return bad("subjectId is not a subject of this school")
			}
			row.SubjectID = &sub
		}
	}
	return nil
}

// CreateSyllabus publishes a standard's syllabus (principal).
func (s *Service) CreateSyllabus(ctx context.Context, schoolID string, v Viewer, req SyllabusRequest) (*Syllabus, error) {
	if err := principalOnly(v); err != nil {
		return nil, err
	}
	row := model.Syllabus{ID: uuid.NewString(), SchoolID: schoolID, CreatedBy: v.UserID, CreatedAt: s.now().UTC()}
	row.UpdatedAt = row.CreatedAt
	if err := s.applySyllabus(ctx, schoolID, &row, req, true); err != nil {
		return nil, err
	}
	if err := s.repo.SaveSyllabus(ctx, &row); err != nil {
		return nil, err
	}
	return s.GetSyllabus(ctx, schoolID, row.ID, v)
}

// UpdateSyllabus changes a syllabus (principal).
func (s *Service) UpdateSyllabus(ctx context.Context, schoolID, id string, v Viewer, req SyllabusRequest) (*Syllabus, error) {
	if err := principalOnly(v); err != nil {
		return nil, err
	}
	row, err := s.loadSyllabus(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if err := s.applySyllabus(ctx, schoolID, row, req, false); err != nil {
		return nil, err
	}
	by := v.UserID
	row.UpdatedBy, row.UpdatedAt = &by, s.now().UTC()
	if err := s.repo.SaveSyllabus(ctx, row); err != nil {
		return nil, err
	}
	return s.GetSyllabus(ctx, schoolID, id, v)
}

// DeleteSyllabus removes a syllabus and its PDF (principal).
func (s *Service) DeleteSyllabus(ctx context.Context, schoolID, id string, v Viewer) error {
	if err := principalOnly(v); err != nil {
		return err
	}
	row, err := s.loadSyllabus(ctx, schoolID, id, v)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteSyllabus(ctx, schoolID, id); err != nil {
		return err
	}
	if row.FileKey != nil && s.store != nil {
		_ = s.store.Delete(*row.FileKey)
	}
	return nil
}

// UploadSyllabusFile attaches the syllabus PDF (principal); a new one
// replaces the old.
func (s *Service) UploadSyllabusFile(ctx context.Context, schoolID, id string, v Viewer, fileName string, body io.Reader) (*Syllabus, error) {
	if err := principalOnly(v); err != nil {
		return nil, err
	}
	row, err := s.loadSyllabus(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, apperrors.New(503, "UNAVAILABLE", "file storage is not configured")
	}
	key, _, size, err := s.store.Put("syllabi", uuid.NewString(), body, MaxSyllabusPDFBytes, media.SniffPDF)
	switch {
	case errors.Is(err, media.ErrTooLarge):
		return nil, apperrors.New(413, "PAYLOAD_TOO_LARGE", fmt.Sprintf("a syllabus PDF may be at most %d MB", MaxSyllabusPDFBytes>>20))
	case errors.Is(err, media.ErrBadType):
		return nil, apperrors.New(415, "UNSUPPORTED_MEDIA_TYPE", "upload a PDF")
	case err != nil:
		return nil, err
	}
	name := cleanFileName(fileName)
	old := row.FileKey
	by := v.UserID
	row.FileKey, row.FileName, row.FileSize, row.UpdatedBy, row.UpdatedAt = &key, &name, &size, &by, s.now().UTC()
	if err := s.repo.SaveSyllabus(ctx, row); err != nil {
		_ = s.store.Delete(key)
		return nil, err
	}
	if old != nil {
		_ = s.store.Delete(*old)
	}
	return s.GetSyllabus(ctx, schoolID, id, v)
}

// cleanFileName keeps a display name safe for a Content-Disposition header.
func cleanFileName(n string) string {
	n = strings.TrimSpace(n)
	if i := strings.LastIndexAny(n, `/\`); i >= 0 {
		n = n[i+1:]
	}
	b := strings.Builder{}
	for _, r := range n {
		if r == '"' || r < 32 || r == 127 {
			continue
		}
		b.WriteRune(r)
	}
	n = b.String()
	if n == "" {
		n = "syllabus.pdf"
	}
	if len(n) > 150 {
		n = n[:150]
	}
	if !strings.HasSuffix(strings.ToLower(n), ".pdf") {
		n += ".pdf"
	}
	return n
}

// OpenSyllabusFile opens the syllabus PDF for a viewer who may read it.
func (s *Service) OpenSyllabusFile(ctx context.Context, schoolID, id string, v Viewer) (media.ReadSeekCloser, time.Time, string, error) {
	row, err := s.loadSyllabus(ctx, schoolID, id, v)
	if err != nil {
		return nil, time.Time{}, "", err
	}
	if row.FileKey == nil || s.store == nil {
		return nil, time.Time{}, "", notFound("syllabus file")
	}
	f, st, err := s.store.Open(ctx, *row.FileKey)
	if err != nil {
		return nil, time.Time{}, "", notFound("syllabus file")
	}
	name := "syllabus.pdf"
	if row.FileName != nil {
		name = *row.FileName
	}
	return f, st, name, nil
}
