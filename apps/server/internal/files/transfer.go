package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Result of a copy or move.
type Result struct {
	Entry        Entry `json:"entry"`
	SkippedLinks int   `json:"skippedLinks"` // links inside a copied tree are not followed
}

type endpoint struct {
	area  string
	parts []string
}

func (s *Service) prepare(ctx context.Context, a Actor, srcArea, srcRel, dstArea, dstDir string) (src, dst endpoint, err error) {
	sp, err := clean(srcRel)
	if err != nil {
		return src, dst, err
	}
	dp, err := clean(dstDir)
	if err != nil {
		return src, dst, err
	}
	if len(sp) == 0 {
		return src, dst, ErrInvalidMove
	}
	return endpoint{srcArea, sp}, endpoint{dstArea, dp}, nil
}

// Copy copies a file or folder into the destination folder.
func (s *Service) Copy(ctx context.Context, a Actor, srcArea, srcRel, dstArea, dstDir string, p Policy) (r *Result, err error) {
	src, dst, err := s.prepare(ctx, a, srcArea, srcRel, dstArea, dstDir)
	if err != nil {
		return nil, err
	}
	name := src.parts[len(src.parts)-1]
	if _, err := s.need(ctx, a, src.area, src.parts, Read); err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, dst.area, join(dst.parts, name), Write); err != nil {
		return nil, err
	}
	if src.area == dst.area && within(src.parts, dst.parts) {
		return nil, ErrInvalidMove
	}
	defer s.lock(src.area, dst.area)()
	defer func() {
		s.audit(ctx, a, "file.copy", src.area, apiPath(src.parts), err, map[string]any{"toArea": dst.area, "to": apiPath(dst.parts)})
	}()
	return s.copyLocked(ctx, a, src, dst, p)
}

func (s *Service) copyLocked(ctx context.Context, a Actor, src, dst endpoint, p Policy) (*Result, error) {
	sr, _, err := s.Storage.OpenRoot(ctx, src.area)
	if err != nil {
		return nil, err
	}
	defer sr.Close()
	dr := sr
	dstArea, err := s.Storage.Get(ctx, dst.area)
	if err != nil {
		return nil, err
	}
	if dst.area != src.area {
		if dr, dstArea, err = s.Storage.OpenRoot(ctx, dst.area); err != nil {
			return nil, err
		}
		defer dr.Close()
	}
	if err := noLinks(sr, src.parts); err != nil {
		return nil, err
	}
	if err := noLinks(dr, dst.parts); err != nil {
		return nil, err
	}
	if err := requireDir(dr, dst.parts); err != nil {
		return nil, err
	}
	fi, err := sr.Lstat(osPath(src.parts))
	if err != nil {
		return nil, mapErr(err)
	}
	final, err := available(dr, dst.parts, fi.Name(), p)
	if err != nil {
		return nil, err
	}
	// Reserve the whole size first (ADR-0015): nothing is written if it cannot fit.
	var written []usedFile
	size, _, err := s.treeSize(ctx, sr, src.parts, &written)
	if err != nil {
		return nil, err
	}
	release, err := s.reserve(ctx, dstArea, a.ID, size)
	if err != nil {
		return nil, err
	}
	defer release()
	target := join(dst.parts, final)
	tmp := join(dst.parts, "."+final+tmpMarker+storage.NewUUID()[:8])
	skipped := 0
	if fi.IsDir() {
		err = copyTree(ctx, sr, dr, src.parts, tmp, 0, &skipped)
	} else {
		err = copyFile(ctx, sr, dr, src.parts, tmp, fi)
	}
	if err == nil {
		// Re-check right before publishing: a same-named item may have
		// appeared while copying. Rename would replace a file silently.
		if _, e := dr.Lstat(osPath(target)); e == nil {
			err = ErrExists
		} else if !errors.Is(e, fs.ErrNotExist) {
			err = mapErr(e)
		} else {
			err = mapErr(dr.Rename(osPath(tmp), osPath(target)))
		}
	}
	if err != nil {
		_ = dr.RemoveAll(osPath(tmp)) // only our own temporary copy
		return nil, err
	}
	s.recordWrite(ctx, dst.area, a.ID, target, written)
	nfi, err := dr.Lstat(osPath(target))
	if err != nil {
		return nil, mapErr(err)
	}
	return &Result{Entry: entryOf(dst.parts, nfi), SkippedLinks: skipped}, nil
}

func copyFile(ctx context.Context, sr, dr *os.Root, from, to []string, fi fs.FileInfo) error {
	if !fi.Mode().IsRegular() {
		return storage.ErrLinkNotAllowed
	}
	in, err := sr.Open(osPath(from))
	if err != nil {
		return mapErr(err)
	}
	defer in.Close()
	out, err := dr.OpenFile(osPath(to), os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return mapErr(err)
	}
	_, err = io.Copy(out, ctxReader{ctx, in})
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_ = dr.Chtimes(osPath(to), fi.ModTime(), fi.ModTime())
	return nil
}

func copyTree(ctx context.Context, sr, dr *os.Root, from, to []string, depth int, skipped *int) error {
	if depth > maxTreeDeep || len(to) > storage.MaxPathDepth {
		return ErrTooDeep
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := dr.Mkdir(osPath(to), dirPerm); err != nil {
		return mapErr(err)
	}
	f, err := sr.Open(osPath(from))
	if err != nil {
		return mapErr(err)
	}
	des, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return mapErr(err)
	}
	for _, de := range des {
		if len(from) == 0 && reserved(de.Name()) {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue
		}
		if storage.IsLinkLike(fi) {
			*skipped++
			continue
		}
		cf, ct := join(from, de.Name()), join(to, de.Name())
		if fi.IsDir() {
			err = copyTree(ctx, sr, dr, cf, ct, depth+1, skipped)
		} else {
			err = copyFile(ctx, sr, dr, cf, ct, fi)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Move moves a file or folder into the destination folder. Within one area
// it is an atomic rename; across areas it is copy, then the source goes to
// its area's trash (never deleted outright).
func (s *Service) Move(ctx context.Context, a Actor, srcArea, srcRel, dstArea, dstDir string, p Policy) (r *Result, err error) {
	src, dst, err := s.prepare(ctx, a, srcArea, srcRel, dstArea, dstDir)
	if err != nil {
		return nil, err
	}
	if err := s.guard(ctx, a); err != nil {
		return nil, err
	}
	name := src.parts[len(src.parts)-1]
	if _, err := s.need(ctx, a, src.area, src.parts, Write); err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, dst.area, join(dst.parts, name), Write); err != nil {
		return nil, err
	}
	if src.area == dst.area && within(src.parts, dst.parts) {
		return nil, ErrInvalidMove
	}
	defer s.lock(src.area, dst.area)()
	defer func() {
		s.audit(ctx, a, "file.move", src.area, apiPath(src.parts), err, map[string]any{"toArea": dst.area, "to": apiPath(dst.parts)})
	}()
	if src.area != dst.area {
		res, err := s.copyLocked(ctx, a, src, dst, p)
		if err != nil {
			return nil, err
		}
		if _, err := s.trashLocked(ctx, a, src.area, src.parts); err != nil {
			// The copy exists and the source is intact: nothing is lost.
			return res, err
		}
		return res, nil
	}
	root, _, err := s.Storage.OpenRoot(ctx, src.area)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, src.parts); err != nil {
		return nil, err
	}
	if err := noLinks(root, dst.parts); err != nil {
		return nil, err
	}
	if err := requireDir(root, dst.parts); err != nil {
		return nil, err
	}
	if _, err := root.Lstat(osPath(src.parts)); err != nil {
		return nil, mapErr(err)
	}
	parent := src.parts[:len(src.parts)-1]
	if within(parent, dst.parts) && len(parent) == len(dst.parts) {
		fi, _ := root.Lstat(osPath(src.parts))
		return &Result{Entry: entryOf(parent, fi)}, nil // already there
	}
	final, err := available(root, dst.parts, name, p)
	if err != nil {
		return nil, err
	}
	if err := root.Rename(osPath(src.parts), osPath(join(dst.parts, final))); err != nil {
		return nil, mapErr(err)
	}
	s.movePrefix(ctx, src.area, pathKey(src.parts), pathKey(join(dst.parts, final)))
	fi, err := root.Lstat(osPath(join(dst.parts, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	return &Result{Entry: entryOf(dst.parts, fi)}, nil
}
