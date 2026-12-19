// Package downloads is the download centre (ADR-0032): a persistent queue of
// HTTP/HTTPS downloads into the user's folders, with priorities, pause and
// resume, per-download speed limits, retries with backoff and SHA-256
// verification. Data goes through the resumable upload engine as the user who
// queued it (access, quota, os.Root, "name (2)" on conflict), so nothing is
// ever replaced and a download resumes where it stopped when the remote server
// supports ranges. Destinations inside the network are refused (guard.go).
// Downloaded files are never opened or executed.
package downloads

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Limits.
const (
	MaxActive       = 2                // downloads running at once (the N4020 has 2 cores)
	MaxPending      = 200              // unfinished downloads per user
	MaxAttempts     = 5                // automatic attempts before "failed"
	MaxUnknownSize  = int64(4) << 30   // a response without a length is staged up to this
	MaxSpeedLimit   = int64(1) << 40   // sanity bound of the per-download limit
	stallTimeout    = 90 * time.Second // no byte for this long: the attempt fails
	tsLayout        = "2006-01-02T15:04:05.000Z"
	chunkSize       = int64(4) << 20
	progressPersist = 2 * time.Second
)

// Errors.
var (
	ErrNotFound  = errors.New("download not found")
	ErrState     = errors.New("the download is not in a state that allows this")
	ErrQueueFull = errors.New("too many unfinished downloads")
	ErrInvalid   = errors.New("invalid download parameters")
)

// Download is one entry of the queue and its result log.
type Download struct {
	ID          string  `json:"id"`
	UserID      string  `json:"userId"`
	AreaID      string  `json:"areaId"`
	Path        string  `json:"path"`
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Priority    int     `json:"priority"`
	State       string  `json:"state"`
	Size        *int64  `json:"size"`
	Received    int64   `json:"received"`
	SHA256      *string `json:"sha256"`
	SpeedLimit  int64   `json:"speedLimit"`
	Attempts    int     `json:"attempts"`
	NextTryAt   *string `json:"nextTryAt"`
	Error       *string `json:"error"`
	ErrorDetail *string `json:"errorDetail"`
	ResultName  *string `json:"resultName"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
	FinishedAt  *string `json:"finishedAt"`
	BytesPerSec *int64  `json:"bytesPerSec"` // live, while running

	uploadID  *string
	validator *string
}

// New describes a download to queue.
type New struct {
	URL        string `json:"url"`
	AreaID     string `json:"areaId"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	SHA256     string `json:"sha256"`
	Priority   int    `json:"priority"`
	SpeedLimit int64  `json:"speedLimit"`
}

// Change edits a queued, paused or running download.
type Change struct {
	Priority   *int   `json:"priority"`
	SpeedLimit *int64 `json:"speedLimit"`
}

// Service runs the queue.
type Service struct {
	DB           *sql.DB
	Files        *files.Service
	DataDir      string // staging of responses without a length (cache/downloads)
	Log          *slog.Logger
	AllowPrivate bool // config downloads.allowPrivateNetworks

	allowAddr func(netip.Addr) bool // tests only
	retryBase time.Duration         // tests only; default 15 s

	once   sync.Once
	wake   chan struct{}
	mu     sync.Mutex
	active map[string]*job
	wg     sync.WaitGroup
}

// job is a running download.
type job struct {
	cancel   context.CancelFunc
	stop     atomic.Value // "", "pause" or "cancel"
	limit    atomic.Int64
	received atomic.Int64
	rate     atomic.Int64
}

func (s *Service) init() {
	s.once.Do(func() {
		s.wake = make(chan struct{}, 1)
		s.active = map[string]*job{}
	})
}

func (s *Service) poke() {
	s.init()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func now() string { return time.Now().UTC().Format(tsLayout) }

const cols = `id,user_id,area_id,dir,name,url,priority,state,size_bytes,received_bytes,sha256,speed_limit,attempts,next_try_at,
	error,error_detail,result_name,created_at,updated_at,finished_at,upload_id,validator`

func scan(row interface{ Scan(...any) error }) (*Download, error) {
	var d Download
	err := row.Scan(&d.ID, &d.UserID, &d.AreaID, &d.Path, &d.Name, &d.URL, &d.Priority, &d.State, &d.Size, &d.Received,
		&d.SHA256, &d.SpeedLimit, &d.Attempts, &d.NextTryAt, &d.Error, &d.ErrorDetail, &d.ResultName, &d.CreatedAt,
		&d.UpdatedAt, &d.FinishedAt, &d.uploadID, &d.validator)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &d, err
}

func (s *Service) get(ctx context.Context, id string) (*Download, error) {
	return scan(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM downloads WHERE id=?`, id))
}

// own returns a download the actor may manage (its owner, or an admin).
func (s *Service) own(ctx context.Context, a files.Actor, id string) (*Download, error) {
	d, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.UserID != a.ID && a.Role != files.RoleAdmin {
		return nil, ErrNotFound
	}
	return d, nil
}

func (s *Service) live(d *Download) {
	s.init()
	s.mu.Lock()
	j := s.active[d.ID]
	s.mu.Unlock()
	if j != nil && d.State == "running" {
		if r := j.received.Load(); r > d.Received {
			d.Received = r
		}
		rate := j.rate.Load()
		d.BytesPerSec = &rate
	}
}

func (s *Service) audit(ctx context.Context, actor, action string, d *Download, err error, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	details["downloadId"] = d.ID
	details["url"] = redact(d.URL)
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: actor, Action: action, Target: d.AreaID + ":" + d.Path, Success: err == nil, Details: details})
}

// redact drops the query string, which may carry signed tokens, from logs.
func redact(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i] + "?…"
	}
	return u
}

// Create queues a download into a folder the actor may write to.
func (s *Service) Create(ctx context.Context, a files.Actor, n New) (*Download, error) {
	if a.Role == files.RoleGuest {
		return nil, files.ErrAccessDenied
	}
	u, err := s.checkURL(strings.TrimSpace(n.URL))
	if err != nil {
		return nil, err
	}
	n.Name = strings.TrimSpace(n.Name)
	if n.Name != "" {
		if err := storage.ValidateName(n.Name); err != nil {
			return nil, err
		}
	}
	sum := strings.ToLower(strings.TrimSpace(n.SHA256))
	if (sum != "" && !isHex64(sum)) || n.Priority < -1 || n.Priority > 1 || n.SpeedLimit < 0 || n.SpeedLimit > MaxSpeedLimit {
		return nil, ErrInvalid
	}
	parts, err := storage.CleanRelative(n.Path)
	if err != nil {
		return nil, err
	}
	n.Path = strings.Join(parts, "/")
	if err := s.Files.CheckWritableFolder(ctx, a, n.AreaID, n.Path); err != nil {
		return nil, err
	}
	var pending int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM downloads WHERE user_id=? AND state IN ('queued','running','paused')`, a.ID).Scan(&pending); err != nil {
		return nil, err
	}
	if pending >= MaxPending {
		return nil, ErrQueueFull
	}
	id := storage.NewUUID()
	var hash any
	if sum != "" {
		hash = sum
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO downloads(id,user_id,area_id,dir,name,url,priority,sha256,speed_limit) VALUES(?,?,?,?,?,?,?,?,?)`,
		id, a.ID, n.AreaID, n.Path, n.Name, u.String(), n.Priority, hash, n.SpeedLimit)
	if err != nil {
		return nil, err
	}
	d, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, a.ID, "download.created", d, nil, nil)
	s.poke()
	return d, nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// List returns the actor's downloads (all for admins), unfinished first by
// queue order, then the log of finished ones, newest first.
func (s *Service) List(ctx context.Context, a files.Actor) ([]Download, error) {
	q, args := `SELECT `+cols+` FROM downloads`, []any{}
	if a.Role != files.RoleAdmin {
		q += ` WHERE user_id=?`
		args = append(args, a.ID)
	}
	q += ` ORDER BY CASE state WHEN 'running' THEN 0 WHEN 'queued' THEN 1 WHEN 'paused' THEN 2 ELSE 3 END,
		CASE WHEN state IN ('running','queued','paused') THEN -priority ELSE 0 END,
		CASE WHEN state IN ('running','queued','paused') THEN created_at END ASC,
		COALESCE(finished_at, updated_at) DESC LIMIT 500`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		s.live(d)
		out = append(out, *d)
	}
	return out, rows.Err()
}

// Get returns one download.
func (s *Service) Get(ctx context.Context, a files.Actor, id string) (*Download, error) {
	d, err := s.own(ctx, a, id)
	if err != nil {
		return nil, err
	}
	s.live(d)
	return d, nil
}

// Update changes the priority or the speed limit.
func (s *Service) Update(ctx context.Context, a files.Actor, id string, c Change) (*Download, error) {
	d, err := s.own(ctx, a, id)
	if err != nil {
		return nil, err
	}
	if d.State != "queued" && d.State != "running" && d.State != "paused" {
		return nil, ErrState
	}
	if c.Priority != nil {
		if *c.Priority < -1 || *c.Priority > 1 {
			return nil, ErrInvalid
		}
		d.Priority = *c.Priority
	}
	if c.SpeedLimit != nil {
		if *c.SpeedLimit < 0 || *c.SpeedLimit > MaxSpeedLimit {
			return nil, ErrInvalid
		}
		d.SpeedLimit = *c.SpeedLimit
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE downloads SET priority=?, speed_limit=?, updated_at=? WHERE id=?`, d.Priority, d.SpeedLimit, now(), id); err != nil {
		return nil, err
	}
	s.init()
	s.mu.Lock()
	if j := s.active[id]; j != nil {
		j.limit.Store(d.SpeedLimit)
	}
	s.mu.Unlock()
	s.poke()
	return s.Get(ctx, a, id)
}

// Pause stops a queued or running download, keeping what arrived.
func (s *Service) Pause(ctx context.Context, a files.Actor, id string) (*Download, error) {
	if _, err := s.own(ctx, a, id); err != nil {
		return nil, err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE downloads SET state='paused', next_try_at=NULL, updated_at=? WHERE id=? AND state IN ('queued','running')`, now(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrState
	}
	s.stopJob(id, "pause")
	return s.Get(ctx, a, id)
}

// Resume puts a paused or failed download back in the queue; it continues
// from the data already received when the remote server allows it.
func (s *Service) Resume(ctx context.Context, a files.Actor, id string) (*Download, error) {
	if _, err := s.own(ctx, a, id); err != nil {
		return nil, err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE downloads SET state='queued', attempts=0, next_try_at=NULL, error=NULL, error_detail=NULL, updated_at=?
		WHERE id=? AND state IN ('paused','failed')`, now(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrState
	}
	s.poke()
	return s.Get(ctx, a, id)
}

// Cancel stops a download for good and deletes its partial data. The entry
// stays in the log as cancelled.
func (s *Service) Cancel(ctx context.Context, a files.Actor, id string) (*Download, error) {
	d, err := s.own(ctx, a, id)
	if err != nil {
		return nil, err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE downloads SET state='cancelled', next_try_at=NULL, finished_at=?, updated_at=? WHERE id=? AND state IN ('queued','running','paused')`, now(), now(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrState
	}
	if !s.stopJob(id, "cancel") {
		s.dropPartial(ctx, d) // nothing running: discard now; else the job does it on exit
	}
	s.audit(ctx, a.ID, "download.cancelled", d, nil, nil)
	return s.Get(ctx, a, id)
}

// Remove deletes a finished entry from the log (never the downloaded file).
func (s *Service) Remove(ctx context.Context, a files.Actor, id string) error {
	d, err := s.own(ctx, a, id)
	if err != nil {
		return err
	}
	if d.State != "done" && d.State != "failed" && d.State != "cancelled" {
		return ErrState
	}
	s.dropPartial(ctx, d)
	_, err = s.DB.ExecContext(ctx, `DELETE FROM downloads WHERE id=? AND state IN ('done','failed','cancelled')`, id)
	return err
}

// ClearFinished removes every finished entry of the actor's log.
func (s *Service) ClearFinished(ctx context.Context, a files.Actor) (int, error) {
	items, err := s.List(ctx, a)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range items {
		if d.UserID == a.ID && (d.State == "done" || d.State == "failed" || d.State == "cancelled") {
			if err := s.Remove(ctx, a, d.ID); err == nil {
				n++
			}
		}
	}
	return n, nil
}

// dropPartial discards the partial upload of a download, if any.
func (s *Service) dropPartial(ctx context.Context, d *Download) {
	if d.uploadID == nil {
		return
	}
	owner, err := s.owner(ctx, d.UserID, true)
	if err == nil {
		_ = s.Files.AbortUpload(ctx, owner, *d.uploadID)
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET upload_id=NULL, validator=NULL WHERE id=?`, d.ID)
}

// stopJob interrupts a running job; it reports whether one was running.
func (s *Service) stopJob(id, why string) bool {
	s.init()
	s.mu.Lock()
	j := s.active[id]
	s.mu.Unlock()
	if j == nil {
		return false
	}
	j.stop.Store(why)
	j.cancel()
	return true
}

// owner returns the actor a download runs as. any=true also accepts a
// disabled account (to clean up its partial data).
func (s *Service) owner(ctx context.Context, userID string, any bool) (files.Actor, error) {
	var role, status string
	if err := s.DB.QueryRowContext(ctx, `SELECT role,status FROM users WHERE id=?`, userID).Scan(&role, &status); err != nil {
		return files.Actor{}, err
	}
	if !any && (status != "active" || role == files.RoleGuest) {
		return files.Actor{}, files.ErrAccessDenied
	}
	return files.Actor{ID: userID, Role: role}, nil
}

// Run processes the queue until ctx ends; running downloads are interrupted
// and continue after the next start.
func (s *Service) Run(ctx context.Context) {
	s.init()
	if _, err := s.DB.ExecContext(ctx, `UPDATE downloads SET state='queued', updated_at=? WHERE state='running'`, now()); err != nil && s.Log != nil {
		s.Log.Warn("download queue recovery failed", "err", err)
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		s.fill(ctx)
		select {
		case <-ctx.Done():
			s.mu.Lock()
			for _, j := range s.active {
				j.cancel()
			}
			s.mu.Unlock()
			s.wg.Wait()
			return
		case <-s.wake:
		case <-tick.C:
		}
	}
}

// fill starts queued downloads while there are free slots.
func (s *Service) fill(ctx context.Context) {
	s.mu.Lock()
	free := MaxActive - len(s.active)
	s.mu.Unlock()
	if free <= 0 || ctx.Err() != nil {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM downloads WHERE state='queued' AND (next_try_at IS NULL OR next_try_at<=?)
		ORDER BY priority DESC, created_at LIMIT ?`, now(), free)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		res, err := s.DB.ExecContext(ctx, `UPDATE downloads SET state='running', updated_at=? WHERE id=? AND state='queued'`, now(), id)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n != 1 {
			continue
		}
		d, err := s.get(ctx, id)
		if err != nil {
			continue
		}
		jctx, cancel := context.WithCancel(ctx)
		j := &job{cancel: cancel}
		j.stop.Store("")
		j.limit.Store(d.SpeedLimit)
		j.received.Store(d.Received)
		s.mu.Lock()
		s.active[id] = j
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer cancel()
			s.runJob(jctx, ctx, d, j)
			s.mu.Lock()
			delete(s.active, d.ID)
			s.mu.Unlock()
			s.poke()
		}()
	}
}

// runJob performs one attempt and records its outcome.
func (s *Service) runJob(jctx, life context.Context, d *Download, j *job) {
	name, err := s.fetch(jctx, d, j)
	bg := context.WithoutCancel(life)
	if life.Err() != nil && j.stop.Load() == "" {
		return // server shutting down: stays "running", requeued at the next start
	}
	switch j.stop.Load() {
	case "pause":
		_, _ = s.DB.ExecContext(bg, `UPDATE downloads SET received_bytes=? WHERE id=?`, j.received.Load(), d.ID)
		return
	case "cancel":
		if cur, e := s.get(bg, d.ID); e == nil {
			s.dropPartial(bg, cur)
		}
		return
	}
	if err == nil {
		t := now()
		_, _ = s.DB.ExecContext(bg, `UPDATE downloads SET state='done', result_name=?, received_bytes=COALESCE(size_bytes,received_bytes),
			error=NULL, error_detail=NULL, next_try_at=NULL, upload_id=NULL, validator=NULL, finished_at=?, updated_at=? WHERE id=?`, name, t, t, d.ID)
		s.audit(bg, d.UserID, "download.finished", d, nil, map[string]any{"name": name})
		return
	}
	fe := classify(err)
	attempts := d.Attempts + 1
	if fe.transient && attempts < MaxAttempts {
		base := s.retryBase
		if base == 0 {
			base = 15 * time.Second
		}
		next := time.Now().UTC().Add(base << (attempts - 1)).Format(tsLayout)
		_, _ = s.DB.ExecContext(bg, `UPDATE downloads SET state='queued', attempts=?, next_try_at=?, error=?, error_detail=?, received_bytes=?, updated_at=?
			WHERE id=? AND state='running'`, attempts, next, fe.code, fe.detail, j.received.Load(), now(), d.ID)
		return
	}
	t := now()
	_, _ = s.DB.ExecContext(bg, `UPDATE downloads SET state='failed', attempts=?, next_try_at=NULL, error=?, error_detail=?, received_bytes=?, finished_at=?, updated_at=?
		WHERE id=? AND state='running'`, attempts, fe.code, fe.detail, j.received.Load(), t, t, d.ID)
	if s.Log != nil {
		s.Log.Info("download failed", "id", d.ID, "code", fe.code, "detail", fe.detail)
	}
	s.audit(bg, d.UserID, "download.failed", d, errors.New(fe.code), map[string]any{"error": fe.code, "detail": fe.detail})
}

// truncate keeps an error detail short and valid UTF-8.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
