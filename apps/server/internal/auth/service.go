package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Roles.
const (
	RoleAdmin    = "admin"
	RoleStandard = "standard"
	RoleGuest    = "guest"
)

// Errors returned by the service; httpapi maps them to stable API codes.
var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrThrottled          = errors.New("too many failed attempts; try again later")
	ErrAccountDisabled    = errors.New("account disabled")
	ErrTOTPRequired       = errors.New("two-factor code required")
	ErrTOTPSetupRequired  = errors.New("two-factor authentication must be enabled to sign in from the Internet")
	ErrTOTPInvalid        = errors.New("invalid two-factor or recovery code")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrUserExists         = errors.New("username already exists")
	ErrUserNotFound       = errors.New("user not found")
	ErrSessionNotFound    = errors.New("session not found")
	ErrLastAdmin          = errors.New("the last active administrator cannot be removed, disabled or demoted")
	ErrInvalidInput       = errors.New("invalid input")
	ErrTOTPState          = errors.New("two-factor authentication is not in the required state")
)

// ThrottledError carries the retry time.
type ThrottledError struct{ Until time.Time }

func (e *ThrottledError) Error() string { return ErrThrottled.Error() }
func (e *ThrottledError) Unwrap() error { return ErrThrottled }

// Service implements authentication and user management.
type Service struct {
	DB         *sql.DB
	Secret     *ServerSecret
	Params     Argon2Params
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	Issuer     string
	Throttle   *Throttle
	Now        func() time.Time

	hashSem   chan struct{}
	dummyHash string
}

// NewService builds a service with production defaults.
func NewService(db *sql.DB, secret *ServerSecret, issuer string) (*Service, error) {
	s := &Service{DB: db, Secret: secret, Params: DefaultArgon2, AccessTTL: 15 * time.Minute,
		RefreshTTL: 30 * 24 * time.Hour, Issuer: issuer, Throttle: NewThrottle(), Now: time.Now}
	return s, s.init()
}

func (s *Service) init() error {
	if s.hashSem == nil {
		// Argon2id with m=19 MiB: bound concurrent hashing to keep peak RAM low.
		s.hashSem = make(chan struct{}, 2)
	}
	if s.dummyHash == "" {
		h, err := HashPassword("kbcloud-timing-equalizer", s.Params)
		if err != nil {
			return err
		}
		s.dummyHash = h
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Throttle == nil {
		s.Throttle = NewThrottle()
	}
	return nil
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *Service) withHashSlot(ctx context.Context, f func()) error {
	select {
	case s.hashSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.hashSem }()
	f()
	return nil
}

func (s *Service) hash(ctx context.Context, pw string) (h string, err error) {
	if e := s.withHashSlot(ctx, func() { h, err = HashPassword(pw, s.Params) }); e != nil {
		return "", e
	}
	return
}

func (s *Service) verify(ctx context.Context, pw, enc string) (ok, rehash bool, err error) {
	if e := s.withHashSlot(ctx, func() { ok, rehash, err = VerifyPassword(pw, enc, s.Params) }); e != nil {
		return false, false, e
	}
	return
}

// ---------------------------------------------------------------- users

// User is the public view of an account (no secrets).
type User struct {
	ID                string `json:"id"`
	Username          string `json:"username"`
	DisplayName       string `json:"displayName"`
	Role              string `json:"role"`
	Status            string `json:"status"`
	TOTPEnabled       bool   `json:"totpEnabled"`
	QuotaBytes        *int64 `json:"quotaBytes"`
	FailedLogins      int    `json:"failedLogins"`
	PasswordChangedAt string `json:"passwordChangedAt"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,31}$`)

func validRole(r string) bool { return r == RoleAdmin || r == RoleStandard || r == RoleGuest }

const userCols = `id, username, display_name, role, status, totp_enabled, quota_bytes, failed_logins, password_changed_at, created_at, updated_at`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	var totp int
	var q sql.NullInt64
	if err := sc.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Status, &totp, &q, &u.FailedLogins, &u.PasswordChangedAt, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	u.TOTPEnabled = totp == 1
	if q.Valid {
		u.QuotaBytes = &q.Int64
	}
	return &u, nil
}

// CountUsers returns the number of accounts.
func (s *Service) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// NewUser describes an account to create.
type NewUser struct {
	Username    string
	DisplayName string
	Role        string
	Password    string
	QuotaBytes  *int64
}

// CreateUser creates an account after validating username, role and password policy.
func (s *Service) CreateUser(ctx context.Context, actor string, n NewUser) (*User, error) {
	n.Username = strings.TrimSpace(n.Username)
	n.DisplayName = strings.TrimSpace(n.DisplayName)
	if n.DisplayName == "" {
		n.DisplayName = n.Username
	}
	if !usernameRe.MatchString(n.Username) || !validRole(n.Role) || utf8.RuneCountInString(n.DisplayName) > 64 ||
		(n.QuotaBytes != nil && *n.QuotaBytes < 0) {
		return nil, ErrInvalidInput
	}
	if err := CheckPasswordPolicy(n.Password, n.Username); err != nil {
		return nil, err
	}
	h, err := s.hash(ctx, n.Password)
	if err != nil {
		return nil, err
	}
	id := storage.NewUUID()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO users(id, username, display_name, role, password_hash, quota_bytes) VALUES (?,?,?,?,?,?)`,
		id, n.Username, n.DisplayName, n.Role, h, n.QuotaBytes)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrUserExists
		}
		return nil, err
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: "user.created", Target: id, Success: true, Details: map[string]any{"username": n.Username, "role": n.Role}})
	return s.GetUser(ctx, id)
}

// GetUser returns one account.
func (s *Service) GetUser(ctx context.Context, id string) (*User, error) {
	u, err := scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return u, err
}

// GetUserByName returns one account by username (case-insensitive).
func (s *Service) GetUserByName(ctx context.Context, username string) (*User, error) {
	u, err := scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username=?`, username))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return u, err
}

// ListUsers returns all accounts ordered by username.
func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// UserPatch lists optional changes.
type UserPatch struct {
	DisplayName *string
	Role        *string
	Status      *string
	QuotaBytes  **int64 // nil = unchanged; pointer to nil = remove quota
}

// otherActiveAdmins counts active admins other than id.
func otherActiveAdmins(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role='admin' AND status='active' AND id<>?`, id).Scan(&n)
	return n, err
}

// UpdateUser applies a patch. Disabling or demoting revokes the user's sessions.
func (s *Service) UpdateUser(ctx context.Context, actor, id string, p UserPatch) (*User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	} else if err != nil {
		return nil, err
	}
	changes := map[string]any{}
	if p.DisplayName != nil {
		d := strings.TrimSpace(*p.DisplayName)
		if d == "" || utf8.RuneCountInString(d) > 64 {
			return nil, ErrInvalidInput
		}
		u.DisplayName, changes["displayName"] = d, d
	}
	losingAdmin := false
	if p.Role != nil {
		if !validRole(*p.Role) {
			return nil, ErrInvalidInput
		}
		if u.Role == RoleAdmin && *p.Role != RoleAdmin {
			losingAdmin = true
		}
		u.Role, changes["role"] = *p.Role, *p.Role
	}
	if p.Status != nil {
		if *p.Status != "active" && *p.Status != "disabled" {
			return nil, ErrInvalidInput
		}
		if u.Role == RoleAdmin && *p.Status == "disabled" {
			losingAdmin = true
		}
		u.Status, changes["status"] = *p.Status, *p.Status
	}
	if p.QuotaBytes != nil {
		if *p.QuotaBytes != nil && **p.QuotaBytes < 0 {
			return nil, ErrInvalidInput
		}
		u.QuotaBytes, changes["quotaBytes"] = *p.QuotaBytes, *p.QuotaBytes
	}
	if losingAdmin {
		n, err := otherActiveAdmins(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, ErrLastAdmin
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET display_name=?, role=?, status=?, quota_bytes=?, updated_at=? WHERE id=?`,
		u.DisplayName, u.Role, u.Status, u.QuotaBytes, ts(s.now()), id); err != nil {
		return nil, err
	}
	if u.Status == "disabled" || losingAdmin {
		if err := revokeUserSessions(ctx, tx, id, "", "account_changed", s.now()); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: "user.updated", Target: id, Success: true, Details: changes})
	return s.GetUser(ctx, id)
}

// DeleteUser removes an account and its sessions. Files are handled by the
// storage layer in later phases; nothing on disk is deleted here.
func (s *Service) DeleteUser(ctx context.Context, actor, id string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var role, status string
	if err := tx.QueryRowContext(ctx, `SELECT role, status FROM users WHERE id=?`, id).Scan(&role, &status); errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	} else if err != nil {
		return err
	}
	if role == RoleAdmin && status == "active" {
		n, err := otherActiveAdmins(ctx, tx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: "user.deleted", Target: id, Success: true})
	return nil
}

// SetPassword sets a new password (admin reset or self-service change after
// verification) and revokes sessions except keepSession.
func (s *Service) SetPassword(ctx context.Context, actor, id, newPassword, keepSession string) error {
	u, err := s.GetUser(ctx, id)
	if err != nil {
		return err
	}
	if err := CheckPasswordPolicy(newPassword, u.Username); err != nil {
		return err
	}
	h, err := s.hash(ctx, newPassword)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := ts(s.now())
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash=?, password_changed_at=?, updated_at=?, failed_logins=0 WHERE id=?`, h, now, now, id); err != nil {
		return err
	}
	if err := revokeUserSessions(ctx, tx, id, keepSession, "password_changed", s.now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Throttle.Succeed(strings.ToLower(u.Username))
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: "user.password_set", Target: id, Success: true})
	return nil
}

// ChangeOwnPassword verifies the current password before changing it.
func (s *Service) ChangeOwnPassword(ctx context.Context, p *Principal, current, next string) error {
	var enc string
	if err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id=?`, p.User.ID).Scan(&enc); err != nil {
		return err
	}
	ok, _, err := s.verify(ctx, current, enc)
	if err != nil {
		return err
	}
	if !ok {
		_ = audit.Record(ctx, s.DB, audit.Entry{Actor: p.User.ID, Action: "user.password_change", Target: p.User.ID, Success: false})
		return ErrInvalidCredentials
	}
	return s.SetPassword(ctx, p.User.ID, p.User.ID, next, p.SessionID)
}

// ---------------------------------------------------------------- login

// LoginRequest carries credentials and device information.
type LoginRequest struct {
	Username     string
	Password     string
	TOTPCode     string
	RecoveryCode string
	DeviceName   string
	DeviceKind   string
	RemoteIP     string
	// RequireTOTP: the request came from the Internet (direct connection,
	// ADR-0039); accounts without two-factor authentication are refused.
	RequireTOTP bool
}

// Tokens is the result of a login or refresh.
type Tokens struct {
	AccessToken      string `json:"accessToken"`
	AccessExpiresAt  string `json:"accessExpiresAt"`
	RefreshToken     string `json:"refreshToken"`
	RefreshExpiresAt string `json:"refreshExpiresAt"`
	SessionID        string `json:"sessionId"`
	User             User   `json:"user"`
}

var deviceKinds = map[string]bool{"windows": true, "android": true, "web": true, "cli": true, "integration": true, "other": true}

// Login authenticates a user and opens a device session.
func (s *Service) Login(ctx context.Context, r LoginRequest) (*Tokens, error) {
	key := strings.ToLower(strings.TrimSpace(r.Username))
	r.DeviceName = strings.TrimSpace(r.DeviceName)
	if key == "" || r.Password == "" || len(r.Password) > MaxPasswordLen || !deviceKinds[r.DeviceKind] ||
		r.DeviceName == "" || utf8.RuneCountInString(r.DeviceName) > 64 {
		return nil, ErrInvalidInput
	}
	if until := s.Throttle.Check(key, r.RemoteIP); !until.IsZero() {
		_ = audit.Record(ctx, s.DB, audit.Entry{Action: "auth.login", Target: key, Success: false, RemoteIP: r.RemoteIP, Details: map[string]any{"reason": "throttled"}})
		return nil, &ThrottledError{Until: until}
	}
	fail := func(userID, reason string, err error) (*Tokens, error) {
		s.Throttle.Fail(key, r.RemoteIP)
		if userID != "" {
			_, _ = s.DB.ExecContext(ctx, `UPDATE users SET failed_logins=failed_logins+1 WHERE id=?`, userID)
		}
		_ = audit.Record(ctx, s.DB, audit.Entry{Actor: userID, Action: "auth.login", Target: key, Success: false, RemoteIP: r.RemoteIP, Details: map[string]any{"reason": reason}})
		return nil, err
	}

	var id, enc, status string
	var totpEnc []byte
	var totpEnabled int
	var lastStep int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, password_hash, status, totp_secret_enc, totp_enabled, totp_last_step FROM users WHERE username=?`, key).
		Scan(&id, &enc, &status, &totpEnc, &totpEnabled, &lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		// Equalise timing with the existing-user path.
		_, _, _ = s.verify(ctx, r.Password, s.dummyHash)
		return fail("", "unknown_user", ErrInvalidCredentials)
	} else if err != nil {
		return nil, err
	}
	ok, rehash, err := s.verify(ctx, r.Password, enc)
	if err != nil {
		return nil, err
	}
	if !ok {
		return fail(id, "bad_password", ErrInvalidCredentials)
	}
	if status != "active" {
		return fail(id, "disabled", ErrAccountDisabled)
	}

	if r.RequireTOTP && totpEnabled != 1 {
		return fail(id, "totp_required_remote", ErrTOTPSetupRequired)
	}

	newStep := lastStep
	usedRecovery := ""
	if totpEnabled == 1 {
		switch {
		case r.TOTPCode != "":
			secret, err := s.Secret.Open(totpEnc, []byte(id))
			if err != nil {
				return nil, fmt.Errorf("unseal totp secret: %w", err)
			}
			step, ok := VerifyTOTP(secret, r.TOTPCode, s.now(), lastStep)
			if !ok {
				return fail(id, "bad_totp", ErrTOTPInvalid)
			}
			newStep = step
		case r.RecoveryCode != "":
			h := s.Secret.MAC(normalizeRecoveryCode(r.RecoveryCode))
			var dummy string
			err := s.DB.QueryRowContext(ctx, `SELECT code_hash FROM recovery_codes WHERE user_id=? AND code_hash=? AND used_at IS NULL`, id, h).Scan(&dummy)
			if err != nil {
				return fail(id, "bad_recovery_code", ErrTOTPInvalid)
			}
			usedRecovery = h
		default:
			// Password was correct; ask for the second factor. Not counted as a failure.
			return nil, ErrTOTPRequired
		}
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if usedRecovery != "" {
		res, err := tx.ExecContext(ctx, `UPDATE recovery_codes SET used_at=? WHERE user_id=? AND code_hash=? AND used_at IS NULL`, ts(s.now()), id, usedRecovery)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 { // concurrent use of the same code
			return fail(id, "bad_recovery_code", ErrTOTPInvalid)
		}
	}
	if totpEnabled == 1 && newStep != lastStep {
		// Compare-and-set prevents two concurrent logins reusing one code.
		res, err := tx.ExecContext(ctx, `UPDATE users SET totp_last_step=? WHERE id=? AND totp_last_step=?`, newStep, id, lastStep)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fail(id, "totp_replay", ErrTOTPInvalid)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET failed_logins=0 WHERE id=?`, id); err != nil {
		return nil, err
	}
	if rehash {
		if h, err := s.hash(ctx, r.Password); err == nil {
			_, _ = tx.ExecContext(ctx, `UPDATE users SET password_hash=? WHERE id=?`, h, id)
		}
	}
	tok, err := s.openSession(ctx, tx, id, r.DeviceName, r.DeviceKind, r.RemoteIP)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Throttle.Succeed(key)
	details := map[string]any{"device": r.DeviceName, "kind": r.DeviceKind}
	if usedRecovery != "" {
		details["recoveryCodeUsed"] = true
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: id, Action: "auth.login", Target: tok.SessionID, Success: true, RemoteIP: r.RemoteIP, Details: details})
	u, err := s.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	tok.User = *u
	return tok, nil
}

func (s *Service) openSession(ctx context.Context, tx *sql.Tx, userID, deviceName, kind, ip string) (*Tokens, error) {
	now := s.now()
	sid := storage.NewUUID()
	refresh, access := newToken(refreshPrefix), newToken(accessPrefix)
	rexp, aexp := now.Add(s.RefreshTTL), now.Add(s.AccessTTL)
	if _, err := tx.ExecContext(ctx, `INSERT INTO sessions(id, user_id, device_name, device_kind, refresh_hash, refresh_expires_at, created_at, last_used_at, last_ip) VALUES (?,?,?,?,?,?,?,?,?)`,
		sid, userID, deviceName, kind, hashToken(refresh), ts(rexp), ts(now), ts(now), nullIfEmpty(ip)); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO access_tokens(token_hash, session_id, expires_at) VALUES (?,?,?)`, hashToken(access), sid, ts(aexp)); err != nil {
		return nil, err
	}
	return &Tokens{AccessToken: access, AccessExpiresAt: ts(aexp), RefreshToken: refresh, RefreshExpiresAt: ts(rexp), SessionID: sid}, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Refresh rotates a refresh token. Presenting an already-rotated token
// revokes the whole session (likely theft).
func (s *Service) Refresh(ctx context.Context, refreshToken, ip string) (*Tokens, error) {
	if !strings.HasPrefix(refreshToken, refreshPrefix) {
		return nil, ErrInvalidToken
	}
	h := hashToken(refreshToken)
	now := s.now()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var sid, uid, exp, status string
	var revoked sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT s.id, s.user_id, s.refresh_expires_at, s.revoked_at, u.status FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.refresh_hash=?`, h).
		Scan(&sid, &uid, &exp, &revoked, &status)
	if errors.Is(err, sql.ErrNoRows) {
		var reusedSID, reusedUID string
		if tx.QueryRowContext(ctx, `SELECT id, user_id FROM sessions WHERE prev_refresh_hash=? AND revoked_at IS NULL`, h).Scan(&reusedSID, &reusedUID) == nil {
			_, _ = tx.ExecContext(ctx, `UPDATE sessions SET revoked_at=?, revoke_reason='refresh_reuse' WHERE id=?`, ts(now), reusedSID)
			_, _ = tx.ExecContext(ctx, `DELETE FROM access_tokens WHERE session_id=?`, reusedSID)
			if tx.Commit() == nil {
				_ = audit.Record(ctx, s.DB, audit.Entry{Actor: reusedUID, Action: "auth.refresh_reuse_detected", Target: reusedSID, Success: false, RemoteIP: ip})
			}
		}
		return nil, ErrInvalidToken
	} else if err != nil {
		return nil, err
	}
	if revoked.Valid || status != "active" || exp <= ts(now) {
		return nil, ErrInvalidToken
	}
	refresh, access := newToken(refreshPrefix), newToken(accessPrefix)
	rexp, aexp := now.Add(s.RefreshTTL), now.Add(s.AccessTTL)
	res, err := tx.ExecContext(ctx, `UPDATE sessions SET refresh_hash=?, prev_refresh_hash=?, refresh_expires_at=?, last_used_at=?, last_ip=? WHERE id=? AND refresh_hash=?`,
		hashToken(refresh), h, ts(rexp), ts(now), nullIfEmpty(ip), sid, h)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrInvalidToken
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO access_tokens(token_hash, session_id, expires_at) VALUES (?,?,?)`, hashToken(access), sid, ts(aexp)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	u, err := s.GetUser(ctx, uid)
	if err != nil {
		return nil, err
	}
	return &Tokens{AccessToken: access, AccessExpiresAt: ts(aexp), RefreshToken: refresh, RefreshExpiresAt: ts(rexp), SessionID: sid, User: *u}, nil
}

// Principal is an authenticated caller.
type Principal struct {
	User       User
	SessionID  string
	DeviceName string
	DeviceKind string
	// Integration is set when the request uses an integration credential
	// (ADR-0036) instead of a user session: it is never an administrator and
	// reaches only its folder.
	Integration *Integration
}

// Integration describes the credential behind a request.
type Integration struct {
	ID     string
	Name   string
	AreaID string
	Path   string
	Write  bool
}

// IsAdmin reports whether the principal has the admin role. An integration
// credential never has it, whoever created it.
func (p *Principal) IsAdmin() bool {
	return p != nil && p.Integration == nil && p.User.Role == RoleAdmin
}

// Authenticate resolves a bearer access token.
func (s *Service) Authenticate(ctx context.Context, accessToken string) (*Principal, error) {
	if !strings.HasPrefix(accessToken, accessPrefix) || len(accessToken) > 128 {
		return nil, ErrInvalidToken
	}
	now := ts(s.now())
	row := s.DB.QueryRowContext(ctx, `SELECT s.id, s.last_used_at, s.device_name, s.device_kind, `+prefixed("u.", userCols)+`
		FROM access_tokens a JOIN sessions s ON s.id=a.session_id JOIN users u ON u.id=s.user_id
		WHERE a.token_hash=? AND a.expires_at>? AND s.revoked_at IS NULL AND u.status='active'`, hashToken(accessToken), now)
	var sid, lastUsed, devName, devKind string
	var u User
	var totp int
	var q sql.NullInt64
	err := row.Scan(&sid, &lastUsed, &devName, &devKind, &u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Status, &totp, &q, &u.FailedLogins, &u.PasswordChangedAt, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidToken
	} else if err != nil {
		return nil, err
	}
	u.TOTPEnabled = totp == 1
	if q.Valid {
		u.QuotaBytes = &q.Int64
	}
	// Avoid a write per request: refresh last_used_at at most once a minute.
	if lastUsed < ts(s.now().Add(-time.Minute)) {
		_, _ = s.DB.ExecContext(ctx, `UPDATE sessions SET last_used_at=? WHERE id=?`, now, sid)
	}
	return &Principal{User: u, SessionID: sid, DeviceName: devName, DeviceKind: devKind}, nil
}

func prefixed(p, cols string) string {
	parts := strings.Split(cols, ",")
	for i, c := range parts {
		parts[i] = p + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}

// ---------------------------------------------------------------- sessions

// Session is the public view of a device session.
type Session struct {
	ID         string  `json:"id"`
	UserID     string  `json:"userId"`
	DeviceName string  `json:"deviceName"`
	DeviceKind string  `json:"deviceKind"`
	CreatedAt  string  `json:"createdAt"`
	LastUsedAt string  `json:"lastUsedAt"`
	LastIP     *string `json:"lastIp"`
	ExpiresAt  string  `json:"expiresAt"`
	RevokedAt  *string `json:"revokedAt"`
	Current    bool    `json:"current"`
}

// ListSessions returns active sessions, for one user or (userID=="") all.
func (s *Service) ListSessions(ctx context.Context, userID, currentSession string) ([]Session, error) {
	q := `SELECT id, user_id, device_name, device_kind, created_at, last_used_at, last_ip, refresh_expires_at, revoked_at FROM sessions WHERE revoked_at IS NULL AND refresh_expires_at>?`
	args := []any{ts(s.now())}
	if userID != "" {
		q += ` AND user_id=?`
		args = append(args, userID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY last_used_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var x Session
		var ip, rev sql.NullString
		if err := rows.Scan(&x.ID, &x.UserID, &x.DeviceName, &x.DeviceKind, &x.CreatedAt, &x.LastUsedAt, &ip, &x.ExpiresAt, &rev); err != nil {
			return nil, err
		}
		if ip.Valid {
			x.LastIP = &ip.String
		}
		if rev.Valid {
			x.RevokedAt = &rev.String
		}
		x.Current = x.ID == currentSession
		out = append(out, x)
	}
	return out, rows.Err()
}

// RevokeSession signs a device out. If ownerID is non-empty the session must
// belong to that user (prevents horizontal access between users).
func (s *Service) RevokeSession(ctx context.Context, actor, sessionID, ownerID, reason string) error {
	q := `UPDATE sessions SET revoked_at=?, revoke_reason=? WHERE id=? AND revoked_at IS NULL`
	args := []any{ts(s.now()), reason, sessionID}
	if ownerID != "" {
		q += ` AND user_id=?`
		args = append(args, ownerID)
	}
	res, err := s.DB.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSessionNotFound
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM access_tokens WHERE session_id=?`, sessionID)
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: "auth.session_revoked", Target: sessionID, Success: true, Details: map[string]any{"reason": reason}})
	return nil
}

func revokeUserSessions(ctx context.Context, tx *sql.Tx, userID, keep, reason string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at=?, revoke_reason=? WHERE user_id=? AND id<>? AND revoked_at IS NULL`, ts(now), reason, userID, keep); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM access_tokens WHERE session_id IN (SELECT id FROM sessions WHERE user_id=? AND id<>?)`, userID, keep)
	return err
}

// Cleanup deletes expired tokens and long-dead sessions.
func (s *Service) Cleanup(ctx context.Context) error {
	now := s.now()
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM access_tokens WHERE expires_at<=?`, ts(now)); err != nil {
		return err
	}
	old := ts(now.Add(-30 * 24 * time.Hour))
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE refresh_expires_at<? OR (revoked_at IS NOT NULL AND revoked_at<?)`, old, old)
	s.Throttle.Prune()
	return err
}

// ---------------------------------------------------------------- TOTP

// TOTPSetup is returned when enrolment starts.
type TOTPSetup struct {
	Secret string `json:"secret"`     // base32, for manual entry
	URI    string `json:"otpauthUri"` // for QR rendering by the client
}

// BeginTOTP generates a pending secret (not yet enforced).
func (s *Service) BeginTOTP(ctx context.Context, p *Principal) (*TOTPSetup, error) {
	if p.User.TOTPEnabled {
		return nil, ErrTOTPState
	}
	secret, err := NewTOTPSecret()
	if err != nil {
		return nil, err
	}
	sealed, err := s.Secret.Seal(secret, []byte(p.User.ID))
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET totp_secret_enc=?, totp_enabled=0, updated_at=? WHERE id=?`, sealed, ts(s.now()), p.User.ID); err != nil {
		return nil, err
	}
	return &TOTPSetup{Secret: b32.EncodeToString(secret), URI: TOTPURI(secret, s.Issuer, p.User.Username)}, nil
}

// RecoveryCodeCount is how many recovery codes are issued.
const RecoveryCodeCount = 10

// ConfirmTOTP enables TOTP after the user proves possession of the secret and
// returns one-time recovery codes (shown once, stored only as HMACs).
func (s *Service) ConfirmTOTP(ctx context.Context, p *Principal, code string) ([]string, error) {
	var sealed []byte
	var enabled int
	if err := s.DB.QueryRowContext(ctx, `SELECT totp_secret_enc, totp_enabled FROM users WHERE id=?`, p.User.ID).Scan(&sealed, &enabled); err != nil {
		return nil, err
	}
	if enabled == 1 || sealed == nil {
		return nil, ErrTOTPState
	}
	secret, err := s.Secret.Open(sealed, []byte(p.User.ID))
	if err != nil {
		return nil, err
	}
	step, ok := VerifyTOTP(secret, code, s.now(), 0)
	if !ok {
		return nil, ErrTOTPInvalid
	}
	codes := make([]string, RecoveryCodeCount)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id=?`, p.User.ID); err != nil {
		return nil, err
	}
	for i := range codes {
		codes[i] = newRecoveryCode()
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes(user_id, code_hash) VALUES (?,?)`, p.User.ID, s.Secret.MAC(normalizeRecoveryCode(codes[i]))); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET totp_enabled=1, totp_last_step=?, updated_at=? WHERE id=?`, step, ts(s.now()), p.User.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: p.User.ID, Action: "auth.totp_enabled", Target: p.User.ID, Success: true})
	return codes, nil
}

// DisableTOTP turns off TOTP for userID (self-service after password
// verification by the caller, or admin reset).
func (s *Service) DisableTOTP(ctx context.Context, actor, userID string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE users SET totp_secret_enc=NULL, totp_enabled=0, totp_last_step=0, updated_at=? WHERE id=?`, ts(s.now()), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id=?`, userID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: "auth.totp_disabled", Target: userID, Success: true})
	return nil
}

// VerifyOwnPassword re-checks the caller's password (step-up for sensitive actions).
func (s *Service) VerifyOwnPassword(ctx context.Context, p *Principal, password string) error {
	var enc string
	if err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id=?`, p.User.ID).Scan(&enc); err != nil {
		return err
	}
	ok, _, err := s.verify(ctx, password, enc)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidCredentials
	}
	return nil
}
