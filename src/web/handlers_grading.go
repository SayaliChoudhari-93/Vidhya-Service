package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/services/grading"
	"vidhya-service/src/util"
)

func handleCreateGradingBand(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req grading.CreateBandRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		band, err := a.GradingService.CreateBand(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, band)
	}
}

func handleListGradingBands(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		bands, err := a.GradingService.ListBands(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, bands)
	}
}

func handleUpdateGradingBand(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req grading.UpdateBandRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		band, err := a.GradingService.UpdateBand(r.Context(), schoolID, mux.Vars(r)["band_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, band)
	}
}

func handleDeleteGradingBand(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.GradingService.DeleteBand(r.Context(), schoolID, mux.Vars(r)["band_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}
