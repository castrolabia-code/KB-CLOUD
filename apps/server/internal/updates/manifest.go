// Package updates implements new-version notifications (spec §21, ADR-0038).
//
// A release is described by a manifest signed with Ed25519. The server only
// trusts manifests signed by a key that was compiled into the build or added by
// the administrator; it never installs anything by itself: it tells the
// administrator and the clients that a version exists, can download and verify
// the packages, and serves them to the clients over the paired connection.
package updates

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Product is the only product name a manifest may carry.
const Product = "kb-cloud-valhalla"

// Format is the manifest format version this build understands.
const Format = 1

// Artifact kinds. Server installers are for administrators only.
const (
	KindServerInstaller = "server-installer"
	KindClientInstaller = "client-installer"
	KindAndroidAPK      = "android-apk"
)

// signContext separates these signatures from any other use of the key.
const signContext = "KBCLOUD-UPDATE-V1\n"

// KeyPrefix starts every public key in text form.
const KeyPrefix = "kbup1:"

// MaxManifestBytes caps the signed file.
const MaxManifestBytes = 1 << 20

// MaxArtifactBytes caps one package (installers are a few MB; the offline ones about 70 MB).
const MaxArtifactBytes = 512 << 20

var (
	ErrNoKeys       = errors.New("no trusted update key is configured")
	ErrBadSignature = errors.New("the manifest is not signed by a trusted key")
	ErrInvalid      = errors.New("the manifest is not valid")
)

// Artifact is one downloadable package of a release.
type Artifact struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	URL    string `json:"url"` // absolute https, or relative to the manifest's address
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest describes a release.
type Manifest struct {
	Format           int        `json:"format"`
	Product          string     `json:"product"`
	Version          string     `json:"version"`
	Released         time.Time  `json:"released"`
	Notes            string     `json:"notes"`
	Schema           int        `json:"schema"`           // database migration level of the server in this release
	MinClientVersion string     `json:"minClientVersion"` // oldest app version that works with this server
	Artifacts        []Artifact `json:"artifacts"`
}

// Signature is one signature over the payload.
type Signature struct {
	Key string `json:"key"`
	Sig string `json:"sig"`
}

// Envelope is the signed file (kbcloud-update.json).
type Envelope struct {
	Payload    string      `json:"payload"` // base64 of the manifest JSON
	Signatures []Signature `json:"signatures"`
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Validate checks the fields of a manifest.
func (m *Manifest) Validate() error {
	bad := func(f string, a ...any) error { return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(f, a...)) }
	switch {
	case m.Format != Format:
		return bad("format %d not supported", m.Format)
	case m.Product != Product:
		return bad("product %q", m.Product)
	case !ValidVersion(m.Version):
		return bad("version %q", m.Version)
	case m.MinClientVersion != "" && !ValidVersion(m.MinClientVersion):
		return bad("minClientVersion %q", m.MinClientVersion)
	case m.Schema < 0:
		return bad("schema")
	case len(m.Notes) > 64<<10:
		return bad("notes too long")
	case len(m.Artifacts) > 16:
		return bad("too many artifacts")
	}
	seen := map[string]bool{}
	for _, a := range m.Artifacts {
		switch a.Kind {
		case KindServerInstaller, KindClientInstaller, KindAndroidAPK:
		default:
			return bad("artifact kind %q", a.Kind)
		}
		if !nameRe.MatchString(a.Name) || strings.Contains(a.Name, "..") || seen[strings.ToLower(a.Name)] {
			return bad("artifact name %q", a.Name)
		}
		seen[strings.ToLower(a.Name)] = true
		if a.Size <= 0 || a.Size > MaxArtifactBytes {
			return bad("artifact %s size", a.Name)
		}
		if b, err := hex.DecodeString(a.SHA256); err != nil || len(b) != 32 || a.SHA256 != strings.ToLower(a.SHA256) {
			return bad("artifact %s sha256", a.Name)
		}
		if a.URL == "" || len(a.URL) > 2048 {
			return bad("artifact %s url", a.Name)
		}
	}
	return nil
}

// Find returns the artifact with that name.
func (m *Manifest) Find(name string) (Artifact, bool) {
	for _, a := range m.Artifacts {
		if a.Name == name {
			return a, true
		}
	}
	return Artifact{}, false
}

// ParseKey reads a public key in text form ("kbup1:" + base64url).
func ParseKey(s string) (ed25519.PublicKey, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, KeyPrefix) {
		return nil, errors.New("an update key starts with " + KeyPrefix)
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, KeyPrefix))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("the update key is not valid")
	}
	return ed25519.PublicKey(b), nil
}

// FormatKey writes a public key in text form.
func FormatKey(k ed25519.PublicKey) string {
	return KeyPrefix + base64.RawURLEncoding.EncodeToString(k)
}

// GenerateKey creates a new signing key.
func GenerateKey() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

// Sign builds the signed envelope of a manifest.
func Sign(m *Manifest, keys ...ed25519.PrivateKey) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, ErrNoKeys
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	env := Envelope{Payload: base64.StdEncoding.EncodeToString(payload)}
	for _, k := range keys {
		sig := ed25519.Sign(k, append([]byte(signContext), payload...))
		env.Signatures = append(env.Signatures, Signature{
			Key: FormatKey(k.Public().(ed25519.PublicKey)),
			Sig: base64.StdEncoding.EncodeToString(sig),
		})
	}
	return json.MarshalIndent(env, "", "  ")
}

// Verify checks the envelope against the trusted keys and returns the manifest
// and the key that signed it. Keys that fail to parse are ignored.
func Verify(raw []byte, trusted []string) (*Manifest, string, error) {
	var keys []ed25519.PublicKey
	var names []string
	for _, t := range trusted {
		if k, err := ParseKey(t); err == nil {
			keys, names = append(keys, k), append(names, FormatKey(k))
		}
	}
	if len(keys) == 0 {
		return nil, "", ErrNoKeys
	}
	if len(raw) > MaxManifestBytes {
		return nil, "", fmt.Errorf("%w: too large", ErrInvalid)
	}
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	payload, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil || len(payload) == 0 {
		return nil, "", fmt.Errorf("%w: payload", ErrInvalid)
	}
	signedBy := ""
	msg := append([]byte(signContext), payload...)
	for _, s := range env.Signatures {
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		if err != nil || len(sig) != ed25519.SignatureSize {
			continue
		}
		for i, k := range keys {
			if ed25519.Verify(k, msg, sig) {
				signedBy = names[i]
				break
			}
		}
		if signedBy != "" {
			break
		}
	}
	if signedBy == "" {
		return nil, "", ErrBadSignature
	}
	// Only the signed bytes are read from here on.
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(payload)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := m.Validate(); err != nil {
		return nil, "", err
	}
	return &m, signedBy, nil
}

var versionRe = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-([0-9A-Za-z.-]{1,32}))?$`)

// ValidVersion reports whether v is MAJOR.MINOR.PATCH with an optional pre-release.
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

// Compare orders two versions like semantic versioning: -1, 0 or 1. A version
// with a pre-release ("0.4.0-dev") comes before the release ("0.4.0").
// Invalid versions sort first.
func Compare(a, b string) int {
	ma, mb := versionRe.FindStringSubmatch(a), versionRe.FindStringSubmatch(b)
	switch {
	case ma == nil && mb == nil:
		return 0
	case ma == nil:
		return -1
	case mb == nil:
		return 1
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			return sign(x - y)
		}
	}
	pa, pb := ma[4], mb[4]
	switch {
	case pa == pb:
		return 0
	case pa == "":
		return 1
	case pb == "":
		return -1
	}
	fa, fb := strings.Split(pa, "."), strings.Split(pb, ".")
	for i := 0; i < len(fa) && i < len(fb); i++ {
		na, ea := strconv.Atoi(fa[i])
		nb, eb := strconv.Atoi(fb[i])
		switch {
		case ea == nil && eb == nil && na != nb:
			return sign(na - nb)
		case ea == nil && eb != nil:
			return -1
		case ea != nil && eb == nil:
			return 1
		case fa[i] != fb[i]:
			return strings.Compare(fa[i], fb[i])
		}
	}
	return sign(len(fa) - len(fb))
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
