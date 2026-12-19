package files

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// ZIP limits (ADR-0029). They bound what one archive can make the server do; the
// quota reservation bounds the disk it can fill.
const (
	MaxZipEntries = 100_000
	MaxZipTotal   = int64(256) << 30 // uncompressed bytes extracted from one archive
	MaxZipItems   = 1000             // items picked to compress at once
	// An entry that inflates more than maxZipRatio times and past zipRatioFloor is
	// treated as a decompression bomb.
	maxZipRatio   = 1000
	zipRatioFloor = int64(64) << 20
)

var (
	ErrArchiveInvalid = errors.New("not a readable ZIP archive (damaged, encrypted or unsupported)")
	ErrArchiveUnsafe  = errors.New("the archive is unsafe (paths outside the folder or a decompression bomb)")
	ErrArchiveLarge   = errors.New("the archive exceeds the extraction limits")
)

// ArchiveProgress reports processed bytes out of the total.
type ArchiveProgress func(done, total int64)

// ArchiveResult describes a created ZIP or the folder an archive was extracted to.
type ArchiveResult struct {
	Entry Entry `json:"entry"`
	Files int   `json:"files"`
	// Skipped: links (never archived nor extracted) and entries whose names are not
	// valid on this server, or that clash with another entry.
	Skipped int `json:"skipped"`
}

// storedExts are already compressed: deflating them again only costs CPU.
var storedExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true, ".heif": true,
	".mp4": true, ".mov": true, ".m4v": true, ".mkv": true, ".webm": true, ".avi": true, ".3gp": true,
	".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".opus": true, ".flac": true,
	".zip": true, ".rar": true, ".7z": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
	".docx": true, ".xlsx": true, ".pptx": true, ".odt": true, ".ods": true, ".odp": true, ".pdf": true,
}

type progressCounter struct {
	done, total int64
	fn          ArchiveProgress
	last        time.Time
}

func (p *progressCounter) add(n int64) {
	p.done += n
	if p.fn != nil && (time.Since(p.last) > 200*time.Millisecond || p.done >= p.total) {
		p.last = time.Now()
		p.fn(p.done, p.total)
	}
}

type countWriter struct {
	w io.Writer
	p *progressCounter
}

func (c countWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.p.add(int64(n))
	return n, err
}

// CreateZip compresses items of one folder into a new ZIP in that same folder. It
// never replaces anything: if the name is taken, "name (2).zip" is used. Links are
// skipped. The space of the uncompressed data is reserved first.
func (s *Service) CreateZip(ctx context.Context, a Actor, areaID, dir string, names []string, zipName string, progress ArchiveProgress) (res *ArchiveResult, err error) {
	parts, err := clean(dir)
	if err != nil {
		return nil, err
	}
	zipName = strings.TrimSpace(zipName)
	if !strings.EqualFold(filepath.Ext(zipName), ".zip") {
		zipName += ".zip"
	}
	if err := storage.ValidateName(zipName); err != nil {
		return nil, err
	}
	if len(names) == 0 || len(names) > MaxZipItems {
		return nil, ErrArchiveLarge
	}
	seen := map[string]bool{}
	for _, n := range names {
		if err := storage.ValidateName(n); err != nil {
			return nil, err
		}
		if (len(parts) == 0 && reserved(n)) || seen[strings.ToLower(n)] {
			return nil, ErrNotFound
		}
		seen[strings.ToLower(n)] = true
		if _, err := s.need(ctx, a, areaID, join(parts, n), Read); err != nil {
			return nil, err
		}
	}
	if _, err := s.need(ctx, a, areaID, join(parts, zipName), Write); err != nil {
		return nil, err
	}
	defer func() {
		s.audit(ctx, a, "file.zip", areaID, apiPath(join(parts, zipName)), err, map[string]any{"items": len(names)})
	}()
	root, area, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, parts); err != nil {
		return nil, err
	}
	if err := requireDir(root, parts); err != nil {
		return nil, err
	}
	var total int64
	for _, n := range names {
		fi, err := root.Lstat(osPath(join(parts, n)))
		if err != nil {
			return nil, mapErr(err)
		}
		if storage.IsLinkLike(fi) {
			return nil, storage.ErrLinkNotAllowed
		}
		size, _, err := s.treeSize(ctx, root, join(parts, n), nil)
		if err != nil {
			return nil, err
		}
		total += size
	}
	// A ZIP is at most a little bigger than its stored content.
	release, err := s.reserve(ctx, area, a.ID, total+total/100+int64(len(names))*1024+64<<10)
	if err != nil {
		return nil, err
	}
	defer release()

	tmp := join(parts, "."+zipName+tmpMarker+storage.NewUUID()[:8])
	out, err := root.OpenFile(osPath(tmp), os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return nil, mapErr(err)
	}
	done := false
	defer func() {
		if !done {
			_ = root.Remove(osPath(tmp)) // only our own temporary file
		}
	}()
	res = &ArchiveResult{}
	pc := &progressCounter{total: total, fn: progress}
	pc.add(0)
	zw := zip.NewWriter(out)
	for _, n := range names {
		if err = zipTree(ctx, root, zw, parts, []string{n}, pc, res); err != nil {
			break
		}
	}
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	unlock := s.lock(areaID)
	final, err := available(root, parts, zipName, PolicyRename)
	if err == nil {
		err = mapErr(root.Rename(osPath(tmp), osPath(join(parts, final))))
	}
	unlock()
	if err != nil {
		return nil, err
	}
	done = true
	fi, err := root.Lstat(osPath(join(parts, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	s.recordWrite(ctx, areaID, a.ID, join(parts, final), []usedFile{{size: fi.Size()}})
	res.Entry = entryOf(parts, fi)
	return res, nil
}

// zipTree adds base/rel (a file or a folder with its content) to the archive under
// the name rel.
func zipTree(ctx context.Context, root *os.Root, zw *zip.Writer, base, rel []string, pc *progressCounter, res *ArchiveResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(rel) > storage.MaxPathDepth {
		return ErrTooDeep
	}
	full := append(append([]string{}, base...), rel...)
	fi, err := root.Lstat(osPath(full))
	if err != nil {
		return mapErr(err)
	}
	name := strings.Join(rel, "/")
	switch {
	case storage.IsLinkLike(fi) || (!fi.IsDir() && !fi.Mode().IsRegular()):
		res.Skipped++
		return nil
	case fi.IsDir():
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: name + "/", Method: zip.Store, Modified: fi.ModTime()}); err != nil {
			return err
		}
		f, err := root.Open(osPath(full))
		if err != nil {
			return mapErr(err)
		}
		des, err := f.ReadDir(-1)
		f.Close()
		if err != nil {
			return mapErr(err)
		}
		for _, de := range des {
			if hiddenTemp(de.Name()) {
				continue
			}
			if err := zipTree(ctx, root, zw, base, join(rel, de.Name()), pc, res); err != nil {
				return err
			}
		}
		return nil
	}
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fi.ModTime()}
	if storedExts[strings.ToLower(filepath.Ext(name))] {
		h.Method = zip.Store
	}
	h.SetMode(0o644)
	w, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	in, err := root.Open(osPath(full))
	if err != nil {
		return mapErr(err)
	}
	defer in.Close()
	if _, err := io.Copy(countWriter{w, pc}, ctxReader{ctx, in}); err != nil {
		return err
	}
	res.Files++
	return nil
}

type zipItem struct {
	f     *zip.File
	parts []string
	dir   bool
}

// zipPath turns an entry name into path components. Paths that try to leave the
// extraction folder make the whole archive unsafe; names merely invalid here
// (characters Windows forbids, for example) return ok=false and are skipped.
func zipPath(name string) (parts []string, ok bool, err error) {
	if strings.ContainsRune(name, 0) {
		return nil, false, ErrArchiveUnsafe
	}
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/") || (len(name) >= 2 && name[1] == ':') {
		return nil, false, ErrArchiveUnsafe // absolute or drive path
	}
	for _, p := range strings.Split(name, "/") {
		switch p {
		case "", ".":
			continue
		case "..":
			return nil, false, ErrArchiveUnsafe
		}
		if storage.ValidateName(p) != nil {
			return nil, false, nil
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 || len(parts) > storage.MaxPathDepth {
		return nil, false, nil
	}
	return parts, true, nil
}

// ExtractZip extracts a ZIP into a new folder next to it, named after it ("fotos
// (2)" if "fotos" exists): nothing existing is ever replaced or merged. Every
// entry path is checked first; links and encrypted entries are not extracted;
// sizes are verified while writing. The whole extraction happens in a hidden
// temporary folder that only appears under its name once complete.
func (s *Service) ExtractZip(ctx context.Context, a Actor, areaID, rel string, progress ArchiveProgress) (res *ArchiveResult, err error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, ErrIsDirectory
	}
	dir, name := parts[:len(parts)-1], parts[len(parts)-1]
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if storage.ValidateName(stem) != nil {
		stem = "ZIP"
	}
	if _, err := s.need(ctx, a, areaID, parts, Read); err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, areaID, join(dir, stem), Write); err != nil {
		return nil, err
	}
	defer func() {
		s.audit(ctx, a, "file.unzip", areaID, apiPath(parts), err, nil)
	}()
	root, area, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, parts); err != nil {
		return nil, err
	}
	zf, err := root.Open(osPath(parts))
	if err != nil {
		return nil, mapErr(err)
	}
	defer zf.Close()
	fi, err := zf.Stat()
	if err != nil {
		return nil, mapErr(err)
	}
	if fi.IsDir() {
		return nil, ErrIsDirectory
	}
	zr, err := zip.NewReader(zf, fi.Size())
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, ErrArchiveInvalid
	}
	if len(zr.File) > MaxZipEntries {
		return nil, ErrArchiveLarge
	}

	res = &ArchiveResult{}
	var items []zipItem
	var total int64
	for _, f := range zr.File {
		ps, ok, err := zipPath(f.Name)
		if err != nil {
			return nil, err
		}
		mode := f.Mode()
		if !ok || mode&fs.ModeSymlink != 0 || (!mode.IsDir() && !mode.IsRegular()) {
			res.Skipped++
			continue
		}
		if f.Flags&0x1 != 0 {
			return nil, ErrArchiveInvalid // encrypted: not supported
		}
		if mode.IsDir() {
			items = append(items, zipItem{f: f, parts: ps, dir: true})
			continue
		}
		if f.Method != zip.Store && f.Method != zip.Deflate {
			return nil, ErrArchiveInvalid
		}
		u := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > uint64(MaxZipTotal) || total+u > MaxZipTotal {
			return nil, ErrArchiveLarge
		}
		if u > zipRatioFloor && u/max(int64(f.CompressedSize64), 1) > maxZipRatio {
			return nil, ErrArchiveUnsafe
		}
		total += u
		items = append(items, zipItem{f: f, parts: ps})
	}
	release, err := s.reserve(ctx, area, a.ID, total)
	if err != nil {
		return nil, err
	}
	defer release()

	tmp := join(dir, "."+stem+tmpMarker+storage.NewUUID()[:8])
	if err := root.Mkdir(osPath(tmp), dirPerm); err != nil {
		return nil, mapErr(err)
	}
	published := false
	defer func() {
		if !published {
			_ = root.RemoveAll(osPath(tmp)) // only our own temporary folder
		}
	}()
	// All writes go through a root opened at the temporary folder: no entry can
	// reach outside it, whatever its name.
	out, err := root.OpenRoot(osPath(tmp))
	if err != nil {
		return nil, mapErr(err)
	}
	defer out.Close()
	pc := &progressCounter{total: total, fn: progress}
	pc.add(0)
	var written []usedFile
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := osPath(it.parts)
		if it.dir {
			if err := out.MkdirAll(p, dirPerm); err != nil {
				res.Skipped++ // clashes with a file of the same name
			}
			continue
		}
		if len(it.parts) > 1 {
			if err := out.MkdirAll(osPath(it.parts[:len(it.parts)-1]), dirPerm); err != nil {
				res.Skipped++
				continue
			}
		}
		n, err := extractEntry(ctx, out, it, pc)
		if errors.Is(err, fs.ErrExist) {
			res.Skipped++ // a duplicate name in the archive: the first one wins
			continue
		}
		if err != nil {
			return nil, err
		}
		written = append(written, usedFile{rel: it.parts, size: n})
		res.Files++
	}
	unlock := s.lock(areaID)
	final, err := available(root, dir, stem, PolicyRename)
	if err == nil {
		err = mapErr(root.Rename(osPath(tmp), osPath(join(dir, final))))
	}
	unlock()
	if err != nil {
		return nil, err
	}
	published = true
	s.recordWrite(ctx, areaID, a.ID, join(dir, final), written)
	nfi, err := root.Lstat(osPath(join(dir, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	res.Entry = entryOf(dir, nfi)
	return res, nil
}

// extractEntry writes one file, refusing to write more than the size its header
// declares (the reservation and the limits were computed from it).
func extractEntry(ctx context.Context, out *os.Root, it zipItem, pc *progressCounter) (int64, error) {
	rc, err := it.f.Open()
	if err != nil {
		return 0, ErrArchiveInvalid
	}
	defer rc.Close()
	p := osPath(it.parts)
	w, err := out.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return 0, fs.ErrExist
		}
		return 0, mapErr(err)
	}
	declared := int64(it.f.UncompressedSize64)
	n, err := io.Copy(countWriter{w, pc}, io.LimitReader(ctxReader{ctx, rc}, declared+1))
	if err == nil && n > declared {
		err = ErrArchiveUnsafe // the data is bigger than its header says
	}
	if err != nil && ctx.Err() == nil && !errors.Is(err, ErrArchiveUnsafe) {
		if errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = ErrArchiveInvalid
		}
	}
	if err == nil {
		err = w.Sync()
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, err
	}
	if !it.f.Modified.IsZero() {
		_ = out.Chtimes(p, it.f.Modified, it.f.Modified)
	}
	return n, nil
}
