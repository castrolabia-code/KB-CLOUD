// Package drops implements file request links ("buzón", ADR-0031): a link with a
// high-entropy token lets anyone who has it upload files into one folder until
// it expires, is revoked or reaches its limits. The recipient never sees the
// folder's content, nor the names the files end up with. Uploads run as the
// link's owner (whose access and quota apply) through the resumable upload engine.
package drops

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Limits of one link.
const (
	MaxBytes      = int64(100) << 30
	MaxFiles      = 10_000
	MaxLifetime   = 30 * 24 * time.Hour
	MinLifetime   = time.Hour
	MaxTitleRunes = 120
	tsLayout      = "2006-01-02T15:04:05.000Z"
)

var (
	// ErrNotFound covers unknown, expired, revoked and exhausted links alike, so
	// a guesser learns nothing.
	ErrNotFound = errors.New("file request link not found or no longer valid")
	ErrInvalid  = errors.New("invalid file request")
	ErrLimit    = errors.New("the link's size or file limit would be exceeded")
	ErrUpload   = errors.New("upload does not belong to this link")
)

// Request is a link as its owner sees it (never with the token).
type Request struct {
	ID         string  `json:"id"`
	OwnerID    string  `json:"ownerId"`
	AreaID     string  `json:"areaId"`
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	ExpiresAt  string  `json:"expiresAt"`
	MaxBytes   int64   `json:"maxBytes"`
	MaxFiles   int     `json:"maxFiles"`
	UsedBytes  int64   `json:"usedBytes"`
	UsedFiles  int     `json:"usedFiles"`
	RevokedAt  *string `json:"revokedAt"`
	LastUsedAt *string `json:"lastUsedAt"`
	CreatedAt  string  `json:"createdAt"`
	Active     bool    `json:"active"`
}

// Public is what the person with the link sees.
type Public struct {
	Title          string `json:"title"`
	ExpiresAt      string `json:"expiresAt"`
	RemainingBytes int64  `json:"remainingBytes"`
	RemainingFiles int    `json:"remainingFiles"`
	MaxChunk       int64  `json:"chunkSize"`
}

// New describes a link to create.
type New struct {
	AreaID     string `json:"areaId"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	ValidHours int    `json:"validHours"`
	MaxBytes   int64  `json:"maxBytes"`
	MaxFiles   int    `json:"maxFiles"`
}

// Service manages links.
type Service struct {
	DB    *sql.DB
	Files *files.Service
	mu    sync.Mutex // serializes limit checks of starting and finishing uploads
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

const cols = `id,owner_id,area_id,path,title,expires_at,max_bytes,max_files,used_bytes,used_files,revoked_at,last_used_at,created_at`

func scan(row interface{ Scan(...any) error }) (*Request, error) {
	var r Request
	if err := row.Scan(&r.ID, &r.OwnerID, &r.AreaID, &r.Path, &r.Title, &r.ExpiresAt, &r.MaxBytes, &r.MaxFiles,
		&r.UsedBytes, &r.UsedFiles, &r.RevokedAt, &r.LastUsedAt, &r.CreatedAt); err != nil {
		return nil, err
	}
	r.Active = r.RevokedAt == nil && r.ExpiresAt > time.Now().UTC().Format(tsLayout) &&
		r.UsedFiles < r.MaxFiles && r.UsedBytes < r.MaxBytes
	return &r, nil
}

func (s *Service) audit(ctx context.Context, actor, action string, r *Request, err error, details map[string]any) {
	target := ""
	if r != nil {
		target = r.AreaID + ":" + r.Path
	}
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: action, Target: target, Success: err == nil, Details: details})
}

// Create makes a link into a folder the owner can write to. The token is returned
// once and never stored.
func (s *Service) Create(ctx context.Context, a files.Actor, n New) (_ *Request, token string, err error) {
	if a.Role == files.RoleGuest {
		return nil, "", files.ErrAccessDenied
	}
	n.Title = strings.TrimSpace(n.Title)
	life := time.Duration(n.ValidHours) * time.Hour
	if n.Title == "" || utf8.RuneCountInString(n.Title) > MaxTitleRunes || strings.ContainsAny(n.Title, "\x00\r\n") ||
		life < MinLifetime || life > MaxLifetime || n.MaxBytes <= 0 || n.MaxBytes > MaxBytes || n.MaxFiles <= 0 || n.MaxFiles > MaxFiles {
		return nil, "", ErrInvalid
	}
	parts, err := storage.CleanRelative(n.Path)
	if err != nil {
		return nil, "", err
	}
	n.Path = strings.Join(parts, "/")
	if err := s.Files.CheckWritableFolder(ctx, a, n.AreaID, n.Path); err != nil {
		return nil, "", err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, "", err
	}
	token = base64.RawURLEncoding.EncodeToString(raw[:])
	id := storage.NewUUID()
	expires := time.Now().UTC().Add(life).Format(tsLayout)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO file_requests(id,token_hash,owner_id,area_id,path,title,expires_at,max_bytes,max_files) VALUES(?,?,?,?,?,?,?,?,?)`,
		id, hashToken(token), a.ID, n.AreaID, n.Path, n.Title, expires, n.MaxBytes, n.MaxFiles)
	r, _ := s.get(ctx, id)
	s.audit(ctx, a.ID, "drop.created", r, err, map[string]any{"expiresAt": expires, "maxBytes": n.MaxBytes, "maxFiles": n.MaxFiles})
	if err != nil {
		return nil, "", err
	}
	return r, token, nil
}

func (s *Service) get(ctx context.Context, id string) (*Request, error) {
	r, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM file_requests WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// List returns the caller's links, newest first (all of them for admins).
func (s *Service) List(ctx context.Context, a files.Actor) ([]Request, error) {
	q, args := `SELECT `+cols+` FROM file_requests`, []any{}
	if a.Role != files.RoleAdmin {
		q += ` WHERE owner_id=?`
		args = append(args, a.ID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY created_at DESC, rowid DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// Revoke disables a link at once (its owner or an admin). Files already received stay.
func (s *Service) Revoke(ctx context.Context, a files.Actor, id string) (err error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if r.OwnerID != a.ID && a.Role != files.RoleAdmin {
		return ErrNotFound
	}
	defer func() { s.audit(ctx, a.ID, "drop.revoked", r, err, map[string]any{"requestId": id}) }()
	_, err = s.DB.ExecContext(ctx, `UPDATE file_requests SET revoked_at=COALESCE(revoked_at,?) WHERE id=?`, time.Now().UTC().Format(tsLayout), id)
	return err
}

// resolve finds an active link and its owner, for the public side.
func (s *Service) resolve(ctx context.Context, token string) (*Request, files.Actor, error) {
	if len(token) < 40 || len(token) > 64 {
		return nil, files.Actor{}, ErrNotFound
	}
	r, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM file_requests WHERE token_hash=?`, hashToken(token)))
	if err != nil || r.RevokedAt != nil || r.ExpiresAt <= time.Now().UTC().Format(tsLayout) {
		return nil, files.Actor{}, ErrNotFound
	}
	var role, status string
	if err := s.DB.QueryRowContext(ctx, `SELECT role,status FROM users WHERE id=?`, r.OwnerID).Scan(&role, &status); err != nil || status != "active" || role == files.RoleGuest {
		return nil, files.Actor{}, ErrNotFound // a disabled owner's links stop working
	}
	return r, files.Actor{ID: r.OwnerID, Role: role}, nil
}

func (s *Service) pending(ctx context.Context, id string) (bytes int64, n int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes),0), COUNT(*) FROM drop_uploads WHERE request_id=?`, id).Scan(&bytes, &n)
	return
}

// Info is the public description of a link.
func (s *Service) Info(ctx context.Context, token string) (*Public, error) {
	r, _, err := s.resolve(ctx, token)
	if err != nil {
		return nil, err
	}
	pb, pn, err := s.pending(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	return &Public{Title: r.Title, ExpiresAt: r.ExpiresAt, RemainingBytes: max(0, r.MaxBytes-r.UsedBytes-pb),
		RemainingFiles: max(0, r.MaxFiles-r.UsedFiles-pn), MaxChunk: files.MaxChunk}, nil
}

// StartUpload opens a resumable upload into the link's folder.
func (s *Service) StartUpload(ctx context.Context, token, name string, size int64, modified string) (*files.Upload, error) {
	r, owner, err := s.resolve(ctx, token)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pb, pn, err := s.pending(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	if size < 0 || r.UsedFiles+pn >= r.MaxFiles || r.UsedBytes+pb+size > r.MaxBytes {
		return nil, ErrLimit
	}
	u, err := s.Files.CreateUpload(ctx, owner, files.NewUpload{AreaID: r.AreaID, Dir: r.Path, Name: name, Size: size, OnConflict: "rename", Modified: modified, Kind: "drop"})
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO drop_uploads(upload_id,request_id,size_bytes) VALUES(?,?,?)`, u.ID, r.ID, size); err != nil {
		_ = s.Files.AbortUpload(ctx, owner, u.ID)
		return nil, err
	}
	return u, nil
}

// upload checks that an upload session was opened through this link.
func (s *Service) upload(ctx context.Context, token, id string) (*Request, files.Actor, error) {
	r, owner, err := s.resolve(ctx, token)
	if err != nil {
		return nil, owner, err
	}
	var rid string
	if err := s.DB.QueryRowContext(ctx, `SELECT request_id FROM drop_uploads WHERE upload_id=?`, id).Scan(&rid); err != nil || rid != r.ID {
		return nil, owner, ErrUpload
	}
	return r, owner, nil
}

// UploadState returns how much of an upload arrived (to resume it).
func (s *Service) UploadState(ctx context.Context, token, id string) (*files.Upload, error) {
	_, owner, err := s.upload(ctx, token, id)
	if err != nil {
		return nil, err
	}
	return s.Files.GetUpload(ctx, owner, id)
}

// PutChunk writes part of an upload.
func (s *Service) PutChunk(ctx context.Context, token, id string, offset, length int64, body interface{ Read([]byte) (int, error) }) (*files.Upload, error) {
	_, owner, err := s.upload(ctx, token, id)
	if err != nil {
		return nil, err
	}
	return s.Files.PutChunk(ctx, owner, id, offset, length, body)
}

// Complete publishes an upload. The final name (" (2)" when taken) is not
// returned: the person with the link must not learn what the folder holds.
func (s *Service) Complete(ctx context.Context, token, id string) error {
	r, owner, err := s.upload(ctx, token, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var size int64
	if err := s.DB.QueryRowContext(ctx, `SELECT size_bytes FROM drop_uploads WHERE upload_id=?`, id).Scan(&size); err != nil {
		return ErrUpload
	}
	res, err := s.Files.CompleteUpload(ctx, owner, id, "rename")
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE file_requests SET used_bytes=used_bytes+?, used_files=used_files+1, last_used_at=? WHERE id=?`,
		size, time.Now().UTC().Format(tsLayout), r.ID)
	s.audit(ctx, "drop:"+r.ID, "drop.received", r, err, map[string]any{"name": res.Entry.Name, "size": size})
	return err
}

// Abort cancels an upload started through the link.
func (s *Service) Abort(ctx context.Context, token, id string) error {
	_, owner, err := s.upload(ctx, token, id)
	if err != nil {
		return err
	}
	return s.Files.AbortUpload(ctx, owner, id)
}
