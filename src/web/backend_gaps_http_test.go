package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// refreshCookie returns the vidhya_refresh cookie a response set, if any.
func refreshCookie(r resp) *http.Cookie {
	for _, c := range r.Result().Cookies() {
		if c.Name == refreshCookieName {
			return c
		}
	}
	return nil
}

// TestRefreshCookie: a browser client asks for the refresh token as an
// httpOnly cookie; it never appears in the body, refresh reads it only with
// the header, rotation still kills the old one, and logout clears it.
func TestRefreshCookie(t *testing.T) {
	e := newTestEnv(t, nil)
	e.seedSchool("RCK")
	hdr := []string{refreshTransportHeader, "cookie"}
	body := map[string]interface{}{"email": "s1@rck.test", "password": testPass, "rememberDevice": true}

	r := e.req("POST", "/v1/auth/login", "", body, hdr...)
	require.Equal(t, 200, r.Code, r.Body.String())
	require.NotContains(t, r.Body.String(), "refreshToken")
	require.Equal(t, true, r.m()["refreshInCookie"])
	c := refreshCookie(r)
	require.NotNil(t, c)
	require.True(t, c.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, c.SameSite)
	require.Equal(t, prefix+"/v1/auth", c.Path)

	refresh := func(cookie *http.Cookie, headers ...string) resp {
		req := httptest.NewRequest("POST", prefix+"/v1/auth/refresh", nil)
		req.AddCookie(cookie)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, req)
		return resp{ResponseRecorder: w, t: t}
	}

	t.Run("without the header the cookie is ignored", func(t *testing.T) {
		require.Equal(t, 400, refresh(c).Code)
	})
	var next *http.Cookie
	t.Run("with the header refresh rotates the cookie", func(t *testing.T) {
		rr := refresh(c, hdr...)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		require.NotContains(t, rr.Body.String(), "refreshToken")
		require.NotEmpty(t, rr.m()["accessToken"])
		next = refreshCookie(rr)
		require.NotNil(t, next)
		require.NotEqual(t, c.Value, next.Value)
	})
	t.Run("the old cookie is dead and a refused refresh clears it", func(t *testing.T) {
		rr := refresh(c, hdr...)
		require.Equal(t, 401, rr.Code)
		cleared := refreshCookie(rr)
		require.NotNil(t, cleared)
		require.True(t, cleared.MaxAge < 0)
	})
	t.Run("logout clears the cookie and revokes it", func(t *testing.T) {
		rr := refresh(next, hdr...)
		require.Equal(t, 200, rr.Code)
		var tok struct{ AccessToken string }
		rr.json(&tok)
		last := refreshCookie(rr)
		lo := e.req("POST", "/v1/auth/logout", tok.AccessToken, nil)
		require.Equal(t, 204, lo.Code)
		require.True(t, refreshCookie(lo).MaxAge < 0)
		require.Equal(t, 401, refresh(last, hdr...).Code)
	})
	t.Run("clients without the header still get the token in the body", func(t *testing.T) {
		r := e.login("s1@rck.test", testPass)
		require.Equal(t, 200, r.Code)
		require.True(t, strings.Contains(r.Body.String(), "refreshToken"))
		require.Nil(t, refreshCookie(r))
	})
	t.Run("CORS lets the browser send the header", func(t *testing.T) {
		require.Contains(t, allowedCORSHeaders, refreshTransportHeader)
	})
}
