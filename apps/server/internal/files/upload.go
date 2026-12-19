package files

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Upload limits (ADR-0016).
const (
	MaxChunk  = 16 << 20
	ChunkSize = 8 << 20 // suggested to clients
	UploadTTL = 7 * 24 * time.Hour
)

// Upload errors.
var (
	ErrUploadNotFound   = errors.New("upload session not found")
	ErrUploadBusy       = errors.New("another chunk of this upload is being written")
	ErrUploadIncomplete = errors.New("upload is not complete yet")
	ErrHashMismatch     = errors.New("SHA-256 of the uploaded data does not match")
	ErrSizeExceeded     = errors.New("chunk exceeds the declared upload size or the chunk limit")
	ErrUploadInvalid    = errors.New("invalid upload parameters")
)

// OffsetError reports the offset the server expects next.
type OffsetError struct{ Expected int64 }

func (e *OffsetError) Error() string {
	return fmt.Sprintf("chunk offset does not match; expected %d", e.Expected)
}

// PolicyReplace moves an existing file to the trash and puts the upload in its
// place. Only uploads accept it.
const PolicyReplace Policy = "replace"

// Upload is an upload session as returned to clients.
type Upload struct {
	ID         string  `json:"id"`
	AreaID     string  `json:"areaId"`
	Dir        string  `json:"path"`
	Name       string  `json:"name"`
	Size       int64   `json:"size"`
	Received   int64   `json:"received"`
	ChunkSize  int64   `json:"chunkSize"`
	SHA256     string  `json:"sha256,omitempty"`
	OnConflict string  `json:"onConflict"`
	Modified   *string `json:"modified,omitempty"`
	CreatedAt  string  `json:"createdAt"`
	UpdatedAt  string  `json:"updatedAt"`

	userID string
	state  []byte
}

// NewUpload are the parameters of a new upload session.
type NewUpload struct {
	AreaID     string
	Dir        string
	Name       string
	Size       int64
	SHA256     string
	OnConflict string
	Modified   string // RFC 3339, optional
	// Kind says who opens the session: "" or "client" (apps), "drop" (file
	// request links) or "download" (download centre). Only client sessions are
	// listed by ListUploads.
	Kind string
}

// UploadResult is a published upload.
type UploadResult struct {
	Entry  Entry  `json:"entry"`
	SHA256 string `json:"sha256"`
}

type uploadRT struct {
	mu    sync.Mutex
	claim *claim
}

var hexSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

func partPath(id string) string { return filepath.Join(storage.UploadsDirName, id+".part") }

func (s *Service) rt(id string) *uploadRT {
	v, _ := s.uploads.LoadOrStore(id, &uploadRT{})
	return v.(*uploadRT)
}

func (s *Service) transferSlot(ctx context.Context) (func(), error) {
	s.semOnce.Do(func() {
		n := s.MaxTransfers
		if n < 1 {
			n = 4
		}
		s.sem = make(chan struct{}, n)
	})
	select {
	case s.sem <- struct{}{}:
		return func() { <-s.sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func newHash() hash.Hash { return sha256.New() }

func saveHash(h hash.Hash) []byte {
	b, err := h.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		panic(err) // sha256 always supports this
	}
	return b
}

func loadHash(state []byte) (hash.Hash, error) {
	h := newHash()
	if err := h.(encoding.BinaryUnmarshaler).UnmarshalBinary(state); err != nil {
		return nil, err
	}
	return h, nil
}

const uploadCols = `id,user_id,area_id,dir,name,size_bytes,received_bytes,COALESCE(sha256_expected,''),hash_state,on_conflict,modified_at,created_at,updated_at`

func scanUpload(sc interface{ Scan(...any) error }) (*Upload, error) {
	var u Upload
	var mod sql.NullString
	if err := sc.Scan(&u.ID, &u.userID, &u.AreaID, &u.Dir, &u.Name, &u.Size, &u.Received, &u.SHA256, &u.state,
		&u.OnConflict, &mod, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	if mod.Valid {
		u.Modified = &mod.String
	}
	u.ChunkSize = ChunkSize
	return &u, nil
}

func (s *Service) getUpload(ctx context.Context, id string) (*Upload, error) {
	u, err := scanUpload(s.DB.QueryRowContext(ctx, `SELECT `+uploadCols+` FROM uploads WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUploadNotFound
	}
	return u, err
}

// ownUpload returns the session if it belongs to the actor. With anyAdmin,
// admins may reach other users' sessions (to inspect or cancel, never to
// write into them).
func (s *Service) ownUpload(ctx context.Context, a Actor, id string, anyAdmin bool) (*Upload, error) {
	u, err := s.getUpload(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.userID != a.ID && !(anyAdmin && a.admin()) {
		return nil, ErrUploadNotFound
	}
	if !a.inScope(u.AreaID, u.Dir) {
		return nil, ErrUploadNotFound
	}
	return u, nil
}

// CreateUpload opens an upload session: checks permission, reserves the
// whole size and creates the partial file next to the destination.
func (s *Service) CreateUpload(ctx context.Context, a Actor, n NewUpload) (u *Upload, err error) {
	dir, err := clean(n.Dir)
	if err != nil {
		return nil, err
	}
	if err := storage.ValidateName(n.Name); err != nil {
		return nil, err
	}
	if (len(dir) == 0 && reserved(n.Name)) || hiddenTemp(n.Name) {
		return nil, storage.ErrInvalidPath
	}
	pol := Policy(n.OnConflict)
	if pol == "" {
		pol = PolicyFail
	}
	if pol != PolicyFail && pol != PolicyRename && pol != PolicyReplace {
		return nil, ErrUploadInvalid
	}
	kind := n.Kind
	if kind == "" {
		kind = "client"
	}
	if kind != "client" && kind != "drop" && kind != "download" {
		return nil, ErrUploadInvalid
	}
	sum := strings.ToLower(n.SHA256)
	if n.Size < 0 || (sum != "" && !hexSHA.MatchString(sum)) {
		return nil, ErrUploadInvalid
	}
	var mod any
	if n.Modified != "" {
		t, err := time.Parse(time.RFC3339Nano, n.Modified)
		if err != nil {
			return nil, ErrUploadInvalid
		}
		mod = t.UTC().Format(time.RFC3339Nano)
	}
	if _, err := s.need(ctx, a, n.AreaID, join(dir, n.Name), Write); err != nil {
		return nil, err
	}
	root, area, err := s.Storage.OpenRoot(ctx, n.AreaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, dir); err != nil {
		return nil, err
	}
	if err := requireDir(root, dir); err != nil {
		return nil, err
	}
	c, err := s.claimSpace(ctx, area, a.ID, n.Size, true)
	if err != nil {
		return nil, err
	}
	id := storage.NewUUID()
	defer func() {
		if err != nil {
			c.release()
			_ = root.Remove(partPath(id))
		}
	}()
	if err := root.Mkdir(storage.UploadsDirName, dirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, mapErr(err)
	}
	if fi, err := root.Lstat(storage.UploadsDirName); err != nil || !fi.IsDir() || storage.IsLinkLike(fi) {
		return nil, storage.ErrLinkNotAllowed
	}
	f, err := root.OpenFile(partPath(id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return nil, mapErr(err)
	}
	f.Close()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO uploads(id,user_id,area_id,dir,name,size_bytes,sha256_expected,hash_state,on_conflict,modified_at,kind)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, id, a.ID, n.AreaID, apiPath(dir), n.Name, n.Size, nullStr(sum), saveHash(newHash()), string(pol), mod, kind)
	if err != nil {
		return nil, err
	}
	s.rt(id).claim = c
	return s.getUpload(ctx, id)
}

// GetUpload returns one of the actor's sessions.
func (s *Service) GetUpload(ctx context.Context, a Actor, id string) (*Upload, error) {
	return s.ownUpload(ctx, a, id, true)
}

// ListUploads returns the actor's open sessions from apps, newest first
// (sessions of file request links and downloads are not theirs to resume).
func (s *Service) ListUploads(ctx context.Context, a Actor) ([]Upload, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+uploadCols+` FROM uploads WHERE user_id=? AND kind='client' ORDER BY created_at DESC`, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Upload{}
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		if a.inScope(u.AreaID, u.Dir) {
			out = append(out, *u)
		}
	}
	return out, rows.Err()
}

// PutChunk appends a chunk at offset. length is the declared body length
// (-1 if unknown). A chunk that was already fully received is accepted
// without writing, so retries are safe.
func (s *Service) PutChunk(ctx context.Context, a Actor, id string, offset, length int64, body io.Reader) (*Upload, error) {
	u, err := s.ownUpload(ctx, a, id, false)
	if err != nil {
		return nil, err
	}
	rt := s.rt(id)
	if !rt.mu.TryLock() {
		return nil, ErrUploadBusy
	}
	defer rt.mu.Unlock()
	if u, err = s.getUpload(ctx, id); err != nil { // re-read under the lock
		return nil, err
	}
	if length >= 0 && offset >= 0 && offset+length <= u.Received && length > 0 {
		return u, nil // duplicate of data we already have
	}
	if offset != u.Received {
		return nil, &OffsetError{Expected: u.Received}
	}
	if length > MaxChunk || (length >= 0 && offset+length > u.Size) {
		return nil, ErrSizeExceeded
	}
	release, err := s.transferSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	root, _, err := s.Storage.OpenRoot(ctx, u.AreaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile(partPath(id), os.O_WRONLY, filePerm)
	if err != nil {
		return nil, mapErr(err)
	}
	defer f.Close()
	h, err := loadHash(u.state)
	if err != nil {
		return nil, err
	}
	rollback := func() { _ = f.Truncate(u.Received) }
	if _, err := f.Seek(u.Received, io.SeekStart); err != nil {
		return nil, err
	}
	limit := min(u.Size-u.Received, MaxChunk)
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(ctxReader{ctx, body}, limit+1))
	switch {
	case err != nil:
		rollback()
		return nil, err
	case n > limit:
		rollback()
		return nil, ErrSizeExceeded
	case length >= 0 && n != length:
		rollback()
		return nil, io.ErrUnexpectedEOF
	}
	if err := f.Sync(); err != nil {
		rollback()
		return nil, err
	}
	// Only now, with the bytes durable, does the database say they arrived.
	err = s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE uploads SET received_bytes=?, hash_state=?, updated_at=? WHERE id=? AND received_bytes=?`,
			u.Received+n, saveHash(h), now(), id, u.Received)
		if err != nil {
			return err
		}
		if k, _ := res.RowsAffected(); k != 1 {
			return ErrUploadNotFound
		}
		return addDelta(ctx, tx, u.AreaID, n)
	})
	if err != nil {
		rollback()
		return nil, err
	}
	if rt.claim != nil {
		rt.claim.shrink(n)
	}
	return s.getUpload(ctx, id)
}

// CompleteUpload verifies and publishes a fully received upload. policy
// overrides the session's conflict policy when not empty.
func (s *Service) CompleteUpload(ctx context.Context, a Actor, id, policy string) (r *UploadResult, err error) {
	u, err := s.ownUpload(ctx, a, id, false)
	if err != nil {
		return nil, err
	}
	rt := s.rt(id)
	if !rt.mu.TryLock() {
		return nil, ErrUploadBusy
	}
	defer rt.mu.Unlock()
	if u, err = s.getUpload(ctx, id); err != nil {
		return nil, err
	}
	if u.Received != u.Size {
		return nil, ErrUploadIncomplete
	}
	pol := Policy(u.OnConflict)
	if policy != "" {
		pol = Policy(policy)
		if pol != PolicyFail && pol != PolicyRename && pol != PolicyReplace {
			return nil, ErrUploadInvalid
		}
	}
	dir, err := clean(u.Dir)
	if err != nil {
		return nil, err
	}
	owner := a
	if _, err := s.need(ctx, owner, u.AreaID, join(dir, u.Name), Write); err != nil {
		return nil, err
	}
	h, err := loadHash(u.state)
	if err != nil {
		return nil, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if u.SHA256 != "" && sum != u.SHA256 {
		_ = s.discard(ctx, u)
		s.audit(ctx, a, "file.upload_rejected", u.AreaID, apiPath(join(dir, u.Name)), ErrHashMismatch, nil)
		return nil, ErrHashMismatch
	}
	defer s.lock(u.AreaID)()
	defer func() {
		s.audit(ctx, a, "file.uploaded", u.AreaID, apiPath(join(dir, u.Name)), err, map[string]any{"size": u.Size, "sha256": sum})
	}()
	root, _, err := s.Storage.OpenRoot(ctx, u.AreaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, dir); err != nil {
		return nil, err
	}
	if err := requireDir(root, dir); err != nil {
		return nil, err
	}
	final := u.Name
	if pol == PolicyReplace {
		fi, err := root.Lstat(osPath(join(dir, u.Name)))
		switch {
		case err == nil && (fi.IsDir() || storage.IsLinkLike(fi)):
			return nil, ErrIsDirectory // never replace a folder or a link
		case err == nil:
			// Keep the old content as a version where enabled (ADR-0030), else trash it.
			kept, err := s.keepVersionLocked(ctx, owner, root, u.AreaID, join(dir, u.Name), "")
			if err != nil {
				return nil, err
			}
			if !kept {
				if _, err := s.trashLocked(ctx, owner, u.AreaID, join(dir, u.Name)); err != nil {
					return nil, err
				}
			}
		case !errors.Is(err, fs.ErrNotExist):
			return nil, mapErr(err)
		}
	} else if final, err = available(root, dir, u.Name, pol); err != nil {
		return nil, err
	}
	target := join(dir, final)
	if _, err := root.Lstat(osPath(target)); err == nil {
		return nil, ErrExists // appeared meanwhile; rename would replace it silently
	}
	if err := root.Rename(partPath(id), osPath(target)); err != nil {
		return nil, mapErr(err)
	}
	if u.Modified != nil {
		if t, err := time.Parse(time.RFC3339Nano, *u.Modified); err == nil {
			_ = root.Chtimes(osPath(target), t, t)
		}
	}
	// Bytes were added to the area delta chunk by chunk; now attribute the file.
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO file_usage(area_id,path_key,user_id,size_bytes) VALUES(?,?,?,?)
			ON CONFLICT(area_id,path_key) DO UPDATE SET user_id=excluded.user_id, size_bytes=excluded.size_bytes`,
			u.AreaID, pathKey(target), u.userID, u.Size); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE id=?`, id)
		return err
	}); err != nil {
		s.warn("upload published but accounting failed", "id", id, "err", err)
	}
	if rt.claim != nil {
		rt.claim.release()
	}
	s.uploads.Delete(id)
	fi, err := root.Lstat(osPath(target))
	if err != nil {
		return nil, mapErr(err)
	}
	return &UploadResult{Entry: entryOf(dir, fi), SHA256: sum}, nil
}

// AbortUpload cancels a session and deletes its partial data.
func (s *Service) AbortUpload(ctx context.Context, a Actor, id string) error {
	u, err := s.ownUpload(ctx, a, id, true)
	if err != nil {
		return err
	}
	// A client that cancels aborts its in-flight chunk and immediately sends
	// the DELETE; the server may still be finishing that chunk. Wait briefly
	// for it instead of answering "busy", which left the partial behind.
	rt := s.rt(id)
	deadline := time.Now().Add(abortWait)
	for !rt.mu.TryLock() {
		if time.Now().After(deadline) {
			return ErrUploadBusy
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer rt.mu.Unlock()
	return s.discard(ctx, u)
}

// abortWait bounds how long AbortUpload waits for a chunk in progress.
var abortWait = 10 * time.Second

// discard removes the partial file and the session. The partial is server
// temporary data, never a user's file.
func (s *Service) discard(ctx context.Context, u *Upload) error {
	if root, _, err := s.Storage.OpenRoot(ctx, u.AreaID); err == nil {
		if err := root.Remove(partPath(u.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			root.Close()
			return mapErr(err)
		}
		root.Close()
	} else if !errors.Is(err, storage.ErrAreaUnavailable) {
		return err
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE id=?`, u.ID); err != nil {
			return err
		}
		return addDelta(ctx, tx, u.AreaID, -u.Received)
	})
	if v, ok := s.uploads.LoadAndDelete(u.ID); ok {
		if c := v.(*uploadRT).claim; c != nil {
			c.release()
		}
	}
	return err
}

// RecoverUploads runs at start: aligns every partial file with what the
// database confirms and restores the reservations of open sessions.
func (s *Service) RecoverUploads(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+uploadCols+` FROM uploads`)
	if err != nil {
		s.warn("upload recovery: list failed", "err", err)
		return
	}
	var all []*Upload
	for rows.Next() {
		if u, err := scanUpload(rows); err == nil {
			all = append(all, u)
		}
	}
	rows.Close()
	for _, u := range all {
		root, area, err := s.Storage.OpenRoot(ctx, u.AreaID)
		if err != nil {
			continue // disk not connected: the session waits (and may expire)
		}
		fi, err := root.Lstat(partPath(u.ID))
		switch {
		case err == nil && fi.Mode().IsRegular() && fi.Size() >= u.Received:
			if fi.Size() > u.Received {
				if f, err := root.OpenFile(partPath(u.ID), os.O_WRONLY, filePerm); err == nil {
					_ = f.Truncate(u.Received)
					f.Close()
				}
			}
		default:
			// Confirmed data is missing: restart this session from zero.
			_ = root.Remove(partPath(u.ID))
			if f, err := root.OpenFile(partPath(u.ID), os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm); err == nil {
				f.Close()
			}
			_ = s.tx(ctx, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `UPDATE uploads SET received_bytes=0, hash_state=?, updated_at=? WHERE id=?`, saveHash(newHash()), now(), u.ID); err != nil {
					return err
				}
				return addDelta(ctx, tx, u.AreaID, -u.Received)
			})
			s.warn("upload restarted: partial data missing", "id", u.ID)
			u.Received = 0
		}
		root.Close()
		if c, err := s.claimSpace(ctx, area, u.userID, u.Size-u.Received, false); err == nil {
			s.rt(u.ID).claim = c
		}
	}
}

// ExpireUploads discards sessions idle for longer than UploadTTL and stray
// partial files with no session.
func (s *Service) ExpireUploads(ctx context.Context) {
	cutoff := time.Now().Add(-UploadTTL).UTC().Format("2006-01-02T15:04:05.000Z")
	rows, err := s.DB.QueryContext(ctx, `SELECT `+uploadCols+` FROM uploads WHERE updated_at < ?`, cutoff)
	if err != nil {
		return
	}
	var old []*Upload
	for rows.Next() {
		if u, err := scanUpload(rows); err == nil {
			old = append(old, u)
		}
	}
	rows.Close()
	for _, u := range old {
		if err := s.discard(ctx, u); err == nil {
			s.audit(ctx, Actor{ID: "system"}, "file.upload_expired", u.AreaID, strings.TrimPrefix(u.Dir+"/"+u.Name, "/"), nil, nil)
		}
	}
	areas, err := s.Storage.List(ctx)
	if err != nil {
		return
	}
	for _, a := range areas {
		root, _, err := s.Storage.OpenRoot(ctx, a.ID)
		if err != nil {
			continue
		}
		if f, err := root.Open(storage.UploadsDirName); err == nil {
			des, _ := f.ReadDir(-1)
			f.Close()
			for _, de := range des {
				id, ok := strings.CutSuffix(de.Name(), ".part")
				info, err := de.Info()
				if !ok || err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) < 24*time.Hour {
					continue
				}
				var x int
				if s.DB.QueryRowContext(ctx, `SELECT 1 FROM uploads WHERE id=?`, id).Scan(&x) == sql.ErrNoRows {
					_ = root.Remove(partPath(id))
				}
			}
		}
		root.Close()
	}
}
