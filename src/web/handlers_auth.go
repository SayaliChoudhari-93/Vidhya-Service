package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

func handleLogin(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.LoginRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		resp, err := a.AuthService.Login(r.Context(), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		writeSession(w, r, a, resp)
	}
}

// handleMFAVerify completes a login that returned mfaRequired=true.
func handleMFAVerify(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.MFAVerifyRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		resp, err := a.AuthService.VerifyMFA(r.Context(), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		writeSession(w, r, a, resp)
	}
}

func handleRefresh(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.RefreshRequest
		// A cookie-transport client may send an empty body.
		if r.ContentLength != 0 || !wantsRefreshCookie(r) {
			if err := util.DecodeJSON(r, &req); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		resp, err := a.AuthService.Refresh(r.Context(), refreshTokenFrom(r, req.RefreshToken), req.Extend)
		if err != nil {
			if wantsRefreshCookie(r) {
				clearRefreshCookie(w, a)
			}
			util.WriteError(w, r, err)
			return
		}
		writeSession(w, r, a, resp)
	}
}

func handlePasswordResetRequest(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.PasswordResetRequestRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.RequestPasswordReset(r.Context(), req.Email); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string]string{"message": "if the email exists, a reset link has been sent"})
	}
}

// handlePasswordResetConfirm sets a new password from a reset OR invite token.
func handlePasswordResetConfirm(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.PasswordResetConfirmRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.ResetPassword(r.Context(), req.Token, req.NewPassword); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string]string{"message": "password updated; please sign in"})
	}
}

func handleChangePassword(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := ClaimsFromContext(r.Context())
		if claims == nil {
			util.WriteError(w, r, apperrors.ErrUnauthorized)
			return
		}
		var req auth.ChangePasswordRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.ChangePassword(r.Context(), claims.UserID, req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// handleLogout revokes every session of the caller (all devices).
func handleLogout(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := ClaimsFromContext(r.Context())
		// ?device=true ends only this device's session (the refresh token in
		// the cookie or the body); the caller discards its access token.
		if r.URL.Query().Get("device") == "true" {
			var req auth.RefreshRequest
			if r.ContentLength != 0 {
				if err := util.DecodeJSON(r, &req); err != nil {
					util.WriteError(w, r, err)
					return
				}
			}
			if err := a.AuthService.LogoutDevice(r.Context(), claims.UserID, refreshTokenFrom(r, req.RefreshToken)); err != nil {
				util.WriteError(w, r, err)
				return
			}
			clearRefreshCookie(w, a)
			util.WriteNoContent(w)
			return
		}
		if err := a.AuthService.Logout(r.Context(), claims.UserID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		clearRefreshCookie(w, a)
		util.WriteNoContent(w)
	}
}

func handleMFAStatus(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := a.AuthService.MFAStatus(r.Context(), ClaimsFromContext(r.Context()).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, resp)
	}
}

func handleMFASetup(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := a.AuthService.SetupMFA(r.Context(), ClaimsFromContext(r.Context()).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, resp)
	}
}

func handleMFAEnable(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.MFACodeRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		resp, err := a.AuthService.EnableMFA(r.Context(), ClaimsFromContext(r.Context()).UserID, req.Code)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		writeSession(w, r, a, resp)
	}
}

func handleMFADisable(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.MFADisableRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.DisableMFA(r.Context(), ClaimsFromContext(r.Context()).UserID, req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// handleMFARecoveryCodes replaces the caller's recovery codes (password and
// a current authenticator code required). The new codes are shown once.
func handleMFARecoveryCodes(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req auth.MFARecoveryCodesRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		resp, err := a.AuthService.RegenerateRecoveryCodes(r.Context(), ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, resp)
	}
}

func handleMe(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := ClaimsFromContext(r.Context())
		if claims == nil {
			util.WriteError(w, r, apperrors.ErrUnauthorized)
			return
		}
		me, err := a.AuthService.Me(r.Context(), claims.UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, me)
	}
}
