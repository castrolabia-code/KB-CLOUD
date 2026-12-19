// Package thumbs makes JPEG thumbnails of photos on demand and keeps them in a
// size-capped disk cache (ADR-0024). Generation runs a few at a time so a modest
// server (Celeron N4020) stays responsive, and refuses images too large to decode
// safely. Only formats the Go standard library and golang.org/x/image decode are
// supported (JPEG, PNG, GIF, WebP); others (HEIC, RAW, videos) have no preview.
package thumbs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // decoder registration
	"image/jpeg"
	_ "image/png" // decoder registration
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decoder registration
)

// ErrUnsupported means the file has no preview: unknown format, damaged, or too large.
var ErrUnsupported = errors.New("thumbs: no preview for this file")

// Sizes are the thumbnail sizes served (longest side, pixels): grid and full-screen preview.
var Sizes = map[int]bool{256: true, 1024: true}

var exts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true}

// Supported reports whether a file name looks like an image this package can preview.
func Supported(name string) bool { return exts[strings.ToLower(filepath.Ext(name))] }

// Cache holds generated thumbnails under Dir.
type Cache struct {
	Dir string
	// MaxBytes caps the cache; the least recently used thumbnails go first.
	MaxBytes int64
	// MaxPixels refuses larger images (memory: about 4 bytes per pixel while decoding).
	MaxPixels int
	// MaxFileBytes refuses larger source files (they are read into memory).
	MaxFileBytes int64

	sem    chan struct{}
	writes atomic.Int64
	pruneM sync.Mutex
}

// New returns a cache that generates at most workers thumbnails at a time.
func New(dir string, maxBytes int64, workers int) *Cache {
	return &Cache{Dir: dir, MaxBytes: maxBytes, MaxPixels: 50_000_000, MaxFileBytes: 64 << 20, sem: make(chan struct{}, max(1, workers))}
}

// Get returns the path of the JPEG thumbnail of a file and its ETag, generating
// it when missing. id names the file (area and path); fi is its current state, so
// an edited file gets a new thumbnail. open is called only when generating.
func (c *Cache) Get(ctx context.Context, id string, fi fs.FileInfo, size int, open func() (io.ReadCloser, error)) (string, string, error) {
	if !Sizes[size] {
		return "", "", fmt.Errorf("thumbs: unsupported size %d", size)
	}
	if !Supported(fi.Name()) || fi.Size() > c.MaxFileBytes {
		return "", "", ErrUnsupported
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d", id, size, fi.Size(), fi.ModTime().UnixNano())))
	key := hex.EncodeToString(sum[:])
	path := filepath.Join(c.Dir, key[:2], key+".jpg")
	etag := `"` + key[:32] + `"`
	if c.fresh(path) {
		return path, etag, nil
	}
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
	defer func() { <-c.sem }()
	if c.fresh(path) { // made by another request meanwhile
		return path, etag, nil
	}
	if err := c.generate(path, size, open); err != nil {
		return "", "", err
	}
	if c.writes.Add(1)%100 == 1 {
		go c.Prune()
	}
	return path, etag, nil
}

// fresh reports whether the thumbnail exists, marking it as recently used.
func (c *Cache) fresh(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return true
}

func (c *Cache) generate(path string, size int, open func() (io.ReadCloser, error)) error {
	rc, err := open()
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(rc, c.MaxFileBytes+1))
	rc.Close()
	if err != nil {
		return err
	}
	if int64(len(data)) > c.MaxFileBytes {
		return ErrUnsupported
	}
	img, err := Render(data, size, c.MaxPixels)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if err := jpeg.Encode(tmp, img, &jpeg.Options{Quality: 82}); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Render decodes an image and returns it scaled to fit size×size (never enlarged),
// upright according to its EXIF orientation, on white where it was transparent.
func Render(data []byte, size, maxPixels int) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrUnsupported
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupported
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > size || h > size {
		if w >= h {
			w, h = size, max(1, h*size/b.Dx())
		} else {
			w, h = max(1, w*size/b.Dy()), size
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return orient(dst, Orientation(data)), nil
}

// Orientation reads the EXIF orientation (1–8) of a JPEG; 1 when absent.
func Orientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xD9 || marker == 0xDA { // end of image, start of scan: no more metadata
			return 1
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+n]
		if marker == 0xE1 && len(seg) > 6 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	count := int(bo.Uint16(t[off:]))
	for k := 0; k < count; k++ {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient applies an EXIF orientation so the picture is shown upright.
func orient(src *image.RGBA, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// Prune removes the least recently used thumbnails while the cache is over MaxBytes
// (down to 80 %), so it never grows without bound. It only touches its own .jpg files.
func (c *Cache) Prune() {
	c.pruneM.Lock()
	defer c.pruneM.Unlock()
	type item struct {
		path string
		size int64
		used time.Time
	}
	var items []item
	var total int64
	_ = filepath.WalkDir(c.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jpg") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			items = append(items, item{p, fi.Size(), fi.ModTime()})
			total += fi.Size()
		}
		return nil
	})
	if total <= c.MaxBytes {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].used.Before(items[j].used) })
	for _, it := range items {
		if total <= c.MaxBytes*8/10 {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}
