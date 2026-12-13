package httpapi

import (
	"net/http"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
)

// Browser sessions (ADR-0011). A login with deviceKind "web" receives its
// tokens as HttpOnly cookies instead of in the JSON body, so page scripts
// never see them. Cookie-authenticated state-changing requests must also
// carry the X-KB-CSRF header, which a cross-site page cannot set without a
// CORS preflight that the server never approves.
const (
	accessCookie  = "__Host-kb_at"
	refreshCookie = "__Secure-kb_rt"
	refreshPath   = "/api/v1/auth/refresh"
	csrfHeader    = "X-KB-CSRF"
)

func setTokenCookies(w http.ResponseWriter, t *auth.Tokens) {
	http.SetCookie(w, &http.Cookie{Name: accessCookie, Value: t.AccessToken, Path: "/",
		Expires: parseTS(t.AccessExpiresAt), HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	http.SetCookie(w, &http.Cookie{Name: refreshCookie, Value: t.RefreshToken, Path: refreshPath,
		Expires: parseTS(t.RefreshExpiresAt), HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

func clearTokenCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: accessCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	http.SetCookie(w, &http.Cookie{Name: refreshCookie, Value: "", Path: refreshPath, MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

// browserTokens is the body returned to cookie-mode clients: everything but
// the secrets themselves.
func browserTokens(t *auth.Tokens) map[string]any {
	return map[string]any{"accessExpiresAt": t.AccessExpiresAt, "refreshExpiresAt": t.RefreshExpiresAt,
		"sessionId": t.SessionID, "user": t.User}
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// checkBrowserCSRF enforces the custom header for cookie-authenticated
// requests that change state. It reports whether the request may proceed.
func checkBrowserCSRF(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if r.Header.Get(csrfHeader) != "1" {
		apierr.Write(w, r, http.StatusForbidden, apierr.CSRFRejected, "missing "+csrfHeader+" header")
		return false
	}
	return true
}

func parseTS(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
