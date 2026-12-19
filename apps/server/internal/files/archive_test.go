package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path string, build func(w *zip.Writer)) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	build(w)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestZipRoundTrip(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "Viaje/notas.txt", strings.Repeat("hola ", 1000))
	f.write(f.pathA, "Viaje/fotos/a.jpg", "jpegdata")
	_ = os.Mkdir(filepath.Join(f.pathA, "Viaje", "vacia"), 0o755)
	f.write(f.pathA, "suelto.txt", "x")
	if err := os.Symlink(filepath.Join(f.pathA, "suelto.txt"), filepath.Join(f.pathA, "Viaje", "enlace")); err != nil {
		t.Skip("symlinks not available:", err)
	}
	var last, total int64
	res, err := f.svc.CreateZip(f.ctx, f.admin, f.areaA.ID, "", []string{"Viaje", "suelto.txt"}, "Paquete", func(d, t int64) { last, total = d, t })
	if err != nil {
		t.Fatal(err)
	}
	if res.Entry.Path != "Paquete.zip" || res.Files != 3 || res.Skipped != 1 || last != total || total != 5000+8+1 {
		t.Fatalf("create: %+v %d/%d", res, last, total)
	}
	// Never replaces: a second one gets another name.
	if res, err = f.svc.CreateZip(f.ctx, f.admin, f.areaA.ID, "", []string{"suelto.txt"}, "Paquete.zip", nil); err != nil || res.Entry.Path != "Paquete (2).zip" {
		t.Fatalf("second: %+v %v", res, err)
	}
	// Extract next to it, into a new folder.
	_ = os.Mkdir(filepath.Join(f.pathA, "Paquete"), 0o755) // name taken: must not merge
	res, err = f.svc.ExtractZip(f.ctx, f.admin, f.areaA.ID, "Paquete.zip", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Entry.Path != "Paquete (2)" || res.Files != 3 {
		t.Fatalf("extract: %+v", res)
	}
	if f.read(f.pathA, "Paquete (2)/Viaje/notas.txt") != strings.Repeat("hola ", 1000) || f.read(f.pathA, "Paquete (2)/Viaje/fotos/a.jpg") != "jpegdata" {
		t.Fatal("content differs")
	}
	if fi, err := os.Stat(filepath.Join(f.pathA, "Paquete (2)", "Viaje", "vacia")); err != nil || !fi.IsDir() {
		t.Fatalf("empty folder lost: %v", err)
	}
	if exists(f.pathA, "Paquete (2)/Viaje/enlace") {
		t.Fatal("a link was archived")
	}
	// Permissions: a read-only user can neither create nor extract.
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "", "read"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateZip(f.ctx, f.user, f.areaA.ID, "", []string{"suelto.txt"}, "x", nil); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("read-only create: %v", err)
	}
	if _, err := f.svc.ExtractZip(f.ctx, f.user, f.areaA.ID, "Paquete.zip", nil); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("read-only extract: %v", err)
	}
}

func TestZipExtractRejectsUnsafe(t *testing.T) {
	f := setup(t)
	add := func(w *zip.Writer, name, content string) {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(content))
	}
	cases := map[string]struct {
		build func(w *zip.Writer)
		want  error
	}{
		"slip.zip":     {func(w *zip.Writer) { add(w, "ok.txt", "a"); add(w, "../../fuera.txt", "x") }, ErrArchiveUnsafe},
		"slipwin.zip":  {func(w *zip.Writer) { add(w, `carpeta\..\..\fuera.txt`, "x") }, ErrArchiveUnsafe},
		"absolute.zip": {func(w *zip.Writer) { add(w, "/etc/fuera.txt", "x") }, ErrArchiveUnsafe},
		"drive.zip":    {func(w *zip.Writer) { add(w, "C:/fuera.txt", "x") }, ErrArchiveUnsafe},
		"liar.zip": {func(w *zip.Writer) {
			data := bytes.Repeat([]byte("A"), 4096)
			fw, err := w.CreateRaw(&zip.FileHeader{Name: "chico.txt", Method: zip.Store, CRC32: crc32.ChecksumIEEE(data),
				CompressedSize64: uint64(len(data)), UncompressedSize64: 10})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fw.Write(data)
		}, ErrArchiveInvalid}, // archive/zip itself refuses data longer than its header; our limit is a second guard
		"bomb.zip": {func(w *zip.Writer) {
			fw, err := w.CreateRaw(&zip.FileHeader{Name: "bomba.bin", Method: zip.Deflate, CompressedSize64: 1000, UncompressedSize64: 10 << 30})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fw.Write(make([]byte, 1000))
		}, ErrArchiveUnsafe},
	}
	for name, c := range cases {
		writeZip(t, filepath.Join(f.pathA, name), c.build)
		if _, err := f.svc.ExtractZip(f.ctx, f.admin, f.areaA.ID, name, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f.write(f.pathA, "roto.zip", "esto no es un zip")
	if _, err := f.svc.ExtractZip(f.ctx, f.admin, f.areaA.ID, "roto.zip", nil); !errors.Is(err, ErrArchiveInvalid) {
		t.Errorf("broken: %v", err)
	}
	// Nothing escaped and no temporary folders were left behind.
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.pathA), "fuera.txt")); err == nil {
		t.Fatal("zip slip escaped the area")
	}
	des, _ := os.ReadDir(f.pathA)
	for _, de := range des {
		if de.IsDir() && !reserved(de.Name()) {
			t.Errorf("left behind: %s", de.Name())
		}
	}
	// Names invalid on Windows and links are skipped, not fatal.
	writeZip(t, filepath.Join(f.pathA, "raro.zip"), func(w *zip.Writer) {
		add(w, "bien.txt", "ok")
		add(w, "dos:puntos.txt", "x")
		add(w, "bien.txt", "duplicado")
		h := &zip.FileHeader{Name: "enlace"}
		h.SetMode(os.ModeSymlink | 0o777)
		fw, _ := w.CreateHeader(h)
		_, _ = fw.Write([]byte("/etc/passwd"))
	})
	res, err := f.svc.ExtractZip(f.ctx, f.admin, f.areaA.ID, "raro.zip", nil)
	if err != nil || res.Files != 1 || res.Skipped != 3 || f.read(f.pathA, "raro/bien.txt") != "ok" {
		t.Fatalf("skips: %+v %v", res, err)
	}
}
