// Package familynotify sends notices to parents and staff: an in-app
// notification (the bell) and an email for each person. It is shared by
// absence streaks, fees, holidays, announcements and family concerns.
//
// Rules every notice follows:
//   - Parents come from ContactsOf: active, and not barred from the child
//     by a court order. Each notice names only that family's child.
//   - Sending never fails the action that caused it: callers log a failure
//     (with the request ID) and carry on.
//   - A nil *Notifier sends nothing, so services work without it in tests.
package familynotify

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
)

// Contacts returns the active, unblocked parents of each student.
type Contacts interface {
	ContactsOf(ctx context.Context, schoolID string, studentIDs []string) (map[string][]repository.ParentContact, error)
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

// Notifier sends notices.
type Notifier struct {
	Repo     *repository.FamilyRepository
	contacts Contacts
	inbox    Inbox
	mail     Mailer
	now      func() time.Time
}

// New builds a Notifier.
func New(repo *repository.FamilyRepository, contacts Contacts, inbox Inbox, mail Mailer) *Notifier {
	return &Notifier{Repo: repo, contacts: contacts, inbox: inbox, mail: mail, now: time.Now}
}

// ChildNotice is a notice to the parents of one student. "{child}" in
// Title and Body becomes the child's first name.
type ChildNotice struct {
	StudentID string
	Kind      string
	Title     string
	Body      string
	LinkType  string
	LinkID    string
}

// Notice is a notice to named people. InAppOnly skips the email (for
// announcements, whose email is the publisher's own choice).
type Notice struct {
	Kind, Title, Body, LinkType, LinkID string
	InAppOnly                           bool
}

// Parents sends each notice to the parents of its student. It returns how
// many parents were told.
func (n *Notifier) Parents(ctx context.Context, schoolID string, notices []ChildNotice) (int, error) {
	if n == nil || len(notices) == 0 {
		return 0, nil
	}
	ids := make([]string, 0, len(notices))
	for _, c := range notices {
		ids = append(ids, c.StudentID)
	}
	names, err := n.Repo.StudentFirstNames(ctx, schoolID, ids)
	if err != nil {
		return 0, err
	}
	contacts, err := n.contacts.ContactsOf(ctx, schoolID, ids)
	if err != nil {
		return 0, err
	}
	var batch []delivery
	for _, c := range notices {
		child := names[c.StudentID]
		if child == "" {
			child = "your child"
		}
		title := strings.ReplaceAll(c.Title, "{child}", child)
		body := strings.ReplaceAll(c.Body, "{child}", child)
		for _, p := range contacts[c.StudentID] {
			batch = append(batch, delivery{
				to:     repository.Recipient{UserID: p.UserID, FirstName: p.FirstName, Email: p.Email, Role: model.RoleParent},
				notice: Notice{Kind: c.Kind, Title: title, Body: body, LinkType: c.LinkType, LinkID: c.LinkID},
			})
		}
	}
	return len(batch), n.deliver(ctx, schoolID, batch)
}

// People sends one notice to each person.
func (n *Notifier) People(ctx context.Context, schoolID string, to []repository.Recipient, msg Notice) (int, error) {
	if n == nil || len(to) == 0 {
		return 0, nil
	}
	seen := map[string]bool{}
	batch := make([]delivery, 0, len(to))
	for _, p := range to {
		if seen[p.UserID] {
			continue
		}
		seen[p.UserID] = true
		batch = append(batch, delivery{to: p, notice: msg})
	}
	return len(batch), n.deliver(ctx, schoolID, batch)
}

// Audience sends one notice to every active parent of a division, of a
// standard, or (both nil) of the whole school.
func (n *Notifier) Audience(ctx context.Context, schoolID string, classID *string, gradeLevel *int, msg Notice) (int, error) {
	if n == nil {
		return 0, nil
	}
	to, err := n.Repo.AudienceParents(ctx, schoolID, classID, gradeLevel)
	if err != nil {
		return 0, err
	}
	return n.People(ctx, schoolID, to, msg)
}

type delivery struct {
	to     repository.Recipient
	notice Notice
}

func (n *Notifier) deliver(ctx context.Context, schoolID string, batch []delivery) error {
	if len(batch) == 0 {
		return nil
	}
	school, err := n.inbox.SchoolName(ctx, schoolID)
	if err != nil {
		return err
	}
	now := n.now().UTC()
	ns := make([]model.UserNotification, 0, len(batch))
	for _, d := range batch {
		ns = append(ns, model.UserNotification{
			ID: uuid.NewString(), SchoolID: schoolID, UserID: d.to.UserID, Kind: d.notice.Kind,
			Title: clip(d.notice.Title, 200), Body: clip(d.notice.Body, 2000),
			LinkType: d.notice.LinkType, LinkID: d.notice.LinkID, CreatedAt: now,
		})
		if d.to.Email != "" && !d.notice.InAppOnly {
			sch := schoolID
			if err := n.mail.EnqueueEmail(ctx, &sch, d.to.Email, notify.NoticeEmail(school, d.to.FirstName, d.notice.Title, d.notice.Body)); err != nil {
				return err
			}
		}
	}
	return n.inbox.AddNotifications(ctx, ns)
}

// clip shortens s to at most max characters (the inbox column sizes).
func clip(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
