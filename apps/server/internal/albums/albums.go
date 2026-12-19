// Package albums implements private family albums (ADR-0026): named sets of
// photo and video references shared with chosen members. Files are never
// copied, moved or deleted here.
package albums

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Roles in an album.
const (
	RoleOwner       = "owner"
	RoleContributor = "contributor"
	RoleViewer      = "viewer"
)

// Limits.
const (
	MaxName     = 100
	MaxItems    = 10000 // per album
	MaxAddBatch = 500   // paths per request
)

var (
	ErrNotFound     = errors.New("album not found")
	ErrItemNotFound = errors.New("album item not found")
	ErrForbidden    = errors.New("not allowed in this album")
	ErrInvalid      = errors.New("invalid album request")
	ErrUserNotFound = errors.New("user not found")
	ErrNotMedia     = errors.New("only photos and videos can be added")
	ErrFull         = errors.New("the album is full")
)

// Person is a user as other album members see them (no role, status or email).
type Person struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// Album is one album as the caller sees it.
type Album struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Owner     Person  `json:"owner"`
	Role      string  `json:"role"` // the caller's role
	ItemCount int     `json:"itemCount"`
	Cover     *string `json:"cover"` // id of the newest item, for a thumbnail
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

// Member of an album.
type Member struct {
	Person
	Role    string `json:"role"`
	AddedAt string `json:"addedAt"`
}

// Item is a photo or video in an album. The path is shown only to whoever can
// already see it: its adder and the owner; other members get the name.
type Item struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"` // image or video
	AreaID  *string `json:"areaId"`
	Path    *string `json:"path"`
	AddedBy Person  `json:"addedBy"`
	AddedAt string  `json:"addedAt"`
}

// Detail is an album with its members and items (newest first).
type Detail struct {
	Album
	Members []Member `json:"members"`
	Items   []Item   `json:"items"`
}

// Service manages albums.
type Service struct {
	DB    *sql.DB
	Files *files.Service
}

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxName || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", ErrInvalid
	}
	return s, nil
}

// role is the caller's role in the album; ErrNotFound when it has none, so
// albums of others are indistinguishable from missing ones.
func (s *Service) role(ctx context.Context, albumID, userID string) (string, error) {
	var role sql.NullString
	err := s.DB.QueryRowContext(ctx, `
		SELECT CASE WHEN a.owner_id = ?2 THEN 'owner' ELSE m.role END
		FROM albums a LEFT JOIN album_members m ON m.album_id = a.id AND m.user_id = ?2
		WHERE a.id = ?1`, albumID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !role.Valid {
		return "", ErrNotFound
	}
	return role.String, err
}

const albumCols = `a.id, a.name, o.id, o.username, o.display_name,
	CASE WHEN a.owner_id = ?1 THEN 'owner' ELSE (SELECT role FROM album_members WHERE album_id = a.id AND user_id = ?1) END,
	(SELECT count(*) FROM album_items WHERE album_id = a.id),
	(SELECT id FROM album_items WHERE album_id = a.id ORDER BY added_at DESC, rowid DESC LIMIT 1),
	a.created_at, a.updated_at`

func scanAlbum(sc interface{ Scan(...any) error }) (*Album, error) {
	var a Album
	var cover sql.NullString
	if err := sc.Scan(&a.ID, &a.Name, &a.Owner.ID, &a.Owner.Username, &a.Owner.DisplayName, &a.Role, &a.ItemCount, &cover, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	if cover.Valid {
		a.Cover = &cover.String
	}
	return &a, nil
}

// List returns the albums the user owns or belongs to, most recently changed first.
func (s *Service) List(ctx context.Context, u files.Actor) ([]Album, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+albumCols+`
		FROM albums a JOIN users o ON o.id = a.owner_id
		WHERE a.owner_id = ?1 OR EXISTS (SELECT 1 FROM album_members WHERE album_id = a.id AND user_id = ?1)
		ORDER BY a.updated_at DESC, a.name`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Album{}
	for rows.Next() {
		a, err := scanAlbum(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Service) album(ctx context.Context, u files.Actor, id string) (*Album, error) {
	a, err := scanAlbum(s.DB.QueryRowContext(ctx, `SELECT `+albumCols+` FROM albums a JOIN users o ON o.id = a.owner_id WHERE a.id = ?2`, u.ID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// Create makes a new album, private to its owner. Guests cannot create albums.
func (s *Service) Create(ctx context.Context, u files.Actor, name string) (*Album, error) {
	if u.Role == files.RoleGuest {
		return nil, ErrForbidden
	}
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	id := storage.NewUUID()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO albums (id, name, owner_id) VALUES (?, ?, ?)`, id, name, u.ID); err != nil {
		return nil, err
	}
	s.audit(ctx, u, "album.created", id, nil)
	return s.album(ctx, u, id)
}

// Get returns an album with members and items.
func (s *Service) Get(ctx context.Context, u files.Actor, id string) (*Detail, error) {
	if _, err := s.role(ctx, id, u.ID); err != nil {
		return nil, err
	}
	a, err := s.album(ctx, u, id)
	if err != nil {
		return nil, err
	}
	d := &Detail{Album: *a, Members: []Member{}, Items: []Item{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.username, u.display_name, m.role, m.added_at
		FROM album_members m JOIN users u ON u.id = m.user_id WHERE m.album_id = ? ORDER BY u.display_name`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.Username, &m.DisplayName, &m.Role, &m.AddedAt); err != nil {
			rows.Close()
			return nil, err
		}
		d.Members = append(d.Members, m)
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT i.id, i.area_id, i.path, u.id, u.username, u.display_name, i.added_at
		FROM album_items i JOIN users u ON u.id = i.added_by WHERE i.album_id = ? ORDER BY i.added_at DESC, i.rowid DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it Item
		var area, path string
		if err := rows.Scan(&it.ID, &area, &path, &it.AddedBy.ID, &it.AddedBy.Username, &it.AddedBy.DisplayName, &it.AddedAt); err != nil {
			return nil, err
		}
		it.Name = path[strings.LastIndex(path, "/")+1:]
		it.Kind = files.MediaKind(it.Name)
		if a.Role == RoleOwner || it.AddedBy.ID == u.ID {
			it.AreaID, it.Path = &area, &path
		}
		d.Items = append(d.Items, it)
	}
	return d, rows.Err()
}

func (s *Service) touch(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE albums SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, id)
}

func (s *Service) need(ctx context.Context, u files.Actor, id string, roles ...string) (string, error) {
	r, err := s.role(ctx, id, u.ID)
	if err != nil {
		return "", err
	}
	for _, want := range roles {
		if r == want {
			return r, nil
		}
	}
	return r, ErrForbidden
}

// Rename changes the album's name (owner only).
func (s *Service) Rename(ctx context.Context, u files.Actor, id, name string) (*Album, error) {
	if _, err := s.need(ctx, u, id, RoleOwner); err != nil {
		return nil, err
	}
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE albums SET name = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, name, id); err != nil {
		return nil, err
	}
	return s.album(ctx, u, id)
}

// Delete removes the album, its members and references (owner only). No file is touched.
func (s *Service) Delete(ctx context.Context, u files.Actor, id string) error {
	if _, err := s.need(ctx, u, id, RoleOwner); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM albums WHERE id = ?`, id); err != nil {
		return err
	}
	s.audit(ctx, u, "album.deleted", id, nil)
	return nil
}

// SetMember adds a member by username, or changes its role (owner only).
func (s *Service) SetMember(ctx context.Context, u files.Actor, id, username, role string) (*Member, error) {
	if _, err := s.need(ctx, u, id, RoleOwner); err != nil {
		return nil, err
	}
	if role != RoleViewer && role != RoleContributor {
		return nil, ErrInvalid
	}
	var m Member
	var status string
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, display_name, status FROM users WHERE username = ?`, strings.TrimSpace(username)).
		Scan(&m.ID, &m.Username, &m.DisplayName, &status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != "active" {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	if m.ID == u.ID {
		return nil, ErrInvalid // the owner is always in its album
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO album_members (album_id, user_id, role) VALUES (?, ?, ?)
		ON CONFLICT (album_id, user_id) DO UPDATE SET role = excluded.role`, id, m.ID, role); err != nil {
		return nil, err
	}
	_ = s.DB.QueryRowContext(ctx, `SELECT added_at FROM album_members WHERE album_id = ? AND user_id = ?`, id, m.ID).Scan(&m.AddedAt)
	m.Role = role
	s.touch(ctx, id)
	s.audit(ctx, u, "album.member_set", id, map[string]any{"member": m.ID, "role": role})
	return &m, nil
}

// RemoveMember revokes a member at once (owner), or lets a member leave.
func (s *Service) RemoveMember(ctx context.Context, u files.Actor, id, userID string) error {
	r, err := s.role(ctx, id, u.ID)
	if err != nil {
		return err
	}
	if r != RoleOwner && userID != u.ID {
		return ErrForbidden
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM album_members WHERE album_id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	s.touch(ctx, id)
	s.audit(ctx, u, "album.member_removed", id, map[string]any{"member": userID})
	return nil
}

// AddItems adds photos or videos the caller can read (owner or contributor).
// Already present ones are skipped; it returns how many were added.
func (s *Service) AddItems(ctx context.Context, u files.Actor, id, areaID string, paths []string) (int, error) {
	if _, err := s.need(ctx, u, id, RoleOwner, RoleContributor); err != nil {
		return 0, err
	}
	if len(paths) == 0 || len(paths) > MaxAddBatch {
		return 0, ErrInvalid
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM album_items WHERE album_id = ?`, id).Scan(&n); err != nil {
		return 0, err
	}
	if n+len(paths) > MaxItems {
		return 0, ErrFull
	}
	clean := make([]string, 0, len(paths))
	for _, p := range paths {
		e, err := s.Files.Stat(ctx, u, areaID, p) // read access, existence, links
		if err != nil {
			return 0, err
		}
		if e.IsDir || files.MediaKind(e.Name) == "" {
			return 0, ErrNotMedia
		}
		clean = append(clean, e.Path)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	added := 0
	for _, p := range clean {
		res, err := tx.ExecContext(ctx, `INSERT INTO album_items (id, album_id, area_id, path, added_by) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (album_id, area_id, path) DO NOTHING`, storage.NewUUID(), id, areaID, p, u.ID)
		if err != nil {
			return 0, err
		}
		k, _ := res.RowsAffected()
		added += int(k)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE albums SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.audit(ctx, u, "album.items_added", id, map[string]any{"count": added})
	return added, nil
}

// RemoveItem takes a photo out of the album (owner, or whoever added it). The file stays.
func (s *Service) RemoveItem(ctx context.Context, u files.Actor, id, itemID string) error {
	r, err := s.role(ctx, id, u.ID)
	if err != nil {
		return err
	}
	var by string
	err = s.DB.QueryRowContext(ctx, `SELECT added_by FROM album_items WHERE id = ? AND album_id = ?`, itemID, id).Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrItemNotFound
	}
	if err != nil {
		return err
	}
	if r != RoleOwner && by != u.ID {
		return ErrForbidden
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM album_items WHERE id = ?`, itemID); err != nil {
		return err
	}
	s.touch(ctx, id)
	s.audit(ctx, u, "album.item_removed", id, nil)
	return nil
}

// OpenItem opens a photo for a member, with the access of whoever added it,
// checked now: a disabled adder, or one that lost access, shares nothing. The
// key identifies the file for the thumbnail cache.
func (s *Service) OpenItem(ctx context.Context, u files.Actor, id, itemID string) (f *os.File, fi fs.FileInfo, key string, err error) {
	if _, err := s.role(ctx, id, u.ID); err != nil {
		return nil, nil, "", err
	}
	var area, path, by, role, status string
	err = s.DB.QueryRowContext(ctx, `SELECT i.area_id, i.path, u.id, u.role, u.status
		FROM album_items i JOIN users u ON u.id = i.added_by WHERE i.id = ? AND i.album_id = ?`, itemID, id).Scan(&area, &path, &by, &role, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, "", ErrItemNotFound
	}
	if err != nil {
		return nil, nil, "", err
	}
	if status != "active" {
		return nil, nil, "", ErrItemNotFound
	}
	f, fi, err = s.Files.Open(ctx, files.Actor{ID: by, Role: role}, area, path)
	if err != nil {
		if errors.Is(err, files.ErrNotFound) || errors.Is(err, files.ErrAccessDenied) {
			err = ErrItemNotFound // moved, trashed, or no longer shared by its adder
		}
		return nil, nil, "", err
	}
	return f, fi, area + "\x00" + path, nil
}

func (s *Service) audit(ctx context.Context, u files.Actor, action, id string, details map[string]any) {
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: u.ID, Action: action, Target: id, Success: true, Details: details})
}
