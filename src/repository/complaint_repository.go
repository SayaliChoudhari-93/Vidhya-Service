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

// ComplaintRepository stores the complaint box.
type ComplaintRepository struct {
	db *gorm.DB
}

// NewComplaintRepository creates a ComplaintRepository.
func NewComplaintRepository(db *gorm.DB) *ComplaintRepository {
	return &ComplaintRepository{db: db}
}

// ComplaintRow is a complaint with the names of the child and the filer.
type ComplaintRow struct {
	model.Complaint
	StudentFirstName string
	StudentLastName  string
	FilerFirstName   string
	FilerLastName    string
	AboutFirstName   string
	AboutLastName    string
	AboutRole        string
}

// ComplaintFilter narrows a list.
type ComplaintFilter struct {
	Status string
	// IncludeAboutPrincipal is false for the principal: complaints about
	// them are for the trustees only.
	IncludeAboutPrincipal bool
	FiledBy               string // "" = anyone
	// NotAbout leaves out complaints about this person: nobody reads a
	// complaint about themself.
	NotAbout string
}

func (r *ComplaintRepository) rows(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("complaints c").
		Select("c.*, su.first_name AS student_first_name, su.last_name AS student_last_name, " +
			"fu.first_name AS filer_first_name, fu.last_name AS filer_last_name, " +
			"au.first_name AS about_first_name, au.last_name AS about_last_name, au.role AS about_role").
		Joins("LEFT JOIN users su ON su.id = c.student_user_id").
		Joins("LEFT JOIN users fu ON fu.id = c.filed_by").
		Joins("LEFT JOIN users au ON au.id = c.about_user_id")
}

// Create stores a new complaint.
func (r *ComplaintRepository) Create(ctx context.Context, c *model.Complaint) error {
	if err := r.db.WithContext(ctx).Create(c).Error; err != nil {
		return fmt.Errorf("ComplaintRepository.Create: %w", err)
	}
	return nil
}

// Get returns one complaint of the school.
func (r *ComplaintRepository) Get(ctx context.Context, schoolID, id string) (*ComplaintRow, error) {
	var row ComplaintRow
	err := r.rows(ctx).Where("c.school_id = ? AND c.id = ?", schoolID, id).Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// List returns the school's complaints, newest first.
func (r *ComplaintRepository) List(ctx context.Context, schoolID string, f ComplaintFilter) ([]ComplaintRow, error) {
	q := r.rows(ctx).Where("c.school_id = ?", schoolID)
	if f.Status != "" {
		q = q.Where("c.status = ?", f.Status)
	}
	if !f.IncludeAboutPrincipal {
		q = q.Where("c.about_principal = ?", false)
	}
	if f.FiledBy != "" {
		q = q.Where("c.filed_by = ?", f.FiledBy)
	}
	if f.NotAbout != "" {
		q = q.Where("(c.about_user_id IS NULL OR c.about_user_id <> ?)", f.NotAbout)
	}
	var rows []ComplaintRow
	if err := q.Order("c.filed_at DESC, c.id").Limit(500).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ComplaintRepository.List: %w", err)
	}
	return rows, nil
}

// Save writes a changed complaint.
func (r *ComplaintRepository) Save(ctx context.Context, c *model.Complaint) error {
	err := r.db.WithContext(ctx).Model(&model.Complaint{}).Where("school_id = ? AND id = ?", c.SchoolID, c.ID).
		Updates(map[string]interface{}{
			"status": c.Status, "outcome_note_enc": c.OutcomeNoteEnc, "resolved_at": c.ResolvedAt,
			"updated_by": c.UpdatedBy, "updated_at": c.UpdatedAt,
			"filer_note_enc": c.FilerNoteEnc, "resolved_by_filer": c.ResolvedByFiler,
		}).Error
	if err != nil {
		return fmt.Errorf("ComplaintRepository.Save: %w", err)
	}
	return nil
}

// ComplaintCounts is the complaint box in numbers.
type ComplaintCounts struct {
	Total      int64            `json:"total"`
	Open       int64            `json:"open"`
	InProgress int64            `json:"inProgress"`
	Pending    int64            `json:"pending"` // open + in progress
	Resolved   int64            `json:"resolved"`
	NewToday   int64            `json:"newLast24Hours"`
	ByCategory map[string]int64 `json:"byCategory"`
	// OldestPendingSince is when the longest-waiting pending complaint was filed.
	OldestPendingSince *time.Time `json:"oldestPendingSince,omitempty"`
}

// Counts returns the school's totals.
func (r *ComplaintRepository) Counts(ctx context.Context, schoolID string, includeAboutPrincipal bool, since time.Time) (*ComplaintCounts, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&model.Complaint{}).Where("school_id = ?", schoolID)
		if !includeAboutPrincipal {
			q = q.Where("about_principal = ?", false)
		}
		return q
	}
	var groups []struct {
		Status   string
		Category string
		N        int64
	}
	if err := base().Select("status, category, COUNT(*) AS n").Group("status, category").Scan(&groups).Error; err != nil {
		return nil, fmt.Errorf("ComplaintRepository.Counts: %w", err)
	}
	c := &ComplaintCounts{ByCategory: map[string]int64{}}
	for _, k := range model.ComplaintCategories {
		c.ByCategory[k] = 0
	}
	for _, g := range groups {
		c.Total += g.N
		c.ByCategory[g.Category] += g.N
		switch g.Status {
		case model.ComplaintOpen:
			c.Open += g.N
		case model.ComplaintInProgress:
			c.InProgress += g.N
		case model.ComplaintResolved:
			c.Resolved += g.N
		}
	}
	c.Pending = c.Open + c.InProgress
	if err := base().Where("filed_at >= ?", since).Count(&c.NewToday).Error; err != nil {
		return nil, fmt.Errorf("ComplaintRepository.Counts: new: %w", err)
	}
	if c.Pending > 0 {
		var oldest model.Complaint
		if err := base().Where("status <> ?", model.ComplaintResolved).Order("filed_at").Take(&oldest).Error; err != nil {
			return nil, fmt.Errorf("ComplaintRepository.Counts: oldest: %w", err)
		}
		t := oldest.FiledAt
		c.OldestPendingSince = &t
	}
	return c, nil
}

// Recipient is a person to tell about the complaint box.
type Recipient struct {
	UserID    string
	FirstName string
	Email     string
	Role      model.Role
}

// Handlers returns the school's active principals and active STAFF users
// (the caller keeps the STAFF users whose custom role holds
// complaints.handle for all divisions).
func (r *ComplaintRepository) Handlers(ctx context.Context, schoolID string) ([]Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND role IN ?", schoolID, true, []model.Role{model.RolePrincipal, model.RoleStaff}).
		Order("role, first_name, id").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("ComplaintRepository.Handlers: %w", err)
	}
	return out, nil
}

// Person returns one active user of the school (to tell a filer).
func (r *ComplaintRepository) Person(ctx context.Context, schoolID, userID string) (*Recipient, error) {
	var out Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND id = ? AND is_active = ?", schoolID, userID, true).Take(&out).Error
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SchoolMember returns an active, signed-up member of the school (not the
// platform admin), for naming who a complaint is about.
func (r *ComplaintRepository) SchoolMember(ctx context.Context, schoolID, userID string) (*Recipient, error) {
	var out Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND id = ? AND is_active = ? AND deleted_at IS NULL AND role <> ?", schoolID, userID, true, model.RoleAdmin).Take(&out).Error
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// PersonRef names a member of the school, for choosing who a complaint is
// about: no contact details.
type PersonRef struct {
	UserID string     `json:"userId"`
	Name   string     `json:"name"`
	Role   model.Role `json:"role"`
}

// SearchPeople finds active members of the school by name, among roles.
func (r *ComplaintRepository) SearchPeople(ctx context.Context, schoolID, q string, roles []model.Role, exclude string, limit int) ([]PersonRef, error) {
	like := "%" + escapeLike(strings.ToLower(q)) + "%"
	var rows []struct {
		UserID    string
		FirstName string
		LastName  string
		Role      model.Role
	}
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Select("id AS user_id, first_name, last_name, role").
		Where("school_id = ? AND is_active = ? AND deleted_at IS NULL AND role IN ? AND id <> ?", schoolID, true, roles, exclude).
		Where(`(LOWER(first_name) LIKE ? ESCAPE '\' OR LOWER(last_name) LIKE ? ESCAPE '\' OR LOWER(first_name || ' ' || last_name) LIKE ? ESCAPE '\')`, like, like, like).
		Order("first_name, last_name, id").Limit(limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ComplaintRepository.SearchPeople: %w", err)
	}
	out := make([]PersonRef, 0, len(rows))
	for _, p := range rows {
		out = append(out, PersonRef{UserID: p.UserID, Name: strings.TrimSpace(p.FirstName + " " + p.LastName), Role: p.Role})
	}
	return out, nil
}

// ActiveSchools returns the IDs of active schools (for the daily summary).
func (r *ComplaintRepository) ActiveSchools(ctx context.Context) ([]string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Model(&model.School{}).Where("is_active = ?", true).Order("id").Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("ComplaintRepository.ActiveSchools: %w", err)
	}
	return ids, nil
}

// ClaimDigest records that the school's summary for day goes out now. It
// returns false when it already went out (another server or a restart).
func (r *ComplaintRepository) ClaimDigest(ctx context.Context, schoolID string, day time.Time, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.ComplaintDigest{SchoolID: schoolID, DigestDate: day, SentAt: now})
	if res.Error != nil {
		return false, fmt.Errorf("ComplaintRepository.ClaimDigest: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// HiddenFrom lists the ids of the school's complaints that userID may not
// see because they are about them (or, for the principal, about the
// principal). The audit log and the email log hide what touches these.
func (r *ComplaintRepository) HiddenFrom(ctx context.Context, schoolID, userID string, isPrincipal bool) ([]string, error) {
	q := r.db.WithContext(ctx).Model(&model.Complaint{}).Where("school_id = ?", schoolID)
	if isPrincipal {
		q = q.Where("about_principal = ? OR about_user_id = ?", true, userID)
	} else {
		q = q.Where("about_user_id = ?", userID)
	}
	var ids []string
	err := q.Pluck("id", &ids).Error
	return ids, err
}

// ------------------------------------------------------- complaint meetings ---

// ComplaintMeetingPersonRef is one invitee, by name and role.
type ComplaintMeetingPersonRef struct {
	MeetingID string     `json:"-"`
	UserID    string     `json:"userId"`
	Name      string     `json:"name"`
	Role      model.Role `json:"role"`
}

// CreateMeeting stores a meeting and its invitees in one transaction.
func (r *ComplaintRepository) CreateMeeting(ctx context.Context, m *model.ComplaintMeeting, people []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("ComplaintRepository.CreateMeeting: %w", err)
		}
		rows := make([]model.ComplaintMeetingPerson, 0, len(people))
		for _, u := range people {
			rows = append(rows, model.ComplaintMeetingPerson{MeetingID: m.ID, UserID: u, SchoolID: m.SchoolID})
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return fmt.Errorf("ComplaintRepository.CreateMeeting people: %w", err)
			}
		}
		return nil
	})
}

// Meetings returns a complaint's meetings, soonest first.
func (r *ComplaintRepository) Meetings(ctx context.Context, schoolID, complaintID string) ([]model.ComplaintMeeting, error) {
	var out []model.ComplaintMeeting
	err := r.db.WithContext(ctx).Where("school_id = ? AND complaint_id = ?", schoolID, complaintID).
		Order("starts_at, id").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("ComplaintRepository.Meetings: %w", err)
	}
	return out, nil
}

// Meeting returns one meeting of a complaint.
func (r *ComplaintRepository) Meeting(ctx context.Context, schoolID, complaintID, id string) (*model.ComplaintMeeting, error) {
	var m model.ComplaintMeeting
	err := r.db.WithContext(ctx).Where("school_id = ? AND complaint_id = ? AND id = ?", schoolID, complaintID, id).Take(&m).Error
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// MeetingPeople returns the invitees of these meetings.
func (r *ComplaintRepository) MeetingPeople(ctx context.Context, schoolID string, meetingIDs []string) ([]ComplaintMeetingPersonRef, error) {
	if len(meetingIDs) == 0 {
		return nil, nil
	}
	var rows []struct {
		MeetingID, UserID, FirstName, LastName string
		Role                                   model.Role
	}
	err := r.db.WithContext(ctx).Table("complaint_meeting_people p").
		Select("p.meeting_id, p.user_id, u.first_name, u.last_name, u.role").
		Joins("JOIN users u ON u.id = p.user_id").
		Where("p.school_id = ? AND p.meeting_id IN ?", schoolID, meetingIDs).
		Order("u.first_name, u.last_name, u.id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ComplaintRepository.MeetingPeople: %w", err)
	}
	out := make([]ComplaintMeetingPersonRef, 0, len(rows))
	for _, p := range rows {
		out = append(out, ComplaintMeetingPersonRef{MeetingID: p.MeetingID, UserID: p.UserID, Name: strings.TrimSpace(p.FirstName + " " + p.LastName), Role: p.Role})
	}
	return out, nil
}

// MeetingRecipients returns the active invitees of a meeting, to tell them.
func (r *ComplaintRepository) MeetingRecipients(ctx context.Context, schoolID, meetingID string) ([]Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Table("complaint_meeting_people p").
		Select("u.id AS user_id, u.first_name, u.email, u.role").
		Joins("JOIN users u ON u.id = p.user_id").
		Where("p.school_id = ? AND p.meeting_id = ? AND u.is_active = ?", schoolID, meetingID, true).
		Order("u.id").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("ComplaintRepository.MeetingRecipients: %w", err)
	}
	return out, nil
}

// CancelMeeting marks a scheduled meeting cancelled; false when it was not
// scheduled any more.
func (r *ComplaintRepository) CancelMeeting(ctx context.Context, m *model.ComplaintMeeting) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.ComplaintMeeting{}).
		Where("school_id = ? AND id = ? AND status = ?", m.SchoolID, m.ID, model.ComplaintMeetingScheduled).
		Updates(map[string]interface{}{"status": model.ComplaintMeetingCancelled, "cancelled_by": m.CancelledBy, "cancelled_at": m.CancelledAt, "cancel_reason": m.CancelReason})
	if res.Error != nil {
		return false, fmt.Errorf("ComplaintRepository.CancelMeeting: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}
