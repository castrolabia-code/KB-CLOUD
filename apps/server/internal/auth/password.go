// Package auth implements users, password hashing, sessions, tokens, TOTP and
// login throttling (spec §8.1–8.2).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2Params are the Argon2id cost parameters.
type Argon2Params struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
	KeyLen  uint32
	SaltLen uint32
}

// DefaultArgon2 follows the OWASP Password Storage Cheat Sheet minimum
// (m=19 MiB, t=2, p=1). It keeps peak memory low on the 4 GB reference host;
// concurrent hashing is additionally bounded by Service.hashSem.
var DefaultArgon2 = Argon2Params{Memory: 19 * 1024, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16}

var b64 = base64.RawStdEncoding

// HashPassword returns an Argon2id PHC string:
// $argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>
func HashPassword(password string, p Argon2Params) (string, error) {
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

var errBadHash = errors.New("malformed password hash")

func parsePHC(encoded string) (p Argon2Params, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return p, nil, nil, errBadHash
	}
	var v int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return p, nil, nil, errBadHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return p, nil, nil, errBadHash
	}
	if salt, err = b64.DecodeString(parts[4]); err != nil {
		return p, nil, nil, errBadHash
	}
	if key, err = b64.DecodeString(parts[5]); err != nil {
		return p, nil, nil, errBadHash
	}
	if p.Memory < 8*1024 || p.Memory > 1024*1024 || p.Time < 1 || p.Time > 20 || p.Threads < 1 || len(key) < 16 || len(salt) < 8 {
		return p, nil, nil, errBadHash
	}
	p.KeyLen, p.SaltLen = uint32(len(key)), uint32(len(salt))
	return p, salt, key, nil
}

// VerifyPassword checks password against an encoded hash in constant time and
// reports whether the hash should be upgraded to the current parameters.
func VerifyPassword(password, encoded string, current Argon2Params) (ok, needsRehash bool, err error) {
	p, salt, key, err := parsePHC(encoded)
	if err != nil {
		return false, false, err
	}
	got := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	if subtle.ConstantTimeCompare(got, key) != 1 {
		return false, false, nil
	}
	return true, p.Memory != current.Memory || p.Time != current.Time || p.Threads != current.Threads || p.KeyLen != current.KeyLen, nil
}

// Password policy (NIST SP 800-63B inspired): length over composition rules,
// block very common passwords and passwords equal to the username.
const (
	MinPasswordLen = 10
	MaxPasswordLen = 256
)

// Policy violations (mapped to API error codes).
var (
	ErrPasswordTooShort = errors.New("password too short")
	ErrPasswordTooLong  = errors.New("password too long")
	ErrPasswordWeak     = errors.New("password is too common or matches the username")
)

// CheckPasswordPolicy validates a new password.
func CheckPasswordPolicy(password, username string) error {
	n := utf8.RuneCountInString(password)
	if n < MinPasswordLen {
		return ErrPasswordTooShort
	}
	if len(password) > MaxPasswordLen {
		return ErrPasswordTooLong
	}
	lp := strings.ToLower(password)
	// The username may appear inside a longer phrase ("ana" in "manzanas"),
	// but what remains without it must still meet the minimum length.
	if u := strings.ToLower(username); u != "" {
		if lp == u || utf8.RuneCountInString(strings.ReplaceAll(lp, u, "")) < MinPasswordLen {
			return ErrPasswordWeak
		}
	}
	if commonPasswords[lp] {
		return ErrPasswordWeak
	}
	// Reject a single repeated character ("aaaaaaaaaa").
	first, _ := utf8.DecodeRuneInString(password)
	if strings.Count(password, string(first)) == n {
		return ErrPasswordWeak
	}
	return nil
}

// commonPasswords is a small list of very common passwords of at least
// MinPasswordLen characters (shorter ones are already rejected by length).
var commonPasswords = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range strings.Fields(`1234567890 0123456789 12345678910 123456789a 1234567890a
		qwertyuiop qwertyuiop1 qwerty1234 qwerty12345 1q2w3e4r5t 1q2w3e4r5t6y q1w2e3r4t5 zaq12wsxcde
		password12 password123 password1234 passw0rd123 p@ssword123 p@ssw0rd123 iloveyou12 iloveyou123
		contraseña contraseña1 contraseña123 contrasena contrasena1 contrasena123 contraseña12
		administrador admin12345 admin123456 administrator welcome123 letmein123 changeme123
		superman123 football123 baseball123 dragon1234 monkey1234 abc1234567 abcdefghij
		1111111111 0000000000 1234512345 9876543210 asdfghjkl1 asdfghjkl123 zxcvbnm123
		bocajuniors riverplate argentina1 argentina123 senha12345 senha123456 brasil1234
		kbcloud123 kbcloud1234 valhalla123 castrolabs castrolabs1 castrolabs123`) {
		m[p] = true
	}
	return m
}()
