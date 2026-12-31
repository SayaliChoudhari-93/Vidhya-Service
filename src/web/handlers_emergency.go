package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/emergency"
	"vidhya-service/src/util"
)

// Audit actions of the emergency button. The actor of EMERGENCY_RAISED is
// the person who pressed it; only the principal and the admin read them.
const (
	ActionEmergencyRaised       = "EMERGENCY_RAISED"
	ActionEmergencyPeopleAdded  = "EMERGENCY_PEOPLE_ADDED"
	ActionEmergencyAcknowledged = "EMERGENCY_ACKNOWLEDGED"
	ActionEmergencyClosed       = "EMERGENCY_CLOSED"
)

func emergencyViewer(r *http.Request) emergency.Viewer {
	c := ClaimsFromContext(r.Context())
	return emergency.Viewer{UserID: c.UserID, Role: c.Role}
}

// handleRaiseEmergency handles POST .../emergencies: the emergency button.
func handleRaiseEmergency(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req emergency.RaiseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.EmergencyService.Raise(r.Context(), schoolID, emergencyViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionEmergencyRaised, "emergency", v.ID)
		util.WriteCreated(w, v)
	}
}

// handleListEmergencies handles GET .../emergencies?status=: everything for
// the principal and the admin; for anyone else what they raised or were
// alerted about.
func handleListEmergencies(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.EmergencyService.List(r.Context(), schoolID, emergencyViewer(r), r.URL.Query().Get("status"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleEmergencyPeople handles GET .../emergencies/people?q=: whom the
// caller may alert, names and roles only.
func handleEmergencyPeople(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.EmergencyService.People(r.Context(), schoolID, emergencyViewer(r), r.URL.Query().Get("q"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// emergencyReply writes the result of a per-emergency call and audits it.
func emergencyReply(w http.ResponseWriter, r *http.Request, a *app.App, action, id string, v *emergency.View, err error) {
	if err != nil {
		util.WriteError(w, r, err)
		return
	}
	if action != "" {
		recordAudit(r, a, action, "emergency", id)
	}
	util.WriteOK(w, v)
}

// handleGetEmergency handles GET .../emergencies/{emergency_id}.
func handleGetEmergency(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.EmergencyService.Get(r.Context(), schoolID, mux.Vars(r)["emergency_id"], emergencyViewer(r))
		emergencyReply(w, r, a, "", "", v, err)
	}
}

// handleAcknowledgeEmergency handles POST .../acknowledge: "I am
// responding".
func handleAcknowledgeEmergency(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["emergency_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResEmergency, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.EmergencyService.Acknowledge(r.Context(), schoolID, id, emergencyViewer(r))
		emergencyReply(w, r, a, ActionEmergencyAcknowledged, id, v, err)
	}
}

// handleAddEmergencyPeople handles POST .../people: alert more people.
func handleAddEmergencyPeople(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["emergency_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResEmergency, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req emergency.PeopleRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.EmergencyService.AddPeople(r.Context(), schoolID, id, emergencyViewer(r), req)
		emergencyReply(w, r, a, ActionEmergencyPeopleAdded, id, v, err)
	}
}

// handleCloseEmergency handles POST .../close.
func handleCloseEmergency(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["emergency_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResEmergency, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req emergency.CloseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.EmergencyService.Close(r.Context(), schoolID, id, emergencyViewer(r), req)
		emergencyReply(w, r, a, ActionEmergencyClosed, id, v, err)
	}
}
