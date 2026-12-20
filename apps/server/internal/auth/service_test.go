package auth

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func newSvc(t *testing.T) (*Service, *clock) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "db", db.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	sec, err := LoadOrCreateSecret(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}
	th := NewThrottle()
	th.now = c.Now
	s := &Service{DB: d.DB, Secret: sec, Params: fastParams, AccessTTL: 15 * time.Minute, RefreshTTL: 30 * 24 * time.Hour,
		Issuer: "KB-CLOUD", Throttle: th, Now: c.Now}
	if err := s.init(); err != nil {
		t.Fatal(err)
	}
	return s, c
}

const pw = "tres tigres tristes"

func mustUser(t *testing.T, s *Service, name, role string) *User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), "test", NewUser{Username: name, Role: role, Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func login(s *Service, user, pass string) (*Tokens, error) {
	return s.Login(context.Background(), LoginRequest{Username: user, Password: pass, DeviceName: "Pixel 8", DeviceKind: "android", RemoteIP: "192.168.1.20"})
}

func TestCreateUserValidation(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	mustUser(t, s, "ana", RoleAdmin)
	if _, err := s.CreateUser(ctx, "t", NewUser{Username: "ANA", Role: RoleStandard, Password: pw}); !errors.Is(err, ErrUserExists) {
		t.Fatalf("case-insensitive duplicate: %v", err)
	}
	for _, n := range []NewUser{
		{Username: "a", Role: RoleStandard, Password: pw},
		{Username: "bad name", Role: RoleStandard, Password: pw},
		{Username: "bob", Role: "root", Password: pw},
	} {
		if _, err := s.CreateUser(ctx, "t", n); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: %v", n, err)
		}
	}
	if _, err := s.CreateUser(ctx, "t", NewUser{Username: "bob", Role: RoleStandard, Password: "123"}); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("weak password: %v", err)
	}
	var stored string
	s.DB.QueryRow(`SELECT password_hash FROM users WHERE username='ana'`).Scan(&stored)
	if stored == pw || stored[:9] != "$argon2id" {
		t.Fatal("password not stored as Argon2id hash")
	}
}

func TestLoginAuthenticateRefreshLogout(t *testing.T) {
	s, c := newSvc(t)
	ctx := context.Background()
	mustUser(t, s, "ana", RoleStandard)
	tok, err := login(s, "Ana", pw) // usernames are case-insensitive
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Authenticate(ctx, tok.AccessToken)
	if err != nil || p.User.Username != "ana" || p.SessionID != tok.SessionID {
		t.Fatalf("authenticate: %+v %v", p, err)
	}
	// Access tokens expire.
	c.Add(16 * time.Minute)
	if _, err := s.Authenticate(ctx, tok.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired token accepted: %v", err)
	}
	// Refresh rotates; the new access token works.
	tok2, err := s.Refresh(ctx, tok.RefreshToken, "192.168.1.20")
	if err != nil {
		t.Fatal(err)
	}
	if tok2.RefreshToken == tok.RefreshToken {
		t.Fatal("refresh token not rotated")
	}
	if _, err := s.Authenticate(ctx, tok2.AccessToken); err != nil {
		t.Fatal(err)
	}
	// Reusing the old refresh token revokes the session (theft detection).
	if _, err := s.Refresh(ctx, tok.RefreshToken, "10.9.9.9"); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("old refresh token accepted")
	}
	if _, err := s.Authenticate(ctx, tok2.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("session not revoked after refresh-token reuse")
	}
	if _, err := s.Refresh(ctx, tok2.RefreshToken, ""); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("revoked session can still refresh")
	}
	// Garbage tokens.
	for _, bad := range []string{"", "kba_", "Bearer x", tok.RefreshToken} {
		if _, err := s.Authenticate(ctx, bad); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestBadPasswordAndThrottling(t *testing.T) {
	s, c := newSvc(t)
	mustUser(t, s, "ana", RoleStandard)
	for i := 0; i < userFreeFailures; i++ {
		if _, err := login(s, "ana", "wrong password!"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	// Even the right password is refused while throttled.
	if _, err := login(s, "ana", pw); !errors.Is(err, ErrThrottled) {
		t.Fatalf("expected throttling, got %v", err)
	}
	// Unknown users are throttled identically (no enumeration).
	for i := 0; i < userFreeFailures; i++ {
		login(s, "ghost", "wrong password!")
	}
	if _, err := login(s, "ghost", "x"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("unknown user not throttled: %v", err)
	}
	c.Add(2 * time.Minute)
	if _, err := login(s, "ana", pw); err != nil {
		t.Fatalf("login after backoff: %v", err)
	}
	var failed int
	s.DB.QueryRow(`SELECT failed_logins FROM users WHERE username='ana'`).Scan(&failed)
	if failed != 0 {
		t.Fatal("failed_logins not reset after success")
	}
}

func TestDisabledUserAndLastAdmin(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	admin := mustUser(t, s, "root1", RoleAdmin)
	std := mustUser(t, s, "bob", RoleStandard)
	tok, _ := login(s, "bob", pw)

	disabled := "disabled"
	if _, err := s.UpdateUser(ctx, "t", std.ID, UserPatch{Status: &disabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, tok.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("disabled user's session still valid")
	}
	if _, err := login(s, "bob", pw); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("disabled login: %v", err)
	}

	standard := RoleStandard
	if _, err := s.UpdateUser(ctx, "t", admin.ID, UserPatch{Role: &standard}); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote last admin: %v", err)
	}
	if _, err := s.UpdateUser(ctx, "t", admin.ID, UserPatch{Status: &disabled}); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("disable last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, "t", admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("delete last admin: %v", err)
	}
	mustUser(t, s, "root2", RoleAdmin)
	if err := s.DeleteUser(ctx, "t", admin.ID); err != nil {
		t.Fatalf("delete with another admin present: %v", err)
	}
}

func TestPasswordChangeRevokesOtherSessions(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	mustUser(t, s, "ana", RoleStandard)
	phone, _ := login(s, "ana", pw)
	laptop, _ := login(s, "ana", pw)
	p, _ := s.Authenticate(ctx, laptop.AccessToken)
	if err := s.ChangeOwnPassword(ctx, p, "wrong current", "otra clave segura"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current password: %v", err)
	}
	if err := s.ChangeOwnPassword(ctx, p, pw, "otra clave segura"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, phone.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("other device not signed out")
	}
	if _, err := s.Authenticate(ctx, laptop.AccessToken); err != nil {
		t.Fatal("current device must stay signed in")
	}
	if _, err := login(s, "ana", pw); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password still works")
	}
}

func TestSessionsAreScopedToOwner(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	mustUser(t, s, "ana", RoleStandard)
	bob := mustUser(t, s, "bob", RoleStandard)
	anaTok, _ := login(s, "ana", pw)
	// Bob cannot revoke Ana's session (horizontal access).
	if err := s.RevokeSession(ctx, bob.ID, anaTok.SessionID, bob.ID, "user"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("cross-user revoke: %v", err)
	}
	list, _ := s.ListSessions(ctx, bob.ID, "")
	if len(list) != 0 {
		t.Fatal("bob sees ana's sessions")
	}
	p, _ := s.Authenticate(ctx, anaTok.AccessToken)
	if err := s.RevokeSession(ctx, p.User.ID, anaTok.SessionID, p.User.ID, "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, anaTok.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("revoked session still valid")
	}
}

func TestTOTPEnrolmentLoginAndRecovery(t *testing.T) {
	s, c := newSvc(t)
	ctx := context.Background()
	mustUser(t, s, "ana", RoleStandard)
	tok, _ := login(s, "ana", pw)
	p, _ := s.Authenticate(ctx, tok.AccessToken)
	setup, err := s.BeginTOTP(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := b32.DecodeString(setup.Secret)
	if err != nil {
		t.Fatal(err)
	}
	// Not enforced until confirmed.
	if _, err := login(s, "ana", pw); err != nil {
		t.Fatalf("pending TOTP must not be enforced: %v", err)
	}
	if _, err := s.ConfirmTOTP(ctx, p, "000000"); !errors.Is(err, ErrTOTPInvalid) {
		t.Fatalf("bad confirm code: %v", err)
	}
	codes, err := s.ConfirmTOTP(ctx, p, hotp(secret, uint64(c.Now().Unix()/30), 6))
	if err != nil || len(codes) != RecoveryCodeCount {
		t.Fatalf("confirm: %v %d", err, len(codes))
	}
	var stored int
	s.DB.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE code_hash=?`, codes[0]).Scan(&stored)
	if stored != 0 {
		t.Fatal("recovery code stored in clear")
	}

	if _, err := login(s, "ana", pw); !errors.Is(err, ErrTOTPRequired) {
		t.Fatalf("second factor not required: %v", err)
	}
	c.Add(30 * time.Second)
	code := hotp(secret, uint64(c.Now().Unix()/30), 6)
	req := LoginRequest{Username: "ana", Password: pw, TOTPCode: code, DeviceName: "PC", DeviceKind: "windows"}
	if _, err := s.Login(ctx, req); err != nil {
		t.Fatalf("totp login: %v", err)
	}
	if _, err := s.Login(ctx, req); !errors.Is(err, ErrTOTPInvalid) {
		t.Fatalf("TOTP code replay accepted: %v", err)
	}
	// Recovery codes work once.
	rc := LoginRequest{Username: "ana", Password: pw, RecoveryCode: codes[3], DeviceName: "PC", DeviceKind: "windows"}
	if _, err := s.Login(ctx, rc); err != nil {
		t.Fatalf("recovery login: %v", err)
	}
	if _, err := s.Login(ctx, rc); !errors.Is(err, ErrTOTPInvalid) {
		t.Fatal("recovery code reused")
	}
	// Admin reset disables TOTP.
	if err := s.DisableTOTP(ctx, "admin", p.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := login(s, "ana", pw); err != nil {
		t.Fatalf("login after TOTP reset: %v", err)
	}
}

func TestCleanup(t *testing.T) {
	s, c := newSvc(t)
	ctx := context.Background()
	mustUser(t, s, "ana", RoleStandard)
	login(s, "ana", pw)
	c.Add(61 * 24 * time.Hour)
	if err := s.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d stale sessions left", n)
	}
}

func TestInternetLoginNeedsTOTP(t *testing.T) {
	s, _ := newSvc(t)
	mustUser(t, s, "ana", "standard")
	_, err := s.Login(context.Background(), LoginRequest{Username: "ana", Password: pw, DeviceName: "Pixel 8", DeviceKind: "android", RemoteIP: "181.45.10.20", RequireTOTP: true})
	if !errors.Is(err, ErrTOTPSetupRequired) {
		t.Fatalf("internet login without 2FA: %v", err)
	}
	if _, err := s.Login(context.Background(), LoginRequest{Username: "ana", Password: "wrong password here", DeviceName: "Pixel 8", DeviceKind: "android", RemoteIP: "181.45.10.20", RequireTOTP: true}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("a wrong password must not reveal the 2FA rule: %v", err)
	}
	if _, err := login(s, "ana", pw); err != nil {
		t.Fatalf("home login: %v", err)
	}
}
