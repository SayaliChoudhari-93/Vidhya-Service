// Package complaint is the complaint box. Anyone at the school files in
// confidence: a student, or a parent for their child (abuse, bullying), and
// a teacher, an accountant or any member of staff, about anyone: another
// teacher, a student, a parent or someone else (harassment, misconduct).
// A complaint may name the person it is about (AboutUserID).
//
// Who can read a complaint, and why:
//   - the person who filed it: they follow its progress and read the
//     outcome note;
//   - the principal, who acts on it;
//   - trustees: STAFF whose custom role holds "complaints.handle" for all
//     divisions. They oversee the principal;
//   - the platform admin, who oversees the school: read only.
//
// Nobody else can: not other teachers, accountants or parents. The person
// a complaint is about never sees it, whoever they are: it is left out of
// their lists and opening it answers "not found". A complaint about the
// principal (marked so, or naming them) is hidden from the principal: it
// does not appear in their list, their counts or their daily summary, and
// opening it answers "not found", so its existence does not leak.
//
// The account and the outcome note are encrypted at rest, bound to the
// complaint, like child-protection concerns. Emails never carry them, or
// the child's name: they say there is something to read in the app.
//
// Sexual abuse of a child must be reported to the police or the Special
// Juvenile Police Unit without delay (POCSO Act 2012 s.19-21), so such a
// complaint is flagged mandatoryReport for the principal and trustees.
//
// Every day at 08:00 IST the principal (and each trustee) gets the box in
// numbers: total, pending, resolved, new in the last day, oldest waiting.
package complaint

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/requestid"
	"vidhya-service/src/util"
)

// Text limits, in characters.
const (
	MinDescription = 20
	MaxDescription = 4000
	MinNote        = 10
	MaxNote        = 2000
)

// Help is shown to whoever files: help that does not wait for the school.
const Help = "If you are in danger now, call 112 (police). Childline 1098 is free, open day and night, and listens to children."

// DigestHourIST is when the daily summary goes out (India time).
const DigestHourIST = 8

var ist = time.FixedZone("IST", 5*3600+1800)

const (
	ctxDescription = "cb-description"
	ctxOutcome     = "cb-outcome"
	ctxFilerNote   = "cb-filer-note"
)

// Grants returns a STAFF user's custom-role permissions.
type Grants interface {
	Grants(ctx context.Context, userID string) (map[model.Permission]repository.DivisionScope, error)
}

// Inbox stores in-app notifications and knows the school's name.
type Inbox interface {
	AddNotifications(ctx context.Context, ns []model.UserNotification) error
	SchoolName(ctx context.Context, schoolID string) (string, error)
}

// Mailer queues an email.
type Mailer interface {
	EnqueueEmail(ctx context.Context, schoolID *string, to string, msg notify.Message) error
}

// Service runs the complaint box.
type Service struct {
	repo   *repository.ComplaintRepository
	box    *util.SecretBox
	grants Grants
	inbox  Inbox
	mail   Mailer
	now    func() time.Time
}

// NewService builds the service; key is PII_ENCRYPTION_KEY.
func NewService(repo *repository.ComplaintRepository, key string, grants Grants, inbox Inbox, mail Mailer) (*Service, error) {
	if len(key) < 16 {
		return nil, errors.New("complaint.NewService: PII encryption key is missing or too short")
	}
	box, err := util.NewSecretBox("vidhya-complaint-box:" + key)
	if err != nil {
		return nil, fmt.Errorf("complaint.NewService: %w", err)
	}
	return &Service{repo: repo, box: box, grants: grants, inbox: inbox, mail: mail, now: time.Now}, nil
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Viewer is who is asking.
type Viewer struct {
	UserID string
	Role   model.Role
}

// IsTrustee reports whether a STAFF user holds complaints.handle for every
// division.
func (s *Service) IsTrustee(ctx context.Context, v Viewer) (bool, error) {
	if v.Role != model.RoleStaff {
		return false, nil
	}
	g, err := s.grants.Grants(ctx, v.UserID)
	if err != nil {
		return false, err
	}
	scope, ok := g[model.PermComplaintsHandle]
	return ok && scope.All, nil
}

// handles reports whether the viewer is the principal or a trustee, and
// whether they may see complaints about the principal.
func (s *Service) handles(ctx context.Context, v Viewer) (ok, seesAboutPrincipal bool, err error) {
	switch v.Role {
	case model.RolePrincipal:
		return true, false, nil
	case model.RoleAdmin:
		return true, true, nil
	}
	t, err := s.IsTrustee(ctx, v)
	return t, t, err
}

// Complaint is a decrypted complaint.
type Complaint struct {
	ID             string  `json:"id"`
	StudentID      string  `json:"studentId,omitempty"`
	StudentName    string  `json:"studentName,omitempty"`
	AboutUserID    string  `json:"aboutUserId,omitempty"`
	AboutName      string  `json:"aboutName,omitempty"`
	AboutRole      string  `json:"aboutRole,omitempty"`
	FiledBy        *string `json:"filedBy,omitempty"`
	FiledByName    string  `json:"filedByName,omitempty"`
	FilerRole      string  `json:"filerRole"`
	Category       string  `json:"category"`
	AboutPrincipal bool    `json:"aboutPrincipal"`
	Description    string  `json:"description"`
	Status         string  `json:"status"`
	OutcomeNote    string  `json:"outcomeNote,omitempty"`
	// ResolvedByFiler is true when the person who filed it closed it;
	// FilerNote is their closing note.
	ResolvedByFiler bool   `json:"resolvedByFiler"`
	FilerNote       string `json:"filerNote,omitempty"`
	// Meetings set up from this complaint (on the single-complaint read
	// only). The filer sees only meetings they are invited to, without the
	// list of other invitees.
	Meetings        []Meeting  `json:"meetings,omitempty"`
	MandatoryReport bool       `json:"mandatoryReport"`
	FiledAt         time.Time  `json:"filedAt"`
	ResolvedAt      *time.Time `json:"resolvedAt,omitempty"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// Receipt is what the filer gets back.
type Receipt struct {
	Complaint
	Help string `json:"help"`
	// Notice is set when nobody can receive this complaint yet (a
	// complaint about the principal in a school with no trustee).
	Notice string `json:"notice,omitempty"`
}

// FileRequest files a complaint.
type FileRequest struct {
	// StudentID is the child the complaint concerns: required for a student
	// (themself) or a parent (their child); optional for staff.
	StudentID string `json:"studentId,omitempty"`
	// AboutUserID optionally names the person the complaint is about: any
	// member of the school. Naming the principal makes it a complaint
	// about the principal.
	AboutUserID    string `json:"aboutUserId,omitempty"`
	Category       string `json:"category"`
	Description    string `json:"description"`
	AboutPrincipal bool   `json:"aboutPrincipal"`
}

func checkText(v *string, min, max int, name string) error {
	*v = strings.TrimSpace(*v)
	n := utf8.RuneCountInString(*v)
	if n < min || n > max {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be %d to %d characters", name, min, max))
	}
	for _, r := range *v {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, name+" must not contain control characters")
		}
	}
	return nil
}

func validCategory(c string) bool {
	for _, k := range model.ComplaintCategories {
		if c == k {
			return true
		}
	}
	return false
}

// Filers are the roles that file in the complaint box. The principal and
// the platform admin read it instead.
var Filers = []model.Role{model.RoleStudent, model.RoleParent, model.RoleTeacher, model.RoleAccountant, model.RoleStaff}

func isFiler(r model.Role) bool {
	for _, f := range Filers {
		if f == r {
			return true
		}
	}
	return false
}

// File stores a complaint. The caller has proved the filer may speak for
// the student (the student themself, or a linked, unblocked parent) and
// that the student and the named person are of the school.
func (s *Service) File(ctx context.Context, schoolID string, filer Viewer, req FileRequest) (*Receipt, error) {
	if !isFiler(filer.Role) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the principal and the platform admin read the complaint box; they do not file in it")
	}
	if (filer.Role == model.RoleStudent || filer.Role == model.RoleParent) && strings.TrimSpace(req.StudentID) == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentId is required")
	}
	var about *string
	if id := strings.TrimSpace(req.AboutUserID); id != "" {
		if id == filer.UserID {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "a complaint cannot be about yourself")
		}
		p, err := s.repo.SchoolMember(ctx, schoolID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "the person this complaint is about was not found in this school")
		}
		if err != nil {
			return nil, err
		}
		if p.Role == model.RolePrincipal {
			req.AboutPrincipal = true
		}
		about = &id
	}
	var student *string
	if id := strings.TrimSpace(req.StudentID); id != "" {
		student = &id
	}
	req.Category = strings.ToUpper(strings.TrimSpace(req.Category))
	if !validCategory(req.Category) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "category must be one of "+strings.Join(model.ComplaintCategories, ", "))
	}
	if err := checkText(&req.Description, MinDescription, MaxDescription, "description"); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	enc, err := s.box.SealFor(req.Description, ctxDescription+":"+id)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	by := filer.UserID
	c := &model.Complaint{
		ID: id, SchoolID: schoolID, StudentUserID: student, AboutUserID: about, FiledBy: &by, FilerRole: string(filer.Role),
		Category: req.Category, AboutPrincipal: req.AboutPrincipal, DescriptionEnc: enc,
		Status: model.ComplaintOpen, FiledAt: now, UpdatedBy: &by, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, apperrors.TranslateDBError(err)
	}
	view, err := s.get(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	rec := &Receipt{Complaint: *view, Help: Help}
	told, err := s.tellHandlers(ctx, c)
	if err != nil {
		// The complaint is safe in the box; the principal's list and the
		// daily summary still show it.
		logger.Log.ErrorCtx(ctx, "COMPLAINT_NOTICE_FAILED", "complaint %s stored but handlers could not be told: %v", id, err)
	} else if told == 0 {
		rec.Notice = "Nobody at the school can read this complaint yet: no trustee has been set up to receive complaints about the principal. " +
			"It is saved, and the platform administrator can read it. Please also tell Childline (1098) or the police (112)."
		logger.Log.WarnCtx(ctx, "COMPLAINT_UNROUTED: complaint %s has no one to receive it (no trustee with complaints.handle)", id)
	}
	return rec, nil
}

// People finds who a complaint can be about, by name (2 to 60
// characters, at most 20 matches, names and roles only). A student or a
// parent chooses among the school's staff; staff filers among everyone at
// the school. Never the platform admin, never the caller.
func (s *Service) People(ctx context.Context, schoolID string, v Viewer, q string) ([]repository.PersonRef, error) {
	if !isFiler(v.Role) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only those who file in the complaint box search it")
	}
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 2 || n > 60 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "q must be 2 to 60 characters")
	}
	roles := []model.Role{model.RolePrincipal, model.RoleTeacher, model.RoleAccountant, model.RoleStaff}
	if v.Role != model.RoleStudent && v.Role != model.RoleParent {
		roles = append(roles, model.RoleStudent, model.RoleParent)
	}
	return s.repo.SearchPeople(ctx, schoolID, q, roles, v.UserID, 20)
}

// recipients returns who handles complaints at the school: the principals
// (unless the complaint is about the principal) and the trustees.
func (s *Service) recipients(ctx context.Context, schoolID string, aboutPrincipal bool) (principals, trustees []repository.Recipient, err error) {
	people, err := s.repo.Handlers(ctx, schoolID)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range people {
		switch p.Role {
		case model.RolePrincipal:
			if !aboutPrincipal {
				principals = append(principals, p)
			}
		case model.RoleStaff:
			ok, err := s.IsTrustee(ctx, Viewer{UserID: p.UserID, Role: p.Role})
			if err != nil {
				return nil, nil, err
			}
			if ok {
				trustees = append(trustees, p)
			}
		}
	}
	return principals, trustees, nil
}

// tellHandlers sends an in-app notification and an email to each handler:
// the category only, never the child's name or the account.
func (s *Service) tellHandlers(ctx context.Context, c *model.Complaint) (int, error) {
	principals, trustees, err := s.recipients(ctx, c.SchoolID, c.AboutPrincipal)
	if err != nil {
		return 0, err
	}
	to := append(principals, trustees...)
	if len(to) == 0 {
		return 0, nil
	}
	label := strings.ToLower(strings.ReplaceAll(c.Category, "_", " "))
	title := "New complaint in the complaint box: " + label
	body := "A " + strings.ToLower(c.FilerRole) + " has filed a complaint (" + label + "). Open the complaint box in the app to read it."
	if c.AboutPrincipal {
		title = "New complaint about the principal: " + label
		body += " It is about the principal, so the principal cannot see it."
	}
	if c.Category == model.ComplaintSexualAbuse && c.StudentUserID != nil {
		body += "\n\nSexual abuse of a child must be reported to the police or the Special Juvenile Police Unit without delay (POCSO Act s.19)."
	}
	return len(to), s.send(ctx, c.SchoolID, to, model.NotifyComplaintFiled, title, body, c.ID)
}

func (s *Service) send(ctx context.Context, schoolID string, to []repository.Recipient, kind, title, body, linkID string) error {
	school, err := s.inbox.SchoolName(ctx, schoolID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	ns := make([]model.UserNotification, 0, len(to))
	for _, p := range to {
		ns = append(ns, model.UserNotification{
			ID: uuid.NewString(), SchoolID: schoolID, UserID: p.UserID, Kind: kind,
			Title: title, Body: body, LinkType: "COMPLAINT", LinkID: linkID, CreatedAt: now,
		})
		if p.Email != "" {
			sch := schoolID
			if err := s.mail.EnqueueEmail(ctx, &sch, p.Email, notify.ComplaintEmail(school, p.FirstName, title, body)); err != nil {
				return err
			}
		}
	}
	return s.inbox.AddNotifications(ctx, ns)
}

func (s *Service) open(enc *string, field, id string) (string, error) {
	if enc == nil {
		return "", nil
	}
	return s.box.OpenFor(*enc, field+":"+id)
}

func (s *Service) decrypt(row *repository.ComplaintRow) (*Complaint, error) {
	c := &Complaint{
		ID: row.ID, StudentName: strings.TrimSpace(row.StudentFirstName + " " + row.StudentLastName),
		AboutName: strings.TrimSpace(row.AboutFirstName + " " + row.AboutLastName), AboutRole: row.AboutRole,
		FiledBy: row.FiledBy, FiledByName: strings.TrimSpace(row.FilerFirstName + " " + row.FilerLastName),
		FilerRole: row.FilerRole, Category: row.Category, AboutPrincipal: row.AboutPrincipal, Status: row.Status,
		MandatoryReport: row.Category == model.ComplaintSexualAbuse,
		FiledAt:         row.FiledAt, ResolvedAt: row.ResolvedAt, UpdatedAt: row.UpdatedAt,
		ResolvedByFiler: row.ResolvedByFiler,
	}
	if row.StudentUserID != nil {
		c.StudentID = *row.StudentUserID
	}
	if row.AboutUserID != nil {
		c.AboutUserID = *row.AboutUserID
	}
	var err error
	desc := row.DescriptionEnc
	if c.Description, err = s.open(&desc, ctxDescription, row.ID); err != nil {
		return nil, err
	}
	if c.OutcomeNote, err = s.open(row.OutcomeNoteEnc, ctxOutcome, row.ID); err != nil {
		return nil, err
	}
	if c.FilerNote, err = s.open(row.FilerNoteEnc, ctxFilerNote, row.ID); err != nil {
		return nil, err
	}
	return c, nil
}

var errNotFound = apperrors.WithMessage(apperrors.ErrNotFound, "complaint not found")

func (s *Service) get(ctx context.Context, schoolID, id string) (*Complaint, error) {
	row, err := s.repo.Get(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.decrypt(row)
}

// Get returns one complaint to someone allowed to read it; anyone else is
// told it does not exist.
func (s *Service) Get(ctx context.Context, schoolID, id string, v Viewer) (*Complaint, error) {
	c, err := s.get(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if c.FiledBy != nil && *c.FiledBy == v.UserID {
		return c, s.attachMeetings(ctx, schoolID, c, v.UserID)
	}
	if c.AboutUserID != "" && c.AboutUserID == v.UserID {
		return nil, errNotFound
	}
	if err := s.mayHandle(ctx, c, v); err != nil {
		return nil, err
	}
	return c, s.attachMeetings(ctx, schoolID, c, "")
}

// mayHandle answers not found unless the viewer handles this complaint
// (principal, trustee or admin; never about the principal for the principal).
func (s *Service) mayHandle(ctx context.Context, c *Complaint, v Viewer) error {
	ok, seesAboutPrincipal, err := s.handles(ctx, v)
	if err != nil {
		return err
	}
	if !ok || (c.AboutPrincipal && !seesAboutPrincipal) {
		return errNotFound
	}
	return nil
}

func checkStatus(status string) (string, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "", model.ComplaintOpen, model.ComplaintInProgress, model.ComplaintResolved:
		return status, nil
	}
	return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be OPEN, IN_PROGRESS or RESOLVED")
}

// List returns the complaints the viewer handles (principal or trustee).
func (s *Service) List(ctx context.Context, schoolID, status string, v Viewer) ([]Complaint, error) {
	status, err := checkStatus(status)
	if err != nil {
		return nil, err
	}
	ok, seesAboutPrincipal, err := s.handles(ctx, v)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the complaint box is read only by the principal and trustees")
	}
	rows, err := s.repo.List(ctx, schoolID, repository.ComplaintFilter{Status: status, IncludeAboutPrincipal: seesAboutPrincipal, NotAbout: v.UserID})
	if err != nil {
		return nil, err
	}
	return s.decryptAll(rows)
}

// Mine returns the complaints the viewer filed.
func (s *Service) Mine(ctx context.Context, schoolID string, v Viewer) ([]Complaint, error) {
	rows, err := s.repo.List(ctx, schoolID, repository.ComplaintFilter{IncludeAboutPrincipal: true, FiledBy: v.UserID})
	if err != nil {
		return nil, err
	}
	return s.decryptAll(rows)
}

func (s *Service) decryptAll(rows []repository.ComplaintRow) ([]Complaint, error) {
	out := make([]Complaint, 0, len(rows))
	for i := range rows {
		c, err := s.decrypt(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, nil
}

// Summary returns the box in numbers, as the viewer may see it.
func (s *Service) Summary(ctx context.Context, schoolID string, v Viewer) (*repository.ComplaintCounts, error) {
	ok, seesAboutPrincipal, err := s.handles(ctx, v)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the complaint box is read only by the principal and trustees")
	}
	return s.repo.Counts(ctx, schoolID, seesAboutPrincipal, s.now().Add(-24*time.Hour))
}

// UpdateRequest moves a complaint on. The note is shared with the filer.
type UpdateRequest struct {
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// Update moves a complaint OPEN -> IN_PROGRESS -> RESOLVED (or straight to
// RESOLVED). Resolving needs a note for the filer; a resolved complaint is
// final. The filer is told there is an update.
func (s *Service) Update(ctx context.Context, schoolID, id string, v Viewer, req UpdateRequest) (*Complaint, error) {
	cur, err := s.Get(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if v.Role == model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the platform admin reads complaints; the principal or a trustee acts on them")
	}
	if ok, _, err := s.handles(ctx, v); err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or a trustee acts on a complaint")
	}
	if cur.Status == model.ComplaintResolved {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this complaint is resolved")
	}
	row, err := s.repo.Get(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	c := row.Complaint
	now := s.now().UTC()
	status, err := checkStatus(req.Status)
	if err != nil {
		return nil, err
	}
	switch status {
	case model.ComplaintInProgress:
		if c.Status != model.ComplaintOpen {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "this complaint is already in progress")
		}
		if strings.TrimSpace(req.Note) != "" {
			if err := checkText(&req.Note, MinNote, MaxNote, "note"); err != nil {
				return nil, err
			}
		}
	case model.ComplaintResolved:
		if err := checkText(&req.Note, MinNote, MaxNote, "note"); err != nil {
			return nil, err
		}
		c.ResolvedAt = &now
	default:
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be IN_PROGRESS or RESOLVED")
	}
	if req.Note != "" {
		enc, err := s.box.SealFor(req.Note, ctxOutcome+":"+id)
		if err != nil {
			return nil, err
		}
		c.OutcomeNoteEnc = &enc
	}
	actor := v.UserID
	c.Status, c.UpdatedBy, c.UpdatedAt = status, &actor, now
	if err := s.repo.Save(ctx, &c); err != nil {
		return nil, err
	}
	if err := s.tellFiler(ctx, &c); err != nil {
		logger.Log.ErrorCtx(ctx, "COMPLAINT_NOTICE_FAILED", "complaint %s updated but the filer could not be told: %v", id, err)
	}
	return s.get(ctx, schoolID, id)
}

func (s *Service) tellFiler(ctx context.Context, c *model.Complaint) error {
	if c.FiledBy == nil {
		return nil
	}
	p, err := s.repo.Person(ctx, c.SchoolID, *c.FiledBy)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil // account closed since
	}
	if err != nil {
		return err
	}
	title := "Your complaint is being looked into"
	if c.Status == model.ComplaintResolved {
		title = "Your complaint has been resolved"
	}
	body := "There is an update on the complaint you filed. Open the complaint box in the app to read it.\n\n" + Help
	return s.send(ctx, c.SchoolID, []repository.Recipient{*p}, model.NotifyComplaintUpdated, title, body, c.ID)
}

// --------------------------------------------------------- daily summary ---

// digestText writes the summary: numbers only.
func digestText(day time.Time, c *repository.ComplaintCounts, now time.Time) (title, body string) {
	title = fmt.Sprintf("%s: %d pending, %d resolved", day.Format("2 Jan"), c.Pending, c.Resolved)
	var b strings.Builder
	fmt.Fprintf(&b, "Complaint box summary for %s.\n\n", day.Format("Monday 2 January 2006"))
	fmt.Fprintf(&b, "Total complaints: %d\nPending: %d (%d open, %d in progress)\nResolved: %d\nNew in the last 24 hours: %d\n",
		c.Total, c.Pending, c.Open, c.InProgress, c.Resolved, c.NewToday)
	if c.OldestPendingSince != nil {
		days := int(now.Sub(*c.OldestPendingSince).Hours() / 24)
		fmt.Fprintf(&b, "Oldest pending complaint: waiting %d day(s).\n", days)
	}
	b.WriteString("\nOpen the complaint box in the app for details.")
	return title, b.String()
}

// SendDigest sends one school's summary for day, once. It returns whether
// it was sent now (false: it already went out).
func (s *Service) SendDigest(ctx context.Context, schoolID string, day time.Time) (bool, error) {
	d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	principals, trustees, err := s.recipients(ctx, schoolID, false)
	if err != nil {
		return false, err
	}
	if len(principals)+len(trustees) == 0 {
		return false, nil
	}
	claimed, err := s.repo.ClaimDigest(ctx, schoolID, d, s.now().UTC())
	if err != nil || !claimed {
		return false, err
	}
	since := s.now().Add(-24 * time.Hour)
	for _, group := range []struct {
		to             []repository.Recipient
		aboutPrincipal bool
	}{{principals, false}, {trustees, true}} {
		if len(group.to) == 0 {
			continue
		}
		counts, err := s.repo.Counts(ctx, schoolID, group.aboutPrincipal, since)
		if err != nil {
			return true, err
		}
		title, body := digestText(d, counts, s.now())
		if err := s.send(ctx, schoolID, group.to, model.NotifyComplaintDigest, title, body, ""); err != nil {
			return true, err
		}
	}
	return true, nil
}

// SendDigests sends today's summary (IST) to every active school.
func (s *Service) SendDigests(ctx context.Context) (sent int, err error) {
	ids, err := s.repo.ActiveSchools(ctx)
	if err != nil {
		return 0, err
	}
	today := s.now().In(ist)
	for _, id := range ids {
		ok, err := s.SendDigest(ctx, id, today)
		if err != nil {
			logger.Log.ErrorCtx(ctx, "COMPLAINT_DIGEST_FAILED", "school %s: %v", id, err)
			continue
		}
		if ok {
			sent++
		}
	}
	return sent, nil
}

// nextDigest is the next 08:00 IST after now.
func nextDigest(now time.Time) time.Time {
	t := now.In(ist)
	next := time.Date(t.Year(), t.Month(), t.Day(), DigestHourIST, 0, 0, 0, ist)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// RunDaily sends the summaries every day at 08:00 IST until ctx ends. If
// the server starts after 08:00 and today's summary has not gone out, it
// goes out at once.
func (s *Service) RunDaily(ctx context.Context) {
	if s.now().In(ist).Hour() >= DigestHourIST {
		s.runOnce(ctx)
	}
	for {
		wait := time.Until(nextDigest(s.now()))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			s.runOnce(ctx)
		}
	}
}

func (s *Service) runOnce(ctx context.Context) {
	run := requestid.ForJob(ctx, "complaint-digest")
	if n, err := s.SendDigests(run); err != nil && ctx.Err() == nil {
		logger.Log.ErrorCtx(run, "COMPLAINT_DIGEST_FAILED", "%v", err)
	} else if n > 0 {
		logger.Log.InfoCtx(run, "Complaint box: daily summary sent to %d school(s)", n)
	}
}

// HiddenFrom lists the complaints viewer may not know about: those about
// them, and for the principal those about the principal. The audit log and
// the email log hide everything that touches them.
func (s *Service) HiddenFrom(ctx context.Context, schoolID, userID string, role model.Role) ([]string, error) {
	return s.repo.HiddenFrom(ctx, schoolID, userID, role == model.RolePrincipal)
}
