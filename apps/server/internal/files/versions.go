package files

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Version history (ADR-0030). Where an administrator enabled it for a folder,
// replacing a file keeps its previous content as a version instead of sending it
// to the trash. Versions live on the same disk as the file: they protect against
// mistakes, not against a failing disk.

var (
	ErrVersionNotFound = errors.New("version not found")
	ErrInvalidPolicy   = errors.New("invalid version policy")
)

const tsLayout = "2006-01-02T15:04:05.000Z"

// VersionPolicy enables versions below a folder. 0 in a limit means no limit.
type VersionPolicy struct {
	AreaID      string `json:"areaId"`
	Path        string `json:"path"`
	KeepDays    int    `json:"keepDays"`
	MaxVersions int    `json:"maxVersions"` // per file
	MaxBytes    int64  `json:"maxBytes"`    // all versions of files below the folder
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// Version is a previous content of a file.
type Version struct {
	ID        string `json:"id"`
	AreaID    string `json:"areaId"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Modified  string `json:"modified"`
	CreatedBy string `json:"createdBy,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// VersionList is a file's history, newest first, with the policy that covers it
// (nil: new replacements go to the trash).
type VersionList struct {
	Items  []Version      `json:"items"`
	Policy *VersionPolicy `json:"policy"`
}

func versionPath(id string) string { return filepath.Join(storage.VersionsDirName, id) }
func versionKey(id string) string  { return storage.VersionsDirName + "/" + id }

// ---- policies ----------------------------------------------------------

// VersionPolicies lists the policies (admin only).
func (s *Service) VersionPolicies(ctx context.Context, a Actor) ([]VersionPolicy, error) {
	if !a.admin() {
		return nil, ErrAccessDenied
	}
	return s.policies(ctx, "")
}

func (s *Service) policies(ctx context.Context, areaID string) ([]VersionPolicy, error) {
	q, args := `SELECT area_id,path,keep_days,max_versions,max_bytes,updated_at FROM version_policies`, []any{}
	if areaID != "" {
		q += ` WHERE area_id=?`
		args = append(args, areaID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY area_id, path`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VersionPolicy{}
	for rows.Next() {
		var p VersionPolicy
		if err := rows.Scan(&p.AreaID, &p.Path, &p.KeepDays, &p.MaxVersions, &p.MaxBytes, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetVersionPolicy creates or updates a policy (admin only).
func (s *Service) SetVersionPolicy(ctx context.Context, a Actor, p VersionPolicy) (_ *VersionPolicy, err error) {
	if !a.admin() {
		return nil, ErrAccessDenied
	}
	parts, err := clean(p.Path)
	if err != nil {
		return nil, err
	}
	if p.KeepDays < 0 || p.KeepDays > 36500 || p.MaxVersions < 0 || p.MaxVersions > 10000 || p.MaxBytes < 0 {
		return nil, ErrInvalidPolicy
	}
	if _, err := s.Storage.Get(ctx, p.AreaID); err != nil {
		return nil, err
	}
	p.Path = apiPath(parts)
	defer func() {
		s.audit(ctx, a, "version.policy_set", p.AreaID, p.Path, err, map[string]any{"keepDays": p.KeepDays, "maxVersions": p.MaxVersions, "maxBytes": p.MaxBytes})
	}()
	p.UpdatedAt = time.Now().UTC().Format(tsLayout)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO version_policies(area_id,path,keep_days,max_versions,max_bytes,created_by,updated_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(area_id,path) DO UPDATE SET keep_days=excluded.keep_days, max_versions=excluded.max_versions,
		max_bytes=excluded.max_bytes, updated_at=excluded.updated_at`,
		p.AreaID, p.Path, p.KeepDays, p.MaxVersions, p.MaxBytes, nullStr(a.ID), p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// DeleteVersionPolicy stops keeping new versions below a folder. Existing versions
// are kept (admin only).
func (s *Service) DeleteVersionPolicy(ctx context.Context, a Actor, areaID, path string) (err error) {
	if !a.admin() {
		return ErrAccessDenied
	}
	parts, err := clean(path)
	if err != nil {
		return err
	}
	defer func() { s.audit(ctx, a, "version.policy_deleted", areaID, apiPath(parts), err, nil) }()
	res, err := s.DB.ExecContext(ctx, `DELETE FROM version_policies WHERE area_id=? AND path=?`, areaID, apiPath(parts))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// policyFor returns the policy covering a file (longest prefix), or nil.
func (s *Service) policyFor(ctx context.Context, areaID string, parts []string) (*VersionPolicy, error) {
	ps, err := s.policies(ctx, areaID)
	if err != nil {
		return nil, err
	}
	var best *VersionPolicy
	bestLen := -1
	for i := range ps {
		pp, err := storage.CleanRelative(ps[i].Path)
		if err != nil {
			continue
		}
		if within(pp, parts) && len(pp) > bestLen {
			best, bestLen = &ps[i], len(pp)
		}
	}
	return best, nil
}

// ---- keeping a version -------------------------------------------------

// keepVersionLocked moves the file at parts into the version store when a policy
// covers it. It reports false (and does nothing) when none does. The caller holds
// the area lock.
func (s *Service) keepVersionLocked(ctx context.Context, a Actor, root *os.Root, areaID string, parts []string, spare string) (bool, error) {
	pol, err := s.policyFor(ctx, areaID, parts)
	if err != nil || pol == nil {
		return false, err
	}
	fi, err := root.Lstat(osPath(parts))
	if err != nil {
		return false, mapErr(err)
	}
	if !fi.Mode().IsRegular() {
		return false, ErrIsDirectory
	}
	if err := root.Mkdir(storage.VersionsDirName, dirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
		return false, mapErr(err)
	}
	if vfi, err := root.Lstat(storage.VersionsDirName); err != nil || !vfi.IsDir() || storage.IsLinkLike(vfi) {
		return false, storage.ErrLinkNotAllowed
	}
	id := storage.NewUUID()
	if err := root.Rename(osPath(parts), versionPath(id)); err != nil {
		return false, mapErr(err)
	}
	now := time.Now().UTC().Format(tsLayout)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO file_versions(id,area_id,path,size_bytes,modified_at,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
		id, areaID, apiPath(parts), fi.Size(), fi.ModTime().UTC().Format(time.RFC3339), nullStr(a.ID), now); err != nil {
		_ = root.Rename(versionPath(id), osPath(parts)) // put it back: never untracked
		return false, err
	}
	s.movePrefix(ctx, areaID, pathKey(parts), versionKey(id))
	s.pruneLocked(ctx, root, areaID, pol, parts, spare)
	return true, nil
}

// pruneLocked applies a policy: per-file count for the given file (nil: skip), then
// age and total size for everything below the policy folder. Oldest go first;
// the current files are never touched.
func (s *Service) pruneLocked(ctx context.Context, root *os.Root, areaID string, pol *VersionPolicy, file []string, spare string) int {
	var doomed []Version
	add := func(q string, args ...any) {
		vs, err := s.queryVersions(ctx, q, args...)
		if err == nil {
			doomed = append(doomed, vs...)
		}
	}
	if file != nil && pol.MaxVersions > 0 {
		add(`WHERE area_id=? AND path=? ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET ?`, areaID, apiPath(file), pol.MaxVersions)
	}
	prefix := pol.Path
	scope := `area_id=? AND (?='' OR path=? OR substr(path,1,?)=?)`
	plen, pslash := utf8.RuneCountInString(prefix)+1, prefix+"/"
	if pol.KeepDays > 0 {
		cutoff := time.Now().UTC().AddDate(0, 0, -pol.KeepDays).Format(tsLayout)
		add(`WHERE `+scope+` AND created_at < ?`, areaID, prefix, prefix, plen, pslash, cutoff)
	}
	// spare: a version being restored right now is never pruned.
	gone := map[string]bool{spare: spare != ""}
	n := 0
	for _, v := range doomed {
		if !gone[v.ID] && s.dropVersionLocked(ctx, root, v) == nil {
			gone[v.ID] = true
			n++
		}
	}
	if pol.MaxBytes > 0 {
		all, err := s.queryVersions(ctx, `WHERE `+scope+` ORDER BY created_at DESC, rowid DESC`, areaID, prefix, prefix, plen, pslash)
		if err == nil {
			var sum int64
			for _, v := range all {
				sum += v.Size
				if sum > pol.MaxBytes && !gone[v.ID] && s.dropVersionLocked(ctx, root, v) == nil {
					gone[v.ID] = true
					n++
				}
			}
		}
	}
	return n
}

func (s *Service) dropVersionLocked(ctx context.Context, root *os.Root, v Version) error {
	if fi, err := root.Lstat(versionPath(v.ID)); err == nil && !fi.Mode().IsRegular() {
		return storage.ErrLinkNotAllowed
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return mapErr(err)
	}
	if err := root.Remove(versionPath(v.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return mapErr(err)
	}
	s.dropPrefix(ctx, v.AreaID, versionKey(v.ID), v.Size)
	_, err := s.DB.ExecContext(ctx, `DELETE FROM file_versions WHERE id=?`, v.ID)
	return err
}

// PruneVersions applies every policy's age and size limits (maintenance task).
// Disconnected areas are skipped.
func (s *Service) PruneVersions(ctx context.Context) (int, error) {
	ps, err := s.policies(ctx, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range ps {
		p := ps[i]
		if p.KeepDays == 0 && p.MaxBytes == 0 {
			continue
		}
		func() {
			defer s.lock(p.AreaID)()
			root, _, err := s.Storage.OpenRoot(ctx, p.AreaID)
			if err != nil {
				return
			}
			defer root.Close()
			n += s.pruneLocked(ctx, root, p.AreaID, &p, nil, "")
		}()
	}
	return n, nil
}

// ---- reading and restoring --------------------------------------------

func (s *Service) queryVersions(ctx context.Context, where string, args ...any) ([]Version, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,area_id,path,size_bytes,modified_at,COALESCE(created_by,''),created_at FROM file_versions `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.ID, &v.AreaID, &v.Path, &v.Size, &v.Modified, &v.CreatedBy, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Versions lists a file's previous contents, newest first (read access needed).
func (s *Service) Versions(ctx context.Context, a Actor, areaID, rel string) (*VersionList, error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, ErrIsDirectory
	}
	if _, err := s.need(ctx, a, areaID, parts, Read); err != nil {
		return nil, err
	}
	items, err := s.queryVersions(ctx, `WHERE area_id=? AND path=? ORDER BY created_at DESC, rowid DESC`, areaID, apiPath(parts))
	if err != nil {
		return nil, err
	}
	pol, err := s.policyFor(ctx, areaID, parts)
	if err != nil {
		return nil, err
	}
	return &VersionList{Items: items, Policy: pol}, nil
}

func (s *Service) version(ctx context.Context, a Actor, id string, want Access) (*Version, []string, error) {
	vs, err := s.queryVersions(ctx, `WHERE id=?`, id)
	if err != nil {
		return nil, nil, err
	}
	if len(vs) == 0 {
		return nil, nil, ErrVersionNotFound
	}
	v := vs[0]
	parts, err := storage.CleanRelative(v.Path)
	if err != nil || len(parts) == 0 {
		return nil, nil, ErrVersionNotFound
	}
	if _, err := s.need(ctx, a, v.AreaID, parts, want); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil, ErrVersionNotFound
		}
		return nil, nil, err
	}
	return &v, parts, nil
}

// OpenVersion opens a version's content for download (read access to its file).
func (s *Service) OpenVersion(ctx context.Context, a Actor, id string) (*os.File, *Version, error) {
	v, _, err := s.version(ctx, a, id, Read)
	if err != nil {
		return nil, nil, err
	}
	root, _, err := s.Storage.OpenRoot(ctx, v.AreaID)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	fi, err := root.Lstat(versionPath(id))
	if err != nil {
		return nil, nil, mapErr(err)
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, storage.ErrLinkNotAllowed
	}
	f, err := root.Open(versionPath(id))
	if err != nil {
		return nil, nil, mapErr(err)
	}
	return f, v, nil
}

// RestoreVersion puts a version back as the file's content. The current content
// is not lost: it becomes a version itself (or goes to the trash when no policy
// covers the file any more). If the file was deleted meanwhile, the version is
// simply put back (missing parent folders are recreated).
func (s *Service) RestoreVersion(ctx context.Context, a Actor, id string) (_ *Entry, err error) {
	v, parts, err := s.version(ctx, a, id, Write)
	if err != nil {
		return nil, err
	}
	defer s.lock(v.AreaID)()
	defer func() {
		s.audit(ctx, a, "version.restored", v.AreaID, v.Path, err, map[string]any{"versionId": id})
	}()
	root, _, err := s.Storage.OpenRoot(ctx, v.AreaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := parts[:len(parts)-1]
	if err := noLinks(root, parts); err != nil {
		return nil, err
	}
	if fi, err := root.Lstat(versionPath(id)); err != nil {
		return nil, mapErr(err)
	} else if !fi.Mode().IsRegular() {
		return nil, storage.ErrLinkNotAllowed
	}
	switch fi, err := root.Lstat(osPath(parts)); {
	case err == nil && fi.IsDir():
		return nil, ErrIsDirectory // a folder took the name: never replace it
	case err == nil:
		kept, err := s.keepVersionLocked(ctx, a, root, v.AreaID, parts, id)
		if err != nil {
			return nil, err
		}
		if !kept {
			if _, err := s.trashLocked(ctx, a, v.AreaID, parts); err != nil {
				return nil, err
			}
		}
	case errors.Is(err, fs.ErrNotExist):
		if len(dir) > 0 {
			if err := root.MkdirAll(osPath(dir), dirPerm); err != nil {
				return nil, mapErr(err)
			}
		}
	default:
		return nil, mapErr(err)
	}
	if err := root.Rename(versionPath(id), osPath(parts)); err != nil {
		return nil, mapErr(err)
	}
	if t, err := time.Parse(time.RFC3339, v.Modified); err == nil {
		_ = root.Chtimes(osPath(parts), t, t)
	}
	s.movePrefix(ctx, v.AreaID, versionKey(id), pathKey(parts))
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM file_versions WHERE id=?`, id); err != nil {
		s.warn("version restored but its record remains", "id", id, "err", err)
	}
	fi, err := root.Lstat(osPath(parts))
	if err != nil {
		return nil, mapErr(err)
	}
	e := entryOf(dir, fi)
	return &e, nil
}

// DeleteVersion permanently deletes one version (admin only).
func (s *Service) DeleteVersion(ctx context.Context, a Actor, id string) (err error) {
	if !a.admin() {
		return ErrAccessDenied
	}
	v, _, err := s.version(ctx, a, id, Read)
	if err != nil {
		return err
	}
	defer s.lock(v.AreaID)()
	defer func() { s.audit(ctx, a, "version.deleted", v.AreaID, v.Path, err, map[string]any{"versionId": id}) }()
	root, _, err := s.Storage.OpenRoot(ctx, v.AreaID)
	if err != nil {
		return err
	}
	defer root.Close()
	return s.dropVersionLocked(ctx, root, *v)
}
