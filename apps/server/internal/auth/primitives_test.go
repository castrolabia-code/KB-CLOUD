package auth

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

var fastParams = Argon2Params{Memory: 8 * 1024, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func TestPasswordHashRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse battery", fastParams)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=8192,t=1,p=1$") || strings.Contains(h, "correct") {
		t.Fatalf("unexpected encoding %s", h)
	}
	h2, _ := HashPassword("correct horse battery", fastParams)
	if h == h2 {
		t.Fatal("salt not random")
	}
	ok, rehash, err := VerifyPassword("correct horse battery", h, fastParams)
	if !ok || rehash || err != nil {
		t.Fatalf("verify: %v %v %v", ok, rehash, err)
	}
	if ok, _, _ := VerifyPassword("wrong", h, fastParams); ok {
		t.Fatal("wrong password accepted")
	}
	if _, rehash, _ := VerifyPassword("correct horse battery", h, DefaultArgon2); !rehash {
		t.Fatal("parameter change must request rehash")
	}
	if _, _, err := VerifyPassword("x", "$argon2id$v=19$m=1,t=1,p=1$AAAA$AAAA", fastParams); err == nil {
		t.Fatal("malformed/weak hash accepted")
	}
}

func TestPasswordPolicy(t *testing.T) {
	for _, bad := range []string{"short", "contraseña123", "Password123", "aaaaaaaaaaaa", "ana-secreta-ana"} {
		if CheckPasswordPolicy(bad, "ana") == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"tres tigres tristes", "el perro come manzanas", "ana y su bicicleta azul"} {
		if err := CheckPasswordPolicy(good, "ana"); err != nil {
			t.Errorf("%q rejected: %v", good, err)
		}
	}
	if CheckPasswordPolicy("castro2026castro", "castro") == nil {
		t.Error("password built from the username accepted")
	}
	if CheckPasswordPolicy(strings.Repeat("x", 300)+"y", "ana") != ErrPasswordTooLong {
		t.Fatal("too long accepted")
	}
}

// RFC 6238 Appendix B test vectors (SHA-1), truncated to 6 digits.
func TestTOTPVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	vectors := map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037"}
	for ts, want := range vectors {
		if got := hotp(secret, uint64(ts/30), 6); got != want {
			t.Errorf("t=%d got %s want %s", ts, got, want)
		}
	}
}

func TestTOTPReplayAndSkew(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1111111111, 0)
	code := hotp(secret, uint64(now.Unix()/30), 6)
	step, ok := VerifyTOTP(secret, code, now, 0)
	if !ok {
		t.Fatal("valid code rejected")
	}
	if _, ok := VerifyTOTP(secret, code, now, step); ok {
		t.Fatal("replayed code accepted")
	}
	if _, ok := VerifyTOTP(secret, code, now.Add(30*time.Second), 0); !ok {
		t.Fatal("one step of clock skew must be tolerated")
	}
	if _, ok := VerifyTOTP(secret, code, now.Add(5*time.Minute), 0); ok {
		t.Fatal("stale code accepted")
	}
	if !strings.HasPrefix(TOTPURI(secret, "KB-CLOUD", "ana"), "otpauth://totp/KB-CLOUD:ana?") {
		t.Fatal(TOTPURI(secret, "KB-CLOUD", "ana"))
	}
}

func TestSecretSealAndMAC(t *testing.T) {
	s, err := LoadOrCreateSecret(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := s.Seal([]byte("totp-secret"), []byte("user-1"))
	if bytes.Contains(sealed, []byte("totp-secret")) {
		t.Fatal("plaintext visible")
	}
	if got, err := s.Open(sealed, []byte("user-1")); err != nil || string(got) != "totp-secret" {
		t.Fatal("open failed")
	}
	if _, err := s.Open(sealed, []byte("user-2")); err == nil {
		t.Fatal("sealed value must be bound to its user")
	}
	if s.MAC("a") == s.MAC("b") || len(s.MAC("a")) != 64 {
		t.Fatal("mac")
	}
}

func TestTokens(t *testing.T) {
	a, b := newToken(accessPrefix), newToken(accessPrefix)
	if a == b || !strings.HasPrefix(a, "kba_") || len(a) < 40 {
		t.Fatal("token generation")
	}
	if hashToken(a) == a || len(hashToken(a)) != 64 {
		t.Fatal("hash")
	}
	c := newRecoveryCode()
	if len(c) != 14 || normalizeRecoveryCode(strings.ToLower(c)) != strings.ReplaceAll(c, "-", "") {
		t.Fatalf("recovery code %q", c)
	}
}
