package files

import (
	"context"
	"errors"
	"strings"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

type grant struct {
	parts  []string
	access Access
}

// Grant is a stored permission.
type Grant struct {
	AreaID    string `json:"areaId"`
	UserID    string `json:"userId"`
	Path      string `json:"path"`
	Access    string `json:"access"`
	CreatedBy string `json:"createdBy,omitempty"`
	CreatedAt string `json:"createdAt"`
}

func (s *Service) grantsFor(ctx context.Context, userID, areaID string) ([]grant, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT path, access FROM file_grants WHERE user_id=? AND area_id=?`, userID, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []grant
	for rows.Next() {
		var p, a string
		if err := rows.Scan(&p, &a); err != nil {
			return nil, err
		}
		parts, err := storage.CleanRelative(p)
		if err != nil {
			continue // unparseable on this OS: ignore rather than widen access
		}
		acc, _ := ParseAccess(a)
		out = append(out, grant{parts: parts, access: acc})
	}
	return out, rows.Err()
}

// access returns the actor's level on a path: admins write everywhere;
// others get the longest covering grant; guests are capped at Read.
func (s *Service) access(ctx context.Context, a Actor, areaID string, parts []string) (Access, error) {
	if a.Scope != nil {
		if areaID != a.Scope.AreaID || !within(a.Scope.Parts, parts) {
			return None, nil
		}
		return a.Scope.Access, nil
	}
	if a.admin() {
		return Write, nil
	}
	gs, err := s.grantsFor(ctx, a.ID, areaID)
	if err != nil {
		return None, err
	}
	best, bestLen := None, -1
	for _, g := range gs {
		if len(g.parts) > bestLen && within(g.parts, parts) {
			best, bestLen = g.access, len(g.parts)
		}
	}
	if a.Role == RoleGuest && best > Read {
		best = Read
	}
	return best, nil
}

// need checks the actor has at least want on the path. Without any access
// the item is reported as not found, so paths of others are not disclosed.
func (s *Service) need(ctx context.Context, a Actor, areaID string, parts []string, want Access) (Access, error) {
	if _, err := s.Storage.Get(ctx, areaID); err != nil {
		return None, err
	}
	got, err := s.access(ctx, a, areaID, parts)
	if err != nil {
		return None, err
	}
	if got == None {
		return None, ErrNotFound
	}
	if got < want {
		return got, ErrAccessDenied
	}
	return got, nil
}

// ListGrants returns grants, optionally filtered by area and/or user.
func (s *Service) ListGrants(ctx context.Context, areaID, userID string) ([]Grant, error) {
	q := `SELECT area_id,user_id,path,access,COALESCE(created_by,''),created_at FROM file_grants WHERE 1=1`
	var args []any
	if areaID != "" {
		q += ` AND area_id=?`
		args = append(args, areaID)
	}
	if userID != "" {
		q += ` AND user_id=?`
		args = append(args, userID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY area_id,user_id,path`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		var g Grant
		if err := rows.Scan(&g.AreaID, &g.UserID, &g.Path, &g.Access, &g.CreatedBy, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SetGrant creates or replaces a grant (admin only, checked by the caller).
// The folder need not exist yet; reserved names are refused.
func (s *Service) SetGrant(ctx context.Context, actor Actor, areaID, userID, path, access string) (*Grant, error) {
	parts, err := clean(path)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrInvalidGrant
		}
		return nil, err
	}
	if _, ok := ParseAccess(access); !ok {
		return nil, ErrInvalidGrant
	}
	if _, err := s.Storage.Get(ctx, areaID); err != nil {
		return nil, err
	}
	var role string
	if err := s.DB.QueryRowContext(ctx, `SELECT role FROM users WHERE id=?`, userID).Scan(&role); err != nil {
		return nil, ErrInvalidGrant
	}
	if role == RoleGuest && access == "write" {
		return nil, ErrInvalidGrant
	}
	p := strings.Join(parts, "/")
	_, err = s.DB.ExecContext(ctx, `INSERT INTO file_grants(area_id,user_id,path,access,created_by) VALUES(?,?,?,?,?)
		ON CONFLICT(area_id,user_id,path) DO UPDATE SET access=excluded.access, created_by=excluded.created_by, created_at=strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		areaID, userID, p, access, actor.ID)
	s.audit(ctx, actor, "file.grant_set", areaID, p, err, map[string]any{"user": userID, "access": access})
	if err != nil {
		return nil, err
	}
	gs, err := s.ListGrants(ctx, areaID, userID)
	if err != nil {
		return nil, err
	}
	for i := range gs {
		if gs[i].Path == p {
			return &gs[i], nil
		}
	}
	return nil, ErrInvalidGrant
}

// DeleteGrant removes one grant. Reports ErrNotFound if it did not exist.
func (s *Service) DeleteGrant(ctx context.Context, actor Actor, areaID, userID, path string) error {
	parts, err := storage.CleanRelative(path)
	if err != nil {
		return err
	}
	p := strings.Join(parts, "/")
	res, err := s.DB.ExecContext(ctx, `DELETE FROM file_grants WHERE area_id=? AND user_id=? AND path=?`, areaID, userID, p)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			err = ErrNotFound
		}
	}
	s.audit(ctx, actor, "file.grant_deleted", areaID, p, err, map[string]any{"user": userID})
	return err
}
