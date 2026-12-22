// Package retention records when students and staff leave the school and
// erases their personal data when the retention period is over
// (docs/architecture/sensitive-data.md, DATA-09):
//
//   - "Left" is the date on the Transfer Certificate for a student (or the
//     day they passed out / were withdrawn) and the last working day for
//     staff. The login is switched off on that day.
//   - One year after it, personal data is erased: contact details, address,
//     blood group, Aadhaar, category, medical details, parent links, the
//     login and free text the family typed. The academic record stays:
//     name, admission number, date of birth, gender, classes, attendance,
//     marks, TC number, fees and consents (the school must answer
//     verification and duplicate-TC requests for years).
//   - A parent is erased, name included, with their last child in the school.
//   - Teachers and other staff follow the same one-year rule; their name
//     stays on the marks and attendance they recorded.
//   - Audit logs are kept for the school's audit_log_years (default 3, at
//     least 1), longer than the data they describe.
package retention

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/requestid"
)

// PersonalDataRetention is how long personal data is kept after leaving.
var PersonalDataRetention = struct{ Years, Months, Days int }{Years: 1}

// DefaultAuditLogYears applies when a school has no policy; the minimum is
// one year (DPDP Rules: logs of processing are kept at least a year).
const (
	DefaultAuditLogYears = 3
	MinAuditLogYears     = 1
	MaxTCNumber          = 50
)

// ActionPersonalDataErased marks the audit row of an erasure.
const ActionPersonalDataErased = "PERSONAL_DATA_ERASED"

var ist = time.FixedZone("IST", 5*3600+1800)

// AuditSink records audit rows (audit.Recorder).
type AuditSink interface {
	RecordEntry(ctx context.Context, row *model.AuditLog) error
}

// Service implements leaving and erasure.
type Service struct {
	repo  *repository.RetentionRepository
	audit AuditSink
	now   func() time.Time
}

// NewService creates the service.
func NewService(repo *repository.RetentionRepository, sink AuditSink) *Service {
	return &Service{repo: repo, audit: sink, now: time.Now}
}

// ExitRequest records that someone left.
type ExitRequest struct {
	LeftOn   string `json:"leftOn"`             // YYYY-MM-DD; today if empty
	Reason   string `json:"reason"`             // see model.StudentLeavingReasons / StaffLeavingReasons
	TCNumber string `json:"tcNumber,omitempty"` // students; required for TC_ISSUED
}

// Leaver is a person who left, with the day their data will be erased.
type Leaver struct {
	repository.LeaverRow
	EraseOn time.Time `json:"eraseOn"`
}

func (s *Service) today() time.Time {
	n := s.now().In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// EraseOn is the day personal data of someone who left on leftOn is erased.
func EraseOn(leftOn time.Time) time.Time {
	return leftOn.AddDate(PersonalDataRetention.Years, PersonalDataRetention.Months, PersonalDataRetention.Days)
}

// RecordStudentExit marks a student as having left and switches off their
// login. Parents keep their login (receipts, report cards, the TC) until
// their last child's data is erased.
func (s *Service) RecordStudentExit(ctx context.Context, schoolID, studentID, actorID string, req ExitRequest) (*Leaver, error) {
	return s.recordExit(ctx, schoolID, studentID, actorID, req, true)
}

// RecordStaffExit does the same for a teacher, accountant, principal or
// STAFF user.
func (s *Service) RecordStaffExit(ctx context.Context, schoolID, userID, actorID string, req ExitRequest) (*Leaver, error) {
	return s.recordExit(ctx, schoolID, userID, actorID, req, false)
}

func (s *Service) recordExit(ctx context.Context, schoolID, userID, actorID string, req ExitRequest, student bool) (*Leaver, error) {
	u, err := s.repo.UserInSchool(ctx, schoolID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	reasons := model.StaffLeavingReasons
	if student {
		if u.Role != model.RoleStudent {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "this user is not a student")
		}
		reasons = model.StudentLeavingReasons
	} else {
		switch u.Role {
		case model.RoleTeacher, model.RoleAccountant, model.RoleStaff, model.RolePrincipal:
		default:
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				"record leaving for teachers and staff here; students use /students/{id}/exit and parents leave with their last child")
		}
	}
	if u.PersonalDataErasedAt != nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this person's personal data has already been erased")
	}
	req.Reason = strings.ToUpper(strings.TrimSpace(req.Reason))
	if !contains(reasons, req.Reason) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "reason must be one of "+strings.Join(reasons, ", "))
	}
	leftOn := s.today()
	if req.LeftOn != "" {
		d, err := time.Parse("2006-01-02", req.LeftOn)
		if err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "leftOn must be a date (YYYY-MM-DD)")
		}
		leftOn = d
	}
	if leftOn.After(s.today()) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "leftOn cannot be in the future; record the exit on the day")
	}
	req.TCNumber = strings.TrimSpace(req.TCNumber)
	if !student && req.TCNumber != "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "tcNumber is for students")
	}
	if req.Reason == model.LeavingTCIssued && req.TCNumber == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "tcNumber is required when a Transfer Certificate is issued")
	}
	if len(req.TCNumber) > MaxTCNumber {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("tcNumber must be at most %d characters", MaxTCNumber))
	}
	if err := s.repo.RecordExit(ctx, schoolID, userID, leftOn, req.Reason, req.TCNumber, actorID); err != nil {
		if errors.Is(err, repository.ErrAlreadyErased) {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "this person's personal data has already been erased")
		}
		return nil, err
	}
	return &Leaver{LeaverRow: repository.LeaverRow{UserID: u.ID, Role: u.Role, FirstName: u.FirstName, LastName: u.LastName,
		LeftOn: leftOn, LeavingReason: req.Reason}, EraseOn: EraseOn(leftOn)}, nil
}

// UndoExit re-admits a student or takes back a staff exit, while the data
// is still there.
func (s *Service) UndoExit(ctx context.Context, schoolID, userID string, student bool) error {
	u, err := s.repo.UserInSchool(ctx, schoolID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return err
	}
	if student != (u.Role == model.RoleStudent) || u.Role == model.RoleParent {
		return apperrors.ErrNotFound
	}
	if u.PersonalDataErasedAt != nil {
		return apperrors.WithMessage(apperrors.ErrConflict, "the personal data has been erased; admit the student again as a new record")
	}
	if u.LeftOn == nil {
		return apperrors.WithMessage(apperrors.ErrConflict, "no exit is recorded")
	}
	if err := s.repo.UndoExit(ctx, schoolID, userID); err != nil {
		if errors.Is(err, repository.ErrAlreadyErased) {
			return apperrors.WithMessage(apperrors.ErrConflict, "the personal data has been erased")
		}
		return err
	}
	return nil
}

// Leavers lists who left and when their data will be erased.
func (s *Service) Leavers(ctx context.Context, schoolID string) ([]Leaver, error) {
	rows, err := s.repo.Leavers(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	out := make([]Leaver, 0, len(rows))
	for _, r := range rows {
		out = append(out, Leaver{LeaverRow: r, EraseOn: EraseOn(r.LeftOn)})
	}
	return out, nil
}

// RunResult says what one run did.
type RunResult struct {
	Erased           int   `json:"erased"`
	Failed           int   `json:"failed"`
	AuditRowsDeleted int64 `json:"auditRowsDeleted"`
}

const batchSize = 200

// Run erases everyone whose retention period is over and trims old audit
// logs. It is safe to run on several instances at once and to repeat.
func (s *Service) Run(ctx context.Context) (RunResult, error) {
	var res RunResult
	now := s.now()
	// Left on or before this date: one year (the retention period) has passed.
	cutoff := s.today().AddDate(-PersonalDataRetention.Years, -PersonalDataRetention.Months, -PersonalDataRetention.Days)
	tried := map[string]bool{}
	for {
		users, err := s.repo.DueForErasure(ctx, cutoff, batchSize)
		if err != nil {
			return res, err
		}
		progressed := false
		for _, u := range users {
			if tried[u.ID] || u.SchoolID == nil {
				continue
			}
			tried[u.ID] = true
			progressed = true
			erased, err := s.erase(ctx, *u.SchoolID, u, now)
			if err != nil {
				res.Failed++
				logger.Log.ErrorCtx(ctx, "RETENTION_ERASE_FAILED", "user %s: %s", u.ID, err)
				continue
			}
			for _, e := range erased {
				res.Erased++
				s.recordErasure(ctx, e, u.LeftOn)
			}
		}
		if !progressed || len(users) < batchSize {
			break
		}
	}

	years, err := s.repo.AuditYearsBySchool(ctx)
	if err != nil {
		return res, err
	}
	years[""] = DefaultAuditLogYears // platform rows
	for school, y := range years {
		if y < MinAuditLogYears {
			y = DefaultAuditLogYears
		}
		n, err := s.repo.PurgeAuditLogs(ctx, school, now.AddDate(-y, 0, 0))
		if err != nil {
			return res, err
		}
		res.AuditRowsDeleted += n
	}
	return res, nil
}

func (s *Service) erase(ctx context.Context, schoolID string, u model.User, now time.Time) ([]repository.ErasedUser, error) {
	switch u.Role {
	case model.RoleStudent:
		return s.repo.EraseStudent(ctx, schoolID, u.ID, now)
	case model.RoleParent, model.RoleAdmin:
		// Parents leave with their last child; never erase an admin here.
		return nil, nil
	default:
		ok, err := s.repo.EraseStaff(ctx, schoolID, u.ID, now)
		if err != nil || !ok {
			return nil, err
		}
		return []repository.ErasedUser{{UserID: u.ID, SchoolID: schoolID, Role: u.Role}}, nil
	}
}

func (s *Service) recordErasure(ctx context.Context, e repository.ErasedUser, leftOn *time.Time) {
	if s.audit == nil {
		return
	}
	det := map[string]string{"role": string(e.Role)}
	if leftOn != nil && e.Role != model.RoleParent {
		det["leftOn"] = leftOn.Format("2006-01-02")
	}
	raw, _ := json.Marshal(det)
	school := e.SchoolID
	_ = s.audit.RecordEntry(ctx, &model.AuditLog{
		SchoolID: &school, Action: ActionPersonalDataErased, EntityType: "user", EntityID: e.UserID,
		ActorRole: "SYSTEM", Outcome: "SUCCESS", Details: string(raw),
	})
}

// RunDaily runs the job at start and then every 24 hours until ctx ends.
func (s *Service) RunDaily(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		// One correlation ID per run: its log lines and the audit rows it
		// writes ("PERSONAL_DATA_ERASED") share it.
		run := requestid.ForJob(ctx, "retention")
		if r, err := s.Run(run); err != nil && ctx.Err() == nil {
			logger.Log.ErrorCtx(run, "RETENTION_RUN_FAILED", "%s", err)
		} else if r.Erased > 0 || r.AuditRowsDeleted > 0 || r.Failed > 0 {
			logger.Log.InfoCtx(run, "Retention: erased %d, failed %d, audit rows deleted %d", r.Erased, r.Failed, r.AuditRowsDeleted)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
