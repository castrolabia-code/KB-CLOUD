package files

import (
	"context"
	"io/fs"
	"os"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// openTree checks read access to a folder and opens its area for a recursive walk.
// The caller closes the root.
func (s *Service) openTree(ctx context.Context, a Actor, areaID, rel string) (*os.Root, []string, error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.need(ctx, a, areaID, parts, Read); err != nil {
		return nil, nil, err
	}
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, nil, err
	}
	if err := noLinks(root, parts); err != nil {
		root.Close()
		return nil, nil, err
	}
	if fi, err := root.Lstat(osPath(parts)); err != nil {
		root.Close()
		return nil, nil, mapErr(err)
	} else if !fi.IsDir() {
		root.Close()
		return nil, nil, ErrNotDirectory
	}
	return root, parts, nil
}

// walkTree visits every file and folder below parts (depth first, unordered). Links
// are never followed or reported, the area's own folders are skipped, and folders
// that vanish or cannot be read are skipped rather than failing the walk. visit
// returns false to stop.
func walkTree(ctx context.Context, root *os.Root, parts []string, visit func(dir []string, info fs.FileInfo) bool) error {
	stack := [][]string{parts}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if len(dir) > storage.MaxPathDepth {
			continue
		}
		f, err := root.Open(osPath(dir))
		if err != nil {
			continue
		}
		des, err := f.ReadDir(-1)
		f.Close()
		if err != nil {
			continue
		}
		for _, de := range des {
			name := de.Name()
			if (len(dir) == 0 && reserved(name)) || hiddenTemp(name) {
				continue
			}
			info, err := de.Info()
			if err != nil || storage.IsLinkLike(info) {
				continue
			}
			if info.IsDir() {
				stack = append(stack, join(dir, name))
			} else if !info.Mode().IsRegular() {
				continue
			}
			if !visit(dir, info) {
				return nil
			}
		}
	}
	return nil
}

// CheckFolder reports whether the actor may read the folder (for work started in
// the background, so that errors reach the caller at once).
func (s *Service) CheckFolder(ctx context.Context, a Actor, areaID, rel string) error {
	root, _, err := s.openTree(ctx, a, areaID, rel)
	if err == nil {
		root.Close()
	}
	return err
}

// CheckWritableFolder reports whether the folder exists and the actor may write in it.
func (s *Service) CheckWritableFolder(ctx context.Context, a Actor, areaID, rel string) error {
	parts, err := clean(rel)
	if err != nil {
		return err
	}
	if _, err := s.need(ctx, a, areaID, parts, Write); err != nil {
		return err
	}
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := noLinks(root, parts); err != nil {
		return err
	}
	return requireDir(root, parts)
}
