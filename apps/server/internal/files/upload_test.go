package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (f *fixture) chunk(a Actor, id string, off int64, b []byte) (*Upload, error) {
	return f.svc.PutChunk(f.ctx, a, id, off, int64(len(b)), bytes.NewReader(b))
}

func partExists(base, id string) bool {
	_, err := os.Stat(filepath.Join(base, storage.UploadsDirName, id+".part"))
	return err == nil
}

func TestUploadChunksResumeAndComplete(t *testing.T) {
	f := setup(t)
	data := bytes.Repeat([]byte("0123456789"), 3000) // 30 000 bytes
	u, err := f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "video.bin", Size: int64(len(data)), SHA256: sum(data), Modified: "2024-05-01T10:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.chunk(f.admin, u.ID, 0, data[:10000]); err != nil {
		t.Fatal(err)
	}
	// Retry of the same chunk (response lost): accepted, nothing written twice.
	if got, err := f.chunk(f.admin, u.ID, 0, data[:10000]); err != nil || got.Received != 10000 {
		t.Fatalf("resend: %v %+v", err, got)
	}
	// A gap is refused with the expected offset.
	var oe *OffsetError
	if _, err := f.chunk(f.admin, u.ID, 15000, data[15000:20000]); !errors.As(err, &oe) || oe.Expected != 10000 {
		t.Fatalf("want OffsetError{10000}, got %v", err)
	}
	if _, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, ""); !errors.Is(err, ErrUploadIncomplete) {
		t.Fatalf("want incomplete, got %v", err)
	}
	// "Server restart": a fresh service recovers from the database.
	f.svc = &Service{DB: f.svc.DB, Storage: f.svc.Storage}
	f.svc.RecoverUploads(f.ctx)
	if _, err := f.chunk(f.admin, u.ID, 10000, data[10000:]); err != nil {
		t.Fatal(err)
	}
	// Chunk past the declared size.
	if _, err := f.chunk(f.admin, u.ID, int64(len(data)), []byte("x")); !errors.Is(err, ErrSizeExceeded) {
		t.Fatalf("want ErrSizeExceeded, got %v", err)
	}
	r, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.SHA256 != sum(data) || r.Entry.Name != "video.bin" || r.Entry.Size == nil || *r.Entry.Size != int64(len(data)) {
		t.Fatalf("result %+v", r)
	}
	if f.read(f.pathA, "video.bin") != string(data) {
		t.Fatal("content differs")
	}
	fi, _ := os.Stat(filepath.Join(f.pathA, "video.bin"))
	if !fi.ModTime().Equal(time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("mtime %v", fi.ModTime())
	}
	if partExists(f.pathA, u.ID) {
		t.Fatal("part left behind")
	}
	if _, err := f.svc.GetUpload(f.ctx, f.admin, u.ID); !errors.Is(err, ErrUploadNotFound) {
		t.Fatal("session must be gone")
	}
	if got := f.used(f.admin.ID); got != int64(len(data)) {
		t.Fatalf("used = %d", got)
	}
	// The uploads folder never shows in listings.
	l, err := f.svc.List(f.ctx, f.admin, f.areaA.ID, "", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if e.Name == storage.UploadsDirName {
			t.Fatal("uploads dir listed")
		}
	}
}

func TestUploadHashMismatchDiscards(t *testing.T) {
	f := setup(t)
	u, err := f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "a.txt", Size: 5, SHA256: sum([]byte("other"))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.chunk(f.admin, u.ID, 0, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, ""); !errors.Is(err, ErrHashMismatch) {
		t.Fatalf("want mismatch, got %v", err)
	}
	if exists(f.pathA, "a.txt") || partExists(f.pathA, u.ID) {
		t.Fatal("corrupt data must not be published or kept")
	}
}

func TestUploadConflicts(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "doc.txt", "old")
	up := func(pol string) *Upload {
		u, err := f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "doc.txt", Size: 3, OnConflict: pol})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.chunk(f.admin, u.ID, 0, []byte("new")); err != nil {
			t.Fatal(err)
		}
		return u
	}
	u := up("fail")
	if _, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, ""); !errors.Is(err, ErrExists) {
		t.Fatalf("want ErrExists, got %v", err)
	}
	// The session survives so the client can choose; then keep both.
	r, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, "rename")
	if err != nil || r.Entry.Name != "doc (2).txt" {
		t.Fatalf("rename: %v %+v", err, r)
	}
	// Replace: the old file goes to the trash, not away.
	u = up("replace")
	if _, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if f.read(f.pathA, "doc.txt") != "new" {
		t.Fatal("not replaced")
	}
	tr, err := f.svc.ListTrash(f.ctx, f.admin, f.areaA.ID)
	if err != nil || len(tr) != 1 || tr[0].OriginalPath != "doc.txt" {
		t.Fatalf("old file must be in trash: %v %+v", err, tr)
	}
	// Never replace a folder.
	if err := os.Mkdir(filepath.Join(f.pathA, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	u, err = f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "dir", Size: 0, OnConflict: "replace"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, ""); !errors.Is(err, ErrIsDirectory) {
		t.Fatalf("want ErrIsDirectory, got %v", err)
	}
}

func TestUploadPermissionsAndQuota(t *testing.T) {
	f := setup(t)
	if _, err := f.svc.CreateUpload(f.ctx, f.user, NewUpload{AreaID: f.areaA.ID, Name: "x", Size: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no grant: %v", err)
	}
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateUpload(f.ctx, f.user, NewUpload{AreaID: f.areaA.ID, Name: storage.UploadsDirName, Size: 1}); err == nil {
		t.Fatal("reserved name accepted")
	}
	if _, err := f.svc.DB.Exec(`UPDATE users SET quota_bytes=1000 WHERE id=?`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateUpload(f.ctx, f.user, NewUpload{AreaID: f.areaA.ID, Name: "big", Size: 1001}); !errors.Is(err, ErrUserQuota) {
		t.Fatalf("want ErrUserQuota, got %v", err)
	}
	u, err := f.svc.CreateUpload(f.ctx, f.user, NewUpload{AreaID: f.areaA.ID, Name: "ok", Size: 600})
	if err != nil {
		t.Fatal(err)
	}
	// The open session's reservation counts: a second 600 does not fit.
	if _, err := f.svc.CreateUpload(f.ctx, f.user, NewUpload{AreaID: f.areaA.ID, Name: "ok2", Size: 600}); !errors.Is(err, ErrUserQuota) {
		t.Fatalf("reservation not counted: %v", err)
	}
	if _, err := f.chunk(f.user, u.ID, 0, make([]byte, 200)); err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 200 {
		t.Fatalf("received bytes count as used: %d", got)
	}
	// Other users cannot see or write into it; an admin may cancel it.
	if _, err := f.chunk(f.admin, u.ID, 200, make([]byte, 10)); !errors.Is(err, ErrUploadNotFound) {
		t.Fatalf("admin must not write into another user's upload: %v", err)
	}
	if err := f.svc.AbortUpload(f.ctx, f.admin, u.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 0 || partExists(f.pathA, u.ID) {
		t.Fatalf("abort must free everything: used %d", got)
	}
	if _, err := f.svc.CreateUpload(f.ctx, f.user, NewUpload{AreaID: f.areaA.ID, Name: "ok2", Size: 1000}); err != nil {
		t.Fatalf("space must be free again: %v", err)
	}
}

func TestUploadRecoveryAndExpiry(t *testing.T) {
	f := setup(t)
	u, err := f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "r.bin", Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.chunk(f.admin, u.ID, 0, []byte("abcd")); err != nil {
		t.Fatal(err)
	}
	// Crash after writing bytes the database never confirmed.
	p := filepath.Join(f.pathA, storage.UploadsDirName, u.ID+".part")
	fh, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	fh.WriteString("garbage")
	fh.Close()
	f.svc = &Service{DB: f.svc.DB, Storage: f.svc.Storage}
	f.svc.RecoverUploads(f.ctx)
	if b, _ := os.ReadFile(p); string(b) != "abcd" {
		t.Fatalf("tail not truncated: %q", b)
	}
	if _, err := f.chunk(f.admin, u.ID, 4, []byte("efghij")); err != nil {
		t.Fatal(err)
	}
	r, err := f.svc.CompleteUpload(f.ctx, f.admin, u.ID, "")
	if err != nil || r.SHA256 != sum([]byte("abcdefghij")) {
		t.Fatalf("%v %+v", err, r)
	}

	// Lost partial file: the session restarts from zero instead of publishing holes.
	u, _ = f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "l.bin", Size: 4})
	f.chunk(f.admin, u.ID, 0, []byte("ab"))
	os.Remove(filepath.Join(f.pathA, storage.UploadsDirName, u.ID+".part"))
	f.svc.RecoverUploads(f.ctx)
	if g, _ := f.svc.GetUpload(f.ctx, f.admin, u.ID); g == nil || g.Received != 0 {
		t.Fatalf("want restart from 0, got %+v", g)
	}

	// Expiry: idle sessions and stray parts are removed.
	if _, err := f.svc.DB.Exec(`UPDATE uploads SET updated_at='2000-01-01T00:00:00.000Z'`); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(f.pathA, storage.UploadsDirName, "stray.part")
	os.WriteFile(stray, []byte("x"), 0o644)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(stray, old, old)
	f.svc.ExpireUploads(f.ctx)
	if _, err := f.svc.GetUpload(f.ctx, f.admin, u.ID); !errors.Is(err, ErrUploadNotFound) {
		t.Fatal("expired session kept")
	}
	if _, err := os.Stat(stray); err == nil || partExists(f.pathA, u.ID) {
		t.Fatal("stray part kept")
	}
	if !strings.Contains(f.read(f.pathA, "r.bin"), "abcd") {
		t.Fatal("published file touched by expiry")
	}
}

// Cancelling sends DELETE while the aborted chunk may still hold the session:
// the abort waits for it instead of failing with "busy" and keeping the part.
func TestUploadAbortWaitsForChunkInProgress(t *testing.T) {
	f := setup(t)
	u, err := f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "c.bin", Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.chunk(f.admin, u.ID, 0, []byte("12345")); err != nil {
		t.Fatal(err)
	}
	rt := f.svc.rt(u.ID)
	rt.mu.Lock()
	go func() { time.Sleep(200 * time.Millisecond); rt.mu.Unlock() }()
	if err := f.svc.AbortUpload(f.ctx, f.admin, u.ID); err != nil {
		t.Fatalf("abort during chunk: %v", err)
	}
	if _, err := f.svc.GetUpload(f.ctx, f.admin, u.ID); !errors.Is(err, ErrUploadNotFound) {
		t.Fatalf("session must be gone: %v", err)
	}

	old := abortWait
	abortWait = 100 * time.Millisecond
	defer func() { abortWait = old }()
	u, _ = f.svc.CreateUpload(f.ctx, f.admin, NewUpload{AreaID: f.areaA.ID, Name: "d.bin", Size: 10})
	rt = f.svc.rt(u.ID)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if err := f.svc.AbortUpload(f.ctx, f.admin, u.ID); !errors.Is(err, ErrUploadBusy) {
		t.Fatalf("a chunk that never ends must still report busy: %v", err)
	}
}
