package thumbs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type info struct {
	name string
	size int64
	mod  time.Time
}

func (i info) Name() string       { return i.name }
func (i info) Size() int64        { return i.size }
func (i info) Mode() fs.FileMode  { return 0o644 }
func (i info) ModTime() time.Time { return i.mod }
func (i info) IsDir() bool        { return false }
func (i info) Sys() any           { return nil }

// photo makes a w×h JPEG whose left half is red and right half blue, with an optional EXIF orientation.
func photo(t *testing.T, w, h, orientation int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				img.Set(x, y, color.RGBA{255, 0, 0, 255})
			} else {
				img.Set(x, y, color.RGBA{0, 0, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if orientation == 0 {
		return b
	}
	// APP1 "Exif" with a little-endian TIFF holding one IFD0 entry: Orientation (0x0112, SHORT).
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(orientation), 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
	out := append([]byte{}, b[:2]...)
	out = append(out, app1...)
	out = append(out, seg...)
	return append(out, b[2:]...)
}

func near(c color.Color, r, g, b uint8) bool {
	cr, cg, cb, _ := c.RGBA()
	d := func(a uint32, e uint8) bool { x := int(a>>8) - int(e); return x > -60 && x < 60 }
	return d(cr, r) && d(cg, g) && d(cb, b)
}

func TestRenderScalesAndKeepsAspect(t *testing.T) {
	img, err := Render(photo(t, 800, 400, 0), 256, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 128 {
		t.Fatalf("size %v", b)
	}
	if !near(img.At(10, 64), 255, 0, 0) || !near(img.At(245, 64), 0, 0, 255) {
		t.Fatal("colors not kept")
	}
	// Small images are not enlarged.
	small, _ := Render(photo(t, 100, 50, 0), 1024, 1<<30)
	if small.Bounds().Dx() != 100 {
		t.Fatalf("enlarged to %v", small.Bounds())
	}
}

func TestRenderHonorsExifOrientation(t *testing.T) {
	data := photo(t, 400, 200, 6) // stored landscape, shown rotated 90° clockwise
	if o := Orientation(data); o != 6 {
		t.Fatalf("orientation %d", o)
	}
	img, err := Render(data, 256, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 128 || b.Dy() != 256 {
		t.Fatalf("not rotated: %v", b)
	}
	// After a clockwise turn the left (red) half is on top.
	if !near(img.At(64, 10), 255, 0, 0) || !near(img.At(64, 245), 0, 0, 255) {
		t.Fatal("rotated the wrong way")
	}
	for _, o := range []int{1, 2, 3, 4, 5, 7, 8} {
		img, err := Render(photo(t, 40, 20, o), 256, 1<<30)
		if err != nil {
			t.Fatal(err)
		}
		if portrait := img.Bounds().Dy() > img.Bounds().Dx(); portrait != (o >= 5) {
			t.Fatalf("orientation %d: %v", o, img.Bounds())
		}
	}
	if Orientation([]byte("not a jpeg")) != 1 || Orientation(photo(t, 8, 8, 0)) != 1 {
		t.Fatal("default orientation")
	}
}

func TestRenderTransparentOnWhiteAndRefusals(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 20, 20)) // fully transparent
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	out, err := Render(buf.Bytes(), 256, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if !near(out.At(5, 5), 255, 255, 255) {
		t.Fatal("transparent should be white")
	}
	if _, err := Render([]byte("garbage"), 256, 1<<30); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("garbage: %v", err)
	}
	if _, err := Render(photo(t, 400, 200, 0), 256, 400*200-1); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("too many pixels: %v", err)
	}
	if !Supported("IMG.JPG") || Supported("video.mp4") || Supported("foto.heic") {
		t.Fatal("Supported")
	}
}

func TestCacheReusesRegeneratesAndPrunes(t *testing.T) {
	dir := t.TempDir()
	c := New(dir, 1<<30, 1)
	data := photo(t, 600, 300, 0)
	fi := info{"a.jpg", int64(len(data)), time.Unix(1700000000, 0)}
	opens := 0
	open := func() (io.ReadCloser, error) { opens++; return io.NopCloser(bytes.NewReader(data)), nil }
	ctx := context.Background()

	p1, tag1, err := c.Get(ctx, "area\x00a.jpg", fi, 256, open)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(p1)
	if cfg, err := jpeg.DecodeConfig(f); err != nil || cfg.Width != 256 {
		t.Fatalf("thumbnail %v %v", cfg, err)
	}
	f.Close()
	p2, tag2, _ := c.Get(ctx, "area\x00a.jpg", fi, 256, open)
	if p1 != p2 || tag1 != tag2 || opens != 1 {
		t.Fatalf("not reused: opens=%d", opens)
	}
	// An edited file (new time) and another size get their own thumbnails.
	fi2 := fi
	fi2.mod = fi.mod.Add(time.Second)
	p3, tag3, _ := c.Get(ctx, "area\x00a.jpg", fi2, 256, open)
	p4, _, _ := c.Get(ctx, "area\x00a.jpg", fi, 1024, open)
	if p3 == p1 || tag3 == tag1 || p4 == p1 || opens != 3 {
		t.Fatalf("expected regeneration: opens=%d", opens)
	}
	if _, _, err := c.Get(ctx, "x", info{"v.mp4", 10, fi.mod}, 256, open); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("video: %v", err)
	}
	if _, _, err := c.Get(ctx, "x", fi, 300, open); err == nil {
		t.Fatal("odd size accepted")
	}

	// Over the cap, the least recently used go first; files that are not thumbnails stay.
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(p3, old, old)
	keep := filepath.Join(dir, "README")
	_ = os.WriteFile(keep, []byte("x"), 0o600)
	var total int64
	for _, p := range []string{p1, p3, p4} {
		st, _ := os.Stat(p)
		total += st.Size()
	}
	c.MaxBytes = total - 1
	c.Prune()
	if _, err := os.Stat(p3); !os.IsNotExist(err) {
		t.Fatal("oldest thumbnail kept")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("pruned a foreign file")
	}

	// A cancelled request waiting for a free worker gives up.
	c.sem <- struct{}{}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := c.Get(cctx, "area\x00b.jpg", fi, 256, open); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
