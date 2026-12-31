package exam_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func setup(t *testing.T) (*exam.Service, *model.Exam, *model.ExamResult) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleTeacher, "u1", "u2")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Subjects(t, db, "s1", "m")
	testutil.Students(t, db, "s1", "c1", "st1")
	svc := exam.NewService(repository.NewExamRepository(db), nil)
	ctx := context.Background()
	ex, err := svc.CreateExam(ctx, "s1", "u1", exam.CreateExamRequest{
		Name: "Unit 1", ClassID: "c1", SubjectID: "m", ExamType: "UNIT_TEST", ExamDate: "2026-07-10", MaxMarks: 50,
	})
	require.NoError(t, err)
	res, err := svc.RecordMarks(ctx, "s1", ex.ID, "u1", exam.RecordMarksRequest{StudentID: "st1", MarksObtained: 40})
	require.NoError(t, err)
	require.Equal(t, "A", res.Grade)
	return svc, ex, res
}

func f64(v float64) *float64 { return &v }
func str(v string) *string   { return &v }

func TestUpdateExamPartialAndValidation(t *testing.T) {
	svc, ex, _ := setup(t)
	ctx := context.Background()
	got, err := svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{Name: str(" Unit Test 1 ")})
	require.NoError(t, err)
	require.Equal(t, "Unit Test 1", got.Name)
	require.Equal(t, model.ExamTypeUnitTest, got.ExamType, "omitted fields unchanged")
	require.Equal(t, 50.0, got.MaxMarks)

	got, err = svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{ExamType: str("FINAL"), ExamDate: str("2027-03-01")})
	require.NoError(t, err)
	require.Equal(t, model.ExamTypeFinal, got.ExamType)
	require.True(t, got.ExamDate.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)))

	for name, req := range map[string]exam.UpdateExamRequest{
		"empty name": {Name: str("  ")}, "bad type": {ExamType: str("ORAL")},
		"bad date": {ExamDate: str("01/03/2027")}, "zero max": {MaxMarks: f64(0)},
	} {
		_, err := svc.UpdateExam(ctx, "s1", ex.ID, req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err = svc.UpdateExam(ctx, "other-school", ex.ID, exam.UpdateExamRequest{Name: str("X")})
	require.Equal(t, "NOT_FOUND", code(err), "another school's exam is not found")
}

func TestUpdateExamDuplicateSlot(t *testing.T) {
	svc, ex, _ := setup(t)
	ctx := context.Background()
	_, err := svc.CreateExam(ctx, "s1", "u1", exam.CreateExamRequest{
		Name: "Unit 2", ClassID: "c1", SubjectID: "m", ExamType: "UNIT_TEST", ExamDate: "2026-08-10", MaxMarks: 50,
	})
	require.NoError(t, err)
	_, err = svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{ExamDate: str("2026-08-10")})
	require.Equal(t, "CONFLICT", code(err))
	// Same slot as itself is fine.
	_, err = svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{ExamDate: str("2026-07-10")})
	require.NoError(t, err)
}

func TestUpdateExamMaxMarksRegradesAndGuards(t *testing.T) {
	svc, ex, res := setup(t)
	ctx := context.Background()
	_, err := svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{MaxMarks: f64(39)})
	require.Equal(t, "CONFLICT", code(err), "below the 40 marks already recorded")
	_, err = svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{MaxMarks: f64(40)})
	require.NoError(t, err, "equal to the highest mark is allowed")
	list, _ := svc.ListResultsForExam(ctx, "s1", ex.ID)
	require.Equal(t, "A+", list[0].Grade, "40/40 = 100%")
	_, err = svc.UpdateExam(ctx, "s1", ex.ID, exam.UpdateExamRequest{MaxMarks: f64(100)})
	require.NoError(t, err)
	list, _ = svc.ListResultsForExam(ctx, "s1", ex.ID)
	require.Equal(t, res.ID, list[0].ID)
	require.Equal(t, "D", list[0].Grade, "40/100 = 40%")
}

func TestUpdateAndDeleteResult(t *testing.T) {
	svc, ex, res := setup(t)
	ctx := context.Background()
	got, err := svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u2", exam.UpdateResultRequest{MarksObtained: f64(15)})
	require.NoError(t, err)
	require.Equal(t, 15.0, got.MarksObtained)
	require.Equal(t, "F", got.Grade)
	require.Equal(t, "u2", got.EvaluatedBy)
	got, err = svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u2", exam.UpdateResultRequest{Remarks: str("absent for part B")})
	require.NoError(t, err)
	require.Equal(t, 15.0, got.MarksObtained, "marks unchanged when omitted")
	require.Equal(t, "absent for part B", got.Remarks)

	for _, m := range []float64{-1, 50.5} {
		_, err = svc.UpdateResult(ctx, "s1", ex.ID, res.ID, "u2", exam.UpdateResultRequest{MarksObtained: f64(m)})
		require.Equal(t, "INVALID_PAYLOAD", code(err))
	}
	_, err = svc.UpdateResult(ctx, "s2", ex.ID, res.ID, "u2", exam.UpdateResultRequest{MarksObtained: f64(1)})
	require.Equal(t, "NOT_FOUND", code(err))
	other, _ := svc.CreateExam(ctx, "s1", "u1", exam.CreateExamRequest{
		Name: "Quiz", ClassID: "c1", SubjectID: "m", ExamType: "QUIZ", ExamDate: "2026-07-11", MaxMarks: 10,
	})
	_, err = svc.UpdateResult(ctx, "s1", other.ID, res.ID, "u2", exam.UpdateResultRequest{MarksObtained: f64(1)})
	require.Equal(t, "NOT_FOUND", code(err), "result must belong to the exam")
	require.Equal(t, "NOT_FOUND", code(svc.DeleteResult(ctx, "s1", other.ID, res.ID, "")))

	require.NoError(t, svc.DeleteResult(ctx, "s1", ex.ID, res.ID, ""))
	require.Equal(t, "NOT_FOUND", code(svc.DeleteResult(ctx, "s1", ex.ID, res.ID, "")))
	list, _ := svc.ListResultsForExam(ctx, "s1", ex.ID)
	require.Empty(t, list)
}
