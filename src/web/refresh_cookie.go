package web

import (
	"net/http"
	"strings"
	"time"

	"vidhya-service/src/app"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

// Browser sessions keep the refresh token out of reach of page scripts.
//
// A client that sends "X-Refresh-Transport: cookie" on sign-in (login,
// two-factor verify, enabling two-factor) or on refresh gets the refresh
// token as an httpOnly, SameSite=Strict cookie scoped to the auth paths,
// and the JSON body carries no refreshToken. Refresh then reads the cookie
// when the body has no token, but only with the same header: a custom
// header cannot be sent cross-site without a CORS preflight, which the
// allow-list refuses, so a forged form post cannot use the cookie.
// Logout clears the cookie. Clients that do not send the header (mobile
// apps, Postman) keep getting the token in the body.
const (
	refreshTransportHeader = "X-Refresh-Transport"
	refreshCookieName      = "vidhya_refresh"
)

func wantsRefreshCookie(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(refreshTransportHeader)), "cookie")
}

func refreshCookiePath(a *app.App) string {
	return a.Config.Server.URLPrefix + "/v1/auth"
}

// writeSession answers a sign-in or refresh, moving the refresh token into
// the cookie when the client asked for it.
func writeSession(w http.ResponseWriter, r *http.Request, a *app.App, resp *auth.LoginResponse) {
	if resp != nil && resp.RefreshToken != "" && wantsRefreshCookie(r) {
		// "Keep me signed in": the cookie survives closing the browser, up to
		// the session's hard end. Otherwise it is a browser-session cookie.
		// Either way the server ends the session on time.
		maxAge := 0
		if resp.Remember && resp.SessionEndsAt != nil {
			maxAge = int(time.Until(*resp.SessionEndsAt).Seconds())
		}
		http.SetCookie(w, &http.Cookie{
			Name:     refreshCookieName,
			Value:    resp.RefreshToken,
			Path:     refreshCookiePath(a),
			MaxAge:   maxAge,
			HttpOnly: true,
			Secure:   a.Config.IsProduction(),
			SameSite: http.SameSiteStrictMode,
		})
		copied := *resp
		copied.RefreshToken = ""
		copied.RefreshInCookie = true
		resp = &copied
	}
	util.WriteOK(w, resp)
}

// refreshTokenFrom returns the token from the body, or from the cookie when
// the body has none and the client uses cookie transport.
func refreshTokenFrom(r *http.Request, body string) string {
	if body != "" || !wantsRefreshCookie(r) {
		return body
	}
	if c, err := r.Cookie(refreshCookieName); err == nil {
		return c.Value
	}
	return ""
}

// clearRefreshCookie removes the cookie (logout, or a refused refresh).
func clearRefreshCookie(w http.ResponseWriter, a *app.App) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     refreshCookiePath(a),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.Config.IsProduction(),
		SameSite: http.SameSiteStrictMode,
	})
}
