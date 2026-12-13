package server

import (
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// TestBrowserCookieSession covers ADR-0011: web logins get HttpOnly cookies,
// never tokens in the body, and cookie-authenticated writes need X-KB-CSRF.
func TestBrowserCookieSession(t *testing.T) {
	dir := initDir(t)
	r := start(t, dir)
	jar, _ := cookiejar.New(nil)
	r.client.Jar = jar
	csrf := map[string]string{"X-KB-CSRF": "1"}

	req, _ := http.NewRequest("POST", r.base+"/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"`+adminPW+`","deviceName":"Firefox","deviceKind":"web"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("web login: %d", resp.StatusCode)
	}
	seen := map[string]*http.Cookie{}
	for _, c := range resp.Cookies() {
		seen[c.Name] = c
	}
	for _, name := range []string{"__Host-kb_at", "__Secure-kb_rt"} {
		c := seen[name]
		if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
			t.Fatalf("cookie %s missing or weak: %+v", name, c)
		}
	}
	if seen["__Secure-kb_rt"].Path != "/api/v1/auth/refresh" {
		t.Fatalf("refresh cookie path: %q", seen["__Secure-kb_rt"].Path)
	}

	code, body := r.do(t, "POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": adminPW, "deviceName": "Firefox", "deviceKind": "web"}, nil)
	if code != 200 || body["accessToken"] != nil || body["refreshToken"] != nil || body["user"] == nil {
		t.Fatalf("web login body must not carry tokens: %d %v", code, body)
	}

	if code, _ = r.do(t, "GET", "/api/v1/auth/me", nil, nil); code != 200 {
		t.Fatalf("cookie auth GET: %d", code)
	}
	code, body = r.do(t, "POST", "/api/v1/admin/storage/check", nil, nil)
	if code != 403 || errCode(body) != "csrf_rejected" {
		t.Fatalf("cookie write without CSRF header: %d %v", code, body)
	}
	if code, _ = r.do(t, "POST", "/api/v1/admin/storage/check", nil, csrf); code != 200 {
		t.Fatalf("cookie write with CSRF header: %d", code)
	}

	// Refresh from the cookie rotates it; the body again carries no secrets.
	if code, _ = r.do(t, "POST", "/api/v1/auth/refresh", map[string]any{}, nil); code != 403 {
		t.Fatalf("cookie refresh without CSRF header: %d", code)
	}
	code, body = r.do(t, "POST", "/api/v1/auth/refresh", map[string]any{}, csrf)
	if code != 200 || body["accessToken"] != nil || body["refreshToken"] != nil {
		t.Fatalf("cookie refresh: %d %v", code, body)
	}
	if code, _ = r.do(t, "GET", "/api/v1/auth/me", nil, nil); code != 200 {
		t.Fatalf("after refresh: %d", code)
	}

	// Logout clears the cookies and revokes the session.
	if code, _ = r.do(t, "POST", "/api/v1/auth/logout", nil, csrf); code != 204 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ = r.do(t, "GET", "/api/v1/auth/me", nil, nil); code != 401 {
		t.Fatalf("still authenticated after logout: %d", code)
	}
	if code, _ = r.do(t, "POST", "/api/v1/auth/refresh", map[string]any{}, csrf); code != 401 && code != 400 {
		t.Fatalf("refresh after logout: %d", code)
	}

	// Bearer clients are unaffected: no CSRF header needed.
	r.client.Jar = nil
	r.loginAs(t, "admin", adminPW)
	if code, _ = r.do(t, "POST", "/api/v1/admin/storage/check", nil, nil); code != 200 {
		t.Fatalf("bearer write: %d", code)
	}
}
