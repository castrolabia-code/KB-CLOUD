package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
)

// Service errors.
var (
	ErrPlanNotFound = errors.New("backup plan not found")
	ErrBusy         = errors.New("a backup task is already running")
	ErrInvalid      = errors.New("invalid backup plan")
	ErrNeedPassword = errors.New("a backup password is required, or confirm that the identity is left out")
)

const tsLayout = "2006-01-02T15:04:05.000Z"

var atTime = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// Service manages backup plans, runs them on schedule and keeps their history.
type Service struct {
	DB         *db.DB
	DataDir    string
	Storage    *storage.Manager
	Files      *files.Service
	ServerID   string
	ServerName func() string
	Version    string
	Log        *slog.Logger
	Notify     func(typ string, v any) // live event; may be nil
	// Go runs background work bound to the server's lifetime.
	Go func(func(ctx context.Context))

	mu          sync.Mutex
	active      *Activity
	lastRestore *RestoreResult
}

// Activity is the task running now.
type Activity struct {
	PlanID    string   `json:"planId"`
	Kind      string   `json:"kind"` // backup | verify | restore
	StartedAt string   `json:"startedAt"`
	Progress  Progress `json:"progress"`
}

// RestoreResult is the outcome of the last file restore from the panel.
type RestoreResult struct {
	PlanID   string       `json:"planId"`
	Snapshot string       `json:"snapshot"`
	Entry    *files.Entry `json:"entry"`
	Files    int          `json:"files"`
	Skipped  int          `json:"skipped"`
	Error    *string      `json:"error"`
	At       string       `json:"at"`
}

// Plan is a backup plan as shown to the administrator.
type Plan struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Dest            string   `json:"dest"`
	Areas           []string `json:"areas"`
	IncludeVersions bool     `json:"includeVersions"`
	IncludeTrash    bool     `json:"includeTrash"`
	EveryHours      int      `json:"everyHours"`
	At              *string  `json:"at"`
	Keep            int      `json:"keep"`
	Protected       bool     `json:"protected"` // identity included, encrypted
	Enabled         bool     `json:"enabled"`
	NextRunAt       *string  `json:"nextRunAt"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt"`
	LastRun         *Run     `json:"lastRun"`
	LastOK          *string  `json:"lastOk"`
	DestAvailable   bool     `json:"destAvailable"`
	FreeBytes       *uint64  `json:"freeBytes"`
	SameDisk        *bool    `json:"sameDisk"` // nil: could not be told

	lock *Lock
}

// Run is one execution of a plan.
type Run struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	State       string   `json:"state"`
	Snapshot    *string  `json:"snapshot"`
	StartedAt   string   `json:"startedAt"`
	FinishedAt  *string  `json:"finishedAt"`
	Files       int64    `json:"files"`
	Bytes       int64    `json:"bytes"`
	CopiedFiles int64    `json:"copiedFiles"`
	CopiedBytes int64    `json:"copiedBytes"`
	LinkedFiles int64    `json:"linkedFiles"`
	Problems    int64    `json:"problems"`
	Error       *string  `json:"error"`
	Notes       []string `json:"notes"`
}

// PlanInput creates or changes a plan; nil fields keep their value.
type PlanInput struct {
	Name            *string   `json:"name"`
	Dest            *string   `json:"dest"`
	Areas           *[]string `json:"areas"`
	IncludeVersions *bool     `json:"includeVersions"`
	IncludeTrash    *bool     `json:"includeTrash"`
	EveryHours      *int      `json:"everyHours"`
	At              *string   `json:"at"` // "" clears
	Keep            *int      `json:"keep"`
	Enabled         *bool     `json:"enabled"`
	Password        *string   `json:"password"`   // new backup password
	NoIdentity      bool      `json:"noIdentity"` // leave the identity out (explicit)
}

func now() string { return time.Now().UTC().Format(tsLayout) }

func (s *Service) notify(v any) {
	if s.Notify != nil {
		s.Notify("backup", v)
	}
}

func (s *Service) serverName() string {
	if s.ServerName != nil {
		return s.ServerName()
	}
	return ""
}

func (s *Service) areaPaths(ctx context.Context) []string {
	areas, _ := s.Storage.List(ctx)
	out := make([]string, 0, len(areas))
	for _, a := range areas {
		out = append(out, a.Path)
	}
	return out
}

// CheckDestination validates a destination for the panel and tells whether it
// shares a physical disk with the server data or the chosen areas.
func (s *Service) CheckDestination(ctx context.Context, dest string, areaIDs []string) (sameDisk *bool, free *uint64, err error) {
	if err := CheckDest(dest, s.DataDir, s.areaPaths(ctx)); err != nil {
		return nil, nil, err
	}
	if d, err := system.ReadDisk(dest); err == nil {
		free = &d.FreeBytes
	}
	return s.sameDisk(ctx, dest, areaIDs), free, nil
}

func (s *Service) sameDisk(ctx context.Context, dest string, areaIDs []string) *bool {
	paths := []string{s.DataDir}
	for _, id := range areaIDs {
		if a, err := s.Storage.Get(ctx, id); err == nil {
			paths = append(paths, a.Path)
		}
	}
	unknown := false
	for _, p := range paths {
		same, known := system.SameDisk(dest, p)
		if same {
			t := true
			return &t
		}
		if !known {
			unknown = true
		}
	}
	if unknown {
		return nil
	}
	f := false
	return &f
}

func nextRun(everyHours int, at *string, from time.Time) *string {
	if everyHours == 0 {
		return nil
	}
	every := time.Duration(everyHours) * time.Hour
	var t time.Time
	if at != nil && everyHours >= 24 {
		var h, m int
		fmt.Sscanf(*at, "%d:%d", &h, &m)
		l := from.Local()
		t = time.Date(l.Year(), l.Month(), l.Day(), h, m, 0, 0, time.Local)
		for !t.After(from) {
			t = t.Add(every)
		}
	} else {
		t = from.Add(every)
	}
	v := t.UTC().Format(tsLayout)
	return &v
}

func (s *Service) validate(ctx context.Context, p *Plan, in PlanInput, creating bool) error {
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > 64 {
			return ErrInvalid
		}
		p.Name = n
	}
	if in.Dest != nil {
		d := filepath.Clean(strings.TrimSpace(*in.Dest))
		if err := CheckDest(d, s.DataDir, s.areaPaths(ctx)); err != nil {
			return err
		}
		p.Dest = d
	}
	if in.Areas != nil {
		seen := map[string]bool{}
		p.Areas = []string{}
		for _, id := range *in.Areas {
			if seen[id] {
				continue
			}
			if _, err := s.Storage.Get(ctx, id); err != nil {
				return ErrInvalid
			}
			seen[id] = true
			p.Areas = append(p.Areas, id)
		}
	}
	if in.IncludeVersions != nil {
		p.IncludeVersions = *in.IncludeVersions
	}
	if in.IncludeTrash != nil {
		p.IncludeTrash = *in.IncludeTrash
	}
	if in.EveryHours != nil {
		switch *in.EveryHours {
		case 0, 6, 12, 24, 168:
			p.EveryHours = *in.EveryHours
		default:
			return ErrInvalid
		}
	}
	if in.At != nil {
		if *in.At == "" {
			p.At = nil
		} else if !atTime.MatchString(*in.At) {
			return ErrInvalid
		} else {
			v := *in.At
			p.At = &v
		}
	}
	if in.Keep != nil {
		if *in.Keep < 1 || *in.Keep > 365 {
			return ErrInvalid
		}
		p.Keep = *in.Keep
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}
	switch {
	case in.Password != nil && *in.Password != "":
		if err := auth.CheckPasswordPolicy(*in.Password, ""); err != nil {
			return err
		}
		l, err := NewLock(*in.Password)
		if err != nil {
			return err
		}
		p.lock = &l
	case in.NoIdentity:
		p.lock = nil
	case creating:
		return ErrNeedPassword
	}
	if p.Name == "" || p.Dest == "" {
		return ErrInvalid
	}
	return nil
}

// Create adds a plan.
func (s *Service) Create(ctx context.Context, actor string, in PlanInput) (*Plan, error) {
	p := &Plan{ID: storage.NewUUID(), Areas: []string{}, IncludeVersions: true, EveryHours: 24, Keep: 7, Enabled: true}
	if err := s.validate(ctx, p, in, true); err != nil {
		return nil, err
	}
	if err := s.save(ctx, p, true); err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, s.DB.DB, audit.Entry{Actor: actor, Action: "backup.plan_created", Target: p.ID, Success: true,
		Details: map[string]any{"areas": len(p.Areas), "identity": p.lock != nil}})
	return s.Get(ctx, p.ID)
}

// Update changes a plan.
func (s *Service) Update(ctx context.Context, actor, id string, in PlanInput) (*Plan, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.validate(ctx, p, in, false); err != nil {
		return nil, err
	}
	if err := s.save(ctx, p, false); err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, s.DB.DB, audit.Entry{Actor: actor, Action: "backup.plan_updated", Target: id, Success: true,
		Details: map[string]any{"passwordChanged": in.Password != nil && *in.Password != "", "identity": p.lock != nil}})
	return s.Get(ctx, id)
}

func (s *Service) save(ctx context.Context, p *Plan, insert bool) error {
	areas, _ := json.Marshal(p.Areas)
	var lock any
	if p.lock != nil {
		b, _ := json.Marshal(p.lock)
		lock = string(b)
	}
	var at any
	if p.At != nil {
		at = *p.At
	}
	var next any
	if p.Enabled {
		if n := nextRun(p.EveryHours, p.At, time.Now()); n != nil {
			next = *n
		}
	}
	if insert {
		_, err := s.DB.ExecContext(ctx, `INSERT INTO backup_plans(id,name,dest,areas,include_versions,include_trash,every_hours,at_time,keep_count,lock,enabled,next_run_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, p.ID, p.Name, p.Dest, string(areas), b2i(p.IncludeVersions), b2i(p.IncludeTrash),
			p.EveryHours, at, p.Keep, lock, b2i(p.Enabled), next)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE backup_plans SET name=?,dest=?,areas=?,include_versions=?,include_trash=?,every_hours=?,at_time=?,keep_count=?,lock=?,enabled=?,next_run_at=?,updated_at=? WHERE id=?`,
		p.Name, p.Dest, string(areas), b2i(p.IncludeVersions), b2i(p.IncludeTrash), p.EveryHours, at, p.Keep, lock, b2i(p.Enabled), next, now(), p.ID)
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Delete removes a plan; the copies on disk are kept.
func (s *Service) Delete(ctx context.Context, actor, id string) error {
	s.mu.Lock()
	busy := s.active != nil && s.active.PlanID == id
	s.mu.Unlock()
	if busy {
		return ErrBusy
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM backup_plans WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPlanNotFound
	}
	_ = audit.Record(ctx, s.DB.DB, audit.Entry{Actor: actor, Action: "backup.plan_deleted", Target: id, Success: true})
	return nil
}

const planCols = `id,name,dest,areas,include_versions,include_trash,every_hours,at_time,keep_count,lock,enabled,next_run_at,created_at,updated_at`

func scanPlan(sc interface{ Scan(...any) error }) (*Plan, error) {
	p := &Plan{}
	var areas string
	var lock sql.NullString
	var iv, it, en int
	if err := sc.Scan(&p.ID, &p.Name, &p.Dest, &areas, &iv, &it, &p.EveryHours, &p.At, &p.Keep, &lock, &en, &p.NextRunAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.IncludeVersions, p.IncludeTrash, p.Enabled = iv == 1, it == 1, en == 1
	if json.Unmarshal([]byte(areas), &p.Areas) != nil || p.Areas == nil {
		p.Areas = []string{}
	}
	if lock.Valid {
		var l Lock
		if json.Unmarshal([]byte(lock.String), &l) == nil {
			p.lock, p.Protected = &l, true
		}
	}
	return p, nil
}

// Get returns one plan with its last run and destination state.
func (s *Service) Get(ctx context.Context, id string) (*Plan, error) {
	p, err := scanPlan(s.DB.QueryRowContext(ctx, `SELECT `+planCols+` FROM backup_plans WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPlanNotFound
	}
	if err != nil {
		return nil, err
	}
	s.decorate(ctx, p)
	return p, nil
}

// List returns every plan.
func (s *Service) List(ctx context.Context) ([]Plan, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+planCols+` FROM backup_plans ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	var out []Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		s.decorate(ctx, &out[i])
	}
	if out == nil {
		out = []Plan{}
	}
	return out, nil
}

func (s *Service) decorate(ctx context.Context, p *Plan) {
	if runs, err := s.Runs(ctx, p.ID, 1); err == nil && len(runs) > 0 {
		p.LastRun = &runs[0]
	}
	var ok sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT max(finished_at) FROM backup_runs WHERE plan_id=? AND kind='backup' AND state IN ('ok','warning')`, p.ID).Scan(&ok)
	if ok.Valid {
		p.LastOK = &ok.String
	}
	if fi, err := os.Stat(p.Dest); err == nil && fi.IsDir() {
		p.DestAvailable = true
		if d, err := system.ReadDisk(p.Dest); err == nil {
			p.FreeBytes = &d.FreeBytes
		}
		p.SameDisk = s.sameDisk(ctx, p.Dest, p.Areas)
	}
}

// Runs returns the latest runs of a plan, newest first.
func (s *Service) Runs(ctx context.Context, planID string, limit int) ([]Run, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,kind,state,snapshot,started_at,finished_at,files,bytes,copied_files,copied_bytes,linked_files,problems,error,notes
		FROM backup_runs WHERE plan_id=? ORDER BY started_at DESC LIMIT ?`, planID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		var notes sql.NullString
		if err := rows.Scan(&r.ID, &r.Kind, &r.State, &r.Snapshot, &r.StartedAt, &r.FinishedAt, &r.Files, &r.Bytes, &r.CopiedFiles, &r.CopiedBytes, &r.LinkedFiles, &r.Problems, &r.Error, &notes); err != nil {
			return nil, err
		}
		r.Notes = []string{}
		if notes.Valid {
			_ = json.Unmarshal([]byte(notes.String), &r.Notes)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Active returns the running task and the last file restore.
func (s *Service) Active() (*Activity, *RestoreResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var a *Activity
	if s.active != nil {
		c := *s.active
		a = &c
	}
	return a, s.lastRestore
}

func (s *Service) begin(planID, kind string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		return ErrBusy
	}
	s.active = &Activity{PlanID: planID, Kind: kind, StartedAt: now()}
	return nil
}

func (s *Service) end() {
	s.mu.Lock()
	s.active = nil
	s.mu.Unlock()
}

func (s *Service) setProgress(p Progress) {
	s.mu.Lock()
	if s.active != nil {
		s.active.Progress = p
	}
	s.mu.Unlock()
}

func (s *Service) spawn(fn func(ctx context.Context)) {
	if s.Go != nil {
		s.Go(fn)
		return
	}
	go fn(context.Background())
}

// RunNow starts a backup of the plan in the background.
func (s *Service) RunNow(ctx context.Context, actor, id string) error {
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.begin(id, "backup"); err != nil {
		return err
	}
	_ = audit.Record(ctx, s.DB.DB, audit.Entry{Actor: actor, Action: "backup.started", Target: id, Success: true})
	s.spawn(func(ctx context.Context) {
		defer s.end()
		s.runBackup(ctx, p)
	})
	return nil
}

// Run is the scheduler loop: it marks interrupted runs and starts due plans.
func (s *Service) Run(ctx context.Context) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE backup_runs SET state='failed', error='interrupted', finished_at=? WHERE state='running'`, now())
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM backup_plans WHERE enabled=1 AND every_hours>0 AND next_run_at IS NOT NULL AND next_run_at<=? ORDER BY next_run_at`, now())
	if err != nil {
		return
	}
	var due []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			due = append(due, id)
		}
	}
	rows.Close()
	for _, id := range due {
		p, err := s.Get(ctx, id)
		if err != nil || s.begin(id, "backup") != nil {
			return // busy: try again at the next tick
		}
		s.runBackup(ctx, p)
		s.end()
	}
}

func dirName(name, id string, used map[string]bool) string {
	b := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.TrimRight(strings.TrimSpace(name), ". "))
	if b == "" || storage.ValidateName(b) != nil {
		b = "area"
	}
	if used[strings.ToLower(b)] {
		b += " (" + id[:8] + ")"
	}
	used[strings.ToLower(b)] = true
	return b
}

func (s *Service) runBackup(ctx context.Context, p *Plan) {
	runID := storage.NewUUID()
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO backup_runs(id,plan_id,kind,state,started_at) VALUES (?,?,'backup','running',?)`, runID, p.ID, now())
	s.notify(map[string]any{"planId": p.ID, "state": "running"})
	var sources []Source
	used := map[string]bool{}
	var pre []string
	for _, id := range p.Areas {
		a, err := s.Storage.Get(ctx, id)
		if err != nil {
			pre = append(pre, "an area of this plan no longer exists: "+id)
			continue
		}
		sources = append(sources, Source{AreaID: a.ID, Name: a.Name, Path: a.Path, Dir: dirName(a.Name, a.ID, used)})
	}
	schema, _ := s.DB.SchemaVersion(ctx)
	var rep *Report
	err := CheckDest(p.Dest, s.DataDir, s.areaPaths(ctx))
	if err == nil {
		rep, err = Snapshot(ctx, Options{
			Dest: p.Dest, ServerID: s.ServerID, ServerName: s.serverName(), Version: s.Version, Schema: schema,
			DBBackup: s.DB.BackupTo, ConfigPath: config.Path(s.DataDir), IdentityDir: filepath.Join(s.DataDir, config.DirIdentity),
			Lock: p.lock, Sources: sources, IncludeVersions: p.IncludeVersions, IncludeTrash: p.IncludeTrash, Keep: p.Keep,
			Progress: s.setProgress,
		})
	}
	state, code := "ok", ""
	notes := []string{}
	notes = append(notes, pre...)
	if rep != nil {
		notes = append(notes, rep.Notes...)
	}
	if err != nil {
		state = "failed"
		switch {
		case errors.Is(err, ErrNoSpace):
			code = "no_space"
		case errors.Is(err, ErrNotWritable):
			code = "not_writable"
		case errors.Is(err, ErrDest):
			code = "dest"
		case errors.Is(err, ErrForeignRepo):
			code = "foreign"
		case errors.Is(err, context.Canceled):
			code = "interrupted"
		case strings.HasPrefix(err.Error(), "database copy"):
			code = "database"
		default:
			code = "internal"
		}
		notes = append(notes, err.Error())
		s.logf("backup failed", "plan", p.ID, "error", err)
	} else {
		if rep.Skipped > 0 || len(pre) > 0 {
			state = "warning"
		}
		if rep.FreeBytes != nil && rep.Bytes > 0 && *rep.FreeBytes < uint64(rep.Bytes/10) {
			state = "warning"
			notes = append(notes, "low_space")
		}
	}
	if len(notes) > maxNotes {
		notes = notes[:maxNotes]
	}
	nj, _ := json.Marshal(notes)
	var snap any
	var files, bytes, cf, cb, lf, probs int64
	if rep != nil && err == nil {
		snap = rep.Name
		files, bytes, cf, cb, lf, probs = rep.Files, rep.Bytes, rep.CopiedFiles, rep.CopiedBytes, rep.LinkedFiles, rep.Skipped+int64(len(pre))
	}
	var errCode any
	if code != "" {
		errCode = code
	}
	// A context cancelled by shutdown must not prevent recording the result.
	wctx := context.WithoutCancel(ctx)
	_, _ = s.DB.ExecContext(wctx, `UPDATE backup_runs SET state=?,snapshot=?,finished_at=?,files=?,bytes=?,copied_files=?,copied_bytes=?,linked_files=?,problems=?,error=?,notes=? WHERE id=?`,
		state, snap, now(), files, bytes, cf, cb, lf, probs, errCode, string(nj), runID)
	if p.Enabled {
		_, _ = s.DB.ExecContext(wctx, `UPDATE backup_plans SET next_run_at=? WHERE id=?`, nextRun(p.EveryHours, p.At, time.Now()), p.ID)
	}
	_ = audit.Record(wctx, s.DB.DB, audit.Entry{Actor: "system", Action: "backup.finished", Target: p.ID, Success: err == nil,
		Details: map[string]any{"state": state, "error": code, "files": files, "copiedBytes": cb}})
	s.notify(map[string]any{"planId": p.ID, "state": state, "error": code})
}

func (s *Service) logf(msg string, args ...any) {
	if s.Log != nil {
		s.Log.Warn(msg, args...)
	}
}

func (s *Service) repo(p *Plan) string { return RepoPath(p.Dest, s.ServerID) }

// Snapshots lists the copies of a plan found at its destination.
func (s *Service) Snapshots(ctx context.Context, id string) ([]Report, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !p.DestAvailable {
		return nil, fmt.Errorf("%w: the folder is missing (disk disconnected?)", ErrDest)
	}
	out, err := Snapshots(s.repo(p))
	if out == nil {
		out = []Report{}
	}
	for i := len(out)/2 - 1; i >= 0; i-- { // newest first
		j := len(out) - 1 - i
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}

// CheckDBFile runs quick_check on a database copy.
func CheckDBFile(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return errors.New("database copy missing")
	}
	d, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return err
	}
	defer d.Close()
	var res string
	if err := d.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return errors.New("database copy damaged: " + res)
	}
	return nil
}

// VerifyNow re-reads a snapshot (the newest when name is "") in the background.
func (s *Service) VerifyNow(ctx context.Context, actor, id, name string) error {
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if name == "" {
		all, err := Snapshots(s.repo(p))
		if err != nil || len(all) == 0 {
			return ErrNoSnapshot
		}
		name = all[len(all)-1].Name
	}
	dir, err := SnapshotDir(s.repo(p), name)
	if err != nil {
		return err
	}
	if err := s.begin(id, "verify"); err != nil {
		return err
	}
	_ = audit.Record(ctx, s.DB.DB, audit.Entry{Actor: actor, Action: "backup.verify_started", Target: id, Success: true, Details: map[string]any{"snapshot": name}})
	s.spawn(func(ctx context.Context) {
		defer s.end()
		runID := storage.NewUUID()
		_, _ = s.DB.ExecContext(ctx, `INSERT INTO backup_runs(id,plan_id,kind,state,snapshot,started_at) VALUES (?,?,'verify','running',?,?)`, runID, id, name, now())
		res, err := Verify(ctx, dir, CheckDBFile, s.setProgress)
		state, code := "ok", any(nil)
		notes := []string{}
		var files, bytes, probs int64
		switch {
		case err != nil:
			state, code, notes = "failed", "internal", []string{err.Error()}
			if errors.Is(err, context.Canceled) {
				code = "interrupted"
			}
		case !res.OK():
			state, code, notes = "failed", "damaged", res.Notes
			if res.Database != "ok" {
				notes = append([]string{res.Database}, notes...)
			}
		}
		if res != nil {
			files, bytes, probs = res.Files, res.Bytes, res.Damaged+res.Missing
		}
		nj, _ := json.Marshal(notes)
		_, _ = s.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE backup_runs SET state=?,finished_at=?,files=?,bytes=?,problems=?,error=?,notes=? WHERE id=?`,
			state, now(), files, bytes, probs, code, string(nj), runID)
		s.notify(map[string]any{"planId": id, "state": state, "kind": "verify"})
	})
	return nil
}

// BrowseEntry is one item inside a snapshot.
type BrowseEntry struct {
	Name     string `json:"name"`
	IsDir    bool   `json:"isDir"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

func (s *Service) snapshotArea(ctx context.Context, id, name, areaID string) (string, *Report, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return "", nil, err
	}
	dir, err := SnapshotDir(s.repo(p), name)
	if err != nil {
		return "", nil, err
	}
	rep, err := ReadReport(dir)
	if err != nil {
		return "", nil, err
	}
	for _, src := range rep.Sources {
		if src.AreaID == areaID {
			return filepath.Join(dir, "files", src.Dir), rep, nil
		}
	}
	return "", nil, ErrNoSnapshot
}

// Browse lists a folder of an area inside a snapshot.
func (s *Service) Browse(ctx context.Context, id, name, areaID, rel string) ([]BrowseEntry, error) {
	base, _, err := s.snapshotArea(ctx, id, name, areaID)
	if err != nil {
		return nil, err
	}
	parts, err := storage.CleanRelative(rel)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return []BrowseEntry{}, nil // the area was empty at backup time
	}
	defer r.Close()
	p := "."
	if len(parts) > 0 {
		p = filepath.Join(parts...)
	}
	f, err := r.Open(p)
	if err != nil {
		return nil, ErrNoSnapshot
	}
	ents, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return nil, ErrNoSnapshot
	}
	out := []BrowseEntry{}
	for _, e := range ents {
		if len(parts) == 0 && strings.HasPrefix(strings.ToLower(e.Name()), ".kbcloud-") {
			continue
		}
		fi, err := e.Info()
		if err != nil || (!e.IsDir() && !e.Type().IsRegular()) {
			continue
		}
		be := BrowseEntry{Name: e.Name(), IsDir: e.IsDir(), Modified: fi.ModTime().UTC().Format(time.RFC3339)}
		if !e.IsDir() {
			be.Size = fi.Size()
		}
		out = append(out, be)
	}
	return out, nil
}

// RestoreFiles copies a file or folder of a snapshot into a NEW folder of an
// area, in the background. Nothing existing is replaced.
func (s *Service) RestoreFiles(ctx context.Context, actor files.Actor, id, name, areaID, rel, targetArea, targetDir, folderName string) error {
	base, _, err := s.snapshotArea(ctx, id, name, areaID)
	if err != nil {
		return err
	}
	parts, err := storage.CleanRelative(rel)
	if err != nil {
		return err
	}
	src := base
	if len(parts) > 0 {
		src = filepath.Join(append([]string{base}, parts...)...)
	}
	if _, err := os.Lstat(src); err != nil {
		return ErrNoSnapshot
	}
	if err := storage.ValidateName(folderName); err != nil {
		return ErrInvalid
	}
	if err := s.begin(id, "restore"); err != nil {
		return err
	}
	s.spawn(func(ctx context.Context) {
		defer s.end()
		res, err := s.Files.ImportTree(ctx, actor, targetArea, targetDir, folderName, src, func(done, total int64) {
			s.setProgress(Progress{Phase: "restore", Bytes: done, TotalBytes: total})
		})
		out := &RestoreResult{PlanID: id, Snapshot: name, At: now()}
		if err != nil {
			msg := err.Error()
			out.Error = &msg
		} else {
			out.Entry, out.Files, out.Skipped = &res.Entry, res.Files, res.Skipped
		}
		s.mu.Lock()
		s.lastRestore = out
		s.mu.Unlock()
		s.notify(map[string]any{"planId": id, "kind": "restore", "ok": err == nil})
	})
	return nil
}
