package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/argon2"
)

// The server identity (TLS key, certificate, server ID and the secret that
// seals TOTP secrets) is only written into a backup encrypted. Scheduled
// backups run unattended, so the password cannot be asked each time and must
// not be stored: the plan keeps an X25519 *public* key whose private half is
// Argon2id(password, salt). Each backup seals the identity to that public key
// with an ephemeral key (ECIES: X25519 + SHA-256 + AES-256-GCM); only the
// password opens it again at restore time.
const (
	lockKDF    = "argon2id;m=65536;t=3;p=1"
	kdfMem     = 64 * 1024
	kdfTime    = 3
	kdfPar     = 1
	sealMagic  = "KBX1"
	sealLabel  = "KB-CLOUD backup identity v1"
	saltLen    = 16
	identityFn = "identity.kbx"
)

// ErrWrongPassword means the backup password does not open the identity.
var ErrWrongPassword = errors.New("wrong backup password or damaged identity file")

// Lock is the public part of a backup password, kept in the plan.
type Lock struct {
	KDF    string `json:"kdf"`
	Salt   []byte `json:"salt"`
	Public []byte `json:"public"`
}

func privateKey(password string, l Lock) (*ecdh.PrivateKey, error) {
	if l.KDF != lockKDF || len(l.Salt) != saltLen {
		return nil, fmt.Errorf("unknown backup key derivation %q", l.KDF)
	}
	seed := argon2.IDKey([]byte(password), l.Salt, kdfTime, kdfMem, kdfPar, 32)
	return ecdh.X25519().NewPrivateKey(seed)
}

// NewLock derives the public key of a new backup password.
func NewLock(password string) (Lock, error) {
	l := Lock{KDF: lockKDF, Salt: make([]byte, saltLen)}
	if _, err := rand.Read(l.Salt); err != nil {
		return Lock{}, err
	}
	k, err := privateKey(password, l)
	if err != nil {
		return Lock{}, err
	}
	l.Public = k.PublicKey().Bytes()
	return l, nil
}

// CheckPassword reports whether password belongs to the lock.
func (l Lock) CheckPassword(password string) bool {
	k, err := privateKey(password, l)
	return err == nil && string(k.PublicKey().Bytes()) == string(l.Public)
}

func sealKey(shared, eph, pub []byte) []byte {
	h := sha256.New()
	h.Write([]byte(sealLabel))
	h.Write(shared)
	h.Write(eph)
	h.Write(pub)
	return h.Sum(nil)
}

func aead(key []byte) cipher.AEAD {
	b, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // key is always 32 bytes
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		panic(err)
	}
	return g
}

// sealedFile is the JSON content of identity.kbx.
type sealedFile struct {
	Format int    `json:"format"`
	Lock   Lock   `json:"lock"`
	Data   []byte `json:"data"` // "KBX1" ‖ ephemeral public key ‖ nonce ‖ AES-GCM(files)
}

func sealIdentity(l Lock, files map[string][]byte) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(l.Public)
	if err != nil {
		return nil, err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(pub)
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	g := aead(sealKey(shared, eph.PublicKey().Bytes(), l.Public))
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte(sealMagic), eph.PublicKey().Bytes()...)
	out = append(out, nonce...)
	out = g.Seal(out, nonce, plain, []byte(sealMagic))
	return json.MarshalIndent(sealedFile{Format: 1, Lock: l, Data: out}, "", "  ")
}

func openIdentity(raw []byte, password string) (map[string][]byte, error) {
	var sf sealedFile
	if err := json.Unmarshal(raw, &sf); err != nil || sf.Format != 1 {
		return nil, ErrWrongPassword
	}
	k, err := privateKey(password, sf.Lock)
	if err != nil {
		return nil, ErrWrongPassword
	}
	d := sf.Data
	if len(d) < len(sealMagic)+32+12+16 || string(d[:4]) != sealMagic {
		return nil, ErrWrongPassword
	}
	ephRaw, nonce, ct := d[4:36], d[36:48], d[48:]
	eph, err := ecdh.X25519().NewPublicKey(ephRaw)
	if err != nil {
		return nil, ErrWrongPassword
	}
	shared, err := k.ECDH(eph)
	if err != nil {
		return nil, ErrWrongPassword
	}
	plain, err := aead(sealKey(shared, ephRaw, k.PublicKey().Bytes())).Open(nil, nonce, ct, []byte(sealMagic))
	if err != nil {
		return nil, ErrWrongPassword
	}
	var files map[string][]byte
	if err := json.Unmarshal(plain, &files); err != nil {
		return nil, ErrWrongPassword
	}
	return files, nil
}
