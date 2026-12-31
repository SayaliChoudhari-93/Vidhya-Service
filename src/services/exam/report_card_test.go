package exam_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/testutil"
)

func day(s string) time.Time {
	d, _ := time.Parse("2006-01-02", s)
	return d
}

// cardSetup: s1 with year y1 (2026-27) and y0 (2025-26), class c1, subjects
// maths and science, student st1 with three exams this year (one not
// published yet) and one last year.
func cardSetup(t *testing.T) (*exam.Service, *gorm.DB, map[string]string) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleTeacher, "u1", "u2")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Subjects(t, db, "s1", "maths", "science")
	testutil.Students(t, db, "s1", "c1", "st1")
	for _, y := range []model.AcademicYear{
		{ID: "y0", SchoolID: "s1", Name: "2025-26", StartDate: day("2025-04-01"), EndDate: day("2026-03-31")},
		{ID: "y1", SchoolID: "s1", Name: "2026-27", StartDate: day("2026-04-01"), EndDate: day("2027-03-31"), IsCurrent: true},
	} {
		require.NoError(t, db.Create(&y).Error)
	}
	svc := exam.NewService(repository.NewExamRepository(db), nil)
	ctx := context.Background()
	ids := map[string]string{}
	for _, e := range []struct {
		key, subject, date string
		max, got           float64
		publish            bool
	}{
		{"m1", "maths", "2026-07-10", 50, 45, true},
		{"m2", "maths", "2026-09-10", 50, 35, true},
		{"s1", "science", "2026-07-12", 100, 60, true},
		{"s2", "science", "2026-11-12", 100, 90, false},
		{"old", "maths", "2026-02-10", 100, 10, true},
	} {
		ex, err := svc.CreateExam(ctx, "s1", "u1", exam.CreateExamRequest{Name: "Exam " + e.key, ClassID: "c1", SubjectID: e.subject,
			ExamType: "UNIT_TEST", ExamDate: e.date, MaxMarks: e.max})
		require.NoError(t, err)
		_, err = svc.RecordMarks(ctx, "s1", ex.ID, "u1", exam.RecordMarksRequest{StudentID: "st1", MarksObtained: e.got})
		require.NoError(t, err)
		if e.publish {
			_, err = svc.Publish(ctx, "s1", ex.ID, "u1")
			require.NoError(t, err)
		}
		ids[e.key] = ex.ID
	}
	return svc, db, ids
}

func TestPublishFreezesResults(t *testing.T) {
	svc, ex, res := setup(t)
	ctx := context.Background()
	ms, err := svc.Marksheet(ctx, "st1", true)
	require.NoError(t, err)
	require.Empty(t, ms.Entries, "not published yet")
	ms, err = svc.Marksheet(ctx, "st1", false)
	require.NoError(t, err)
	require.Len(t, ms.Entries, 1, "staff see it")

	_, err = svc.Unpublish(ctx, "s1", ex.ID)
	require.Equal(t, "CONFLICT", code(err), "not published")
	_, err = svc.Publish(ctx, "s2", ex.ID, "u1")
	require.Equal(t, "NOT_FOUND", code(err), "another school")
	p, err := svc.Publish(ctx, "s1", ex.ID, "u1")
	require.NoError(t, err)
	require.NotNil(t, p.PublishedAt)
	require.Equal(t, "u1", *p.PublishedBy)
	_, err = svc.Publish(ctx, "s1", ex.ID, "u1")
	require.Equal(t, "CONFLICT", code(err), "already published")
	got, err := svc.GetExam(ctx, "s1", ex.ID)
	require.NoError(t, err)
	require.NotNil(t, got.PublishedAt, "stored")

	ms, err = svc.Marksheet(ctx, "st1", true)
	require.NoError(t, err)
	require.Len(t, ms.Entries, 1)

	// The correction window: changes need a reason and are reported with
	// the old and new mark. The exam itself no longer changes.
	var seen []exam.MarkChange
	svc.OnMarksChanged(func(_ context.Context, c exam.MarkChange) { seen = append(seen, c) })
	_, err = svc.RecordMarks(ctx, "s1", ex.ID, "u1", exam.RecordMarksRequest{StudentID: "st1", MarksObtained: 1})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "a reason is required")
	_, err = svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u1", exam.UpdateResultRequest{MarksObtained: f64(1), Reason: "   "})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	require.Equal(t, "INVALID_PAYLOAD", code(svc.DeleteResult(ctx, "s1", ex.ID, res.ID, "")))
	_, err = svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u1", exam.UpdateResultRequest{MarksObtained: f64(44), Reason: "re-check: question 4 not totalled"})
	require.NoError(t, err)
	require.Len(t, seen, 1)
	require.Equal(t, 40.0, *seen[0].Before)
	require.Equal(t, 44.0, *seen[0].After)
	require.Equal(t, model.MarksCorrection, seen[0].Stage)
	require.Equal(t, "re-check: question 4 not totalled", seen[0].Reason)
	_, err = svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{MaxMarks: f64(100)})
	require.Equal(t, "CONFLICT", code(err))
	require.Equal(t, "CONFLICT", code(svc.DeleteExam(ctx, "s1", ex.ID)))

	// Unpublishing does not move the window.
	_, err = svc.Unpublish(ctx, "s1", ex.ID)
	require.NoError(t, err)
	again, err := svc.Publish(ctx, "s1", ex.ID, "u1")
	require.NoError(t, err)
	require.Equal(t, p.CorrectionUntil.Unix(), again.CorrectionUntil.Unix(), "the window is fixed at first publication")

	// Day 10: final by itself, for everyone.
	svc.SetClock(func() time.Time { return p.CorrectionUntil.Add(time.Second) })
	got, err = svc.GetExam(ctx, "s1", ex.ID)
	require.NoError(t, err)
	require.Equal(t, model.MarksFinal, got.Stage(p.CorrectionUntil.Add(time.Second)))
	_, err = svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u1", exam.UpdateResultRequest{MarksObtained: f64(50), Reason: "late"})
	require.Equal(t, "CONFLICT", code(err), "final")
	_, err = svc.RecordMarks(ctx, "s1", ex.ID, "u1", exam.RecordMarksRequest{StudentID: "st1", MarksObtained: 50, Reason: "late"})
	require.Equal(t, "CONFLICT", code(err))
	require.Equal(t, "CONFLICT", code(svc.DeleteResult(ctx, "s1", ex.ID, res.ID, "late")))
	_, err = svc.Unpublish(ctx, "s1", ex.ID)
	require.Equal(t, "CONFLICT", code(err), "final results cannot be hidden to reopen them")
	_, err = svc.Finalise(ctx, "s1", ex.ID, "u1")
	require.Equal(t, "CONFLICT", code(err), "already final")
	require.Len(t, seen, 1, "nothing changed after the lock")
}

// The principal can finalise before day 10; not before publishing.
func TestFinaliseEarly(t *testing.T) {
	svc, ex, res := setup(t)
	ctx := context.Background()
	var seen []exam.MarkChange
	svc.OnMarksChanged(func(_ context.Context, c exam.MarkChange) { seen = append(seen, c) })
	// Drafts: corrections need no reason; a first entry is not reported,
	// a changed mark is.
	_, err := svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u1", exam.UpdateResultRequest{MarksObtained: f64(38)})
	require.NoError(t, err)
	require.Len(t, seen, 1)
	require.Equal(t, model.MarksDraft, seen[0].Stage)
	_, err = svc.Finalise(ctx, "s1", ex.ID, "u1")
	require.Equal(t, "CONFLICT", code(err), "publish first")
	_, err = svc.Publish(ctx, "s1", ex.ID, "u1")
	require.NoError(t, err)
	_, err = svc.Finalise(ctx, "s2", ex.ID, "u1")
	require.Equal(t, "NOT_FOUND", code(err))
	f, err := svc.Finalise(ctx, "s1", ex.ID, "u1")
	require.NoError(t, err)
	require.Equal(t, model.MarksFinal, f.MarksStage)
	_, err = svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u1", exam.UpdateResultRequest{MarksObtained: f64(40), Reason: "re-check"})
	require.Equal(t, "CONFLICT", code(err))
	got, err := svc.GetExam(ctx, "s1", ex.ID)
	require.NoError(t, err)
	require.Equal(t, model.MarksFinal, got.MarksStage, "stored and read back")
}

func TestReportCard(t *testing.T) {
	svc, db, _ := cardSetup(t)
	ctx := context.Background()
	for i, d := range []string{"2026-07-01", "2026-07-02", "2026-07-03", "2026-07-04"} {
		status := "PRESENT"
		if i == 3 {
			status = "ABSENT"
		}
		require.NoError(t, db.Create(&model.Attendance{ID: d, SchoolID: "s1", StudentID: "st1", ClassID: "c1", Date: day(d),
			Status: model.AttendanceStatus(status), MarkedBy: "u1"}).Error)
	}
	_, err := svc.SaveRemark(ctx, "s1", "st1", "y1", "u1", exam.RemarkRequest{Remark: "  Sincere and curious.  "})
	require.NoError(t, err)

	rc, err := svc.ReportCard(ctx, "s1", "st1", "y1", false)
	require.NoError(t, err)
	require.Equal(t, "2026-27", rc.AcademicYear)
	require.Equal(t, "ADM-st1", rc.Student.AdmissionNumber)
	require.Len(t, rc.Subjects, 2)
	maths, science := rc.Subjects[0], rc.Subjects[1]
	require.Equal(t, "maths", maths.Subject)
	require.Len(t, maths.Exams, 2, "last year's exam is left out")
	require.Equal(t, 80.0, maths.MarksObtained)
	require.Equal(t, 100.0, maths.MaxMarks)
	require.Equal(t, 80.0, maths.Percent)
	require.Equal(t, "A", maths.Grade)
	require.Equal(t, 150.0, science.MarksObtained, "staff see the unpublished exam")
	require.Equal(t, 230.0, rc.MarksObtained)
	require.Equal(t, 300.0, rc.MaxMarks)
	require.Equal(t, 76.7, rc.Percent)
	require.Equal(t, 4.0, rc.DaysMarked)
	require.Equal(t, 75.0, *rc.AttendancePercent)
	require.Equal(t, "Sincere and curious.", rc.Remark)

	pub, err := svc.ReportCard(ctx, "s1", "st1", "y1", true)
	require.NoError(t, err)
	require.True(t, pub.PublishedOnly)
	require.Equal(t, 60.0, pub.Subjects[1].MarksObtained, "only the published science exam")
	require.Len(t, pub.Subjects[1].Exams, 1)

	def, err := svc.ReportCard(ctx, "s1", "st1", "", true)
	require.NoError(t, err)
	require.Equal(t, "y1", def.AcademicYearID, "the current year by default")

	old, err := svc.ReportCard(ctx, "s1", "st1", "y0", true)
	require.NoError(t, err)
	require.Len(t, old.Subjects, 1)
	require.Equal(t, 10.0, old.Percent)
	require.Equal(t, "F", old.Grade)
	require.Empty(t, old.Remark)

	_, err = svc.ReportCard(ctx, "s2", "st1", "y1", true)
	require.Equal(t, "NOT_FOUND", code(err), "another school's year")

	b := string(exam.ReportCardPDF(rc))
	require.True(t, strings.HasPrefix(b, "%PDF-1.4"))
	for _, want := range []string{"(REPORT CARD  2026-27)", "(maths)", "(Total \\(80.0%\\))", "(Overall: 230 / 300  \\(76.7%\\)  Grade B+)",
		"(Attendance: 3 of 4 days \\(75.0%\\))", "(Sincere and curious.)", "(Principal)"} {
		require.Contains(t, b, want)
	}
}

func TestSaveRemark(t *testing.T) {
	svc, _, _ := cardSetup(t)
	ctx := context.Background()
	a, err := svc.SaveRemark(ctx, "s1", "st1", "y1", "u1", exam.RemarkRequest{Remark: "Good"})
	require.NoError(t, err)
	b, err := svc.SaveRemark(ctx, "s1", "st1", "y1", "u2", exam.RemarkRequest{Remark: "Very good"})
	require.NoError(t, err)
	require.Equal(t, a.ID, b.ID, "one remark per student and year")
	require.Equal(t, "u2", *b.WrittenBy)
	for _, bad := range []string{"", "   ", strings.Repeat("x", 1001)} {
		_, err = svc.SaveRemark(ctx, "s1", "st1", "y1", "u1", exam.RemarkRequest{Remark: bad})
		require.Equal(t, "INVALID_PAYLOAD", code(err))
	}
}

func TestReportCardPDFManyPages(t *testing.T) {
	rc := &exam.ReportCard{SchoolName: "S", Remark: strings.Repeat("word ", 400)}
	for i := 0; i < 12; i++ {
		sr := exam.SubjectResult{Subject: "Subject", MarksObtained: 10, MaxMarks: 20, Percent: 50, Grade: "C"}
		for j := 0; j < 4; j++ {
			sr.Exams = append(sr.Exams, exam.ExamMark{ExamName: "Test", ExamDate: day("2026-07-01"), MaxMarks: 5, MarksObtained: 2.5})
		}
		rc.Subjects = append(rc.Subjects, sr)
	}
	b := string(exam.ReportCardPDF(rc))
	require.NotContains(t, b, "/Count 1 ", "it breaks onto more pages")
	require.Greater(t, strings.Count(b, "/Type /Page /Parent"), 1)
	require.Contains(t, b, "(2.5)")
}
