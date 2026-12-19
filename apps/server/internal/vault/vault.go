// Package vault is the per-user encrypted vault ("caja fuerte", ADR-0033).
//
// Encryption happens on the server: it protects the data at rest (a stolen or
// copied disk, another account, the administrator browsing the area, backups of
// the folder) but NOT from whoever controls the server while a vault is open,
// so it is never presented as end-to-end encryption. Opening a vault takes its
// own passphrase (not the login password); the master key then lives only in
// memory, bound to that login session, for a few minutes. Names, contents and
// times are encrypted; nothing of a vault reaches thumbnails, search, the
// duplicate finder, ZIP, versions, the trash or logs.
package vault

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Limits and timings.
const (
	IdleTimeout    = 15 * time.Minute // an open vault closes after this long unused
	MaxOpen        = 2 * time.Hour    // and always after this long
	MaxFailures    = 5                // wrong passphrases before a pause
	FailurePause   = 15 * time.Minute
	MaxFileSize    = int64(1) << 40
	MaxChunk       = files.MaxChunk
	PartialTTL     = 7 * 24 * time.Hour
	tsLayout       = "2006-01-02T15:04:05.000Z"
	minRecoveryLen = 20
)

// Errors.
var (
	ErrNoVault      = errors.New("you have no vault yet")
	ErrExists       = errors.New("you already have a vault")
	ErrLocked       = errors.New("the vault is closed: open it with its passphrase")
	ErrWrongSecret  = errors.New("wrong vault passphrase or recovery key")
	ErrSameAsLogin  = errors.New("the vault passphrase must differ from the login password")
	ErrNotFound     = errors.New("vault file not found")
	ErrInvalid      = errors.New("invalid vault request")
	ErrBusy         = errors.New("another part of this file is being written")
	ErrIncomplete   = errors.New("the file has not been fully received")
	ErrDamaged      = errors.New("the encrypted data is damaged or was altered")
	ErrOffset       = errors.New("chunk offset does not match")
	ErrNotConfirmed = errors.New("the loss warning must be accepted")
)

// ThrottledError: too many wrong passphrases; try again after Until.
type ThrottledError struct{ Until time.Time }

func (e *ThrottledError) Error() string {
	return "too many wrong passphrases; vault paused until " + e.Until.Format(time.RFC3339)
}

// Status describes the caller's vault.
type Status struct {
	Exists      bool    `json:"exists"`
	Open        bool    `json:"open"`
	AreaID      *string `json:"areaId"`
	Files       int     `json:"files"`
	Bytes       int64   `json:"bytes"`
	OpenUntil   *string `json:"openUntil"`
	PausedUntil *string `json:"pausedUntil"`
	CreatedAt   *string `json:"createdAt"`
}

// File is a vault entry as its owner sees it, once the vault is open.
type File struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Size      int64   `json:"size"`
	Received  int64   `json:"received"`
	State     string  `json:"state"`
	Modified  *string `json:"modified"`
	CreatedAt string  `json:"createdAt"`
	ChunkSize int64   `json:"chunkSize"`
}

type session struct {
	userID string
	key    []byte
	idle   time.Time
	hard   time.Time
}

// Service manages vaults.
type Service struct {
	DB    *sql.DB
	Files *files.Service
	Log   *slog.Logger

	once  sync.Once
	mu    sync.Mutex
	open  map[string]*session // by login session id
	kdf   chan struct{}       // one Argon2id (64 MiB) at a time
	work  chan struct{}       // bounded chunk encryption (memory)
	busy  sync.Map            // file id → *sync.Mutex
	nowFn func() time.Time    // tests
}

func (s *Service) init() {
	s.once.Do(func() {
		s.open = map[string]*session{}
		s.kdf = make(chan struct{}, 1)
		s.work = make(chan struct{}, 2)
	})
}

func (s *Service) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

type record struct {
	areaID, kdf, createdAt  string
	salt, wrapped, recovery []byte
	failures                int
	pausedUntil             sql.NullString
}

func (s *Service) record(ctx context.Context, userID string) (*record, error) {
	var r record
	err := s.DB.QueryRowContext(ctx, `SELECT area_id,kdf,salt,wrapped_key,recovery_key,failed_attempts,locked_until,created_at FROM vaults WHERE user_id=?`, userID).
		Scan(&r.areaID, &r.kdf, &r.salt, &r.wrapped, &r.recovery, &r.failures, &r.pausedUntil, &r.createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoVault
	}
	return &r, err
}

func (s *Service) audit(ctx context.Context, userID, action string, err error, details map[string]any) {
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: userID, Action: action, Target: "vault", Success: err == nil, Details: details})
}

// Status returns the caller's vault state.
func (s *Service) Status(ctx context.Context, a files.Actor, sessionID string) (*Status, error) {
	s.init()
	st := &Status{}
	r, err := s.record(ctx, a.ID)
	if errors.Is(err, ErrNoVault) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	st.Exists, st.AreaID, st.CreatedAt = true, &r.areaID, &r.createdAt
	if r.pausedUntil.Valid && r.pausedUntil.String > ts(s.now()) {
		st.PausedUntil = &r.pausedUntil.String
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size_bytes),0) FROM vault_files WHERE user_id=? AND state='ready'`, a.ID).Scan(&st.Files, &st.Bytes); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if v := s.alive(sessionID, a.ID); v != nil {
		st.Open = true
		u := ts(minTime(v.idle, v.hard))
		st.OpenUntil = &u
	}
	s.mu.Unlock()
	return st, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// alive returns the open vault of a session (s.mu held), forgetting expired ones.
func (s *Service) alive(sessionID, userID string) *session {
	now := s.now()
	for id, v := range s.open {
		if now.After(v.idle) || now.After(v.hard) {
			clear(v.key)
			delete(s.open, id)
		}
	}
	v := s.open[sessionID]
	if v == nil || v.userID != userID {
		return nil
	}
	return v
}

// key returns the master key of an open vault and extends its idle time.
func (s *Service) key(sessionID, userID string) ([]byte, error) {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.alive(sessionID, userID)
	if v == nil {
		return nil, ErrLocked
	}
	v.idle = s.now().Add(IdleTimeout)
	return append([]byte(nil), v.key...), nil
}

func (s *Service) remember(sessionID, userID string, key []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.open[sessionID]; old != nil {
		clear(old.key)
	}
	now := s.now()
	s.open[sessionID] = &session{userID: userID, key: key, idle: now.Add(IdleTimeout), hard: now.Add(MaxOpen)}
}

// LockSession closes the vault opened by a login session (logout, lock button).
func (s *Service) LockSession(sessionID string) {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.open[sessionID]; v != nil {
		clear(v.key)
		delete(s.open, sessionID)
	}
}

// LockUser closes every open vault of a user (password reset, account disabled).
func (s *Service) LockUser(userID string) {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, v := range s.open {
		if v.userID == userID {
			clear(v.key)
			delete(s.open, id)
		}
	}
}

// checkPassphrase applies the password policy and refuses the login password.
func (s *Service) checkPassphrase(ctx context.Context, userID, pass string) error {
	var username, hash string
	if err := s.DB.QueryRowContext(ctx, `SELECT username,password_hash FROM users WHERE id=?`, userID).Scan(&username, &hash); err != nil {
		return err
	}
	if err := auth.CheckPasswordPolicy(pass, username); err != nil {
		return err
	}
	if ok, _, _ := auth.VerifyPassword(pass, hash, auth.Argon2Params{}); ok {
		return ErrSameAsLogin
	}
	return nil
}

func (s *Service) derive(pass string, salt []byte, kdf string) ([]byte, error) {
	s.init()
	s.kdf <- struct{}{}
	defer func() { <-s.kdf }()
	return kek(pass, salt, kdf)
}

// Create makes the caller's vault, keeping its blobs in an area where the
// caller can write. It returns the recovery key, shown once.
func (s *Service) Create(ctx context.Context, a files.Actor, sessionID, areaID, path, pass string, accepted bool) (recovery string, err error) {
	if a.Role == files.RoleGuest {
		return "", files.ErrAccessDenied
	}
	if !accepted {
		return "", ErrNotConfirmed
	}
	if _, err := s.record(ctx, a.ID); err == nil {
		return "", ErrExists
	} else if !errors.Is(err, ErrNoVault) {
		return "", err
	}
	if err := s.checkPassphrase(ctx, a.ID, pass); err != nil {
		return "", err
	}
	if err := s.Files.CheckVaultArea(ctx, a, areaID, path); err != nil {
		return "", err
	}
	master, salt, secret := randBytes(keyLen), randBytes(16), randBytes(keyLen)
	k, err := s.derive(pass, salt, kdfLabel)
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO vaults(user_id,area_id,kdf,salt,wrapped_key,recovery_key) VALUES(?,?,?,?,?,?)`,
		a.ID, areaID, kdfLabel, salt, seal(k, master, "vault-key|"+a.ID), seal(recoveryKEK(secret), master, "vault-recovery|"+a.ID))
	s.audit(ctx, a.ID, "vault.created", err, map[string]any{"areaId": areaID})
	if err != nil {
		return "", err
	}
	s.remember(sessionID, a.ID, master)
	return formatRecovery(secret), nil
}

// failed counts a wrong secret and pauses the vault after MaxFailures.
func (s *Service) failed(ctx context.Context, userID string, r *record) error {
	n := r.failures + 1
	var until any
	if n >= MaxFailures {
		t := s.now().Add(FailurePause)
		until, n = ts(t), 0
		_, _ = s.DB.ExecContext(ctx, `UPDATE vaults SET failed_attempts=?, locked_until=? WHERE user_id=?`, n, until, userID)
		s.audit(ctx, userID, "vault.paused", errors.New("too many wrong passphrases"), nil)
		return &ThrottledError{Until: t}
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE vaults SET failed_attempts=? WHERE user_id=?`, n, userID)
	return ErrWrongSecret
}

func (s *Service) paused(r *record) error {
	if r.pausedUntil.Valid && r.pausedUntil.String > ts(s.now()) {
		t, _ := time.Parse(tsLayout, r.pausedUntil.String)
		return &ThrottledError{Until: t}
	}
	return nil
}

// masterFromPassphrase checks the passphrase, counting failures.
func (s *Service) masterFromPassphrase(ctx context.Context, userID, pass string) ([]byte, *record, error) {
	r, err := s.record(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.paused(r); err != nil {
		return nil, nil, err
	}
	k, err := s.derive(pass, r.salt, r.kdf)
	if err != nil {
		return nil, nil, err
	}
	master, err := open(k, r.wrapped, "vault-key|"+userID)
	if err != nil {
		return nil, nil, s.failed(ctx, userID, r)
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE vaults SET failed_attempts=0, locked_until=NULL WHERE user_id=?`, userID)
	return master, r, nil
}

// Open opens the caller's vault for this login session.
func (s *Service) Open(ctx context.Context, a files.Actor, sessionID, pass string) error {
	master, _, err := s.masterFromPassphrase(ctx, a.ID, pass)
	if errors.Is(err, ErrNoVault) {
		return err
	}
	s.audit(ctx, a.ID, "vault.opened", err, nil)
	if err != nil {
		return err
	}
	s.remember(sessionID, a.ID, master)
	return nil
}

// ChangePassphrase rewraps the master key under a new passphrase.
func (s *Service) ChangePassphrase(ctx context.Context, a files.Actor, current, next string) error {
	master, _, err := s.masterFromPassphrase(ctx, a.ID, current)
	if err != nil {
		return err
	}
	defer clear(master)
	if err := s.checkPassphrase(ctx, a.ID, next); err != nil {
		return err
	}
	salt := randBytes(16)
	k, err := s.derive(next, salt, kdfLabel)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE vaults SET kdf=?, salt=?, wrapped_key=?, updated_at=? WHERE user_id=?`,
		kdfLabel, salt, seal(k, master, "vault-key|"+a.ID), ts(s.now()), a.ID)
	s.audit(ctx, a.ID, "vault.passphrase_changed", err, nil)
	return err
}

// Recover sets a new passphrase with the recovery key, issues a new recovery
// key (the old one stops working) and opens the vault.
func (s *Service) Recover(ctx context.Context, a files.Actor, sessionID, recoveryKey, next string) (string, error) {
	r, err := s.record(ctx, a.ID)
	if err != nil {
		return "", err
	}
	if err := s.paused(r); err != nil {
		return "", err
	}
	if len(strings.TrimSpace(recoveryKey)) < minRecoveryLen {
		return "", s.failed(ctx, a.ID, r)
	}
	secret, err := parseRecovery(recoveryKey)
	if err != nil {
		return "", s.failed(ctx, a.ID, r)
	}
	master, err := open(recoveryKEK(secret), r.recovery, "vault-recovery|"+a.ID)
	if err != nil {
		s.audit(ctx, a.ID, "vault.recovered", err, nil)
		return "", s.failed(ctx, a.ID, r)
	}
	if err := s.checkPassphrase(ctx, a.ID, next); err != nil {
		return "", err
	}
	salt, newSecret := randBytes(16), randBytes(keyLen)
	k, err := s.derive(next, salt, kdfLabel)
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE vaults SET kdf=?, salt=?, wrapped_key=?, recovery_key=?, failed_attempts=0, locked_until=NULL, updated_at=? WHERE user_id=?`,
		kdfLabel, salt, seal(k, master, "vault-key|"+a.ID), seal(recoveryKEK(newSecret), master, "vault-recovery|"+a.ID), ts(s.now()), a.ID)
	s.audit(ctx, a.ID, "vault.recovered", err, nil)
	if err != nil {
		return "", err
	}
	s.remember(sessionID, a.ID, master)
	return formatRecovery(newSecret), nil
}

// fileRow is a vault_files record.
type fileRow struct {
	id, areaID, state, createdAt string
	name, fkey, mod              []byte
	size, received               int64
}

func (s *Service) row(ctx context.Context, userID, id string) (*fileRow, error) {
	var f fileRow
	err := s.DB.QueryRowContext(ctx, `SELECT id,area_id,state,created_at,name_sealed,file_key,modified_sealed,size_bytes,received_bytes FROM vault_files WHERE id=? AND user_id=?`, id, userID).
		Scan(&f.id, &f.areaID, &f.state, &f.createdAt, &f.name, &f.fkey, &f.mod, &f.size, &f.received)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &f, err
}

func (s *Service) view(master []byte, f *fileRow) (*File, error) {
	name, err := open(master, f.name, "vault-name|"+f.id)
	if err != nil {
		return nil, ErrDamaged
	}
	out := &File{ID: f.id, Name: string(name), Size: f.size, Received: f.received, State: f.state, CreatedAt: f.createdAt, ChunkSize: 4 << 20}
	if f.mod != nil {
		if m, err := open(master, f.mod, "vault-mod|"+f.id); err == nil {
			v := string(m)
			out.Modified = &v
		}
	}
	return out, nil
}

// List returns the files of the caller's open vault, by name.
func (s *Service) List(ctx context.Context, a files.Actor, sessionID string) ([]File, error) {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return nil, err
	}
	defer clear(master)
	rows, err := s.DB.QueryContext(ctx, `SELECT id,area_id,state,created_at,name_sealed,file_key,modified_sealed,size_bytes,received_bytes FROM vault_files WHERE user_id=? ORDER BY created_at DESC`, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		var f fileRow
		if err := rows.Scan(&f.id, &f.areaID, &f.state, &f.createdAt, &f.name, &f.fkey, &f.mod, &f.size, &f.received); err != nil {
			return nil, err
		}
		v, err := s.view(master, &f)
		if err != nil {
			v = &File{ID: f.id, Name: "?", Size: f.size, State: "damaged", CreatedAt: f.createdAt}
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

// StartUpload registers a file to be sent in chunks; nothing of it touches the
// disk unencrypted.
func (s *Service) StartUpload(ctx context.Context, a files.Actor, sessionID, name string, size int64, modified string) (*File, error) {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return nil, err
	}
	defer clear(master)
	r, err := s.record(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if err := storage.ValidateName(name); err != nil {
		return nil, err
	}
	if size < 0 || size > MaxFileSize {
		return nil, ErrInvalid
	}
	var mod []byte
	id := storage.NewUUID()
	if modified != "" {
		t, err := time.Parse(time.RFC3339Nano, modified)
		if err != nil {
			return nil, ErrInvalid
		}
		mod = seal(master, []byte(t.UTC().Format(time.RFC3339)), "vault-mod|"+id)
	}
	fkey := randBytes(keyLen)
	defer clear(fkey)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO vault_files(id,user_id,area_id,name_sealed,file_key,size_bytes,modified_sealed) VALUES(?,?,?,?,?,?,?)`,
		id, a.ID, r.areaID, seal(master, []byte(name), "vault-name|"+id), seal(master, fkey, "vault-file|"+id), size, mod)
	if err != nil {
		return nil, err
	}
	f, err := s.row(ctx, a.ID, id)
	if err != nil {
		return nil, err
	}
	return s.view(master, f)
}

func (s *Service) lockFile(id string) (func(), error) {
	m, _ := s.busy.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, ErrBusy
	}
	return mu.Unlock, nil
}

// PutChunk encrypts and stores plaintext bytes starting at offset, which must
// be where the previous chunk ended (a multiple of 64 KiB). Chunks are whole
// multiples of 64 KiB except the last one.
func (s *Service) PutChunk(ctx context.Context, a files.Actor, sessionID, id string, offset, length int64, body io.Reader) (*File, error) {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return nil, err
	}
	defer clear(master)
	unlock, err := s.lockFile(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	f, err := s.row(ctx, a.ID, id)
	if err != nil {
		return nil, err
	}
	if f.state != "partial" {
		return nil, ErrInvalid
	}
	if offset != f.received {
		return nil, &files.OffsetError{Expected: f.received}
	}
	if length <= 0 || length > MaxChunk || offset+length > f.size || (offset+length != f.size && length%segSize != 0) {
		return nil, ErrInvalid
	}
	s.init()
	s.work <- struct{}{}
	defer func() { <-s.work }()
	plain := make([]byte, length)
	defer clear(plain)
	if _, err := io.ReadFull(body, plain); err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	if k, _ := body.Read(make([]byte, 1)); k > 0 {
		return nil, files.ErrSizeExceeded
	}
	fkey, err := open(master, f.fkey, "vault-file|"+id)
	if err != nil {
		return nil, ErrDamaged
	}
	defer clear(fkey)
	ct := encryptRange(fkey, offset, f.size, plain)
	at := cipherOffset(offset)
	if offset == 0 {
		at = 0 // the first chunk carries the header
	}
	if err := s.Files.VaultAppend(ctx, a, f.areaID, id, at, ct); err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE vault_files SET received_bytes=?, updated_at=? WHERE id=? AND received_bytes=?`, offset+length, ts(s.now()), id, offset); err != nil {
		return nil, err
	}
	f.received = offset + length
	return s.view(master, f)
}

// Complete finishes an upload once every byte arrived.
func (s *Service) Complete(ctx context.Context, a files.Actor, sessionID, id string) (*File, error) {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return nil, err
	}
	defer clear(master)
	unlock, err := s.lockFile(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	f, err := s.row(ctx, a.ID, id)
	if err != nil {
		return nil, err
	}
	if f.state == "ready" {
		return s.view(master, f)
	}
	if f.received != f.size {
		return nil, ErrIncomplete
	}
	if f.size == 0 { // an empty file still has its header and one sealed segment
		fkey, err := open(master, f.fkey, "vault-file|"+id)
		if err != nil {
			return nil, ErrDamaged
		}
		err = s.Files.VaultAppend(ctx, a, f.areaID, id, 0, encryptRange(fkey, 0, 0, []byte{}))
		clear(fkey)
		if err != nil {
			return nil, err
		}
	}
	if err := s.Files.VaultCommit(ctx, f.areaID, a.ID, id, cipherSize(f.size)); err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE vault_files SET state='ready', updated_at=? WHERE id=?`, ts(s.now()), id); err != nil {
		return nil, err
	}
	s.audit(ctx, a.ID, "vault.file_added", nil, map[string]any{"fileId": id, "size": f.size})
	f.state = "ready"
	return s.view(master, f)
}

// Reader decrypts a vault file; every segment is authenticated before any of
// its bytes are returned, and a missing or extra segment is an error.
type Reader struct {
	src    io.ReadCloser
	fkey   []byte
	size   int64
	idx    int64
	last   int64
	buf    []byte
	out    []byte
	done   bool
	header bool
}

// Read implements io.Reader.
func (r *Reader) Read(p []byte) (int, error) {
	for len(r.out) == 0 {
		if r.done {
			return 0, io.EOF
		}
		if err := r.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.out)
	r.out = r.out[n:]
	return n, nil
}

func (r *Reader) next() error {
	if !r.header {
		h := make([]byte, hdrLen)
		if _, err := io.ReadFull(r.src, h); err != nil || string(h[:len(header)]) != header || h[len(header)] != segExp {
			return ErrDamaged
		}
		r.header = true
	}
	want := int64(segSize)
	if r.idx == r.last {
		want = r.size - r.idx*segSize
	}
	ct := r.buf[:want+tagSize]
	if _, err := io.ReadFull(r.src, ct); err != nil {
		return ErrDamaged
	}
	plain, err := gcm(r.fkey).Open(ct[:0], segNonce(uint64(r.idx), r.idx == r.last), ct, nil)
	if err != nil {
		return ErrDamaged
	}
	r.out = plain
	if r.idx == r.last {
		var extra [1]byte
		if k, _ := r.src.Read(extra[:]); k > 0 {
			return ErrDamaged
		}
		r.done = true
	}
	r.idx++
	return nil
}

// Close releases the blob and forgets the key.
func (r *Reader) Close() error {
	clear(r.fkey)
	return r.src.Close()
}

// OpenFile returns a file's metadata and a decrypting reader.
func (s *Service) OpenFile(ctx context.Context, a files.Actor, sessionID, id string) (*File, *Reader, error) {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return nil, nil, err
	}
	defer clear(master)
	f, err := s.row(ctx, a.ID, id)
	if err != nil {
		return nil, nil, err
	}
	if f.state != "ready" {
		return nil, nil, ErrIncomplete
	}
	v, err := s.view(master, f)
	if err != nil {
		return nil, nil, err
	}
	fkey, err := open(master, f.fkey, "vault-file|"+id)
	if err != nil {
		return nil, nil, ErrDamaged
	}
	src, err := s.Files.VaultOpen(ctx, f.areaID, a.ID, id)
	if err != nil {
		clear(fkey)
		return nil, nil, err
	}
	if st, err := src.Stat(); err != nil || st.Size() != cipherSize(f.size) {
		clear(fkey)
		src.Close()
		return nil, nil, ErrDamaged
	}
	return v, &Reader{src: src, fkey: fkey, size: f.size, last: segments(f.size) - 1, buf: make([]byte, segSize+tagSize)}, nil
}

// Rename changes a file's (encrypted) name.
func (s *Service) Rename(ctx context.Context, a files.Actor, sessionID, id, name string) (*File, error) {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return nil, err
	}
	defer clear(master)
	name = strings.TrimSpace(name)
	if err := storage.ValidateName(name); err != nil {
		return nil, err
	}
	f, err := s.row(ctx, a.ID, id)
	if err != nil {
		return nil, err
	}
	f.name = seal(master, []byte(name), "vault-name|"+id)
	if _, err := s.DB.ExecContext(ctx, `UPDATE vault_files SET name_sealed=?, updated_at=? WHERE id=?`, f.name, ts(s.now()), id); err != nil {
		return nil, err
	}
	return s.view(master, f)
}

// Delete permanently deletes a vault file (or an unfinished upload). There is
// no trash inside the vault: the caller confirms first.
func (s *Service) Delete(ctx context.Context, a files.Actor, sessionID, id string) error {
	master, err := s.key(sessionID, a.ID)
	if err != nil {
		return err
	}
	clear(master)
	unlock, err := s.lockFile(id)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.row(ctx, a.ID, id)
	if err != nil {
		return err
	}
	if err := s.Files.VaultRemove(ctx, f.areaID, a.ID, id); err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM vault_files WHERE id=?`, id)
	s.audit(ctx, a.ID, "vault.file_deleted", err, map[string]any{"fileId": id})
	return err
}

// ExpirePartial removes uploads into vaults abandoned for PartialTTL.
func (s *Service) ExpirePartial(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,user_id,area_id FROM vault_files WHERE state='partial' AND updated_at<?`, ts(s.now().Add(-PartialTTL)))
	if err != nil {
		return
	}
	type p struct{ id, user, area string }
	var list []p
	for rows.Next() {
		var x p
		if rows.Scan(&x.id, &x.user, &x.area) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		if err := s.Files.VaultRemove(ctx, x.area, x.user, x.id); err == nil {
			_, _ = s.DB.ExecContext(ctx, `DELETE FROM vault_files WHERE id=? AND state='partial'`, x.id)
		}
	}
}
