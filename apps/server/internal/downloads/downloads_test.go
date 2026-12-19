package downloads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

type fx struct {
	s     *Service
	admin files.Actor
	area  string
	disk  string
}

func setup(t *testing.T, allowLoopback bool) *fx {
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
	_ = os.Mkdir(filepath.Join(disk, "Bajadas"), 0o755)
	area, err := m.Register(ctx, "admin", "Disco", disk, "folder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO users(id, username, display_name, role, password_hash) VALUES ('u-admin','admin','admin','admin','x')`); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: d.DB, Files: &files.Service{DB: d.DB, Storage: m}, DataDir: dataDir, retryBase: 50 * time.Millisecond}
	if allowLoopback {
		s.allowAddr = func(ip netip.Addr) bool { return ip.IsLoopback() }
	}
	ctxRun, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.Run(ctxRun); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	return &fx{s: s, admin: files.Actor{ID: "u-admin", Role: "admin"}, area: area.ID, disk: disk}
}

func (f *fx) wait(t *testing.T, id string, states ...string) *Download {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		d, err := f.s.Get(context.Background(), f.admin, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range states {
			if d.State == st {
				return d
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	d, _ := f.s.Get(context.Background(), f.admin, id)
	t.Fatalf("download %s stayed %s (error %v %v)", id, d.State, deref(d.Error), deref(d.ErrorDetail))
	return nil
}

func TestBlocksInternalDestinations(t *testing.T) {
	f := setup(t, false)
	ctx := context.Background()
	for _, u := range []string{"ftp://example.com/a", "file:///etc/passwd", "http://user:pw@example.com/", "http://127.0.0.1/", "http://[::1]/",
		"http://169.254.169.254/latest/meta-data", "http://192.168.1.1/", "http://localhost:8443/", "http://10.0.0.1/", "http://100.100.1.1/", "javascript:alert(1)"} {
		if _, err := f.s.Create(ctx, f.admin, New{URL: u, AreaID: f.area, Path: "Bajadas"}); err == nil {
			t.Fatalf("accepted %s", u)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("secreto")) }))
	defer srv.Close()
	if !allowedAddr(netip.MustParseAddr("8.8.8.8"), false) || allowedAddr(netip.MustParseAddr("::ffff:127.0.0.1"), false) ||
		allowedAddr(netip.MustParseAddr("192.168.1.10"), false) || !allowedAddr(netip.MustParseAddr("192.168.1.10"), true) ||
		allowedAddr(netip.MustParseAddr("169.254.169.254"), true) || allowedAddr(netip.MustParseAddr("fe80::1"), true) {
		t.Fatal("address policy")
	}
	// Redirect to an internal address is refused at connect time.
	s := &Service{}
	c := s.newClient()
	_, err := c.Get(srv.URL)
	if _, ok := blockedIn(err); !ok {
		t.Fatalf("loopback dial not blocked: %v", err)
	}
}

func TestDownloadResumeHashAndNames(t *testing.T) {
	f := setup(t, true)
	ctx := context.Background()
	data := []byte(strings.Repeat("kb-cloud valhalla ", 600_000)) // ~10.8 MB: several chunks
	sum := sha256.Sum256(data)
	var cut atomic.Bool
	cut.Store(true)
	var ranges atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archivo.iso":
			if r.Header.Get("Range") != "" {
				ranges.Add(1)
			}
			if cut.Load() && r.Header.Get("Range") == "" { // first attempt: drop the connection after 6 MB
				w.Header().Set("Content-Length", "10800000")
				w.Header().Set("ETag", `"v1"`)
				_, _ = w.Write(data[:6<<20])
				cut.Store(false)
				panic(http.ErrAbortHandler)
			}
			w.Header().Set("ETag", `"v1"`)
			http.ServeContent(w, r, "archivo.iso", time.Unix(1700000000, 0), strings.NewReader(string(data)))
		case "/sinlargo":
			w.Header().Set("Content-Disposition", `attachment; filename="../informe:final.pdf"`)
			w.(http.Flusher).Flush() // chunked: no length
			_, _ = w.Write([]byte("pdf"))
		case "/redir":
			http.Redirect(w, r, "/archivo.iso", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	d, err := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/archivo.iso", AreaID: f.area, Path: "Bajadas", SHA256: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	got := f.wait(t, d.ID, "done", "failed")
	if got.State != "done" || deref(got.ResultName) != "archivo.iso" || ranges.Load() == 0 || got.Attempts != 1 {
		t.Fatalf("download: %+v ranges=%d", got, ranges.Load())
	}
	if b, _ := os.ReadFile(filepath.Join(f.disk, "Bajadas", "archivo.iso")); len(b) != len(data) {
		t.Fatalf("size %d", len(b))
	}
	// Same file again: kept apart, never replaced. Wrong hash: refused.
	d2, _ := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/redir", AreaID: f.area, Path: "Bajadas"})
	d3, _ := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/archivo.iso", AreaID: f.area, Path: "Bajadas", Name: "otro.iso", SHA256: strings.Repeat("0", 64)})
	d4, _ := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/sinlargo", AreaID: f.area, Path: "Bajadas"})
	d5, _ := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/nada", AreaID: f.area, Path: "Bajadas"})
	if g := f.wait(t, d2.ID, "done", "failed"); deref(g.ResultName) != "archivo (2).iso" {
		t.Fatalf("rename: %+v", g)
	}
	if g := f.wait(t, d3.ID, "done", "failed"); g.State != "failed" || deref(g.Error) != codeHash {
		t.Fatalf("hash: %+v", g)
	}
	if _, err := os.Stat(filepath.Join(f.disk, "Bajadas", "otro.iso")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file with a wrong hash was published")
	}
	if g := f.wait(t, d4.ID, "done", "failed"); deref(g.ResultName) != "informe_final.pdf" {
		t.Fatalf("no length: %+v %v", g, deref(g.ErrorDetail))
	}
	if g := f.wait(t, d5.ID, "done", "failed"); g.State != "failed" || deref(g.Error) != codeHTTP || deref(g.ErrorDetail) != "404" {
		t.Fatalf("404: %+v", g)
	}
	// Uploads opened by downloads are not offered to apps for resuming.
	if l, _ := f.s.Files.ListUploads(ctx, f.admin); len(l) != 0 {
		t.Fatalf("download sessions listed: %d", len(l))
	}
	if err := f.s.Remove(ctx, f.admin, d5.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPauseResumeCancel(t *testing.T) {
	f := setup(t, true)
	ctx := context.Background()
	data := []byte(strings.Repeat("x", 3<<20))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"x1"`)
		http.ServeContent(w, r, "lento.bin", time.Unix(1700000000, 0), strings.NewReader(string(data)))
	}))
	defer srv.Close()
	// 1 MiB/s: about 3 s, time to pause.
	d, err := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/lento.bin", AreaID: f.area, Path: "Bajadas", SpeedLimit: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	f.wait(t, d.ID, "running")
	time.Sleep(1200 * time.Millisecond)
	p, err := f.s.Pause(ctx, f.admin, d.ID)
	if err != nil || p.State != "paused" {
		t.Fatalf("pause: %v %+v", err, p)
	}
	time.Sleep(200 * time.Millisecond)
	if err := f.s.Remove(ctx, f.admin, d.ID); !errors.Is(err, ErrState) {
		t.Fatalf("removing a paused download: %v", err)
	}
	unlimited := int64(0)
	if _, err := f.s.Update(ctx, f.admin, d.ID, Change{SpeedLimit: &unlimited}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Resume(ctx, f.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if g := f.wait(t, d.ID, "done", "failed"); g.State != "done" {
		t.Fatalf("resume: %+v", g)
	}
	// Cancel deletes the partial data and keeps the log entry.
	c, _ := f.s.Create(ctx, f.admin, New{URL: srv.URL + "/lento.bin", AreaID: f.area, Path: "Bajadas", Name: "cancelado.bin", SpeedLimit: 256 << 10})
	f.wait(t, c.ID, "running")
	time.Sleep(600 * time.Millisecond)
	if g, err := f.s.Cancel(ctx, f.admin, c.ID); err != nil || g.State != "cancelled" {
		t.Fatalf("cancel: %v %+v", err, g)
	}
	time.Sleep(300 * time.Millisecond)
	var n int
	_ = f.s.DB.QueryRow(`SELECT COUNT(*) FROM uploads`).Scan(&n)
	if n != 0 {
		t.Fatalf("partial data left: %d", n)
	}
	if _, err := os.Stat(filepath.Join(f.disk, "Bajadas", "cancelado.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled download published")
	}
}
