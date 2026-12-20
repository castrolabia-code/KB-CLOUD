package updates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Settings are the administrator's choices (config.json "updates").
type Settings struct {
	Source      string   // https address of kbcloud-update.json; empty = no automatic checks
	TrustedKeys []string // keys added by the administrator
	AutoCheck   bool     // check the source once a day
}

// Service keeps the latest verified manifest and the downloaded packages under
// <data>/updates. It never runs an installer.
type Service struct {
	DataDir     string
	Version     string   // installed server version
	Schema      int      // installed database migration level
	BuiltinKeys []string // keys compiled into this build
	Settings    func() Settings
	Client      func() *http.Client // fetches manifests and packages (SSRF-guarded in production)
	Log         *slog.Logger
	Notify      func(typ string, v any)

	mu          sync.Mutex
	loaded      bool
	st          state
	downloading bool
	progress    int64
}

// state is persisted in <data>/updates/state.json.
type state struct {
	Raw       json.RawMessage `json:"raw,omitempty"` // the verified envelope, as received
	Source    string          `json:"source,omitempty"`
	CheckedAt *time.Time      `json:"checkedAt,omitempty"`
	LastError string          `json:"lastError,omitempty"`
	SignedBy  string          `json:"signedBy,omitempty"`
}

// Status is what the panel shows.
type Status struct {
	Installed   string     `json:"installed"`
	Schema      int        `json:"schema"`
	Available   *Manifest  `json:"available"`
	Newer       bool       `json:"newer"`
	Migrates    bool       `json:"migrates"` // the new version changes the database
	SignedBy    *string    `json:"signedBy"`
	CheckedAt   *time.Time `json:"checkedAt"`
	LastError   *string    `json:"lastError"`
	Downloaded  []string   `json:"downloaded"`
	Downloading bool       `json:"downloading"`
	Progress    int64      `json:"progress"`
}

// Error codes kept in state (the panel translates them).
const (
	ProblemNoKeys    = "no_keys"
	ProblemSignature = "bad_signature"
	ProblemInvalid   = "invalid"
	ProblemFetch     = "fetch_failed"
	ProblemDownload  = "download_failed"
)

// ErrNoSource means there is no address to check.
var ErrNoSource = errors.New("no update source is configured")

// ErrNotAvailable means the package is not (yet) downloaded and verified.
var ErrNotAvailable = errors.New("package not available on this server")

func (s *Service) dir() string { return filepath.Join(s.DataDir, "updates") }

// TrustedKeys returns the compiled-in keys plus the administrator's.
func (s *Service) TrustedKeys() []string {
	keys := append([]string{}, s.BuiltinKeys...)
	if s.Settings != nil {
		keys = append(keys, s.Settings().TrustedKeys...)
	}
	return keys
}

func (s *Service) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	b, err := os.ReadFile(filepath.Join(s.dir(), "state.json"))
	if err != nil {
		return
	}
	var st state
	if json.Unmarshal(b, &st) == nil {
		s.st = st
	}
}

func (s *Service) save() error {
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir(), "state.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir(), "state.json"))
}

// manifest re-verifies the stored envelope with the keys trusted now, so a
// key the administrator removed stops counting at once.
func (s *Service) manifest() (*Manifest, string) {
	if len(s.st.Raw) == 0 {
		return nil, ""
	}
	m, by, err := Verify(s.st.Raw, s.TrustedKeys())
	if err != nil {
		return nil, ""
	}
	return m, by
}

// Manifest returns the stored manifest if it still verifies.
func (s *Service) Manifest() *Manifest {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	m, _ := s.manifest()
	return m
}

// Status reports the installed and available versions.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	st := Status{Installed: s.Version, Schema: s.Schema, CheckedAt: s.st.CheckedAt, Downloading: s.downloading, Progress: s.progress, Downloaded: []string{}}
	if s.st.LastError != "" {
		e := s.st.LastError
		st.LastError = &e
	}
	if m, by := s.manifest(); m != nil {
		st.Available, st.SignedBy = m, &by
		st.Newer = Compare(m.Version, s.Version) > 0
		st.Migrates = st.Newer && m.Schema > s.Schema
		for _, a := range m.Artifacts {
			if s.verifiedFile(m, a) != "" {
				st.Downloaded = append(st.Downloaded, a.Name)
			}
		}
	}
	return st
}

func problemOf(err error) string {
	switch {
	case errors.Is(err, ErrNoKeys):
		return ProblemNoKeys
	case errors.Is(err, ErrBadSignature):
		return ProblemSignature
	case errors.Is(err, ErrInvalid):
		return ProblemInvalid
	}
	return ProblemFetch
}

// Check fetches the manifest from the configured source and keeps it if it verifies.
func (s *Service) Check(ctx context.Context) (Status, error) {
	src := ""
	if s.Settings != nil {
		src = strings.TrimSpace(s.Settings().Source)
	}
	if src == "" {
		return s.Status(), ErrNoSource
	}
	var err error
	if len(s.TrustedKeys()) == 0 {
		err = s.record(nil, src, ErrNoKeys)
	} else if raw, ferr := s.fetchManifest(ctx, src); ferr != nil {
		err = s.record(nil, src, ferr)
	} else {
		err = s.record(raw, src, nil)
	}
	return s.Status(), err
}

// Import keeps a manifest file given by the administrator (no Internet needed
// to learn about a version; relative package addresses then cannot be downloaded).
func (s *Service) Import(raw []byte) (Status, error) {
	if len(s.TrustedKeys()) == 0 {
		return s.Status(), ErrNoKeys
	}
	err := s.record(raw, "", nil)
	return s.Status(), err
}

func (s *Service) record(raw []byte, src string, fetchErr error) error {
	err := fetchErr
	var by string
	var m *Manifest
	if err == nil {
		m, by, err = Verify(raw, s.TrustedKeys())
	}
	now := time.Now().UTC()
	s.mu.Lock()
	s.load()
	s.st.CheckedAt = &now
	if err != nil {
		s.st.LastError = problemOf(err)
	} else {
		s.st.Raw, s.st.Source, s.st.SignedBy, s.st.LastError = append(json.RawMessage{}, raw...), src, by, ""
	}
	serr := s.save()
	newer := m != nil && Compare(m.Version, s.Version) > 0
	s.mu.Unlock()
	if err != nil {
		s.log().Warn("update check failed", "err", err)
		return err
	}
	if serr != nil {
		return serr
	}
	s.log().Info("update manifest verified", "version", m.Version, "newer", newer, "signedBy", by)
	if newer && s.Notify != nil {
		s.Notify("update.available", map[string]any{"version": m.Version})
	}
	return nil
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) client() *http.Client {
	if s.Client != nil {
		return s.Client()
	}
	return http.DefaultClient
}

// CheckSource validates an update source address: https only, no credentials.
func CheckSource(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("the update source must be an https address without credentials")
	}
	return nil
}

func (s *Service) fetchManifest(ctx context.Context, src string) ([]byte, error) {
	if err := CheckSource(src); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "kbcloud-server/"+s.Version)
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update source answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxManifestBytes {
		return nil, fmt.Errorf("%w: too large", ErrInvalid)
	}
	return b, nil
}

// resolve turns an artifact address into an absolute https URL.
func (s *Service) resolve(a Artifact) (string, error) {
	u, err := url.Parse(a.URL)
	if err != nil {
		return "", err
	}
	if !u.IsAbs() {
		if s.st.Source == "" {
			return "", errors.New("relative package address and no update source")
		}
		base, err := url.Parse(s.st.Source)
		if err != nil {
			return "", err
		}
		u = base.ResolveReference(u)
	}
	if u.Scheme != "https" || u.User != nil {
		return "", errors.New("packages are downloaded over https only")
	}
	return u.String(), nil
}

// versionDir is where the packages of a version are kept.
func (s *Service) versionDir(m *Manifest) string { return filepath.Join(s.dir(), "v"+m.Version) }

// verifiedFile returns the path of a downloaded package whose size matches
// (the hash was checked before the file got its final name), or "".
func (s *Service) verifiedFile(m *Manifest, a Artifact) string {
	p := filepath.Join(s.versionDir(m), a.Name)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != a.Size {
		return ""
	}
	return p
}

// Open returns a downloaded, verified package of the current manifest.
func (s *Service) Open(name string) (*os.File, Artifact, *Manifest, error) {
	s.mu.Lock()
	s.load()
	m, _ := s.manifest()
	s.mu.Unlock()
	if m == nil {
		return nil, Artifact{}, nil, ErrNotAvailable
	}
	a, ok := m.Find(name)
	if !ok {
		return nil, Artifact{}, nil, ErrNotAvailable
	}
	p := s.verifiedFile(m, a)
	if p == "" {
		return nil, Artifact{}, nil, ErrNotAvailable
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, Artifact{}, nil, ErrNotAvailable
	}
	return f, a, m, nil
}

// ErrBusy means a download is already running.
var ErrBusy = errors.New("a download is already running")

// StartDownload checks that a download can start and marks it running; the
// caller then runs Download in the background.
func (s *Service) StartDownload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if s.downloading {
		return ErrBusy
	}
	if m, _ := s.manifest(); m == nil {
		return ErrNotAvailable
	}
	s.downloading, s.progress = true, 0
	return nil
}

// Download fetches every package of the manifest that is not on disk yet and
// verifies its size and SHA-256; packages of older versions are removed after.
// StartDownload must have succeeded.
func (s *Service) Download(ctx context.Context) error {
	s.mu.Lock()
	m, _ := s.manifest()
	type job struct {
		a   Artifact
		url string
	}
	var jobs []job
	var resolveErr error
	if m != nil {
		for _, a := range m.Artifacts {
			if s.verifiedFile(m, a) != "" {
				continue
			}
			u, err := s.resolve(a)
			if err != nil {
				resolveErr = err
				continue
			}
			jobs = append(jobs, job{a, u})
		}
	}
	s.mu.Unlock()

	err := resolveErr
	if m == nil {
		err = ErrNotAvailable
	}
	for _, j := range jobs {
		if e := s.fetchArtifact(ctx, m, j.a, j.url); e != nil {
			err = e
			s.log().Warn("update package download failed", "name", j.a.Name, "err", e)
		}
	}
	if m != nil && err == nil {
		s.removeOtherVersions(m)
	}

	s.mu.Lock()
	s.downloading = false
	if err != nil {
		s.st.LastError = ProblemDownload
	} else if s.st.LastError == ProblemDownload {
		s.st.LastError = ""
	}
	_ = s.save()
	s.mu.Unlock()
	if s.Notify != nil {
		s.Notify("update.downloaded", map[string]any{"ok": err == nil})
	}
	return err
}

func (s *Service) fetchArtifact(ctx context.Context, m *Manifest, a Artifact, src string) error {
	dir := s.versionDir(m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	final := filepath.Join(dir, a.Name)
	tmp := final + ".partial"
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "kbcloud-server/"+s.Version)
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("package %s: %s", a.Name, resp.Status)
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, progressWriter{s}), io.LimitReader(resp.Body, a.Size+1))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case n != a.Size:
		err = fmt.Errorf("package %s: %d bytes, expected %d", a.Name, n, a.Size)
	case hex.EncodeToString(h.Sum(nil)) != a.SHA256:
		err = fmt.Errorf("package %s: SHA-256 does not match the signed manifest", a.Name)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, final)
}

type progressWriter struct{ s *Service }

func (p progressWriter) Write(b []byte) (int, error) {
	p.s.mu.Lock()
	p.s.progress += int64(len(b))
	p.s.mu.Unlock()
	return len(b), nil
}

// removeOtherVersions deletes package folders of other versions (only files
// this service downloaded live there).
func (s *Service) removeOtherVersions(m *Manifest) {
	entries, err := os.ReadDir(s.dir())
	if err != nil {
		return
	}
	keep := filepath.Base(s.versionDir(m))
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "v") && e.Name() != keep {
			_ = os.RemoveAll(filepath.Join(s.dir(), e.Name()))
		}
	}
}

// Run checks the source once a day while AutoCheck is on.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if set := s.Settings(); set.AutoCheck && set.Source != "" {
			_, _ = s.Check(ctx)
		}
		t.Reset(24 * time.Hour)
	}
}
