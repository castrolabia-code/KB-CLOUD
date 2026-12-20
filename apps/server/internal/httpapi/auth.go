package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
)

type ctxKey int

const principalKey ctxKey = 1

// principal returns the authenticated caller (nil on public routes).
func principal(r *http.Request) *auth.Principal {
	p, _ := r.Context().Value(principalKey).(*auth.Principal)
	return p
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// requireAuth rejects requests without a valid access token.
func (a *API) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, viaCookie := bearer(r), false
		if tok == "" {
			tok, viaCookie = cookieValue(r, accessCookie), true
		}
		if tok == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="kbcloud"`)
			apierr.Write(w, r, http.StatusUnauthorized, apierr.Unauthorized, "authentication required")
			return
		}
		var p *auth.Principal
		var err error
		if auth.IsIntegrationToken(tok) && !viaCookie {
			p, err = a.Auth.AuthenticateIntegration(r.Context(), tok)
		} else {
			p, err = a.Auth.Authenticate(r.Context(), tok)
		}
		if err != nil {
			if errors.Is(err, auth.ErrInvalidToken) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="kbcloud", error="invalid_token"`)
				apierr.Write(w, r, http.StatusUnauthorized, apierr.Unauthorized, "invalid or expired access token")
				return
			}
			a.Log.Error("authenticate", "err", err)
			apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
			return
		}
		if viaCookie && !checkBrowserCSRF(w, r) {
			return
		}
		if p.Integration != nil && !integrationAllowed(r) {
			apierr.Write(w, r, http.StatusForbidden, apierr.IntegrationForbidden, "not available to integration credentials")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

// requireAdmin must run after requireAuth.
func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !principal(r).IsAdmin() {
			apierr.Write(w, r, http.StatusForbidden, apierr.Forbidden, "administrator role required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authError maps auth errors to HTTP responses.
func (a *API) authError(w http.ResponseWriter, r *http.Request, err error) {
	var te *auth.ThrottledError
	if errors.As(err, &te) {
		secs := int(math.Ceil(time.Until(te.Until).Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		apierr.Write(w, r, http.StatusTooManyRequests, apierr.AuthThrottled, err.Error())
		return
	}
	type m struct {
		err    error
		status int
		code   apierr.Code
	}
	for _, x := range []m{
		{auth.ErrInvalidCredentials, http.StatusUnauthorized, apierr.AuthInvalidCredentials},
		{auth.ErrAccountDisabled, http.StatusForbidden, apierr.AuthAccountDisabled},
		{auth.ErrTOTPRequired, http.StatusUnauthorized, apierr.AuthTOTPRequired},
		{auth.ErrTOTPSetupRequired, http.StatusForbidden, apierr.AuthTOTPSetupRequired},
		{auth.ErrTOTPInvalid, http.StatusUnauthorized, apierr.AuthTOTPInvalid},
		{auth.ErrTOTPState, http.StatusConflict, apierr.AuthTOTPState},
		{auth.ErrInvalidToken, http.StatusUnauthorized, apierr.Unauthorized},
		{auth.ErrPasswordTooShort, http.StatusBadRequest, apierr.AuthPasswordTooShort},
		{auth.ErrPasswordTooLong, http.StatusBadRequest, apierr.AuthPasswordTooLong},
		{auth.ErrPasswordWeak, http.StatusBadRequest, apierr.AuthPasswordWeak},
		{auth.ErrUserExists, http.StatusConflict, apierr.UserExists},
		{auth.ErrUserNotFound, http.StatusNotFound, apierr.NotFound},
		{auth.ErrSessionNotFound, http.StatusNotFound, apierr.NotFound},
		{auth.ErrLastAdmin, http.StatusConflict, apierr.UserLastAdmin},
		{auth.ErrInvalidInput, http.StatusBadRequest, apierr.BadRequest},
	} {
		if errors.Is(err, x.err) {
			apierr.Write(w, r, x.status, x.code, x.err.Error())
			return
		}
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	a.Log.Error("auth handler", "err", err)
	apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
}

// ------------------------------------------------------------ /auth

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username     string `json:"username"`
		Password     string `json:"password"`
		TOTPCode     string `json:"totpCode"`
		RecoveryCode string `json:"recoveryCode"`
		DeviceName   string `json:"deviceName"`
		DeviceKind   string `json:"deviceKind"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	tok, err := a.Auth.Login(r.Context(), auth.LoginRequest{Username: req.Username, Password: req.Password, TOTPCode: req.TOTPCode,
		RecoveryCode: req.RecoveryCode, DeviceName: req.DeviceName, DeviceKind: req.DeviceKind, RemoteIP: remoteIP(r),
		RequireTOTP: fromInternet(r)})
	if err != nil {
		a.authError(w, r, err)
		return
	}
	if req.DeviceKind == "web" {
		setTokenCookies(w, tok)
		writeJSON(w, http.StatusOK, browserTokens(tok))
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

func (a *API) refresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	viaCookie := false
	if req.RefreshToken == "" {
		if req.RefreshToken = cookieValue(r, refreshCookie); req.RefreshToken != "" {
			viaCookie = true
			if !checkBrowserCSRF(w, r) {
				return
			}
		}
	}
	tok, err := a.Auth.Refresh(r.Context(), req.RefreshToken, remoteIP(r))
	if err != nil {
		if viaCookie {
			clearTokenCookies(w)
		}
		a.authError(w, r, err)
		return
	}
	if viaCookie {
		setTokenCookies(w, tok)
		writeJSON(w, http.StatusOK, browserTokens(tok))
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	clearTokenCookies(w)
	if a.Vault != nil {
		a.Vault.LockSession(p.SessionID) // an open vault closes with the session
	}
	if err := a.Auth.RevokeSession(r.Context(), p.User.ID, p.SessionID, p.User.ID, "logout"); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	writeJSON(w, http.StatusOK, map[string]any{"user": p.User, "sessionId": p.SessionID})
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := a.Auth.ChangeOwnPassword(r.Context(), principal(r), req.CurrentPassword, req.NewPassword); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) mySessions(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	list, err := a.Auth.ListSessions(r.Context(), p.User.ID, p.SessionID)
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *API) revokeMySession(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if err := a.Auth.RevokeSession(r.Context(), p.User.ID, r.PathValue("id"), p.User.ID, "user"); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) totpSetup(w http.ResponseWriter, r *http.Request) {
	setup, err := a.Auth.BeginTOTP(r.Context(), principal(r))
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, setup)
}

func (a *API) totpConfirm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	codes, err := a.Auth.ConfirmTOTP(r.Context(), principal(r), req.Code)
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

func (a *API) totpDisable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	p := principal(r)
	if err := a.Auth.VerifyOwnPassword(r.Context(), p, req.Password); err != nil {
		a.authError(w, r, err)
		return
	}
	if err := a.Auth.DisableTOTP(r.Context(), p.User.ID, p.User.ID); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ------------------------------------------------------------ /admin/users

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := a.Auth.ListUsers(r.Context())
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := a.Auth.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Role        string `json:"role"`
		Password    string `json:"password"`
		QuotaBytes  *int64 `json:"quotaBytes"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	u, err := a.Auth.CreateUser(r.Context(), principal(r).User.ID, auth.NewUser{Username: req.Username, DisplayName: req.DisplayName,
		Role: req.Role, Password: req.Password, QuotaBytes: req.QuotaBytes})
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// optionalInt64 distinguishes an absent field from an explicit null.
type optionalInt64 struct {
	Set   bool
	Value *int64
}

func (o *optionalInt64) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		return nil
	}
	v, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return err
	}
	o.Value = &v
	return nil
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName *string       `json:"displayName"`
		Role        *string       `json:"role"`
		Status      *string       `json:"status"`
		QuotaBytes  optionalInt64 `json:"quotaBytes"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	patch := auth.UserPatch{DisplayName: req.DisplayName, Role: req.Role, Status: req.Status}
	if req.QuotaBytes.Set {
		patch.QuotaBytes = &req.QuotaBytes.Value
	}
	u, err := a.Auth.UpdateUser(r.Context(), principal(r).User.ID, r.PathValue("id"), patch)
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.DeleteUser(r.Context(), principal(r).User.ID, r.PathValue("id")); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := a.Auth.SetPassword(r.Context(), principal(r).User.ID, r.PathValue("id"), req.NewPassword, ""); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) resetUserTOTP(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.DisableTOTP(r.Context(), principal(r).User.ID, r.PathValue("id")); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminListSessions(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	list, err := a.Auth.ListSessions(r.Context(), r.URL.Query().Get("userId"), p.SessionID)
	if err != nil {
		a.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *API) adminRevokeSession(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.RevokeSession(r.Context(), principal(r).User.ID, r.PathValue("id"), "", "admin"); err != nil {
		a.authError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// activity lists the activity log, newest first, with keyset pagination.
func (a *API) activity(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	before := int64(math.MaxInt64)
	if v, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); err == nil && v > 0 {
		before = v
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, at, COALESCE(actor,''), action, COALESCE(target,''), outcome, COALESCE(remote_ip,''), COALESCE(details,'')
		FROM activity_log WHERE id < ? ORDER BY id DESC LIMIT ?`, before, limit)
	if err != nil {
		a.authError(w, r, err)
		return
	}
	defer rows.Close()
	type entry struct {
		ID       int64  `json:"id"`
		At       string `json:"at"`
		Actor    string `json:"actor,omitempty"`
		Action   string `json:"action"`
		Target   string `json:"target,omitempty"`
		Outcome  string `json:"outcome"`
		RemoteIP string `json:"remoteIp,omitempty"`
		Details  string `json:"details,omitempty"`
	}
	items := []entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Target, &e.Outcome, &e.RemoteIP, &e.Details); err != nil {
			a.authError(w, r, err)
			return
		}
		items = append(items, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
