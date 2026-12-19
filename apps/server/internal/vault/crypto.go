package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Cryptography of the vault (ADR-0033).
//
//   master key (32 random bytes)
//     ├─ wrapped by KEK = Argon2id(passphrase, salt)        → vaults.wrapped_key
//     └─ wrapped by RK  = HMAC-SHA256(recovery secret, label) → vaults.recovery_key
//   per file: key (32 random bytes) wrapped by the master key, name and time
//   sealed by the master key, all with AES-256-GCM and the record bound as AAD.
//   content: "KBV1" + segment exponent, then 64 KiB segments, each sealed with
//   AES-256-GCM under the file key; nonce = 0x000000 ‖ index (8 bytes BE) ‖ last
//   flag, so segments cannot be reordered, dropped or truncated unnoticed.

const (
	segExp   = 16
	segSize  = 1 << segExp // plaintext bytes per segment
	tagSize  = 16
	header   = "KBV1"
	hdrLen   = len(header) + 1
	keyLen   = 32
	kdfMem   = 64 * 1024 // KiB
	kdfTime  = 3
	kdfPar   = 1
	kdfLabel = "argon2id;m=65536;t=3;p=1"
)

var (
	errAuth     = errors.New("authentication failed") // wrong key or tampered data
	errSegment  = errors.New("vault data is damaged")
	recoveryEnc = base32.StdEncoding.WithPadding(base32.NoPadding)
)

func randBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err)) // never continue without randomness
	}
	return b
}

func kek(passphrase string, salt []byte, kdf string) ([]byte, error) {
	if kdf != kdfLabel {
		return nil, fmt.Errorf("unknown key derivation %q", kdf)
	}
	return argon2.IDKey([]byte(passphrase), salt, kdfTime, kdfMem, kdfPar, keyLen), nil
}

func recoveryKEK(secret []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("KB-CLOUD vault recovery v1"))
	return m.Sum(nil)
}

// formatRecovery shows the recovery secret as groups of 4 base32 characters.
func formatRecovery(secret []byte) string {
	s := recoveryEnc.EncodeToString(secret)
	var b strings.Builder
	for i := 0; i < len(s); i += 4 {
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(s[i:min(i+4, len(s))])
	}
	return b.String()
}

func parseRecovery(s string) ([]byte, error) {
	s = strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s))
	b, err := recoveryEnc.DecodeString(s)
	if err != nil || len(b) != keyLen {
		return nil, errAuth
	}
	return b, nil
}

func gcm(key []byte) cipher.AEAD {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // key length is always 32
	}
	a, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return a
}

// seal encrypts small values (keys, names) with a random nonce.
func seal(key, plain []byte, aad string) []byte {
	a := gcm(key)
	nonce := randBytes(a.NonceSize())
	return a.Seal(nonce, nonce, plain, []byte(aad))
}

func open(key, sealed []byte, aad string) ([]byte, error) {
	a := gcm(key)
	if len(sealed) < a.NonceSize()+tagSize {
		return nil, errAuth
	}
	p, err := a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], []byte(aad))
	if err != nil {
		return nil, errAuth
	}
	return p, nil
}

func segNonce(index uint64, last bool) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[3:11], index)
	if last {
		n[11] = 1
	}
	return n
}

// segments returns how many segments a plaintext of size bytes has (≥ 1).
func segments(size int64) int64 {
	if size == 0 {
		return 1
	}
	return (size + segSize - 1) / segSize
}

// cipherSize is the blob length for a plaintext of size bytes.
func cipherSize(size int64) int64 { return int64(hdrLen) + size + segments(size)*tagSize }

// cipherOffset is where the segment starting at plaintext offset off begins.
func cipherOffset(off int64) int64 { return int64(hdrLen) + off + (off/segSize)*tagSize }

// encryptRange seals plaintext that starts at offset off (a segment boundary)
// of a file of total size; it returns the ciphertext to append (the header too
// when off is 0).
func encryptRange(fileKey []byte, off, total int64, plain []byte) []byte {
	a := gcm(fileKey)
	out := make([]byte, 0, len(plain)+(len(plain)/segSize+2)*tagSize+hdrLen)
	if off == 0 {
		out = append(out, header...)
		out = append(out, segExp)
	}
	last := segments(total) - 1
	idx := off / segSize
	for {
		n := min(int64(len(plain)), segSize)
		out = a.Seal(out, segNonce(uint64(idx), idx == last), plain[:n], nil)
		plain = plain[n:]
		idx++
		if len(plain) == 0 {
			break
		}
	}
	return out
}
