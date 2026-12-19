package files

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// TrashItem is an item in an area's trash.
type TrashItem struct {
	ID           string `json:"id"`
	AreaID       string `json:"areaId"`
	OriginalPath string `json:"originalPath"`
	Name         string `json:"name"`
	IsDir        bool   `json:"isDir"`
	Size         *int64 `json:"size"`
	DeletedBy    string `json:"deletedBy,omitempty"`
	DeletedAt    string `json:"deletedAt"`
}

const trashPayload = "item"

// trashInfo is written next to each item so the trash stays understandable
// (and restorable by hand) even without the database.
type trashInfo struct {
	OriginalPath string    `json:"originalPath"`
	DeletedBy    string    `json:"deletedBy"`
	DeletedAt    time.Time `json:"deletedAt"`
}

// Trash moves an item to its area's trash. Nothing is deleted.
func (s *Service) Trash(ctx context.Context, a Actor, areaID, rel string) (t *TrashItem, err error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, ErrInvalidMove
	}
	if err := s.guard(ctx, a); err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, areaID, parts, Write); err != nil {
		return nil, err
	}
	defer s.lock(areaID)()
	defer func() { s.audit(ctx, a, "file.trashed", areaID, apiPath(parts), err, nil) }()
	return s.trashLocked(ctx, a, areaID, parts)
}

func (s *Service) trashLocked(ctx context.Context, a Actor, areaID string, parts []string) (*TrashItem, error) {
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, parts[:len(parts)-1]); err != nil {
		return nil, err
	}
	fi, err := root.Lstat(osPath(parts))
	if err != nil {
		return nil, mapErr(err)
	}
	if err := root.Mkdir(storage.TrashDirName, dirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, mapErr(err)
	}
	if tfi, err := root.Lstat(storage.TrashDirName); err != nil || !tfi.IsDir() || storage.IsLinkLike(tfi) {
		return nil, storage.ErrLinkNotAllowed
	}
	id := storage.NewUUID()
	dir := filepath.Join(storage.TrashDirName, id)
	if err := root.Mkdir(dir, dirPerm); err != nil {
		return nil, mapErr(err)
	}
	now := time.Now().UTC()
	info, _ := json.MarshalIndent(trashInfo{OriginalPath: apiPath(parts), DeletedBy: a.ID, DeletedAt: now}, "", "  ")
	if err := root.WriteFile(filepath.Join(dir, "info.json"), info, filePerm); err != nil {
		_ = root.RemoveAll(dir)
		return nil, mapErr(err)
	}
	if err := root.Rename(osPath(parts), filepath.Join(dir, trashPayload)); err != nil {
		_ = root.RemoveAll(dir) // holds only info.json
		return nil, mapErr(err)
	}
	item := &TrashItem{ID: id, AreaID: areaID, OriginalPath: apiPath(parts), Name: fi.Name(),
		IsDir: fi.IsDir() && !storage.IsLinkLike(fi), DeletedBy: a.ID, DeletedAt: now.Format("2006-01-02T15:04:05.000Z")}
	if !item.IsDir {
		n := fi.Size()
		item.Size = &n
	} else if n, _, err := s.treeSize(ctx, root, []string{storage.TrashDirName, id, trashPayload}, nil); err == nil {
		item.Size = &n // folders too, so the trash can show the space it holds
	}
	isDir := 0
	if item.IsDir {
		isDir = 1
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO trash_items(id,area_id,original_path,name,is_dir,size_bytes,deleted_by,deleted_at) VALUES(?,?,?,?,?,?,?,?)`,
		id, areaID, item.OriginalPath, item.Name, isDir, item.Size, nullStr(a.ID), item.DeletedAt)
	if err != nil {
		// Put it back so the item never ends up in an untracked state.
		if rerr := root.Rename(filepath.Join(dir, trashPayload), osPath(parts)); rerr == nil {
			_ = root.RemoveAll(dir)
		}
		return nil, err
	}
	s.movePrefix(ctx, areaID, pathKey(parts), trashKey(id))
	return item, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Service) trashItem(ctx context.Context, id string) (*TrashItem, error) {
	var t TrashItem
	var isDir int
	var size sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id,area_id,original_path,name,is_dir,size_bytes,COALESCE(deleted_by,''),deleted_at FROM trash_items WHERE id=?`, id).
		Scan(&t.ID, &t.AreaID, &t.OriginalPath, &t.Name, &isDir, &size, &t.DeletedBy, &t.DeletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTrashNotFound
	}
	if err != nil {
		return nil, err
	}
	t.IsDir = isDir == 1
	if size.Valid {
		t.Size = &size.Int64
	}
	return &t, nil
}

// ListTrash lists trash items of an area (or all areas) the actor may write
// at the original location, newest first.
func (s *Service) ListTrash(ctx context.Context, a Actor, areaID string) ([]TrashItem, error) {
	q := `SELECT id FROM trash_items`
	var args []any
	if areaID != "" {
		q += ` WHERE area_id=?`
		args = append(args, areaID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY deleted_at DESC LIMIT 5000`, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := []TrashItem{}
	for _, id := range ids {
		t, err := s.trashItem(ctx, id)
		if err != nil {
			continue
		}
		parts, err := storage.CleanRelative(t.OriginalPath)
		if err != nil {
			continue
		}
		if acc, err := s.access(ctx, a, t.AreaID, parts); err == nil && acc == Write {
			out = append(out, *t)
		}
	}
	return out, nil
}

// Restore puts a trash item back at its original path (or a renamed variant
// with PolicyRename). Missing parent folders are recreated.
func (s *Service) Restore(ctx context.Context, a Actor, id string, p Policy) (e *Entry, err error) {
	t, err := s.trashItem(ctx, id)
	if err != nil {
		return nil, err
	}
	parts, err := clean(t.OriginalPath)
	if err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, t.AreaID, parts, Write); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrTrashNotFound
		}
		return nil, err
	}
	defer s.lock(t.AreaID)()
	defer func() { s.audit(ctx, a, "file.restored", t.AreaID, t.OriginalPath, err, map[string]any{"trashId": id}) }()
	root, _, err := s.Storage.OpenRoot(ctx, t.AreaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := parts[:len(parts)-1]
	if err := noLinks(root, dir); err != nil {
		return nil, err
	}
	if len(dir) > 0 {
		if err := root.MkdirAll(osPath(dir), dirPerm); err != nil {
			return nil, mapErr(err)
		}
	}
	if err := requireDir(root, dir); err != nil {
		return nil, err
	}
	final, err := available(root, dir, parts[len(parts)-1], p)
	if err != nil {
		return nil, err
	}
	tdir := filepath.Join(storage.TrashDirName, id)
	if err := root.Rename(filepath.Join(tdir, trashPayload), osPath(join(dir, final))); err != nil {
		return nil, mapErr(err)
	}
	s.movePrefix(ctx, t.AreaID, trashKey(id), pathKey(join(dir, final)))
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, id); err != nil {
		s.Log.Warn("restored item but could not drop trash row", "id", id, "err", err)
	}
	_ = root.RemoveAll(tdir) // only info.json is left in it
	fi, err := root.Lstat(osPath(join(dir, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	out := entryOf(dir, fi)
	return &out, nil
}

// Purge permanently deletes a trash item. Admin only: it is the single
// operation in this package that destroys user data, and only on request.
func (s *Service) Purge(ctx context.Context, a Actor, id string) (err error) {
	if err := s.guard(ctx, a); err != nil {
		return err
	}
	if !a.admin() {
		return ErrAccessDenied
	}
	t, err := s.trashItem(ctx, id)
	if err != nil {
		return err
	}
	defer s.lock(t.AreaID)()
	defer func() { s.audit(ctx, a, "file.purged", t.AreaID, t.OriginalPath, err, map[string]any{"trashId": id}) }()
	root, _, err := s.Storage.OpenRoot(ctx, t.AreaID)
	if err != nil {
		return err
	}
	defer root.Close()
	tdir := filepath.Join(storage.TrashDirName, id)
	if fi, err := root.Lstat(tdir); err == nil && (storage.IsLinkLike(fi) || !fi.IsDir()) {
		return storage.ErrLinkNotAllowed
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return mapErr(err)
	}
	freed, _, _ := s.treeSize(ctx, root, []string{storage.TrashDirName, id}, nil)
	// os.Root.RemoveAll does not follow links out of the root.
	if err := root.RemoveAll(tdir); err != nil {
		return mapErr(err)
	}
	s.dropPrefix(ctx, t.AreaID, storage.TrashDirName+"/"+id, freed)
	_, err = s.DB.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, id)
	return err
}

// System is the actor of automatic maintenance (trash retention).
var System = Actor{ID: "system", Role: RoleAdmin}

// EmptyTrash permanently deletes every trash item of an area, or of all areas
// when areaID is "" (admin only, on explicit request). Items of a disconnected
// area are skipped, never forgotten.
func (s *Service) EmptyTrash(ctx context.Context, a Actor, areaID string) (purged int, freed int64, err error) {
	if !a.admin() {
		return 0, 0, ErrAccessDenied
	}
	q, args := `SELECT id, COALESCE(size_bytes,0) FROM trash_items`, []any{}
	if areaID != "" {
		q += ` WHERE area_id=?`
		args = append(args, areaID)
	}
	return s.purgeAll(ctx, a, q, args...)
}

// PurgeExpired applies the retention policy: items deleted more than days ago
// are permanently removed. days <= 0 does nothing.
func (s *Service) PurgeExpired(ctx context.Context, days int) (purged int, freed int64, err error) {
	if days <= 0 {
		return 0, 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02T15:04:05.000Z")
	return s.purgeAll(ctx, System, `SELECT id, COALESCE(size_bytes,0) FROM trash_items WHERE deleted_at < ?`, cutoff)
}

func (s *Service) purgeAll(ctx context.Context, a Actor, q string, args ...any) (purged int, freed int64, err error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return 0, 0, err
	}
	type it struct {
		id   string
		size int64
	}
	var list []it
	for rows.Next() {
		var x it
		if err := rows.Scan(&x.id, &x.size); err != nil {
			rows.Close()
			return 0, 0, err
		}
		list = append(list, x)
	}
	rows.Close()
	var firstErr error
	for _, x := range list {
		if ctx.Err() != nil {
			return purged, freed, ctx.Err()
		}
		if err := s.Purge(ctx, a, x.id); err != nil {
			if firstErr == nil && !errors.Is(err, storage.ErrAreaUnavailable) {
				firstErr = err
			}
			continue
		}
		purged++
		freed += x.size
	}
	return purged, freed, firstErr
}
