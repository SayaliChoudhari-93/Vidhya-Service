package notify

import (
	"fmt"
	"strings"
)

// Message is a rendered plain-text email.
type Message struct {
	Subject string
	Body    string
}

const signature = "\n\n-- \nVidhya School ERP\nThis is an automated message; please do not reply."

// InviteEmail welcomes a newly onboarded user and asks them to set a
// password via a one-time link. No password is ever emailed.
func InviteEmail(firstName, schoolName, role, link, validFor string) Message {
	return Message{
		Subject: fmt.Sprintf("Welcome to %s on Vidhya", schoolName),
		Body: fmt.Sprintf("Hello %s,\n\nAn account has been created for you at %s with the role %s.\n\n"+
			"Set your password using this one-time link (valid for %s):\n%s\n\n"+
			"If you were not expecting this email, you can ignore it.%s",
			firstName, schoolName, strings.ToLower(role), validFor, link, signature),
	}
}

// PasswordResetEmail carries a one-time password reset link.
func PasswordResetEmail(firstName, link string) Message {
	return Message{
		Subject: "Reset your Vidhya password",
		Body: fmt.Sprintf("Hello %s,\n\nWe received a request to reset your password. Use this one-time link "+
			"(valid for 1 hour):\n%s\n\nIf you did not request this, ignore this email - your password will not change.%s",
			firstName, link, signature),
	}
}

// PasswordChangedEmail is a security notice sent after any password change.
func PasswordChangedEmail(firstName string) Message {
	return Message{
		Subject: "Your Vidhya password was changed",
		Body: fmt.Sprintf("Hello %s,\n\nYour password was just changed and all other sessions were signed out.\n"+
			"If this was not you, contact your school administrator immediately.%s", firstName, signature),
	}
}

// AccountLockedEmail tells the user their account was temporarily locked.
func AccountLockedEmail(firstName, duration string) Message {
	return Message{
		Subject: "Your Vidhya account was temporarily locked",
		Body: fmt.Sprintf("Hello %s,\n\nThere were too many unsuccessful sign-in attempts on your account, so it "+
			"has been locked for %s.\nIf this was not you, reset your password and contact your school administrator.%s",
			firstName, duration, signature),
	}
}

// MFAChangedEmail notifies the user that two-factor sign-in was turned on/off.
func MFAChangedEmail(firstName string, enabled bool) Message {
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	return Message{
		Subject: "Two-factor sign-in was " + state,
		Body: fmt.Sprintf("Hello %s,\n\nTwo-factor sign-in was %s on your Vidhya account.\n"+
			"If this was not you, contact your school administrator immediately.%s", firstName, state, signature),
	}
}

// RecoveryCodeUsedEmail warns that a recovery code was used to sign in.
func RecoveryCodeUsedEmail(firstName string, remaining int) Message {
	return Message{
		Subject: "A recovery code was used to sign in",
		Body: fmt.Sprintf("Hello %s,\n\nA two-factor recovery code was just used to sign in to your Vidhya account. "+
			"You have %d recovery codes left. If your phone is lost, generate new codes or ask your school "+
			"administrator to reset two-factor sign-in.\n"+
			"If this was not you, contact your school administrator immediately.%s", firstName, remaining, signature),
	}
}

// RecoveryCodesRegeneratedEmail confirms new recovery codes were created.
func RecoveryCodesRegeneratedEmail(firstName string) Message {
	return Message{
		Subject: "New two-factor recovery codes were created",
		Body: fmt.Sprintf("Hello %s,\n\nNew two-factor recovery codes were created for your Vidhya account. "+
			"Your old codes no longer work.\n"+
			"If this was not you, contact your school administrator immediately.%s", firstName, signature),
	}
}

// AnnouncementEmail relays a school announcement.
func AnnouncementEmail(schoolName, title, body string) Message {
	return Message{
		Subject: fmt.Sprintf("[%s] %s", schoolName, title),
		Body:    body + signature,
	}
}

// BreachNoticeEmail tells a family about a personal data breach (DPDP
// s.8(6), Rule 7): what happened and what the school is doing are in
// message; the grievance contact is how to reach the school.
func BreachNoticeEmail(schoolName, title, message, contact string) Message {
	body := fmt.Sprintf("Dear parent,\n\n%s is writing to tell you about a personal data breach that may affect "+
		"your child's records.\n\n%s\n\nIf you have questions, or want to know what data of your child is "+
		"involved, please contact the school's grievance officer: %s.\n\nYou may also complain to the Data "+
		"Protection Board of India.", schoolName, message, contact)
	return Message{
		Subject: fmt.Sprintf("[%s] Important: %s", schoolName, title),
		Body:    body + signature,
	}
}

// MeetingEmail tells a parent about a parent-teacher meeting: an
// invitation, a change, a cancellation or notes shared afterwards. title
// and body are the same text the parent sees in the app's notifications.
func MeetingEmail(schoolName, firstName, title, body string) Message {
	greeting := "Dear parent"
	if firstName != "" {
		greeting = "Dear " + firstName
	}
	return Message{
		Subject: fmt.Sprintf("[%s] %s", schoolName, title),
		Body:    greeting + ",\n\n" + body + signature,
	}
}

// AbsenceEmail tells a parent about their child's attendance for a day
// (absent, or a correction of an earlier "absent").
func AbsenceEmail(schoolName, firstName, title, body string) Message {
	greeting := "Dear parent"
	if firstName != "" {
		greeting = "Dear " + firstName
	}
	return Message{
		Subject: fmt.Sprintf("[%s] %s", schoolName, title),
		Body:    greeting + ",\n\n" + body + signature,
	}
}

// ComplaintEmail is a complaint-box notice: it never carries the account
// or the child's name, only that there is something to read in the app.
// ComplaintSubjectTag starts the subject of every complaint-box email after
// the school's name ("[School] Complaint box · ..."). The email log uses it
// to keep complaint mail sent to others out of the principal's view.
const ComplaintSubjectTag = "Complaint box · "

func ComplaintEmail(schoolName, firstName, title, body string) Message {
	greeting := "Dear " + firstName
	if firstName == "" {
		greeting = "Hello"
	}
	return Message{
		Subject: fmt.Sprintf("[%s] %s%s", schoolName, ComplaintSubjectTag, title),
		Body:    greeting + ",\n\n" + body + signature,
	}
}

// NoticeEmail is a short notice to a parent or member of staff, mirroring
// an in-app notification.
func NoticeEmail(schoolName, firstName, title, body string) Message {
	greeting := "Dear " + firstName
	if firstName == "" {
		greeting = "Hello"
	}
	return Message{
		Subject: fmt.Sprintf("[%s] %s", schoolName, title),
		Body:    greeting + ",\n\n" + body + signature,
	}
}
