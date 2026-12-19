// Package backup makes independent copies of the server (ADR-0034): the
// metadata database (consistent VACUUM INTO copy), config.json, the server
// identity (only encrypted with the backup password) and the chosen storage
// areas, into a folder on another disk.
//
// Each backup is a complete, browsable folder tree ("snapshot"); files that did
// not change since the previous snapshot are hard links to it, so a new
// snapshot only costs what changed (incremental) while any snapshot can be
// restored, or opened with the Windows Explorer, on its own. A manifest keeps
// the size, modification time and SHA-256 of every file for verification.
// A snapshot is written as "<name>.partial" and renamed only when complete.
package backup

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
)

// Layout.
const (
	RepoDirName  = "KB-CLOUD-Backup" // created inside the destination folder
	repoMarker   = "kbcloud-backup.json"
	manifestName = "manifest.jsonl.gz"
	reportName   = "snapshot.json"
	partialExt   = ".partial"
	nameLayout   = "2006-01-02_150405"
	maxNotes     = 200
	// FormatVersion of the snapshot layout.
	FormatVersion = 1
)

var snapName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d{6}(-\d+)?$`)

// Errors.
var (
	ErrNoSpace      = errors.New("not enough free space at the backup destination")
	ErrDest         = errors.New("backup destination not usable")
	ErrForeignRepo  = errors.New("the destination holds backups of another server")
	ErrNoSnapshot   = errors.New("backup snapshot not found")
	ErrIncompatible = errors.New("the backup was made by a newer KB-CLOUD version")
)

// Source is one storage area to copy, stored under files/<Dir>.
type Source struct {
	AreaID string `json:"areaId"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Dir    string `json:"dir"`
}

// Options describe one snapshot.
type Options struct {
	Dest            string // folder chosen by the administrator (must exist)
	ServerID        string
	ServerName      string
	Version         string // KB-CLOUD version that writes the snapshot
	Schema          int    // database schema version
	DBBackup        func(ctx context.Context, dest string) error
	ConfigPath      string
	IdentityDir     string
	Lock            *Lock // nil: the identity's private parts are not included
	Sources         []Source
	IncludeVersions bool
	IncludeTrash    bool
	Keep            int
	Progress        func(Progress)
	now             func() time.Time
}

// Progress of a running snapshot.
type Progress struct {
	Phase      string `json:"phase"` // database, scan, copy, verify, retention
	Files      int64  `json:"files"`
	TotalFiles int64  `json:"totalFiles"`
	Bytes      int64  `json:"bytes"`
	TotalBytes int64  `json:"totalBytes"`
}

// Report is the summary of a snapshot, kept as snapshot.json inside it.
type Report struct {
	Format      int      `json:"format"`
	Name        string   `json:"name"`
	ServerID    string   `json:"serverId"`
	ServerName  string   `json:"serverName"`
	Version     string   `json:"version"`
	Schema      int      `json:"schema"`
	StartedAt   string   `json:"startedAt"`
	FinishedAt  string   `json:"finishedAt"`
	Identity    string   `json:"identity"` // "encrypted" or "public-only"
	Sources     []Source `json:"sources"`
	Files       int64    `json:"files"`
	Bytes       int64    `json:"bytes"`
	CopiedFiles int64    `json:"copiedFiles"`
	CopiedBytes int64    `json:"copiedBytes"`
	LinkedFiles int64    `json:"linkedFiles"`
	Skipped     int64    `json:"skipped"`
	Notes       []string `json:"notes"` // skipped files and warnings (capped)
	Removed     []string `json:"removed,omitempty"`
	FreeBytes   *uint64  `json:"freeBytes"`
}

func (r *Report) note(format string, args ...any) {
	if len(r.Notes) < maxNotes {
		r.Notes = append(r.Notes, fmt.Sprintf(format, args...))
	}
}

type entry struct {
	P string `json:"p"` // slash path inside the snapshot (files/<dir>/...)
	S int64  `json:"s"`
	M int64  `json:"m"` // modification time, Unix nanoseconds
	H string `json:"h"` // SHA-256, hex
}

// RepoPath is where the snapshots of a server live inside dest.
func RepoPath(dest, serverID string) string {
	id := serverID
	if len(id) > 8 {
		id = id[:8]
	}
	return filepath.Join(dest, RepoDirName, "server-"+id)
}

type marker struct {
	Product    string `json:"product"`
	ServerID   string `json:"serverId"`
	ServerName string `json:"serverName"`
	CreatedAt  string `json:"createdAt"`
}

// CheckDest validates a backup destination: an existing, absolute, writable
// folder that is not a system location and does not overlap a storage area or
// the server data directory (a copy inside an area would be visible to its
// users and copy itself).
func CheckDest(dest, dataDir string, areaPaths []string) error {
	if !filepath.IsAbs(dest) {
		return fmt.Errorf("%w: the path must be absolute", ErrDest)
	}
	dest = filepath.Clean(dest)
	if storage.IsProtected(dest) {
		return fmt.Errorf("%w: protected system location", ErrDest)
	}
	fi, err := os.Lstat(dest)
	if err != nil || !fi.IsDir() || storage.IsLinkLike(fi) {
		return fmt.Errorf("%w: the folder does not exist", ErrDest)
	}
	if dataDir != "" {
		if dd, err := filepath.Abs(dataDir); err == nil && storage.Overlaps(dest, dd) {
			return fmt.Errorf("%w: it overlaps the server data folder", ErrDest)
		}
	}
	for _, p := range areaPaths {
		if storage.Overlaps(dest, p) {
			return fmt.Errorf("%w: it overlaps a storage area", ErrDest)
		}
	}
	probe := filepath.Join(dest, ".kbcloud-write-test-"+storage.NewUUID()[:8])
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("%w: the server cannot write there: %v", ErrNotWritable, err)
	}
	f.Close()
	_ = os.Remove(probe)
	return nil
}

// ErrNotWritable is wrapped by CheckDest when the service account cannot write.
var ErrNotWritable = errors.New("backup destination not writable")

func openRepo(o *Options) (string, error) {
	repo := RepoPath(o.Dest, o.ServerID)
	if err := os.MkdirAll(repo, 0o700); err != nil {
		return "", fmt.Errorf("%w: %v", ErrDest, err)
	}
	mp := filepath.Join(repo, repoMarker)
	if b, err := os.ReadFile(mp); err == nil {
		var m marker
		if json.Unmarshal(b, &m) != nil || m.ServerID != o.ServerID {
			return "", ErrForeignRepo
		}
	} else {
		b, _ := json.MarshalIndent(marker{Product: "KB-CLOUD", ServerID: o.ServerID, ServerName: o.ServerName, CreatedAt: o.now().UTC().Format(time.RFC3339)}, "", "  ")
		if err := os.WriteFile(mp, append(b, '\n'), 0o600); err != nil {
			return "", fmt.Errorf("%w: %v", ErrDest, err)
		}
	}
	return repo, nil
}

// Snapshots lists the complete snapshots of a repository, oldest first.
func Snapshots(repo string) ([]Report, error) {
	ents, err := os.ReadDir(repo)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Report
	for _, e := range ents {
		if !e.IsDir() || !snapName.MatchString(e.Name()) {
			continue
		}
		r, err := ReadReport(filepath.Join(repo, e.Name()))
		if err != nil {
			continue // not complete or not ours
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ReadReport reads the snapshot.json of a snapshot folder.
func ReadReport(dir string) (*Report, error) {
	b, err := os.ReadFile(filepath.Join(dir, reportName))
	if err != nil {
		return nil, ErrNoSnapshot
	}
	var r Report
	if err := json.Unmarshal(b, &r); err != nil || r.Format == 0 {
		return nil, ErrNoSnapshot
	}
	if r.Format > FormatVersion {
		return nil, ErrIncompatible
	}
	return &r, nil
}

func readManifest(dir string) (map[string]entry, error) {
	f, err := os.Open(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	m := map[string]entry{}
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.P != "" {
			m[e.P] = e
		}
	}
	return m, sc.Err()
}

// skipTop reports whether a top-level entry of an area stays out of a backup.
func skipTop(name string, o *Options) bool {
	switch name {
	case storage.UploadsDirName:
		return true // unfinished uploads
	case storage.TrashDirName:
		return !o.IncludeTrash
	case storage.VersionsDirName:
		return !o.IncludeVersions
	}
	return false
}

type planned struct {
	src  int
	rel  string // slash path inside the area
	size int64
	mod  time.Time
}

// destination-side failures stop the whole snapshot; source-side ones skip a file.
type destError struct{ err error }

func (e destError) Error() string { return e.err.Error() }
func (e destError) Unwrap() error { return e.err }

func isNoSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || strings.Contains(strings.ToLower(fmt.Sprint(err)), "not enough space")
}

// Snapshot writes one complete snapshot and applies the retention.
func Snapshot(ctx context.Context, o Options) (*Report, error) {
	if o.now == nil {
		o.now = time.Now
	}
	if o.Keep < 1 {
		o.Keep = 1
	}
	progress := func(p Progress) {
		if o.Progress != nil {
			o.Progress(p)
		}
	}
	if fi, err := os.Stat(o.Dest); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%w: the folder is missing (disk disconnected?)", ErrDest)
	}
	repo, err := openRepo(&o)
	if err != nil {
		return nil, err
	}
	// Leftovers of an interrupted snapshot are ours and incomplete.
	if ents, err := os.ReadDir(repo); err == nil {
		for _, e := range ents {
			if n := e.Name(); e.IsDir() && strings.HasSuffix(n, partialExt) && snapName.MatchString(strings.TrimSuffix(n, partialExt)) {
				_ = os.RemoveAll(filepath.Join(repo, n))
			}
		}
	}
	snaps, err := Snapshots(repo)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDest, err)
	}
	var prevDir string
	prev := map[string]entry{}
	if len(snaps) > 0 {
		prevDir = filepath.Join(repo, snaps[len(snaps)-1].Name)
		if m, err := readManifest(prevDir); err == nil {
			prev = m
		}
	}

	start := o.now()
	name := start.Format(nameLayout)
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(repo, name)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		name = start.Format(nameLayout) + fmt.Sprintf("-%d", i)
	}
	work := filepath.Join(repo, name+partialExt)
	rep := &Report{Format: FormatVersion, Name: name, ServerID: o.ServerID, ServerName: o.ServerName, Version: o.Version,
		Schema: o.Schema, StartedAt: start.UTC().Format(time.RFC3339), Sources: o.Sources, Identity: "public-only"}
	fail := func(err error) (*Report, error) {
		_ = os.RemoveAll(work)
		if isNoSpace(err) {
			return rep, fmt.Errorf("%w: %v", ErrNoSpace, err)
		}
		return rep, err
	}
	if err := os.MkdirAll(filepath.Join(work, "server"), 0o700); err != nil {
		return fail(fmt.Errorf("%w: %v", ErrDest, err))
	}

	// 1. Server state.
	progress(Progress{Phase: "database"})
	if err := o.DBBackup(ctx, filepath.Join(work, "server", "kbcloud.db")); err != nil {
		return fail(fmt.Errorf("database copy: %w", err))
	}
	if o.ConfigPath != "" {
		if err := copyPlain(o.ConfigPath, filepath.Join(work, "server", "config.json")); err != nil {
			return fail(fmt.Errorf("config copy: %w", err))
		}
	}
	if err := writeIdentity(&o, filepath.Join(work, "server"), rep); err != nil {
		return fail(err)
	}

	// 2. Scan the areas.
	progress(Progress{Phase: "scan"})
	var plan []planned
	var need int64
	roots := make([]*os.Root, len(o.Sources))
	defer func() {
		for _, r := range roots {
			if r != nil {
				r.Close()
			}
		}
	}()
	for i, s := range o.Sources {
		r, err := os.OpenRoot(s.Path)
		if err != nil {
			rep.note("%s: the area is not available (%v); it was not copied", s.Name, err)
			rep.Skipped++
			continue
		}
		roots[i] = r
		err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				rep.note("%s/%s: %v", s.Name, p, err)
				rep.Skipped++
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if p == "." {
				return nil
			}
			if !strings.Contains(p, "/") && skipTop(d.Name(), &o) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
				rep.note("%s/%s: link or special file, not copied", s.Name, p)
				rep.Skipped++
				return nil
			}
			if d.IsDir() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				rep.note("%s/%s: %v", s.Name, p, err)
				rep.Skipped++
				return nil
			}
			plan = append(plan, planned{src: i, rel: p, size: fi.Size(), mod: fi.ModTime()})
			if pe, ok := prev[path.Join("files", s.Dir, p)]; !ok || pe.S != fi.Size() || pe.M != fi.ModTime().UnixNano() {
				need += fi.Size()
			}
			return nil
		})
		if err != nil {
			return fail(err)
		}
	}
	var total int64
	for _, p := range plan {
		total += p.size
	}
	if d, err := system.ReadDisk(work); err == nil {
		margin := uint64(need/50) + 64<<20 // 2 % + 64 MiB for metadata and the manifest
		if uint64(need)+margin > d.FreeBytes {
			return fail(fmt.Errorf("%w: %d bytes needed, %d free", ErrNoSpace, uint64(need)+margin, d.FreeBytes))
		}
	}

	// 3. Copy or link.
	mf, err := os.OpenFile(filepath.Join(work, manifestName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fail(fmt.Errorf("%w: %v", ErrDest, err))
	}
	gz := gzip.NewWriter(mf)
	enc := json.NewEncoder(gz)
	canLink := prevDir != ""
	pr := Progress{Phase: "copy", TotalFiles: int64(len(plan)), TotalBytes: total}
	lastReport := time.Time{}
	for _, p := range plan {
		if err := ctx.Err(); err != nil {
			gz.Close()
			mf.Close()
			return fail(err)
		}
		s := o.Sources[p.src]
		sp := path.Join("files", s.Dir, p.rel)
		dst := filepath.Join(work, filepath.FromSlash(sp))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			gz.Close()
			mf.Close()
			return fail(fmt.Errorf("%w: %v", ErrDest, err))
		}
		e := entry{P: sp, S: p.size, M: p.mod.UnixNano()}
		linked := false
		if pe, ok := prev[sp]; ok && canLink && pe.S == p.size && pe.M == e.M && pe.H != "" {
			if err := os.Link(filepath.Join(prevDir, filepath.FromSlash(sp)), dst); err == nil {
				e.H, linked = pe.H, true
				rep.LinkedFiles++
			} else if !errors.Is(err, fs.ErrNotExist) {
				// The file system has no hard links (exFAT, FAT32): copy everything.
				canLink = false
				rep.note("the destination does not support hard links: unchanged files are copied again (more space)")
			}
		}
		if !linked {
			h, n, err := copyFile(roots[p.src], p.rel, dst, p.mod)
			if err != nil {
				var de destError
				if errors.As(err, &de) {
					gz.Close()
					mf.Close()
					return fail(de.err)
				}
				rep.note("%s/%s: %v", s.Name, p.rel, err)
				rep.Skipped++
				continue
			}
			if n != p.size {
				rep.note("%s/%s: changed while it was being copied; the copy has %d bytes", s.Name, p.rel, n)
				e.S = n
			}
			e.H = h
			rep.CopiedFiles++
			rep.CopiedBytes += n
		}
		if err := enc.Encode(e); err != nil {
			gz.Close()
			mf.Close()
			return fail(fmt.Errorf("%w: %v", ErrDest, err))
		}
		rep.Files++
		rep.Bytes += e.S
		pr.Files, pr.Bytes = rep.Files, rep.Bytes
		if time.Since(lastReport) > 500*time.Millisecond {
			progress(pr)
			lastReport = time.Now()
		}
	}
	if err := gz.Close(); err != nil {
		mf.Close()
		return fail(fmt.Errorf("%w: %v", ErrDest, err))
	}
	if err := mf.Sync(); err != nil {
		mf.Close()
		return fail(fmt.Errorf("%w: %v", ErrDest, err))
	}
	mf.Close()

	// 4. Publish.
	rep.FinishedAt = o.now().UTC().Format(time.RFC3339)
	if d, err := system.ReadDisk(work); err == nil {
		rep.FreeBytes = &d.FreeBytes
	}
	if err := writeJSON(filepath.Join(work, reportName), rep); err != nil {
		return fail(fmt.Errorf("%w: %v", ErrDest, err))
	}
	if err := os.Rename(work, filepath.Join(repo, name)); err != nil {
		return fail(fmt.Errorf("%w: %v", ErrDest, err))
	}

	// 5. Retention: drop the oldest complete snapshots beyond Keep.
	progress(Progress{Phase: "retention"})
	if all, err := Snapshots(repo); err == nil && len(all) > o.Keep {
		for _, old := range all[:len(all)-o.Keep] {
			if old.Name == name || !snapName.MatchString(old.Name) {
				continue
			}
			if err := os.RemoveAll(filepath.Join(repo, old.Name)); err != nil {
				rep.note("old backup %s could not be removed: %v", old.Name, err)
				continue
			}
			rep.Removed = append(rep.Removed, old.Name)
		}
	}
	return rep, nil
}

func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func copyPlain(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}

// identity files: the private ones only go in encrypted.
var (
	identityPublic  = []string{"server-id", "server.crt"}
	identityPrivate = []string{"server.key", "secrets.key"}
)

func writeIdentity(o *Options, serverDir string, rep *Report) error {
	if o.IdentityDir == "" {
		return nil
	}
	if o.Lock == nil {
		pd := filepath.Join(serverDir, "identity-public")
		if err := os.MkdirAll(pd, 0o700); err != nil {
			return err
		}
		for _, n := range identityPublic {
			if err := copyPlain(filepath.Join(o.IdentityDir, n), filepath.Join(pd, n)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("identity copy: %w", err)
			}
		}
		return nil
	}
	files := map[string][]byte{}
	for _, n := range append(append([]string{}, identityPublic...), identityPrivate...) {
		b, err := os.ReadFile(filepath.Join(o.IdentityDir, n))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("identity read: %w", err)
		}
		files[n] = b
	}
	sealed, err := sealIdentity(*o.Lock, files)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(serverDir, identityFn), sealed, 0o600); err != nil {
		return err
	}
	rep.Identity = "encrypted"
	return nil
}

// copyFile copies one area file through its os.Root, hashing it on the way,
// syncs it and keeps its modification time.
func copyFile(root *os.Root, rel, dst string, mod time.Time) (string, int64, error) {
	in, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, destError{err}
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var n int64
	for {
		k, rerr := in.Read(buf)
		if k > 0 {
			h.Write(buf[:k])
			if _, werr := out.Write(buf[:k]); werr != nil {
				out.Close()
				_ = os.Remove(dst)
				return "", 0, destError{werr}
			}
			n += int64(k)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			_ = os.Remove(dst)
			return "", 0, rerr
		}
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return "", 0, destError{err}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return "", 0, destError{err}
	}
	_ = os.Chtimes(dst, mod, mod)
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// VerifyResult is the outcome of re-reading a snapshot.
type VerifyResult struct {
	Snapshot string   `json:"snapshot"`
	Files    int64    `json:"files"`
	Bytes    int64    `json:"bytes"`
	Damaged  int64    `json:"damaged"`
	Missing  int64    `json:"missing"`
	Database string   `json:"database"` // "ok" or the problem
	Notes    []string `json:"notes"`
}

// OK reports whether everything matched.
func (v *VerifyResult) OK() bool { return v.Damaged == 0 && v.Missing == 0 && v.Database == "ok" }

// Verify re-reads every file of a snapshot against its manifest and checks
// the database copy.
func Verify(ctx context.Context, dir string, checkDB func(ctx context.Context, path string) error, progress func(Progress)) (*VerifyResult, error) {
	rep, err := ReadReport(dir)
	if err != nil {
		return nil, err
	}
	m, err := readManifest(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: manifest unreadable: %v", ErrNoSnapshot, err)
	}
	res := &VerifyResult{Snapshot: rep.Name, Database: "ok"}
	if err := checkDB(ctx, filepath.Join(dir, "server", "kbcloud.db")); err != nil {
		res.Database = err.Error()
	}
	keys := make([]string, 0, len(m))
	var total int64
	for k, e := range m {
		keys = append(keys, k)
		total += e.S
	}
	sort.Strings(keys)
	pr := Progress{Phase: "verify", TotalFiles: int64(len(keys)), TotalBytes: total}
	last := time.Time{}
	buf := make([]byte, 1<<20)
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e := m[k]
		f, err := os.Open(filepath.Join(dir, filepath.FromSlash(k)))
		if err != nil {
			res.Missing++
			if len(res.Notes) < maxNotes {
				res.Notes = append(res.Notes, "missing: "+k)
			}
			continue
		}
		h := sha256.New()
		n, err := io.CopyBuffer(h, f, buf)
		f.Close()
		if err != nil || n != e.S || hex.EncodeToString(h.Sum(nil)) != e.H {
			res.Damaged++
			if len(res.Notes) < maxNotes {
				res.Notes = append(res.Notes, "damaged: "+k)
			}
		}
		res.Files++
		res.Bytes += n
		pr.Files, pr.Bytes = res.Files, res.Bytes
		if progress != nil && time.Since(last) > 500*time.Millisecond {
			progress(pr)
			last = time.Now()
		}
	}
	return res, nil
}

// SnapshotDir returns the folder of a named snapshot in a repository.
func SnapshotDir(repo, name string) (string, error) {
	if !snapName.MatchString(name) {
		return "", ErrNoSnapshot
	}
	d := filepath.Join(repo, name)
	if _, err := ReadReport(d); err != nil {
		return "", err
	}
	return d, nil
}
