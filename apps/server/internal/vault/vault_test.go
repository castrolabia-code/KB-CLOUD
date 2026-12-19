package vault

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

const loginPW = "clave de inicio muy larga"

func setup(t *testing.T) (*Service, files.Actor, string, string) {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dataDir, "db", db.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	m := &storage.Manager{DB: d.DB, DataDir: dataDir, ServerID: "srv-test"}
	disk := t.TempDir()
	area, err := m.Register(ctx, "admin", "Disco", disk, "folder")
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPassword(loginPW, auth.Argon2Params{Memory: 8 * 1024, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32})
	if _, err := d.ExecContext(ctx, `INSERT INTO users(id, username, display_name, role, password_hash) VALUES ('u1','castro','Castro','standard',?),('u2','ana','Ana','admin',?)`, hash, hash); err != nil {
		t.Fatal(err)
	}
	fs := &files.Service{DB: d.DB, Storage: m}
	if _, err := d.ExecContext(ctx, `INSERT INTO file_grants(area_id,user_id,path,access,created_by) VALUES(?,?,?,?,?)`, area.ID, "u1", "", "write", "u2"); err != nil {
		t.Fatal(err)
	}
	return &Service{DB: d.DB, Files: fs}, files.Actor{ID: "u1", Role: "standard"}, area.ID, disk
}

func upload(t *testing.T, s *Service, a files.Actor, sess, name string, data []byte) string {
	t.Helper()
	ctx := context.Background()
	f, err := s.StartUpload(ctx, a, sess, name, int64(len(data)), "2024-05-01T10:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	const chunk = 3 * segSize
	for off := 0; off < len(data) || (len(data) == 0 && off == 0); off += chunk {
		if len(data) == 0 {
			break
		}
		end := min(off+chunk, len(data))
		if _, err := s.PutChunk(ctx, a, sess, f.ID, int64(off), int64(end-off), bytes.NewReader(data[off:end])); err != nil {
			t.Fatalf("chunk at %d: %v", off, err)
		}
	}
	if _, err := s.Complete(ctx, a, sess, f.ID); err != nil {
		t.Fatal(err)
	}
	return f.ID
}

func read(t *testing.T, s *Service, a files.Actor, sess, id string) ([]byte, error) {
	t.Helper()
	_, r, err := s.OpenFile(context.Background(), a, sess, id)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func TestVaultRoundTripAndTamper(t *testing.T) {
	s, a, area, disk := setup(t)
	ctx := context.Background()
	if _, err := s.Create(ctx, a, "sess", area, "", "otra frase secreta larga", false); !errors.Is(err, ErrNotConfirmed) {
		t.Fatalf("loss warning: %v", err)
	}
	if _, err := s.Create(ctx, a, "sess", area, "", loginPW, true); !errors.Is(err, ErrSameAsLogin) {
		t.Fatalf("login password accepted: %v", err)
	}
	if _, err := s.Create(ctx, a, "sess", area, "", "corta", true); err == nil {
		t.Fatal("weak passphrase accepted")
	}
	rec, err := s.Create(ctx, a, "sess", area, "", "otra frase secreta larga", true)
	if err != nil || len(rec) < 50 {
		t.Fatalf("create: %v %q", err, rec)
	}
	sizes := []int{0, 1, segSize - 1, segSize, segSize + 1, 5*segSize + 123}
	ids := map[int]string{}
	data := map[int][]byte{}
	for _, n := range sizes {
		b := make([]byte, n)
		_, _ = rand.Read(b)
		data[n] = b
		ids[n] = upload(t, s, a, "sess", "secreto-"+strings.Repeat("x", n%7)+".pdf", b)
	}
	for _, n := range sizes {
		got, err := read(t, s, a, "sess", ids[n])
		if err != nil || !bytes.Equal(got, data[n]) {
			t.Fatalf("size %d: %v (%d bytes)", n, err, len(got))
		}
	}
	// Nothing readable on disk: no names, no content.
	_ = filepath.Walk(disk, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			b, _ := os.ReadFile(p)
			if bytes.Contains([]byte(p), []byte("secreto")) || (len(data[segSize]) > 0 && bytes.Contains(b, data[segSize][:64])) {
				t.Fatalf("plaintext on disk: %s", p)
			}
		}
		return nil
	})
	// The vault folder is hidden from the file API.
	l, err := s.Files.List(ctx, a, area, "", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if strings.Contains(e.Name, "vault") {
			t.Fatalf("vault folder listed: %s", e.Name)
		}
	}
	// One flipped bit anywhere in the blob is detected.
	blob := filepath.Join(disk, storage.VaultDirName, "u1", ids[5*segSize+123]+".kbv")
	raw, _ := os.ReadFile(blob)
	for _, pos := range []int{2, hdrLen + 10, len(raw) - 3} {
		bad := append([]byte(nil), raw...)
		bad[pos] ^= 0x01
		_ = os.WriteFile(blob, bad, 0o600)
		if _, err := read(t, s, a, "sess", ids[5*segSize+123]); !errors.Is(err, ErrDamaged) {
			t.Fatalf("tamper at %d not detected: %v", pos, err)
		}
	}
	// Truncation is detected too (size check).
	_ = os.WriteFile(blob, raw[:len(raw)-segSize-tagSize], 0o600)
	if _, err := read(t, s, a, "sess", ids[5*segSize+123]); !errors.Is(err, ErrDamaged) {
		t.Fatalf("truncation: %v", err)
	}
	_ = os.WriteFile(blob, raw, 0o600)
	// Another session, or another user, cannot read while not opened there.
	if _, err := s.List(ctx, a, "otra-sesion"); !errors.Is(err, ErrLocked) {
		t.Fatalf("other session: %v", err)
	}
	if _, err := s.List(ctx, files.Actor{ID: "u2", Role: "admin"}, "sess"); !errors.Is(err, ErrLocked) {
		t.Fatalf("admin reached the vault: %v", err)
	}
	// Rename and delete.
	if f, err := s.Rename(ctx, a, "sess", ids[1], "nuevo.txt"); err != nil || f.Name != "nuevo.txt" {
		t.Fatalf("rename: %v", err)
	}
	if err := s.Delete(ctx, a, "sess", ids[0]); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, a, "sess"); len(l) != len(sizes)-1 {
		t.Fatalf("list after delete: %d", len(l))
	}
	// Idle timeout closes the vault.
	s.nowFn = func() time.Time { return time.Now().Add(IdleTimeout + time.Minute) }
	if _, err := s.List(ctx, a, "sess"); !errors.Is(err, ErrLocked) {
		t.Fatalf("idle: %v", err)
	}
	s.nowFn = nil
	// Wrong passphrases pause the vault.
	for i := 0; i < MaxFailures-1; i++ {
		if err := s.Open(ctx, a, "sess", "no es esta frase"); !errors.Is(err, ErrWrongSecret) {
			t.Fatalf("wrong %d: %v", i, err)
		}
	}
	var te *ThrottledError
	if err := s.Open(ctx, a, "sess", "no es esta frase"); !errors.As(err, &te) {
		t.Fatalf("pause: %v", err)
	}
	if err := s.Open(ctx, a, "sess", "otra frase secreta larga"); !errors.As(err, &te) {
		t.Fatalf("paused vault opened: %v", err)
	}
	_, _ = s.DB.Exec(`UPDATE vaults SET locked_until=NULL`)
	// Recovery: new passphrase, new recovery key, old passphrase stops working.
	rec2, err := s.Recover(ctx, a, "sess2", strings.ToLower(rec), "frase nueva despues de olvidar")
	if err != nil || rec2 == rec {
		t.Fatalf("recover: %v", err)
	}
	if got, err := read(t, s, a, "sess2", ids[segSize]); err != nil || !bytes.Equal(got, data[segSize]) {
		t.Fatalf("read after recovery: %v", err)
	}
	if err := s.Open(ctx, a, "sess3", "otra frase secreta larga"); !errors.Is(err, ErrWrongSecret) {
		t.Fatalf("old passphrase: %v", err)
	}
	if _, err := s.Recover(ctx, a, "sess3", rec, "otra frase nueva cualquiera"); !errors.Is(err, ErrWrongSecret) {
		t.Fatalf("old recovery key: %v", err)
	}
	if err := s.ChangePassphrase(ctx, a, "frase nueva despues de olvidar", "tercera frase bien larga"); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(ctx, a, "sess4", "tercera frase bien larga"); err != nil {
		t.Fatal(err)
	}
	// Chunk rules.
	f, _ := s.StartUpload(ctx, a, "sess4", "b.bin", 3*segSize, "")
	if _, err := s.PutChunk(ctx, a, "sess4", f.ID, 0, 100, bytes.NewReader(make([]byte, 100))); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unaligned chunk: %v", err)
	}
	var oe *files.OffsetError
	if _, err := s.PutChunk(ctx, a, "sess4", f.ID, segSize, segSize, bytes.NewReader(make([]byte, segSize))); !errors.As(err, &oe) {
		t.Fatalf("offset: %v", err)
	}
	if _, err := s.Complete(ctx, a, "sess4", f.ID); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("incomplete: %v", err)
	}
	// Usage counts the encrypted bytes to the owner.
	var used int64
	_ = s.DB.QueryRow(`SELECT COALESCE(SUM(size_bytes),0) FROM file_usage WHERE user_id='u1'`).Scan(&used)
	if used == 0 {
		t.Fatal("vault bytes not counted to the quota")
	}
}
