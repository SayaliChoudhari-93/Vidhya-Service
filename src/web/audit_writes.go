package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

// Every request that changes data (POST, PUT, PATCH, DELETE) is written to
// the audit log by AuditWrites, whoever makes it and whatever the result:
// done, refused by role or school (DENIED), refused as invalid (REJECTED)
// or failed (ERROR). Handlers still add their own named events
// (FEE_PLAN_CREATED, CUSTOM_ROLE_ASSIGNED, ...) on top.
//
// What is stored: who (user and role), which school, the route template
// and method, the ids in the path, the id the response created, the status
// and the request id. What is never stored: the request or response body,
// so passwords, codes and children's personal details stay out of the log.

// Outcomes of an audited request.
const (
	OutcomeSuccess  = "SUCCESS"
	OutcomeDenied   = "DENIED"
	OutcomeRejected = "REJECTED"
	OutcomeError    = "ERROR"
)

// auditCaptureLimit caps how much of a response is kept to find the id of
// what was created.
const auditCaptureLimit = 64 << 10

func isWrite(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// auditRecorder captures the status and the start of the response body.
type auditRecorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *auditRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *auditRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if room := auditCaptureLimit - w.body.Len(); room > 0 {
		if len(b) < room {
			room = len(b)
		}
		w.body.Write(b[:room])
	}
	return w.ResponseWriter.Write(b)
}

func outcomeOf(status int) string {
	switch {
	case status >= 200 && status < 400:
		return OutcomeSuccess
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return OutcomeDenied
	case status >= 500:
		return OutcomeError
	default:
		return OutcomeRejected
	}
}

// routeEntity names what a route acts on: the last path variable other than
// school_id and the resource segment before it (".../students/{student_id}"
// is students + its id). Without such a variable it is the last plain
// segment (".../announcements" is announcements).
func routeEntity(template string, vars map[string]string) (entityType, entityID string) {
	segs := strings.Split(strings.Trim(template, "/"), "/")
	for i := len(segs) - 1; i >= 0; i-- {
		if !strings.HasPrefix(segs[i], "{") {
			continue
		}
		name := strings.Trim(segs[i], "{}")
		if name == "school_id" && i != len(segs)-1 {
			continue // the school is its own column
		}
		if i > 0 && !strings.HasPrefix(segs[i-1], "{") {
			return segs[i-1], vars[name]
		}
		return strings.TrimSuffix(name, "_id"), vars[name]
	}
	for i := len(segs) - 1; i >= 0; i-- {
		if segs[i] != "" && !strings.HasPrefix(segs[i], "{") {
			return segs[i], ""
		}
	}
	return "request", ""
}

// createdID finds the id of what a successful create returned.
func createdID(body []byte) string {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil {
		return ""
	}
	for _, k := range []string{"id", "userId", "studentUserId"} {
		var s string
		if raw, ok := top[k]; ok && json.Unmarshal(raw, &s) == nil && s != "" {
			return s
		}
	}
	for _, k := range []string{"user", "announcement"} {
		var inner struct {
			ID string `json:"id"`
		}
		if raw, ok := top[k]; ok && json.Unmarshal(raw, &inner) == nil && inner.ID != "" {
			return inner.ID
		}
	}
	return ""
}

// auditDetails is the JSON kept in audit_logs.details.
type auditDetails struct {
	Path        map[string]string `json:"path,omitempty"`
	Query       []string          `json:"queryKeys,omitempty"`
	Created     string            `json:"createdId,omitempty"`   // id of what a POST created
	OtherSchool bool              `json:"otherSchool,omitempty"` // a school user aimed at another school
}

// AuditWrites records every write request in the audit log, after it ran.
// It sits after AuthMiddleware (so it knows the caller) and before the role
// check (so refused attempts are recorded too). On public sign-in routes
// the caller is unknown and only the outcome is kept.
func AuditWrites(a *app.App) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isWrite(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			rec := &auditRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			if rec.status == 0 {
				rec.status = http.StatusOK
			}
			writeAudit(r, a, rec)
		})
	}
}

func writeAudit(r *http.Request, a *app.App, rec *auditRecorder) {
	template := r.URL.Path
	if route := mux.CurrentRoute(r); route != nil {
		if t, err := route.GetPathTemplate(); err == nil {
			template = t
		}
	}
	vars := mux.Vars(r)
	entityType, entityID := routeEntity(strings.TrimPrefix(template, a.Config.Server.URLPrefix), vars)
	outcome := outcomeOf(rec.status)
	created := ""
	if outcome == OutcomeSuccess && r.Method == http.MethodPost {
		created = createdID(rec.body.Bytes())
		if entityID == "" {
			entityID = created
		}
	}
	row := &model.AuditLog{
		Action:     "API_" + r.Method,
		EntityType: entityType,
		EntityID:   entityID,
		RequestID:  util.RequestIDFromContext(r.Context()),
		HTTPMethod: r.Method,
		Route:      template,
		StatusCode: rec.status,
		Outcome:    outcome,
	}
	det := auditDetails{}
	if created != entityID {
		det.Created = created
	}
	if len(vars) > 0 {
		det.Path = vars
	}
	for k := range r.URL.Query() {
		det.Query = append(det.Query, k)
	}
	sort.Strings(det.Query)
	schoolID := vars["school_id"]
	claims := ClaimsFromContext(r.Context())
	if claims == nil && outcome == OutcomeSuccess {
		// A sign-in: the user it signed in is the actor.
		var signed struct {
			User struct {
				ID   string     `json:"id"`
				Role model.Role `json:"role"`
			} `json:"user"`
		}
		if json.Unmarshal(rec.body.Bytes(), &signed) == nil && signed.User.ID != "" {
			row.ActorID, row.ActorRole = &signed.User.ID, string(signed.User.Role)
		}
	}
	// Premium Pro is the company's business with a student: it stays in
	// the platform's trail, never the school's (handlers_learning_pro.go).
	pro := proRoute(strings.TrimPrefix(template, a.Config.Server.URLPrefix))
	if claims != nil {
		actor := claims.UserID
		row.ActorID = &actor
		row.ActorRole = string(claims.Role)
		// A school user's events stay in their own school's trail, even when
		// they tried another school (kept in details).
		if !pro && claims.Role != model.RoleAdmin && claims.SchoolID != "" && schoolID != claims.SchoolID {
			det.OtherSchool = schoolID != ""
			schoolID = claims.SchoolID
		}
	}
	if schoolID != "" && !pro {
		row.SchoolID = &schoolID
	}
	if b, err := json.Marshal(det); err == nil && string(b) != "{}" {
		row.Details = string(b)
	}
	_ = a.AuditRecorder.RecordEntry(context.WithoutCancel(r.Context()), row)
}
