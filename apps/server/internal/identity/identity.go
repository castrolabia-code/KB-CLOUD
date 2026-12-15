// Package identity manages the server's cryptographic identity: a long-lived
// ECDSA P-256 key pair and a self-signed TLS certificate for it.
//
// Trust model (ADR-0004): clients do not rely on public CAs (a home server has
// no public DNS name). During pairing they pin the SHA-256 of the server's
// SubjectPublicKeyInfo. The certificate can be renewed with the same key
// without breaking paired clients; rotating the key requires re-pairing.
package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
)

const (
	keyFile  = "server.key"
	certFile = "server.crt"
	idFile   = "server-id"

	// CertValidity is the lifetime of generated certificates.
	CertValidity = 397 * 24 * time.Hour
	// RenewBefore triggers renewal when the certificate expires sooner.
	RenewBefore = 30 * 24 * time.Hour
)

// Identity is the loaded server identity.
type Identity struct {
	ServerID    string
	Key         *ecdsa.PrivateKey
	Cert        *x509.Certificate
	TLS         tls.Certificate
	Fingerprint string // SHA-256 of SPKI, lowercase hex
	dir         string
}

// Dir returns the identity directory inside a data dir.
func Dir(dataDir string) string { return filepath.Join(dataDir, config.DirIdentity) }

// SPKIFingerprint returns the SHA-256 hex digest of a certificate's public key info.
func SPKIFingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// FormatFingerprint groups a hex fingerprint for human comparison (AB12:CD34:…).
func FormatFingerprint(fp string) string {
	fp = strings.ToUpper(fp)
	var parts []string
	for i := 0; i < len(fp); i += 4 {
		j := min(i+4, len(fp))
		parts = append(parts, fp[i:j])
	}
	return strings.Join(parts, ":")
}

// LoadOrCreate loads the identity in dataDir, creating it on first use, and
// renews the certificate (same key) when it is close to expiry.
func LoadOrCreate(dataDir, serverName string) (*Identity, bool, error) {
	dir := Dir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	created := false
	key, err := loadKey(filepath.Join(dir, keyFile))
	if errors.Is(err, os.ErrNotExist) {
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, false, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return nil, false, err
		}
		if err := config.WriteFileAtomic(filepath.Join(dir, keyFile), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
			return nil, false, err
		}
		created = true
	} else if err != nil {
		return nil, false, err
	}

	serverID, err := loadOrCreateID(filepath.Join(dir, idFile))
	if err != nil {
		return nil, false, err
	}

	cert, err := loadCert(filepath.Join(dir, certFile))
	needNew := err != nil || time.Until(cert.NotAfter) < RenewBefore || !samePublicKey(cert, key)
	if needNew {
		cert, err = issue(key, serverName, serverID)
		if err != nil {
			return nil, false, err
		}
		if err := config.WriteFileAtomic(filepath.Join(dir, certFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0o644); err != nil {
			return nil, false, err
		}
	}
	id := &Identity{
		ServerID:    serverID,
		Key:         key,
		Cert:        cert,
		TLS:         tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key, Leaf: cert},
		Fingerprint: SPKIFingerprint(cert),
		dir:         dir,
	}
	return id, created, nil
}

func samePublicKey(c *x509.Certificate, k *ecdsa.PrivateKey) bool {
	pub, ok := c.PublicKey.(*ecdsa.PublicKey)
	return ok && pub.Equal(&k.PublicKey)
}

func loadKey(path string) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("%s: no PEM block", path)
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: not an ECDSA key", path)
	}
	return ek, nil
}

func loadCert(path string) (*x509.Certificate, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("%s: no PEM block", path)
	}
	return x509.ParseCertificate(blk.Bytes)
}

func loadOrCreateID(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		id := strings.TrimSpace(string(b))
		if len(id) == 36 {
			return id, nil
		}
		return "", fmt.Errorf("%s: malformed server id", path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var r [16]byte
	if _, err := rand.Read(r[:]); err != nil {
		return "", err
	}
	r[6] = (r[6] & 0x0f) | 0x40
	r[8] = (r[8] & 0x3f) | 0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", r[0:4], r[4:6], r[6:8], r[8:10], r[10:16])
	return id, config.WriteFileAtomic(path, []byte(id+"\n"), 0o600)
}

func issue(key *ecdsa.PrivateKey, serverName, serverID string) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "KB-CLOUD " + serverName, Organization: []string{"Castro Labs KB-CLOUD"}, SerialNumber: serverID},
		NotBefore:             now.Add(-1 * time.Hour),
		NotAfter:              now.Add(CertValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames(),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

func dnsNames() []string {
	names := []string{"localhost"}
	if h, err := os.Hostname(); err == nil && h != "" {
		h = strings.ToLower(h)
		names = append(names, h)
		if !strings.Contains(h, ".") {
			names = append(names, h+".local")
		}
	}
	return names
}

// Renew forces issuance of a new certificate with the same key.
func (id *Identity) Renew(serverName string) error {
	cert, err := issue(id.Key, serverName, id.ServerID)
	if err != nil {
		return err
	}
	if err := config.WriteFileAtomic(filepath.Join(id.dir, certFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0o644); err != nil {
		return err
	}
	id.Cert = cert
	id.TLS = tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: id.Key, Leaf: cert}
	return nil
}

// proofDomain separates identity proofs from any other use of the key.
const proofDomain = "KBCLOUD-PROOF-1"

// ProofMessage is what Prove signs: a fixed domain, the server id and the
// client's random nonce. The nonce prevents replaying an old proof.
func ProofMessage(serverID, nonce string) []byte {
	return []byte(proofDomain + "\n" + serverID + "\n" + nonce)
}

// Prove signs ProofMessage(serverID, nonce) with the server's identity key
// (ECDSA P-256, SHA-256, ASN.1 DER). It lets a client that reached the server
// through a proxy with its own certificate (e.g. a Cloudflare Tunnel domain)
// still confirm it is talking to the server whose key it pinned.
func (id *Identity) Prove(nonce string) ([]byte, error) {
	h := sha256.Sum256(ProofMessage(id.ServerID, nonce))
	return ecdsa.SignASN1(rand.Reader, id.Key, h[:])
}

// VerifyProof checks a proof against a DER SubjectPublicKeyInfo whose SHA-256
// must equal the pinned fingerprint (lowercase hex).
func VerifyProof(spkiDER []byte, pinned, serverID, nonce string, sig []byte) bool {
	sum := sha256.Sum256(spkiDER)
	if fmt.Sprintf("%x", sum[:]) != strings.ToLower(pinned) {
		return false
	}
	pub, err := x509.ParsePKIXPublicKey(spkiDER)
	if err != nil {
		return false
	}
	k, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return false
	}
	h := sha256.Sum256(ProofMessage(serverID, nonce))
	return ecdsa.VerifyASN1(k, h[:], sig)
}
