package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Integration credentials (ADR-0036) let another program (CHIPI, KB Musiquero…)
// reach one folder, read-only or read-write, without a user password. They are
// never administrators, can expire and are revoked at once. Only the SHA-256 of
// the token is stored; the token is shown once, when it is created.

const integrationPrefix = "kbi_"

var ErrIntegrationNotFound = errors.New("integration credential not found")

// IntegrationCred is the stored, public view of a credential.
type IntegrationCred struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	CreatedBy  string  `json:"createdBy"`
	AreaID     string  `json:"areaId"`
	Path       string  `json:"path"`
	Write      bool    `json:"write"`
	CreatedAt  string  `json:"createdAt"`
	ExpiresAt  *string `json:"expiresAt"`
	LastUsedAt *string `json:"lastUsedAt"`
	RevokedAt  *string `json:"revokedAt"`
}

// IsIntegrationToken tells integration tokens from session tokens.
func IsIntegrationToken(t string) bool { return strings.HasPrefix(t, integrationPrefix) }

// CreateIntegration stores a credential for the administrator adminID and returns
// it with its token. areaID and path (slash path, "" = area root) must already be
// validated by the caller. expires is zero for no expiry.
func (s *Service) CreateIntegration(ctx context.Context, adminID, name, areaID, path string, write bool, expires time.Time) (*IntegrationCred, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return nil, "", errors.New("invalid name")
	}
	tok := newToken(integrationPrefix)
	c := &IntegrationCred{ID: storage.NewUUID(), Name: name, CreatedBy: adminID, AreaID: areaID, Path: path, Write: write, CreatedAt: ts(s.now())}
	var exp any
	if !expires.IsZero() {
		e := ts(expires)
		c.ExpiresAt, exp = &e, e
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO integration_tokens(id,name,user_id,token_hash,area_id,path,can_write,created_at,expires_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Name, adminID, hashToken(tok), areaID, path, boolInt(write), c.CreatedAt, exp)
	if err != nil {
		return nil, "", err
	}
	return c, tok, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

const integrationCols = `id,name,user_id,area_id,path,can_write,created_at,expires_at,last_used_at,revoked_at`

func scanIntegration(sc interface{ Scan(...any) error }) (*IntegrationCred, error) {
	var c IntegrationCred
	var w int
	var exp, used, rev sql.NullString
	if err := sc.Scan(&c.ID, &c.Name, &c.CreatedBy, &c.AreaID, &c.Path, &w, &c.CreatedAt, &exp, &used, &rev); err != nil {
		return nil, err
	}
	c.Write = w == 1
	for _, x := range []struct {
		n *sql.NullString
		d **string
	}{{&exp, &c.ExpiresAt}, {&used, &c.LastUsedAt}, {&rev, &c.RevokedAt}} {
		if x.n.Valid {
			v := x.n.String
			*x.d = &v
		}
	}
	return &c, nil
}

// ListIntegrations returns every credential, newest first.
func (s *Service) ListIntegrations(ctx context.Context) ([]IntegrationCred, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+integrationCols+` FROM integration_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IntegrationCred{}
	for rows.Next() {
		c, err := scanIntegration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// RevokeIntegration stops a credential at once. It stays listed as revoked.
func (s *Service) RevokeIntegration(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE integration_tokens SET revoked_at=COALESCE(revoked_at,?) WHERE id=?`, ts(s.now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIntegrationNotFound
	}
	return nil
}

// DeleteIntegration removes a credential that is already revoked or expired.
func (s *Service) DeleteIntegration(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM integration_tokens WHERE id=? AND (revoked_at IS NOT NULL OR (expires_at IS NOT NULL AND expires_at<=?))`, id, ts(s.now()))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIntegrationNotFound
	}
	return nil
}

// AuthenticateIntegration resolves an integration token. The principal carries the
// creating administrator's account (for quotas and history) but is not an
// administrator: Principal.Integration limits it to its folder.
func (s *Service) AuthenticateIntegration(ctx context.Context, token string) (*Principal, error) {
	if !IsIntegrationToken(token) || len(token) > 128 {
		return nil, ErrInvalidToken
	}
	now := ts(s.now())
	row := s.DB.QueryRowContext(ctx, `SELECT i.id, i.name, i.area_id, i.path, i.can_write, COALESCE(i.last_used_at,''), `+prefixed("u.", userCols)+`
		FROM integration_tokens i JOIN users u ON u.id=i.user_id
		WHERE i.token_hash=? AND i.revoked_at IS NULL AND (i.expires_at IS NULL OR i.expires_at>?) AND u.status='active'`, hashToken(token), now)
	var in Integration
	var w, totp int
	var lastUsed string
	var u User
	var q sql.NullInt64
	err := row.Scan(&in.ID, &in.Name, &in.AreaID, &in.Path, &w, &lastUsed, &u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Status, &totp, &q, &u.FailedLogins, &u.PasswordChangedAt, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidToken
	} else if err != nil {
		return nil, err
	}
	in.Write = w == 1
	u.TOTPEnabled = totp == 1
	if q.Valid {
		u.QuotaBytes = &q.Int64
	}
	if lastUsed < ts(s.now().Add(-time.Minute)) {
		_, _ = s.DB.ExecContext(ctx, `UPDATE integration_tokens SET last_used_at=? WHERE id=?`, now, in.ID)
	}
	return &Principal{User: u, Integration: &in}, nil
}
