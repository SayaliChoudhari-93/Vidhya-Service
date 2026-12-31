package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// MeetingRepository stores parent-teacher meetings, their invites and the
// in-app notification inbox. Every query names the school (TEN-01), so a
// meeting or a notification of another school is simply "not found".
type MeetingRepository struct {
	db *gorm.DB
}

// NewMeetingRepository creates a MeetingRepository.
func NewMeetingRepository(db *gorm.DB) *MeetingRepository {
	return &MeetingRepository{db: db}
}

// InviteRow is an invite with the student's name.
type InviteRow struct {
	model.MeetingInvite
	FirstName string
	LastName  string
}

// CreateWithInvites stores a meeting and its invites in one transaction, so
// a meeting never exists without its invite list.
func (r *MeetingRepository) CreateWithInvites(ctx context.Context, m *model.Meeting, invites []model.MeetingInvite) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("MeetingRepository.Create: %w", err)
		}
		if len(invites) > 0 {
			if err := tx.CreateInBatches(invites, 200).Error; err != nil {
				return fmt.Errorf("MeetingRepository.Create invites: %w", err)
			}
		}
		return nil
	})
}

// Get returns a meeting of the school, or gorm.ErrRecordNotFound.
func (r *MeetingRepository) Get(ctx context.Context, schoolID, id string) (*model.Meeting, error) {
	var m model.Meeting
	if err := r.db.WithContext(ctx).Where("school_id = ? AND id = ?", schoolID, id).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// Save updates a meeting's editable fields.
func (r *MeetingRepository) Save(ctx context.Context, m *model.Meeting) error {
	err := r.db.WithContext(ctx).Model(&model.Meeting{}).
		Where("school_id = ? AND id = ?", m.SchoolID, m.ID).
		Updates(map[string]interface{}{
			"title": m.Title, "agenda_json": m.AgendaJSON, "mode": m.Mode, "location": m.Location,
			"starts_at": m.StartsAt, "ends_at": m.EndsAt, "slot_minutes": m.SlotMinutes,
			"status": m.Status, "cancel_reason": m.CancelReason, "updated_at": m.UpdatedAt,
		}).Error
	if err != nil {
		return fmt.Errorf("MeetingRepository.Save: %w", err)
	}
	return nil
}

// MeetingFilter narrows a meeting list.
type MeetingFilter struct {
	// ClassIDs limits to these divisions; nil = every division.
	ClassIDs []string
	// StudentIDs limits to meetings that invite one of these students.
	StudentIDs []string
	From, To   *time.Time
	Status     string
}

// List returns the school's meetings, soonest first.
func (r *MeetingRepository) List(ctx context.Context, schoolID string, f MeetingFilter) ([]model.Meeting, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if f.ClassIDs != nil {
		if len(f.ClassIDs) == 0 {
			return []model.Meeting{}, nil
		}
		q = q.Where("class_id IN ?", f.ClassIDs)
	}
	if f.StudentIDs != nil {
		if len(f.StudentIDs) == 0 {
			return []model.Meeting{}, nil
		}
		q = q.Where("id IN (SELECT meeting_id FROM meeting_invites WHERE school_id = ? AND student_user_id IN ?)", schoolID, f.StudentIDs)
	}
	if f.From != nil {
		q = q.Where("ends_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("starts_at < ?", *f.To)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var out []model.Meeting
	if err := q.Order("starts_at, id").Limit(500).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("MeetingRepository.List: %w", err)
	}
	return out, nil
}

// Invites returns a meeting's invites in slot order; studentIDs non-nil
// limits them to those students (a parent sees only their own children).
func (r *MeetingRepository) Invites(ctx context.Context, schoolID, meetingID string, studentIDs []string) ([]InviteRow, error) {
	q := r.db.WithContext(ctx).Table("meeting_invites i").
		Select("i.*, u.first_name, u.last_name").
		Joins("JOIN users u ON u.id = i.student_user_id").
		Where("i.school_id = ? AND i.meeting_id = ?", schoolID, meetingID)
	if studentIDs != nil {
		if len(studentIDs) == 0 {
			return []InviteRow{}, nil
		}
		q = q.Where("i.student_user_id IN ?", studentIDs)
	}
	var rows []InviteRow
	if err := q.Order("i.slot_start, u.first_name, u.last_name").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("MeetingRepository.Invites: %w", err)
	}
	return rows, nil
}

// InvitesOf returns the invites of several meetings, for the given students
// only (nil = all), keyed by meeting.
func (r *MeetingRepository) InvitesOf(ctx context.Context, schoolID string, meetingIDs, studentIDs []string) (map[string][]InviteRow, error) {
	out := map[string][]InviteRow{}
	if len(meetingIDs) == 0 || (studentIDs != nil && len(studentIDs) == 0) {
		return out, nil
	}
	q := r.db.WithContext(ctx).Table("meeting_invites i").
		Select("i.*, u.first_name, u.last_name").
		Joins("JOIN users u ON u.id = i.student_user_id").
		Where("i.school_id = ? AND i.meeting_id IN ?", schoolID, meetingIDs)
	if studentIDs != nil {
		q = q.Where("i.student_user_id IN ?", studentIDs)
	}
	var rows []InviteRow
	if err := q.Order("i.slot_start, u.first_name").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("MeetingRepository.InvitesOf: %w", err)
	}
	for _, row := range rows {
		out[row.MeetingID] = append(out[row.MeetingID], row)
	}
	return out, nil
}

// UpdateInvite changes one invite's columns; false if there is no such invite.
func (r *MeetingRepository) UpdateInvite(ctx context.Context, schoolID, meetingID, studentID string, cols map[string]interface{}) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.MeetingInvite{}).
		Where("school_id = ? AND meeting_id = ? AND student_user_id = ?", schoolID, meetingID, studentID).
		Updates(cols)
	if res.Error != nil {
		return false, fmt.Errorf("MeetingRepository.UpdateInvite: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// SetSlots rewrites every invite's slot (after a reschedule).
func (r *MeetingRepository) SetSlots(ctx context.Context, schoolID, meetingID string, invites []model.MeetingInvite, resetResponses bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, inv := range invites {
			set := map[string]interface{}{"slot_start": inv.SlotStart, "slot_end": inv.SlotEnd}
			if resetResponses {
				// Rescheduled: every family answers again for the new time.
				set["response"], set["responded_by"], set["responded_at"] = model.InvitePending, nil, nil
			}
			if err := tx.Model(&model.MeetingInvite{}).
				Where("school_id = ? AND meeting_id = ? AND student_user_id = ?", schoolID, meetingID, inv.StudentUserID).
				Updates(set).Error; err != nil {
				return fmt.Errorf("MeetingRepository.SetSlots: %w", err)
			}
		}
		return nil
	})
}

// CurrentStudents returns the students currently in a division, in roll
// order, so slots follow the class register.
func (r *MeetingRepository) CurrentStudents(ctx context.Context, schoolID, classID string) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Table("students s").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND s.class_id = ? AND u.is_active = ?", schoolID, classID, true).
		Order("s.roll_number, u.first_name, u.last_name").Pluck("s.user_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("MeetingRepository.CurrentStudents: %w", err)
	}
	return ids, nil
}

// ClassLabel returns "Grade 7 - B" style text for a division of the school.
func (r *MeetingRepository) ClassLabel(ctx context.Context, schoolID, classID string) (string, error) {
	var c model.Class
	if err := r.db.WithContext(ctx).Where("school_id = ? AND id = ?", schoolID, classID).First(&c).Error; err != nil {
		return "", err
	}
	if c.Section != "" {
		return c.Name + " - " + c.Section, nil
	}
	return c.Name, nil
}

// SchoolName returns the school's display name for emails.
func (r *MeetingRepository) SchoolName(ctx context.Context, schoolID string) (string, error) {
	var s model.School
	if err := r.db.WithContext(ctx).Select("name").Where("id = ?", schoolID).First(&s).Error; err != nil {
		return "", fmt.Errorf("MeetingRepository.SchoolName: %w", err)
	}
	return s.Name, nil
}

// ---------------------------------------------------------------- inbox ---

// AddNotifications stores in-app notifications.
func (r *MeetingRepository) AddNotifications(ctx context.Context, ns []model.UserNotification) error {
	if len(ns) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).CreateInBatches(ns, 200).Error; err != nil {
		return fmt.Errorf("MeetingRepository.AddNotifications: %w", err)
	}
	return nil
}

// Inbox returns a person's notifications, newest first.
func (r *MeetingRepository) Inbox(ctx context.Context, schoolID, userID string, unreadOnly bool, limit int) ([]model.UserNotification, error) {
	q := r.db.WithContext(ctx).Where("school_id = ? AND user_id = ?", schoolID, userID)
	if unreadOnly {
		q = q.Where("read_at IS NULL")
	}
	var out []model.UserNotification
	if err := q.Order("created_at DESC, id").Limit(limit).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("MeetingRepository.Inbox: %w", err)
	}
	return out, nil
}

// UnreadCount counts a person's unread notifications (the badge).
func (r *MeetingRepository) UnreadCount(ctx context.Context, schoolID, userID string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.UserNotification{}).
		Where("school_id = ? AND user_id = ? AND read_at IS NULL", schoolID, userID).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("MeetingRepository.UnreadCount: %w", err)
	}
	return n, nil
}

// MarkRead marks one of a person's notifications read ("" = all of them);
// it never touches someone else's notification.
func (r *MeetingRepository) MarkRead(ctx context.Context, schoolID, userID, id string, at time.Time) (int64, error) {
	q := r.db.WithContext(ctx).Model(&model.UserNotification{}).
		Where("school_id = ? AND user_id = ? AND read_at IS NULL", schoolID, userID)
	if id != "" {
		q = q.Where("id = ?", id)
	}
	res := q.Update("read_at", at)
	if res.Error != nil {
		return 0, fmt.Errorf("MeetingRepository.MarkRead: %w", res.Error)
	}
	return res.RowsAffected, nil
}

// NotificationExists reports whether the notification is the person's.
func (r *MeetingRepository) NotificationExists(ctx context.Context, schoolID, userID, id string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.UserNotification{}).
		Where("school_id = ? AND user_id = ? AND id = ?", schoolID, userID, id).Count(&n).Error
	return n > 0, err
}
