// Package config loads, validates and persists the server configuration.
//
// The configuration file lives in the data directory as config.json. It never
// contains secrets: private keys and credentials are stored in separate files
// with restricted permissions (see internal/identity) or in SQLite as hashes.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// FileName is the name of the configuration file inside the data directory.
const FileName = "config.json"

// CurrentSchema is the version of the configuration file format.
const CurrentSchema = 1

// Profile is a performance profile (spec §6.6).
type Profile string

const (
	ProfileEco         Profile = "eco"
	ProfileBalanced    Profile = "balanced"
	ProfilePerformance Profile = "performance"
	ProfileCustom      Profile = "custom"
)

// Limits are resource limits derived from the performance profile.
type Limits struct {
	MaxConcurrentTransfers int `json:"maxConcurrentTransfers"`
	MaxBackgroundWorkers   int `json:"maxBackgroundWorkers"`
	CacheSizeMB            int `json:"cacheSizeMB"`
	MaxRequestBodyMB       int `json:"maxRequestBodyMB"`
}

// Config is the persistent server configuration.
type Config struct {
	Schema     int    `json:"schema"`
	ServerName string `json:"serverName"`
	Language   string `json:"language"`

	// ListenAddress is the IP the HTTPS listener binds to. Empty means all
	// interfaces. Exposure to the Internet is never configured automatically.
	ListenAddress string `json:"listenAddress"`
	Port          int    `json:"port"`

	Profile Profile `json:"profile"`
	Limits  Limits  `json:"limits"`

	Log LogConfig `json:"log"`

	// Remote describes how the server is reached from outside the home
	// (ADR-0020/0021). Nothing here opens ports or changes the router.
	Remote RemoteConfig `json:"remote"`

	// Trash holds the trash policy (Phase 11, ADR-0027).
	Trash TrashConfig `json:"trash"`

	// Downloads configures the download centre (Phase 11, ADR-0032).
	Downloads DownloadsConfig `json:"downloads"`

	// Updates configures new-version notifications (Phase 14, ADR-0038).
	Updates UpdatesConfig `json:"updates"`

	// dataDir is not serialised: it is where the file was loaded from.
	dataDir string
}

// RemoteConfig holds the optional public HTTPS address of the server, served
// by a tunnel the user set up (e.g. Cloudflare Tunnel). Empty = none.
type RemoteConfig struct {
	PublicURL string       `json:"publicUrl,omitempty"`
	Direct    DirectConfig `json:"direct"`
}

// DirectConfig: direct connections from the Internet that the user's own
// router forwards to this PC, without any third party (ADR-0039). Off by
// default; while off, requests from Internet addresses are refused. Address
// is the public IP or host name of the house (no scheme); Port is the port
// opened on the router (0 = the server port).
type DirectConfig struct {
	Enabled bool   `json:"enabled"`
	Address string `json:"address,omitempty"`
	Port    int    `json:"port,omitempty"`
}

var hostRe = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// cgnat is the shared address space of carrier-grade NAT (RFC 6598).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Direct address problems, stable for the i18n of the panel.
var (
	ErrDirectAddress = errors.New("address must be a public IP address or a host name, without https:// or port")
	ErrDirectPrivate = errors.New("that address belongs to a home network, not to the Internet")
	ErrDirectCGNAT   = errors.New("that address is carrier-grade NAT (100.64.0.0/10): the Internet provider shares it, so the router cannot receive connections from outside")
)

// ValidateDirect checks the direct-connection settings.
func ValidateDirect(d DirectConfig) error {
	if d.Port < 0 || d.Port > 65535 {
		return fmt.Errorf("direct.port %d out of range", d.Port)
	}
	if d.Address == "" {
		if d.Enabled {
			return ErrDirectAddress
		}
		return nil
	}
	if ip, err := netip.ParseAddr(d.Address); err == nil {
		ip = ip.Unmap()
		switch {
		case cgnat.Contains(ip):
			return ErrDirectCGNAT
		case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast():
			return ErrDirectPrivate
		}
		return nil
	}
	if len(d.Address) > 253 || !hostRe.MatchString(d.Address) {
		return ErrDirectAddress
	}
	return nil
}

// TrashConfig: RetentionDays > 0 permanently deletes trash items older than
// that; 0 (the default) never deletes anything automatically.
type TrashConfig struct {
	RetentionDays int `json:"retentionDays"`
}

// DownloadsConfig: AllowPrivateNetworks lets the download centre reach
// addresses of the local network and VPN (10/8, 172.16/12, 192.168/16, fc00::/7,
// 100.64/10). Off by default (SSRF). Loopback, link-local and multicast stay
// blocked whatever this says.
type DownloadsConfig struct {
	AllowPrivateNetworks bool `json:"allowPrivateNetworks"`
}

// UpdatesConfig: Source is the https address of a signed update manifest
// (empty = none); TrustedKeys are Ed25519 public keys ("kbup1:…") added by the
// administrator besides the ones compiled into the build; AutoCheck checks the
// source once a day. Nothing is ever installed automatically.
type UpdatesConfig struct {
	Source      string   `json:"source,omitempty"`
	TrustedKeys []string `json:"trustedKeys,omitempty"`
	AutoCheck   bool     `json:"autoCheck"`
}

// MaxTrashRetentionDays bounds the policy (10 years).
const MaxTrashRetentionDays = 3650

// ValidatePublicURL accepts "" or an https URL with a host, an optional port
// and no path, query or credentials.
func ValidatePublicURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("publicUrl %q must look like https://nube.example.com", s)
	}
	return nil
}

// LogConfig controls the activity/diagnostic log.
type LogConfig struct {
	Level      string `json:"level"`
	MaxSizeMB  int    `json:"maxSizeMB"`
	MaxFiles   int    `json:"maxFiles"`
	RetainDays int    `json:"retainDays"`
}

// Supported UI/server languages (spec §3).
var SupportedLanguages = []string{"es", "en", "pt"}

// Default returns a configuration with safe defaults.
func Default() Config {
	c := Config{
		Schema:        CurrentSchema,
		ServerName:    defaultServerName(),
		Language:      "es",
		ListenAddress: "",
		Port:          8443,
		Profile:       ProfileBalanced,
		Log: LogConfig{
			Level:      "info",
			MaxSizeMB:  10,
			MaxFiles:   5,
			RetainDays: 90,
		},
	}
	c.Limits = LimitsFor(c.Profile)
	return c
}

func defaultServerName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "KB-CLOUD"
	}
	return h
}

// LimitsFor returns the resource limits associated with a profile. Values were
// chosen for the reference hardware (Celeron N4020, 4 GB RAM) and must be
// validated with real measurements (see docs/development/performance.md).
func LimitsFor(p Profile) Limits {
	switch p {
	case ProfileEco:
		return Limits{MaxConcurrentTransfers: 2, MaxBackgroundWorkers: 1, CacheSizeMB: 32, MaxRequestBodyMB: 16}
	case ProfilePerformance:
		return Limits{MaxConcurrentTransfers: 8, MaxBackgroundWorkers: 4, CacheSizeMB: 256, MaxRequestBodyMB: 64}
	default:
		return Limits{MaxConcurrentTransfers: 4, MaxBackgroundWorkers: 2, CacheSizeMB: 64, MaxRequestBodyMB: 32}
	}
}

// DataDir returns the directory the configuration belongs to.
func (c *Config) DataDir() string { return c.dataDir }

// Validate checks the configuration for invalid or unsafe values.
func (c *Config) Validate() error {
	var errs []error
	if c.Schema != CurrentSchema {
		errs = append(errs, fmt.Errorf("unsupported config schema %d (expected %d)", c.Schema, CurrentSchema))
	}
	name := strings.TrimSpace(c.ServerName)
	if name == "" || len([]rune(name)) > 64 {
		errs = append(errs, errors.New("serverName must be 1-64 characters"))
	}
	if !isSupportedLanguage(c.Language) {
		errs = append(errs, fmt.Errorf("language %q not supported", c.Language))
	}
	if c.ListenAddress != "" && net.ParseIP(c.ListenAddress) == nil {
		errs = append(errs, fmt.Errorf("listenAddress %q is not an IP address", c.ListenAddress))
	}
	if err := ValidateDirect(c.Remote.Direct); err != nil {
		return err
	}
	if err := ValidatePublicURL(c.Remote.PublicURL); err != nil {
		errs = append(errs, err)
	}
	if c.Trash.RetentionDays < 0 || c.Trash.RetentionDays > MaxTrashRetentionDays {
		errs = append(errs, fmt.Errorf("trash.retentionDays must be 0-%d", MaxTrashRetentionDays))
	}
	if len(c.Updates.Source) > 2048 || len(c.Updates.TrustedKeys) > 8 {
		errs = append(errs, errors.New("updates: source too long or more than 8 trusted keys"))
	}
	if c.Port < 1 || c.Port > 65535 {
		errs = append(errs, fmt.Errorf("port %d out of range", c.Port))
	}
	switch c.Profile {
	case ProfileEco, ProfileBalanced, ProfilePerformance, ProfileCustom:
	default:
		errs = append(errs, fmt.Errorf("unknown profile %q", c.Profile))
	}
	l := c.Limits
	if l.MaxConcurrentTransfers < 1 || l.MaxConcurrentTransfers > 256 {
		errs = append(errs, errors.New("limits.maxConcurrentTransfers must be 1-256"))
	}
	if l.MaxBackgroundWorkers < 1 || l.MaxBackgroundWorkers > 64 {
		errs = append(errs, errors.New("limits.maxBackgroundWorkers must be 1-64"))
	}
	if l.CacheSizeMB < 0 || l.CacheSizeMB > 65536 {
		errs = append(errs, errors.New("limits.cacheSizeMB must be 0-65536"))
	}
	if l.MaxRequestBodyMB < 1 || l.MaxRequestBodyMB > 1024 {
		errs = append(errs, errors.New("limits.maxRequestBodyMB must be 1-1024"))
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("log.level %q invalid", c.Log.Level))
	}
	if c.Log.MaxSizeMB < 1 || c.Log.MaxFiles < 1 || c.Log.RetainDays < 1 {
		errs = append(errs, errors.New("log.maxSizeMB, log.maxFiles and log.retainDays must be positive"))
	}
	return errors.Join(errs...)
}

func isSupportedLanguage(l string) bool {
	for _, s := range SupportedLanguages {
		if s == l {
			return true
		}
	}
	return false
}

// Path returns the configuration file path for a data directory.
func Path(dataDir string) string { return filepath.Join(dataDir, FileName) }

// ErrNotInitialized is returned by Load when no configuration exists yet.
var ErrNotInitialized = errors.New("server not initialized: configuration file not found")

// Load reads and validates the configuration in dataDir.
func Load(dataDir string) (*Config, error) {
	b, err := os.ReadFile(Path(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotInitialized
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	c := Default()
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if c.Profile != ProfileCustom {
		c.Limits = LimitsFor(c.Profile)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	c.dataDir = dataDir
	return &c, nil
}

// Save validates and atomically writes the configuration into dataDir.
func Save(dataDir string, c *Config) error {
	if err := c.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(Path(dataDir), append(b, '\n'), 0o600); err != nil {
		return err
	}
	c.dataDir = dataDir
	return nil
}

// WriteFileAtomic writes data to a temporary file in the same directory,
// flushes it to disk and renames it over path, so readers never observe a
// partially written file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := f.Write(data); err != nil {
		f.Close()
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return err
	}
	return nil
}
