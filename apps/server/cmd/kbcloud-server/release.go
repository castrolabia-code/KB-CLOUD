package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/updates"
)

const pemType = "KBCLOUD UPDATE PRIVATE KEY"

// cmdRelease signs update manifests (ADR-0038). The private key never goes
// into the repository: keygen refuses to write inside a Git working tree.
func cmdRelease(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: release keygen --out FILE | release sign --key FILE --version V [--notes FILE] [--min-client V] [--schema N] [--base-url URL] --out FILE PACKAGE... | release verify --trust KEY FILE")
	}
	switch args[0] {
	case "keygen":
		return releaseKeygen(args[1:])
	case "sign":
		return releaseSign(args[1:])
	case "verify":
		return releaseVerify(args[1:])
	}
	return fmt.Errorf("unknown release action %q", args[0])
}

func insideGitTree(p string) bool {
	d, err := filepath.Abs(filepath.Dir(p))
	if err != nil {
		return true
	}
	for {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}

func releaseKeygen(args []string) error {
	fs := flag.NewFlagSet("release keygen", flag.ContinueOnError)
	out := fs.String("out", "", "file for the PRIVATE key (outside any Git repository; keep a copy offline)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("--out is required")
	}
	if insideGitTree(*out) {
		return errors.New("refusing to write a private key inside a Git working tree; choose a folder outside the repository")
	}
	pub, priv, err := updates.GenerateKey()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("%w (an existing key is never overwritten)", err)
	}
	err = pem.Encode(f, &pem.Block{Type: pemType, Bytes: priv.Seed()})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(*out)
		return err
	}
	fmt.Println("Private key written to", *out, "- keep it secret and backed up; whoever has it can sign updates.")
	fmt.Println("Public key (add it under Updates in the panel, or build with KBCLOUD_UPDATE_KEYS):")
	fmt.Println(updates.FormatKey(pub))
	return nil
}

func readPrivateKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil || blk.Type != pemType || len(blk.Bytes) != ed25519.SeedSize {
		return nil, errors.New("not a KB-CLOUD update private key")
	}
	return ed25519.NewKeyFromSeed(blk.Bytes), nil
}

func kindOf(name string) (string, error) {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".apk"):
		return updates.KindAndroidAPK, nil
	case strings.HasSuffix(n, ".exe") && strings.Contains(n, "server-setup"):
		return updates.KindServerInstaller, nil
	case strings.HasSuffix(n, ".exe") && strings.Contains(n, "setup"):
		return updates.KindClientInstaller, nil
	}
	return "", fmt.Errorf("%s: cannot tell the package kind (expected *Server-Setup*.exe, *Setup*.exe or *.apk)", name)
}

func releaseSign(args []string) error {
	fs := flag.NewFlagSet("release sign", flag.ContinueOnError)
	key := fs.String("key", "", "private key file from 'release keygen'")
	version := fs.String("version", "", "version of the release (MAJOR.MINOR.PATCH[-pre])")
	notesFile := fs.String("notes", "", "text file with the release notes")
	minClient := fs.String("min-client", buildinfo.MinClientVersion, "oldest app version that works with this server")
	schema := fs.Int("schema", db.LatestVersion(), "database migration level of the server in this release")
	baseURL := fs.String("base-url", "", "https folder the packages are published in (default: next to the manifest)")
	out := fs.String("out", "kbcloud-update.json", "signed manifest to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *key == "" || *version == "" || fs.NArg() == 0 {
		return errors.New("--key, --version and at least one package are required")
	}
	priv, err := readPrivateKey(*key)
	if err != nil {
		return err
	}
	notes := ""
	if *notesFile != "" {
		b, err := os.ReadFile(*notesFile)
		if err != nil {
			return err
		}
		notes = strings.TrimSpace(string(b))
	}
	if *baseURL != "" {
		if err := updates.CheckSource(*baseURL); err != nil {
			return err
		}
		*baseURL = strings.TrimSuffix(*baseURL, "/") + "/"
	}
	m := &updates.Manifest{Format: updates.Format, Product: updates.Product, Version: *version, Released: time.Now().UTC().Truncate(time.Second),
		Notes: notes, Schema: *schema, MinClientVersion: *minClient}
	for _, p := range fs.Args() {
		name := filepath.Base(p)
		kind, err := kindOf(name)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		m.Artifacts = append(m.Artifacts, updates.Artifact{Kind: kind, Name: name, URL: *baseURL + name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))})
	}
	raw, err := updates.Sign(m, priv)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("Signed manifest for %s written to %s (%d packages), key %s\n", *version, *out, len(m.Artifacts), updates.FormatKey(priv.Public().(ed25519.PublicKey)))
	return nil
}

func releaseVerify(args []string) error {
	fs := flag.NewFlagSet("release verify", flag.ContinueOnError)
	trust := fs.String("trust", buildinfo.UpdateKeys, "trusted public key(s), comma-separated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("give the manifest file")
	}
	raw, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	m, by, err := updates.Verify(raw, strings.Split(*trust, ","))
	if err != nil {
		return err
	}
	fmt.Printf("Valid: %s %s, signed by %s\n", m.Product, m.Version, by)
	dir := filepath.Dir(fs.Arg(0))
	bad := false
	for _, a := range m.Artifacts {
		status := "not next to the manifest"
		if f, err := os.Open(filepath.Join(dir, a.Name)); err == nil {
			h := sha256.New()
			n, _ := io.Copy(h, f)
			f.Close()
			status = "OK"
			if n != a.Size || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
				status, bad = "DIFFERENT - do not install", true
			}
		}
		fmt.Printf("  %-18s %s  %s\n", a.Kind, a.Name, status)
	}
	if bad {
		return errors.New("a package does not match the signed manifest")
	}
	return nil
}
