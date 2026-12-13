package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/calendar"
	"vidhya-service/src/util"
)

func handleCreateAcademicYear(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req calendar.CreateYearRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		year, err := a.CalendarService.CreateAcademicYear(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, year)
	}
}

func handleListAcademicYears(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		years, err := a.CalendarService.ListAcademicYears(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, years)
	}
}

func handleCreateTerm(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req calendar.CreateTermRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		term, err := a.CalendarService.CreateTerm(r.Context(), schoolID, mux.Vars(r)["year_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, term)
	}
}

func handleListTerms(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		terms, err := a.CalendarService.ListTerms(r.Context(), schoolID, mux.Vars(r)["year_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, terms)
	}
}

func handleCreateHoliday(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req calendar.CreateHolidayRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResAcademicYear, req.AcademicYearID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		holiday, err := a.CalendarService.CreateHoliday(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, holiday)
	}
}

func handleListHolidays(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		holidays, err := a.CalendarService.ListHolidays(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, holidays)
	}
}
