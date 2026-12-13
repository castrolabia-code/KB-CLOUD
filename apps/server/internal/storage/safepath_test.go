package storage

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	good := []string{"a.txt", "Nube Castro", "año 2026", "日本語.pdf", "emoji 😀.png", ".hidden", "CONSOLE.txt", "x..y"}
	for _, n := range good {
		if err := ValidateName(n); err != nil {
			t.Errorf("%q rejected: %v", n, err)
		}
	}
	bad := []string{"", ".", "..", "a/b", `a\b`, "a:b", "file.", "file ", " lead", "CON", "con.txt", "Lpt1.log", "COM¹", "a\x00b", "a\nb", "a*b", "a?b", "a|b", strings.Repeat("x", 256)}
	for _, n := range bad {
		if err := ValidateName(n); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestCleanRelativeTraversal(t *testing.T) {
	for _, p := range []string{"../x", "a/../../x", `..\x`, `a\..\..\windows`, "a/./b", "//server/share", "C:/Windows", "a:stream"} {
		if _, err := CleanRelative(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
	parts, err := CleanRelative(`/docs\sub/ñ.txt`)
	if err != nil || len(parts) != 3 || parts[2] != "ñ.txt" {
		t.Fatalf("got %v %v", parts, err)
	}
	if parts, err := CleanRelative("/"); err != nil || parts != nil {
		t.Fatalf("root: %v %v", parts, err)
	}
}

func TestResolveRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows; covered by junction test on real hardware")
	}
	root := t.TempDir()
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o600)
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(root, "link/secret.txt"); !errors.Is(err, ErrLinkNotAllowed) {
		t.Fatalf("expected ErrLinkNotAllowed, got %v", err)
	}
	os.Mkdir(filepath.Join(root, "real"), 0o700)
	got, err := Resolve(root, "real/new/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "real", "new", "file.txt"); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestOverlaps(t *testing.T) {
	sep := string(filepath.Separator)
	a := filepath.Join(sep+"data", "a")
	if !Overlaps(a, filepath.Join(a, "b")) || !Overlaps(a, a) {
		t.Fatal("expected overlap")
	}
	if Overlaps(a, filepath.Join(sep+"data", "ab")) {
		t.Fatal("prefix without separator must not overlap")
	}
}
