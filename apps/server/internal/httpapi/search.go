package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

const (
	searchTimeout = 60 * time.Second
	dupTimeout    = 6 * time.Hour
	// dupKeep is how long a finished duplicate report stays available.
	dupKeep = 24 * time.Hour
)

func parseDay(s string, endOfDay bool) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return time.Time{}, err
	}
	if endOfDay {
		t = t.AddDate(0, 0, 1) // "before 2024-05-31" includes that whole day
	}
	return t, nil
}

func parseSize(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}

// fileSearch: GET /api/v1/files/search (ADR-0028).
func (a *API) fileSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var sq files.SearchQuery
	var errs []error
	var err error
	sq.Name = q.Get("q")
	sq.Kind = q.Get("type")
	for _, e := range strings.Split(q.Get("ext"), ",") {
		if e = strings.TrimSpace(e); e != "" {
			sq.Exts = append(sq.Exts, e)
		}
	}
	sq.MinSize, err = parseSize(q.Get("minSize"))
	errs = append(errs, err)
	sq.MaxSize, err = parseSize(q.Get("maxSize"))
	errs = append(errs, err)
	sq.After, err = parseDay(q.Get("after"), false)
	errs = append(errs, err)
	sq.Before, err = parseDay(q.Get("before"), true)
	errs = append(errs, err)
	if errors.Join(errs...) != nil || len(sq.Name) > 255 || len(sq.Exts) > 20 {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, files.ErrInvalidSearch.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	res, err := a.Files.Search(ctx, actor(r), q.Get("area"), q.Get("path"), sq)
	if errors.Is(err, files.ErrInvalidSearch) {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, err.Error())
		return
	}
	if errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil {
		apierr.Write(w, r, http.StatusServiceUnavailable, apierr.Unavailable, "search took too long: narrow it to a folder")
		return
	}
	if err != nil {
		fileError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// dupJob is one user's duplicate scan. Only one scan runs at a time on the server
// (hashing is disk and CPU heavy on a small machine); finished reports are kept in
// memory for dupKeep and are lost on restart (they are cheap to redo, and stale
// after any change anyway).
type dupJob struct {
	State      string           `json:"state"` // running, done, failed, canceled
	AreaID     string           `json:"areaId"`
	Path       string           `json:"path"`
	MinSize    int64            `json:"minSize"`
	StartedAt  time.Time        `json:"startedAt"`
	FinishedAt *time.Time       `json:"finishedAt"`
	DoneBytes  int64            `json:"doneBytes"`
	TotalBytes int64            `json:"totalBytes"`
	Error      apierr.Code      `json:"error,omitempty"`
	Report     *files.DupReport `json:"report"`

	cancel context.CancelFunc
}

type dupJobs struct {
	mu   sync.Mutex
	jobs map[string]*dupJob // by user ID
}

func (d *dupJobs) get(user string) (dupJob, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	j := d.jobs[user]
	if j == nil || (j.FinishedAt != nil && time.Since(*j.FinishedAt) > dupKeep) {
		delete(d.jobs, user)
		return dupJob{}, false
	}
	return *j, true
}

func (a *API) dupStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Area    string `json:"area"`
		Path    string `json:"path"`
		MinSize int64  `json:"minSize"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.MinSize < 0 {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "minSize must not be negative")
		return
	}
	act := actor(r)
	if err := a.Files.CheckFolder(r.Context(), act, req.Area, req.Path); err != nil {
		fileError(w, r, err)
		return
	}
	a.dupes.mu.Lock()
	for _, j := range a.dupes.jobs {
		if j.State == "running" {
			a.dupes.mu.Unlock()
			apierr.Write(w, r, http.StatusConflict, apierr.Conflict, "a duplicate scan is already running")
			return
		}
	}
	if a.dupes.jobs == nil {
		a.dupes.jobs = map[string]*dupJob{}
	}
	j := &dupJob{State: "running", AreaID: req.Area, Path: req.Path, MinSize: req.MinSize, StartedAt: time.Now().UTC()}
	a.dupes.jobs[act.ID] = j
	snapshot := *j
	a.dupes.mu.Unlock()

	run := a.Go
	if run == nil {
		run = func(f func(context.Context)) { go f(context.Background()) }
	}
	ready := make(chan struct{})
	run(func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, dupTimeout)
		defer cancel()
		a.dupes.mu.Lock()
		j.cancel = cancel
		a.dupes.mu.Unlock()
		close(ready)
		rep, err := a.Files.Duplicates(ctx, act, req.Area, req.Path, req.MinSize, func(done, total int64) {
			a.dupes.mu.Lock()
			j.DoneBytes, j.TotalBytes = done, total
			a.dupes.mu.Unlock()
		})
		a.dupes.mu.Lock()
		defer a.dupes.mu.Unlock()
		now := time.Now().UTC()
		j.FinishedAt, j.cancel = &now, nil
		switch {
		case err == nil:
			j.State, j.Report = "done", rep
		case errors.Is(err, context.Canceled):
			j.State = "canceled"
		case errors.Is(err, storage.ErrAreaUnavailable):
			j.State, j.Error = "failed", apierr.StorageAreaUnavailable
		default:
			j.State, j.Error = "failed", apierr.Internal
			a.Log.Warn("duplicate scan failed", "area", req.Area, "err", err)
		}
	})
	<-ready
	writeJSON(w, http.StatusAccepted, snapshot)
}

func (a *API) dupStatus(w http.ResponseWriter, r *http.Request) {
	j, ok := a.dupes.get(actor(r).ID)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"state": "none"})
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// dupCancel stops the caller's running scan, or forgets its finished report.
func (a *API) dupCancel(w http.ResponseWriter, r *http.Request) {
	a.dupes.mu.Lock()
	defer a.dupes.mu.Unlock()
	id := actor(r).ID
	if j := a.dupes.jobs[id]; j != nil {
		if j.cancel != nil {
			j.cancel()
		} else {
			delete(a.dupes.jobs, id)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
