package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// Sensitive personal data (see docs/architecture/sensitive-data.md).
//
// Date of birth identifies a child more than any other field we hold, so it
// is shown only to:
//   - ADMIN and PRINCIPAL;
//   - the student's class teacher;
//   - the student themselves and a parent of that student (their own data).
//
// Subject teachers, ACCOUNTANT and STAFF never receive it, whatever custom role a
// STAFF user holds. Teachers keep contact details (email, phone), which they
// need to reach a family. STAFF without students.profile additionally loses
// contact details, address, blood group, gender and the parent link.

// dobReaders decides, for one request, whose date of birth the caller may
// read.
type dobReaders struct {
	role       model.Role
	userID     string
	classTeach map[string]bool // divisions a TEACHER is class teacher of
}

func newDOBReaders(ctx context.Context, a *app.App) (dobReaders, error) {
	claims := ClaimsFromContext(ctx)
	if claims == nil {
		return dobReaders{}, nil
	}
	d := dobReaders{role: claims.Role, userID: claims.UserID}
	if claims.Role == model.RoleTeacher {
		ids, err := a.Tenant.ClassTeacherOf(ctx, claims.UserID)
		if err != nil {
			return d, err
		}
		d.classTeach = map[string]bool{}
		for _, id := range ids {
			d.classTeach[id] = true
		}
	}
	return d, nil
}

// may reports whether the caller may read the date of birth of s:
//   - ADMIN and PRINCIPAL: everyone;
//   - TEACHER: students of the divisions they are class teacher of (not
//     subject teachers);
//   - STUDENT: themselves; PARENT: their children (both already passed
//     studentScope or the parent_id check, so it is their own record);
//   - ACCOUNTANT, STAFF: nobody.
func (d dobReaders) may(s *model.StudentWithUser) bool {
	switch d.role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleParent:
		return true
	case model.RoleStudent:
		return d.userID == s.UserID
	case model.RoleTeacher:
		return s.ClassID != nil && d.classTeach[*s.ClassID]
	default:
		return false
	}
}

// limitStudentFields clears what the caller may not read from s. Every
// handler that returns a student record calls it.
func limitStudentFields(r *http.Request, a *app.App, s *model.StudentWithUser) error {
	if s == nil {
		return nil
	}
	rows := []model.StudentWithUser{*s}
	if err := limitStudents(r, a, rows, false); err != nil {
		return err
	}
	*s = rows[0]
	return nil
}

// limitStudentList applies the field rules to every row of a list, then
// records in the read audit which students' sensitive fields the caller
// received.
//
// Teachers see a student's address and blood group on that student's own
// record, not in lists: a class list with home addresses is a download in
// all but name (decision Q, DATA-06).
func limitStudentList(r *http.Request, a *app.App, rows []model.StudentWithUser) error {
	return limitStudents(r, a, rows, true)
}

func limitStudents(r *http.Request, a *app.App, rows []model.StudentWithUser, list bool) error {
	ctx := r.Context()
	d, err := newDOBReaders(ctx, a)
	if err != nil {
		return err
	}
	for i := range rows {
		if !d.may(&rows[i]) {
			rows[i].DateOfBirth, rows[i].DOBProof = nil, ""
		}
		// Accountants need contact details for fees, not where a child
		// lives or their health (decision S).
		if d.role == model.RoleAccountant || (list && d.role == model.RoleTeacher) {
			rows[i].Address, rows[i].BloodGroup = "", ""
		}
		redactForStaff(ctx, &rows[i])
	}
	recordSensitiveRead(r, a, rows)
	return nil
}

// Sensitive fields whose reads are audited (DATA-07). Phone and email are
// not: teachers and accountants use them daily.
const (
	fieldDateOfBirth = "dateOfBirth"
	fieldAddress     = "address"
	fieldBloodGroup  = "bloodGroup"
)

// sensitiveRead is the details JSON of a SENSITIVE_READ audit row.
type sensitiveRead struct {
	Fields     []string `json:"fields"`
	StudentIDs []string `json:"studentIds"`
	Count      int      `json:"count"`
	// Export marks a download of the full record (data export).
	Export bool `json:"export,omitempty"`
	// ComplaintIDs names the complaints a list read returned, so the audit
	// log can hide the row from someone a complaint is hidden from.
	ComplaintIDs []string `json:"complaintIds,omitempty"`
}

// recordSensitiveRead writes one SENSITIVE_READ audit row for the request
// listing the students whose date of birth, address or blood group was
// returned (one row for a list of 40, not 40 rows). Nothing is written when
// no sensitive value left the server.
func recordSensitiveRead(r *http.Request, a *app.App, rows []model.StudentWithUser) {
	seen := map[string]bool{}
	var det sensitiveRead
	for i := range rows {
		s := &rows[i]
		got := false
		for _, f := range []struct {
			name string
			has  bool
		}{{fieldDateOfBirth, s.DateOfBirth != nil}, {fieldAddress, s.Address != ""}, {fieldBloodGroup, s.BloodGroup != ""}} {
			if !f.has {
				continue
			}
			got = true
			if !seen[f.name] {
				seen[f.name] = true
				det.Fields = append(det.Fields, f.name)
			}
		}
		if got {
			det.StudentIDs = append(det.StudentIDs, s.UserID)
		}
	}
	if len(det.StudentIDs) == 0 {
		return
	}
	sort.Strings(det.Fields)
	det.Count = len(det.StudentIDs)
	entityID := ""
	if det.Count == 1 {
		entityID = det.StudentIDs[0]
	}
	recordRead(r, a, "student", entityID, det)
}

// recordRead writes a SENSITIVE_READ audit row with the given details.
func recordRead(r *http.Request, a *app.App, entityType, entityID string, details interface{}) {
	claims := ClaimsFromContext(r.Context())
	raw, _ := json.Marshal(details)
	row := &model.AuditLog{
		Action: ActionSensitiveRead, EntityType: entityType, EntityID: entityID,
		RequestID: util.RequestIDFromContext(r.Context()), HTTPMethod: r.Method, Outcome: OutcomeSuccess,
		StatusCode: http.StatusOK, Details: string(raw),
	}
	if route := mux.CurrentRoute(r); route != nil {
		row.Route, _ = route.GetPathTemplate()
	}
	if schoolID := mux.Vars(r)["school_id"]; schoolID != "" {
		row.SchoolID = &schoolID
	}
	if claims != nil {
		actor := claims.UserID
		row.ActorID, row.ActorRole = &actor, string(claims.Role)
	}
	_ = a.AuditRecorder.RecordEntry(context.WithoutCancel(r.Context()), row)
}

// ActionSensitiveRead marks an audit row recording a read of sensitive data.
const ActionSensitiveRead = "SENSITIVE_READ"

// handleStudentParents handles GET .../students/{student_id}/parents: how to
// reach a student's parents.
//   - ADMIN, PRINCIPAL: any student;
//   - TEACHER: students of divisions they teach (e.g. to call home when a
//     child is unwell);
//   - ACCOUNTANT: only while the student has fees due (fee reminders).
func handleStudentParents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if ClaimsFromContext(r.Context()).Role == model.RoleAccountant {
			due, err := a.FeesService.HasDues(r.Context(), schoolID, studentID)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			if !due {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
					"accountants see parent contacts only for students with fees due"))
				return
			}
		}
		contacts, err := a.ParentRepo.ContactsOf(r.Context(), schoolID, []string{studentID})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out := contacts[studentID]
		if out == nil {
			out = []repository.ParentContact{}
		}
		util.WriteOK(w, out)
	}
}
