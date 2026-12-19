package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// ImportTree copies a file or folder from a local path outside the storage
// areas (a backup snapshot, a FileBrowser folder) into a NEW folder named name
// under dir ("name (2)" when taken): nothing existing is replaced or merged
// and the source is only read. Links, special files and KB-CLOUD's own hidden
// folders are skipped. Quota is reserved up front; the copy is assembled in a
// hidden temporary folder that only appears under its name once complete, and
// keeps the modification times.
func (s *Service) ImportTree(ctx context.Context, a Actor, areaID, dir, name, src string, progress ArchiveProgress) (res *ArchiveResult, err error) {
	parts, err := clean(dir)
	if err != nil {
		return nil, err
	}
	if err := storage.ValidateName(name); err != nil {
		return nil, err
	}
	if reserved(name) {
		return nil, storage.ErrInvalidPath
	}
	if _, err := s.need(ctx, a, areaID, join(parts, name), Write); err != nil {
		return nil, err
	}
	defer func() {
		s.audit(ctx, a, "file.import", areaID, apiPath(join(parts, name)), err, nil)
	}()

	sfi, err := os.Lstat(src)
	if err != nil || storage.IsLinkLike(sfi) || (!sfi.IsDir() && !sfi.Mode().IsRegular()) {
		return nil, ErrNotFound
	}
	srcDir, single := src, ""
	if !sfi.IsDir() {
		srcDir, single = filepath.Dir(src), filepath.Base(src)
	}
	in, err := os.OpenRoot(srcDir)
	if err != nil {
		return nil, ErrNotFound
	}
	defer in.Close()

	type item struct {
		rel  string // slash path inside the source folder
		dir  bool
		size int64
		mod  fs.FileInfo
	}
	res = &ArchiveResult{}
	var items []item
	var total int64
	walk := func(p string, d fs.DirEntry, werr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if werr != nil {
			res.Skipped++
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == "." {
			return nil
		}
		base := path.Base(p)
		internal := strings.HasPrefix(strings.ToLower(base), ".kbcloud-") // server bookkeeping, not user data
		if internal || storage.ValidateName(base) != nil {
			if !internal {
				res.Skipped++
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			res.Skipped++
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			res.Skipped++
			return nil
		}
		it := item{rel: p, dir: d.IsDir(), mod: fi}
		if !it.dir {
			it.size = fi.Size()
			total += it.size
		}
		items = append(items, it)
		return nil
	}
	if single != "" {
		d, err := in.Lstat(single)
		if err != nil {
			return nil, ErrNotFound
		}
		if err := walk(single, fs.FileInfoToDirEntry(d), nil); err != nil {
			return nil, err
		}
	} else if err := fs.WalkDir(in.FS(), ".", walk); err != nil {
		return nil, err
	}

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
	release, err := s.reserve(ctx, area, a.ID, total)
	if err != nil {
		return nil, err
	}
	defer release()

	tmp := join(parts, "."+name+tmpMarker+storage.NewUUID()[:8])
	if err := root.Mkdir(osPath(tmp), dirPerm); err != nil {
		return nil, mapErr(err)
	}
	published := false
	defer func() {
		if !published {
			_ = root.RemoveAll(osPath(tmp)) // only our own temporary folder
		}
	}()
	out, err := root.OpenRoot(osPath(tmp))
	if err != nil {
		return nil, mapErr(err)
	}
	defer out.Close()
	pc := &progressCounter{total: total, fn: progress}
	pc.add(0)
	var written []usedFile
	var dirs []item
	buf := make([]byte, 1<<20)
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := filepath.FromSlash(it.rel)
		if it.dir {
			if err := out.MkdirAll(p, dirPerm); err != nil {
				return nil, mapErr(err)
			}
			dirs = append(dirs, it)
			continue
		}
		if d := filepath.Dir(p); d != "." {
			if err := out.MkdirAll(d, dirPerm); err != nil {
				return nil, mapErr(err)
			}
		}
		n, err := copyInto(ctx, in, out, it.rel, buf, pc)
		if err != nil {
			if errors.Is(err, errSourceRead) {
				res.Skipped++
				continue
			}
			return nil, err
		}
		_ = out.Chtimes(p, it.mod.ModTime(), it.mod.ModTime())
		written = append(written, usedFile{rel: strings.Split(it.rel, "/"), size: n})
		res.Files++
	}
	for i := len(dirs) - 1; i >= 0; i-- { // after their content was written
		_ = out.Chtimes(filepath.FromSlash(dirs[i].rel), dirs[i].mod.ModTime(), dirs[i].mod.ModTime())
	}
	unlock := s.lock(areaID)
	final, err := available(root, parts, name, PolicyRename)
	if err == nil {
		err = mapErr(root.Rename(osPath(tmp), osPath(join(parts, final))))
	}
	unlock()
	if err != nil {
		return nil, err
	}
	published = true
	s.recordWrite(ctx, areaID, a.ID, join(parts, final), written)
	nfi, err := root.Lstat(osPath(join(parts, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	res.Entry = entryOf(parts, nfi)
	return res, nil
}

var errSourceRead = errors.New("source file unreadable")

func copyInto(ctx context.Context, in, out *os.Root, rel string, buf []byte, pc *progressCounter) (int64, error) {
	r, err := in.Open(filepath.FromSlash(rel))
	if err != nil {
		return 0, errSourceRead
	}
	defer r.Close()
	p := filepath.FromSlash(rel)
	w, err := out.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return 0, mapErr(err)
	}
	var n int64
	for {
		if err := ctx.Err(); err != nil {
			w.Close()
			return 0, err
		}
		k, rerr := r.Read(buf)
		if k > 0 {
			if _, werr := w.Write(buf[:k]); werr != nil {
				w.Close()
				return 0, mapErr(werr)
			}
			n += int64(k)
			pc.add(int64(k))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			w.Close()
			_ = out.Remove(p)
			return 0, errSourceRead
		}
	}
	if err := w.Sync(); err != nil {
		w.Close()
		return 0, mapErr(err)
	}
	return n, mapErr(w.Close())
}
