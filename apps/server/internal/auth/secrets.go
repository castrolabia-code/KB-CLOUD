package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
)

// ServerSecret is a 32-byte key kept in identity/secrets.key (0600, ACL'd on
// Windows). It seals TOTP secrets (AES-256-GCM) and peppers recovery codes
// (HMAC-SHA256), so a stolen database or DB-only backup does not reveal them.
type ServerSecret struct{ key []byte }

const secretFile = "secrets.key"

// LoadOrCreateSecret loads or creates the server secret.
func LoadOrCreateSecret(dataDir string) (*ServerSecret, error) {
	p := filepath.Join(dataDir, config.DirIdentity, secretFile)
	b, err := os.ReadFile(p)
	if err == nil {
		k, derr := hex.DecodeString(string(trimNL(b)))
		if derr != nil || len(k) != 32 {
			return nil, fmt.Errorf("%s is corrupt", p)
		}
		return &ServerSecret{key: k}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := config.WriteFileAtomic(p, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
		return nil, err
	}
	return &ServerSecret{key: k}, nil
}

func trimNL(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

func (s *ServerSecret) aead() (cipher.AEAD, error) {
	blk, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// Seal encrypts plaintext bound to aad (e.g. the user id).
func (s *ServerSecret) Seal(plaintext, aad []byte) ([]byte, error) {
	a, err := s.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, plaintext, aad), nil
}

// Open decrypts data produced by Seal with the same aad.
func (s *ServerSecret) Open(sealed, aad []byte) ([]byte, error) {
	a, err := s.aead()
	if err != nil {
		return nil, err
	}
	if len(sealed) < a.NonceSize() {
		return nil, errors.New("sealed data too short")
	}
	return a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], aad)
}

// MAC returns hex(HMAC-SHA256(key, data)).
func (s *ServerSecret) MAC(data string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}
