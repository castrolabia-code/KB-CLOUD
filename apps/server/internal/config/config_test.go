package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	c := Default()
	c.ServerName = "Servidor Castro ñandú"
	c.Port = 9443
	if err := Save(dir, &c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.ServerName != c.ServerName || got.Port != 9443 || got.DataDir() != dir {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	fi, err := os.Stat(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	// On Windows permission bits are not meaningful (protection comes from the
	// data directory ACL applied by winsvc.SecureDataDir).
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("config file too permissive: %v", fi.Mode())
	}
}

func TestLoadMissing(t *testing.T) {
	_, err := Load(t.TempDir())
	if !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("expected ErrNotInitialized, got %v", err)
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"schema":1,"bogus":true}`), 0o600)
	if _, err := Load(dir); err == nil {
		t.Fatal("expected error for unknown field")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cases := map[string]func(*Config){
		"port":     func(c *Config) { c.Port = 70000 },
		"lang":     func(c *Config) { c.Language = "fr" },
		"listen":   func(c *Config) { c.ListenAddress = "example.com" },
		"name":     func(c *Config) { c.ServerName = "  " },
		"profile":  func(c *Config) { c.Profile = "turbo" },
		"loglevel": func(c *Config) { c.Log.Level = "trace" },
	}
	for name, mut := range cases {
		c := Default()
		mut(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestProfileLimitsApplied(t *testing.T) {
	dir := t.TempDir()
	c := Default()
	c.Profile = ProfileEco
	c.Limits = LimitsFor(ProfilePerformance) // stale limits must be replaced on load
	if err := Save(dir, &c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Limits != LimitsFor(ProfileEco) {
		t.Fatalf("eco limits not applied: %+v", got.Limits)
	}
}
