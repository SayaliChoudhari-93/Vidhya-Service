// Package privacy implements what the DPDP Act 2023 and the CERT-In
// Directions 2022 ask of a school beyond keeping data safe: a versioned
// privacy notice (s.5, Rule 3), grievance and data-rights requests answered
// within 90 days (s.11-14, Rule 14), and breach handling with its 6-hour,
// 72-hour and "without delay" reports (s.8(6), Rule 7). See
// docs/architecture/legal-compliance.md and DATA-10, DATA-11.
package privacy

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
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
)

// ResponseDays is how long the school has to answer a grievance or a
// data-rights request (DPDP Rules 2025, Rule 14(3)).
const ResponseDays = 90

// Reporting windows after an incident is detected.
const (
	CertInWindow = 6 * time.Hour  // CERT-In Directions 2022, para (ii)
	BoardWindow  = 72 * time.Hour // DPDP Rules 2025, Rule 7(2)(b)
)

var ist = time.FixedZone("IST", 5*3600+1800)

// Mailer queues an email (notify.Outbox).
type Mailer interface {
	EnqueueEmail(ctx context.Context, schoolID *string, to string, msg notify.Message) error
}

// Contacts returns the active, unblocked parents of each student.
type Contacts interface {
	ContactsOf(ctx context.Context, schoolID string, studentIDs []string) (map[string][]repository.ParentContact, error)
}

// Settings returns a school's settings.
type Settings interface {
	Get(ctx context.Context, schoolID string) (model.SchoolSettings, error)
}

// Service implements notices, requests and incidents.
type Service struct {
	repo     *repository.PrivacyRepository
	contacts Contacts
	settings Settings
	mail     Mailer
	now      func() time.Time
}

// NewService creates a privacy Service.
func NewService(repo *repository.PrivacyRepository, contacts Contacts, settings Settings, mail Mailer) *Service {
	return &Service{repo: repo, contacts: contacts, settings: settings, mail: mail, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func invalid(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }

// checkText trims v and checks its length in characters and that it holds
// no control characters other than newlines and tabs.
func checkText(v *string, min, max int, name string) error {
	*v = strings.TrimSpace(*v)
	n := utf8.RuneCountInString(*v)
	if n < min || n > max {
		if min == 0 {
			return invalid(fmt.Sprintf("%s must be at most %d characters", name, max))
		}
		return invalid(fmt.Sprintf("%s must be %d to %d characters", name, min, max))
	}
	for _, r := range *v {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return invalid(name + " must not contain control characters")
		}
	}
	return nil
}

// --- privacy notices --------------------------------------------------------

// NoticeLanguages are English and the 22 languages of the Eighth Schedule
// (ISO 639 codes), in which Rule 3 lets the notice be given.
var NoticeLanguages = []string{"en", "as", "bn", "brx", "doi", "gu", "hi", "kn", "ks", "kok", "mai", "ml",
	"mni", "mr", "ne", "or", "pa", "sa", "sat", "sd", "ta", "te", "ur"}

// Limits of a notice text.
const (
	MaxNoticeTitle = 200
	MaxNoticeBody  = 20000
)

// NoticeText is one language of a notice.
type NoticeText struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// PublishNoticeRequest publishes a new version in one or more languages;
// English is required, so every family can be shown the same text.
type PublishNoticeRequest struct {
	Texts []NoticeText `json:"texts"`
}

// NoticeVersion is a published version with all its languages.
type NoticeVersion struct {
	Version     int                   `json:"version"`
	PublishedAt time.Time             `json:"publishedAt"`
	Texts       []model.PrivacyNotice `json:"texts"`
}

// PublishNotice validates and publishes a new version.
func (s *Service) PublishNotice(ctx context.Context, schoolID, actorID string, req PublishNoticeRequest) (*NoticeVersion, error) {
	if len(req.Texts) == 0 {
		return nil, invalid("texts must have at least the English notice")
	}
	if len(req.Texts) > len(NoticeLanguages) {
		return nil, invalid("too many texts")
	}
	seen := map[string]bool{}
	now := s.now().UTC()
	rows := make([]model.PrivacyNotice, 0, len(req.Texts))
	for _, t := range req.Texts {
		t.Language = strings.ToLower(strings.TrimSpace(t.Language))
		if !contains(NoticeLanguages, t.Language) {
			return nil, invalid("language must be en or a language of the Eighth Schedule (" + strings.Join(NoticeLanguages, ", ") + ")")
		}
		if seen[t.Language] {
			return nil, invalid("language " + t.Language + " is given twice")
		}
		seen[t.Language] = true
		if err := checkText(&t.Title, 3, MaxNoticeTitle, "title"); err != nil {
			return nil, err
		}
		if err := checkText(&t.Body, 50, MaxNoticeBody, "body"); err != nil {
			return nil, err
		}
		actor := actorID
		rows = append(rows, model.PrivacyNotice{
			ID: newID(), SchoolID: schoolID, Language: t.Language, Title: t.Title, Body: t.Body,
			PublishedBy: &actor, PublishedAt: now,
		})
	}
	if !seen["en"] {
		return nil, invalid("an English text (language en) is required")
	}
	v, err := s.repo.PublishNotice(ctx, schoolID, rows)
	if err != nil {
		return nil, err
	}
	return &NoticeVersion{Version: v, PublishedAt: now, Texts: rows}, nil
}

// CurrentNotice is what a family is shown.
type CurrentNotice struct {
	model.PrivacyNotice
	Languages []string `json:"languages"`
	// GrievanceOfficer is how to reach the school about the notice.
	GrievanceOfficer GrievanceContact `json:"grievanceOfficer"`
}

// GrievanceContact is the school's grievance officer.
type GrievanceContact struct {
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// String is the contact as one line for an email.
func (g GrievanceContact) String() string {
	parts := []string{}
	for _, p := range []string{g.Name, g.Email, g.Phone} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return "the school office"
	}
	return strings.Join(parts, ", ")
}

// Grievance returns the school's grievance officer.
func (s *Service) Grievance(ctx context.Context, schoolID string) (GrievanceContact, error) {
	st, err := s.settings.Get(ctx, schoolID)
	if err != nil {
		return GrievanceContact{}, err
	}
	return GrievanceContact{Name: st.GrievanceOfficerName, Email: st.GrievanceOfficerEmail, Phone: st.GrievanceOfficerPhone}, nil
}

// CurrentNotice returns the newest version in the language asked for, or
// in English when that language was not published.
func (s *Service) CurrentNotice(ctx context.Context, schoolID, language string) (*CurrentNotice, error) {
	v, err := s.repo.LatestNoticeVersion(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	if v == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "the school has not published a privacy notice yet")
	}
	all, err := s.repo.Notices(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	language = strings.ToLower(strings.TrimSpace(language))
	var en, want *model.PrivacyNotice
	langs := []string{}
	for i := range all {
		if all[i].Version != v {
			continue
		}
		langs = append(langs, all[i].Language)
		if all[i].Language == language {
			want = &all[i]
		}
		if all[i].Language == "en" {
			en = &all[i]
		}
	}
	if want == nil {
		want = en
	}
	if want == nil {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "the school has not published a privacy notice yet")
	}
	g, err := s.Grievance(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	return &CurrentNotice{PrivacyNotice: *want, Languages: langs, GrievanceOfficer: g}, nil
}

// LatestNoticeVersion returns the newest version number, 0 if none.
func (s *Service) LatestNoticeVersion(ctx context.Context, schoolID string) (int, error) {
	return s.repo.LatestNoticeVersion(ctx, schoolID)
}

// NoticeExists reports whether the version was published.
func (s *Service) NoticeExists(ctx context.Context, schoolID string, version int) (bool, error) {
	n, err := s.repo.Notice(ctx, schoolID, version, "en")
	return n != nil, err
}

// Notices lists every version, newest first.
func (s *Service) Notices(ctx context.Context, schoolID string) ([]NoticeVersion, error) {
	rows, err := s.repo.Notices(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	out := []NoticeVersion{}
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].Version != r.Version {
			out = append(out, NoticeVersion{Version: r.Version, PublishedAt: r.PublishedAt})
		}
		last := &out[len(out)-1]
		last.Texts = append(last.Texts, r)
	}
	return out, nil
}

// --- grievances and data-rights requests ------------------------------------

// Limits of request text.
const (
	MaxRequestDetails = 2000
	MaxResolution     = 2000
)

// SubmitRequest is a grievance or data-rights request. SubjectUserID is
// whose data it is about: the caller (empty) or, for a parent, a child.
type SubmitRequest struct {
	RequestType   string `json:"requestType"`
	SubjectUserID string `json:"subjectUserId,omitempty"`
	Details       string `json:"details"`
}

// Submit stores a request due in ResponseDays. The caller has checked that
// the subject is the requester or a child the requester may act for.
func (s *Service) Submit(ctx context.Context, schoolID, requesterID string, role model.Role, subjectID string, req SubmitRequest) (*model.DataRequest, error) {
	t := strings.ToUpper(strings.TrimSpace(req.RequestType))
	if !contains(model.DataRequestTypes, t) {
		return nil, invalid("requestType must be one of " + strings.Join(model.DataRequestTypes, ", "))
	}
	min := 10
	if t == model.DataRequestAccess {
		min = 0 // "a copy of my child's data" needs no explanation
	}
	if err := checkText(&req.Details, min, MaxRequestDetails, "details"); err != nil {
		return nil, err
	}
	now := s.now()
	today := now.In(ist)
	due := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, ResponseDays)
	requester := requesterID
	d := &model.DataRequest{
		ID: newID(), SchoolID: schoolID, RequesterID: &requester, RequesterRole: string(role),
		SubjectUserID: subjectID, RequestType: t, Details: req.Details, Status: model.DataRequestOpen,
		DueOn: due, CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	if err := s.repo.CreateRequest(ctx, d); err != nil {
		return nil, translate(err)
	}
	return s.withOverdue(d), nil
}

func (s *Service) withOverdue(d *model.DataRequest) *model.DataRequest {
	if d.Status == model.DataRequestOpen || d.Status == model.DataRequestInProgress {
		t := s.now().In(ist)
		today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		d.Overdue = today.After(d.DueOn)
	}
	return d
}

// RequestFilter narrows Requests.
type RequestFilter = repository.RequestFilter

// Requests lists the school's requests, oldest due first, with Overdue set.
func (s *Service) Requests(ctx context.Context, schoolID string, f RequestFilter) ([]model.DataRequest, error) {
	if f.Status != "" {
		f.Status = strings.ToUpper(f.Status)
		if !contains([]string{model.DataRequestOpen, model.DataRequestInProgress, model.DataRequestResolved, model.DataRequestRejected}, f.Status) {
			return nil, invalid("status must be OPEN, IN_PROGRESS, RESOLVED or REJECTED")
		}
	}
	rows, err := s.repo.Requests(ctx, schoolID, f)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		s.withOverdue(&rows[i])
	}
	if rows == nil {
		rows = []model.DataRequest{}
	}
	return rows, nil
}

// Request returns one request of the school.
func (s *Service) Request(ctx context.Context, schoolID, id string) (*model.DataRequest, error) {
	d, err := s.repo.Request(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "request not found")
	}
	return s.withOverdue(d), nil
}

// UpdateRequestStatus moves a request on: OPEN -> IN_PROGRESS -> RESOLVED or
// REJECTED. Closing needs a resolution the requester will read.
type UpdateRequestStatus struct {
	Status     string `json:"status"`
	Resolution string `json:"resolution,omitempty"`
}

// UpdateRequest changes a request's status.
func (s *Service) UpdateRequest(ctx context.Context, schoolID, id, actorID string, req UpdateRequestStatus) (*model.DataRequest, error) {
	d, err := s.repo.Request(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "request not found")
	}
	if d.Status == model.DataRequestResolved || d.Status == model.DataRequestRejected {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this request is already closed")
	}
	st := strings.ToUpper(strings.TrimSpace(req.Status))
	now := s.now().UTC()
	switch st {
	case model.DataRequestInProgress:
		if err := checkText(&req.Resolution, 0, MaxResolution, "resolution"); err != nil {
			return nil, err
		}
		if req.Resolution != "" {
			d.Resolution = req.Resolution
		}
	case model.DataRequestResolved, model.DataRequestRejected:
		if err := checkText(&req.Resolution, 10, MaxResolution, "resolution"); err != nil {
			return nil, err
		}
		actor := actorID
		d.Resolution, d.ResolvedAt, d.ResolvedBy = req.Resolution, &now, &actor
	default:
		return nil, invalid("status must be IN_PROGRESS, RESOLVED or REJECTED")
	}
	d.Status, d.UpdatedAt = st, now
	if err := s.repo.SaveRequest(ctx, d); err != nil {
		return nil, err
	}
	return s.withOverdue(d), nil
}

// --- security incidents ------------------------------------------------------

// Limits of incident text.
const (
	MaxIncidentTitle       = 200
	MaxIncidentDescription = 4000
	MaxDataCategories      = 300
	MaxReference           = 100
	MaxFamilyMessage       = 4000
)

// IncidentRequest records a new incident.
type IncidentRequest struct {
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	Severity       string    `json:"severity"`
	DataCategories string    `json:"dataCategories"`
	DetectedAt     time.Time `json:"detectedAt"`
}

// IncidentView is an incident with its reporting deadlines.
type IncidentView struct {
	model.SecurityIncident
	CertInDueBy      time.Time `json:"certInDueBy"`
	CertInOverdue    bool      `json:"certInOverdue"`
	BoardDueBy       time.Time `json:"boardDueBy"`
	BoardOverdue     bool      `json:"boardOverdue"`
	StudentsNotified int64     `json:"studentsNotified"`
}

func (s *Service) view(ctx context.Context, i *model.SecurityIncident) (*IncidentView, error) {
	n, err := s.repo.CountNotified(ctx, i.SchoolID, i.ID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	v := &IncidentView{SecurityIncident: *i, CertInDueBy: i.DetectedAt.Add(CertInWindow), BoardDueBy: i.DetectedAt.Add(BoardWindow), StudentsNotified: n}
	v.CertInOverdue = i.CertInReportedAt == nil && now.After(v.CertInDueBy)
	v.BoardOverdue = i.BoardReportedAt == nil && now.After(v.BoardDueBy)
	return v, nil
}

var severities = []string{model.SeverityLow, model.SeverityMedium, model.SeverityHigh, model.SeverityCritical}

// CreateIncident records an incident.
func (s *Service) CreateIncident(ctx context.Context, schoolID, actorID string, req IncidentRequest) (*IncidentView, error) {
	if err := checkText(&req.Title, 5, MaxIncidentTitle, "title"); err != nil {
		return nil, err
	}
	if err := checkText(&req.Description, 0, MaxIncidentDescription, "description"); err != nil {
		return nil, err
	}
	if err := checkText(&req.DataCategories, 0, MaxDataCategories, "dataCategories"); err != nil {
		return nil, err
	}
	sev := strings.ToUpper(strings.TrimSpace(req.Severity))
	if !contains(severities, sev) {
		return nil, invalid("severity must be one of " + strings.Join(severities, ", "))
	}
	now := s.now().UTC()
	if req.DetectedAt.IsZero() {
		req.DetectedAt = now
	}
	if req.DetectedAt.After(now.Add(5*time.Minute)) || req.DetectedAt.Before(now.AddDate(-1, 0, 0)) {
		return nil, invalid("detectedAt must be within the last year and not in the future")
	}
	actor := actorID
	i := &model.SecurityIncident{
		ID: newID(), SchoolID: schoolID, Title: req.Title, Description: req.Description, Severity: sev,
		DataCategories: req.DataCategories, Status: model.IncidentOpen, DetectedAt: req.DetectedAt.UTC(),
		CreatedBy: &actor, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.CreateIncident(ctx, i); err != nil {
		return nil, translate(err)
	}
	return s.view(ctx, i)
}

// Incidents lists the school's incidents with their deadlines.
func (s *Service) Incidents(ctx context.Context, schoolID string) ([]IncidentView, error) {
	rows, err := s.repo.Incidents(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	out := make([]IncidentView, 0, len(rows))
	for i := range rows {
		v, err := s.view(ctx, &rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, nil
}

// Incident returns one incident with its deadlines.
func (s *Service) Incident(ctx context.Context, schoolID, id string) (*IncidentView, error) {
	i, err := s.repo.Incident(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "incident not found")
	}
	return s.view(ctx, i)
}

// UpdateIncidentRequest records progress. Omitted fields keep their value.
type UpdateIncidentRequest struct {
	Status           *string    `json:"status,omitempty"`
	Severity         *string    `json:"severity,omitempty"`
	Description      *string    `json:"description,omitempty"`
	DataCategories   *string    `json:"dataCategories,omitempty"`
	CertInReportedAt *time.Time `json:"certInReportedAt,omitempty"`
	CertInReference  *string    `json:"certInReference,omitempty"`
	BoardReportedAt  *time.Time `json:"boardReportedAt,omitempty"`
	BoardReference   *string    `json:"boardReference,omitempty"`
}

// UpdateIncident records progress on an incident. A closed incident cannot
// change.
func (s *Service) UpdateIncident(ctx context.Context, schoolID, id string, req UpdateIncidentRequest) (*IncidentView, error) {
	i, err := s.repo.Incident(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "incident not found")
	}
	if i.Status == model.IncidentClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this incident is closed")
	}
	now := s.now().UTC()
	if req.Description != nil {
		if err := checkText(req.Description, 0, MaxIncidentDescription, "description"); err != nil {
			return nil, err
		}
		i.Description = *req.Description
	}
	if req.DataCategories != nil {
		if err := checkText(req.DataCategories, 0, MaxDataCategories, "dataCategories"); err != nil {
			return nil, err
		}
		i.DataCategories = *req.DataCategories
	}
	if req.Severity != nil {
		sev := strings.ToUpper(strings.TrimSpace(*req.Severity))
		if !contains(severities, sev) {
			return nil, invalid("severity must be one of " + strings.Join(severities, ", "))
		}
		i.Severity = sev
	}
	for _, r := range []struct {
		at   *time.Time
		ref  *string
		dAt  **time.Time
		dRef *string
		name string
	}{
		{req.CertInReportedAt, req.CertInReference, &i.CertInReportedAt, &i.CertInReference, "certIn"},
		{req.BoardReportedAt, req.BoardReference, &i.BoardReportedAt, &i.BoardReference, "board"},
	} {
		if r.at != nil {
			if r.at.Before(i.DetectedAt) || r.at.After(now.Add(5*time.Minute)) {
				return nil, invalid(r.name + "ReportedAt must be after detectedAt and not in the future")
			}
			t := r.at.UTC()
			*r.dAt = &t
		}
		if r.ref != nil {
			if err := checkText(r.ref, 0, MaxReference, r.name+"Reference"); err != nil {
				return nil, err
			}
			*r.dRef = *r.ref
		}
	}
	if req.Status != nil {
		st := strings.ToUpper(strings.TrimSpace(*req.Status))
		switch st {
		case model.IncidentOpen, model.IncidentContained:
		case model.IncidentClosed:
			if i.CertInReportedAt == nil || i.BoardReportedAt == nil {
				return nil, apperrors.WithMessage(apperrors.ErrConflict,
					"record the CERT-In and Data Protection Board reports before closing the incident")
			}
			i.ClosedAt = &now
		default:
			return nil, invalid("status must be OPEN, CONTAINED or CLOSED")
		}
		i.Status = st
	}
	i.UpdatedAt = now
	if err := s.repo.SaveIncident(ctx, i); err != nil {
		return nil, translate(err)
	}
	return s.view(ctx, i)
}

// NotifyFamiliesRequest tells affected families. Name the students, or
// the divisions, or set AllStudents; Message says what happened, what data
// was involved, the likely consequences and what the school is doing
// (Rule 7(1)).
type NotifyFamiliesRequest struct {
	StudentIDs  []string `json:"studentIds,omitempty"`
	ClassIDs    []string `json:"classIds,omitempty"`
	AllStudents bool     `json:"allStudents,omitempty"`
	Message     string   `json:"message"`
}

// NotifyResult reports what NotifyFamilies queued.
type NotifyResult struct {
	Students int `json:"students"`
	// AlreadyNotified were told earlier about this incident and skipped.
	AlreadyNotified int `json:"alreadyNotified"`
	EmailsQueued    int `json:"emailsQueued"`
	// WithoutContact lists students with no parent email on record: the
	// office must reach these families another way.
	WithoutContact []string `json:"withoutContact"`
}

// MaxNotifyStudents bounds one call.
const MaxNotifyStudents = 10000

// NotifyFamilies emails the parents of each affected student once per
// incident and records who was told. The caller has checked the ids
// belong to the school. Blocked parents (court orders) are not written to.
func (s *Service) NotifyFamilies(ctx context.Context, schoolID, id string, req NotifyFamiliesRequest) (*NotifyResult, error) {
	i, err := s.repo.Incident(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "incident not found")
	}
	if err := checkText(&req.Message, 20, MaxFamilyMessage, "message"); err != nil {
		return nil, err
	}
	var ids []string
	switch {
	case req.AllStudents:
		ids, err = s.repo.CurrentStudentIDs(ctx, schoolID, nil)
	case len(req.ClassIDs) > 0:
		ids, err = s.repo.CurrentStudentIDs(ctx, schoolID, req.ClassIDs)
	default:
		ids = dedupe(req.StudentIDs)
		if len(ids) > MaxNotifyStudents {
			return nil, invalid(fmt.Sprintf("at most %d students per call", MaxNotifyStudents))
		}
		var in map[string]bool
		if in, err = s.repo.StudentsInSchool(ctx, schoolID, ids); err == nil {
			for _, id := range ids {
				if !in[id] {
					return nil, apperrors.WithMessage(apperrors.ErrNotFound, "student not found")
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, invalid("name studentIds or classIds, or set allStudents")
	}
	if len(ids) > MaxNotifyStudents {
		return nil, invalid(fmt.Sprintf("at most %d students per call", MaxNotifyStudents))
	}
	done, err := s.repo.NotifiedStudents(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	todo := make([]string, 0, len(ids))
	res := &NotifyResult{Students: len(ids), WithoutContact: []string{}}
	for _, sid := range ids {
		if done[sid] {
			res.AlreadyNotified++
			continue
		}
		todo = append(todo, sid)
	}
	contacts, err := s.contacts.ContactsOf(ctx, schoolID, todo)
	if err != nil {
		return nil, err
	}
	name, err := s.repo.SchoolName(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	g, err := s.Grievance(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	msg := notify.BreachNoticeEmail(name, i.Title, req.Message, g.String())
	now := s.now().UTC()
	sent := map[string]bool{} // one email per parent, even with two children affected
	rows := make([]model.SecurityIncidentStudent, 0, len(todo))
	school := schoolID
	for _, sid := range todo {
		n := 0
		for _, c := range contacts[sid] {
			if c.Email == "" {
				continue
			}
			n++
			if sent[c.Email] {
				continue
			}
			sent[c.Email] = true
			if err := s.mail.EnqueueEmail(ctx, &school, c.Email, msg); err != nil {
				return nil, err
			}
			res.EmailsQueued++
		}
		if n == 0 {
			res.WithoutContact = append(res.WithoutContact, sid)
		}
		rows = append(rows, model.SecurityIncidentStudent{IncidentID: id, SchoolID: schoolID, StudentUserID: sid, NotifiedAt: now, Recipients: n})
	}
	if len(rows) > 0 {
		i.FamiliesNotifiedAt, i.UpdatedAt = &now, now
		if err := s.repo.RecordNotified(ctx, i, rows); err != nil {
			return nil, translate(err)
		}
	}
	return res, nil
}

// --- helpers -----------------------------------------------------------------

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func dedupe(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func notFound(err error, msg string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperrors.WithMessage(apperrors.ErrNotFound, msg)
	}
	return err
}

func translate(err error) error { return apperrors.TranslateDBError(err) }

func newID() string { return uuid.NewString() }
