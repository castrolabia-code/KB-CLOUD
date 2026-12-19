package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
)

const (
	archiveTimeout = 12 * time.Hour
	archiveKeep    = time.Hour
)

// archiveJob is one user's ZIP creation or extraction (ADR-0029). One runs at a time
// on the server; the finished state is kept for archiveKeep so the panel can show
// the outcome even if it was closed meanwhile.
type archiveJob struct {
	Kind       string               `json:"kind"` // zip, unzip
	State      string               `json:"state"`
	AreaID     string               `json:"areaId"`
	Path       string               `json:"path"` // folder (zip) or archive (unzip)
	StartedAt  time.Time            `json:"startedAt"`
	FinishedAt *time.Time           `json:"finishedAt"`
	DoneBytes  int64                `json:"doneBytes"`
	TotalBytes int64                `json:"totalBytes"`
	Error      apierr.Code          `json:"error,omitempty"`
	Result     *files.ArchiveResult `json:"result"`

	cancel context.CancelFunc
}

type archiveJobs struct {
	mu   sync.Mutex
	jobs map[string]*archiveJob
}

func (a *API) archiveStart(w http.ResponseWriter, r *http.Request, kind, area, folder string,
	run func(ctx context.Context, act files.Actor, p files.ArchiveProgress) (*files.ArchiveResult, error)) {
	act := actor(r)
	a.archives.mu.Lock()
	for _, j := range a.archives.jobs {
		if j.State == "running" {
			a.archives.mu.Unlock()
			apierr.Write(w, r, http.StatusConflict, apierr.Conflict, "another ZIP operation is running")
			return
		}
	}
	if a.archives.jobs == nil {
		a.archives.jobs = map[string]*archiveJob{}
	}
	j := &archiveJob{Kind: kind, State: "running", AreaID: area, Path: folder, StartedAt: time.Now().UTC()}
	a.archives.jobs[act.ID] = j
	snapshot := *j
	a.archives.mu.Unlock()

	goRun := a.Go
	if goRun == nil {
		goRun = func(f func(context.Context)) { go f(context.Background()) }
	}
	ready := make(chan struct{})
	goRun(func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, archiveTimeout)
		defer cancel()
		a.archives.mu.Lock()
		j.cancel = cancel
		a.archives.mu.Unlock()
		close(ready)
		res, err := run(ctx, act, func(done, total int64) {
			a.archives.mu.Lock()
			j.DoneBytes, j.TotalBytes = done, total
			a.archives.mu.Unlock()
		})
		a.archives.mu.Lock()
		defer a.archives.mu.Unlock()
		now := time.Now().UTC()
		j.FinishedAt, j.cancel = &now, nil
		switch {
		case err == nil:
			j.State, j.Result = "done", res
		case errors.Is(err, context.Canceled):
			j.State = "canceled"
		default:
			j.State, j.Error = "failed", apierr.Internal
			if x, ok := fileErrCode(err); ok {
				j.Error = x.code
			} else {
				a.Log.Warn("zip operation failed", "kind", kind, "area", area, "err", err)
			}
		}
	})
	<-ready
	writeJSON(w, http.StatusAccepted, snapshot)
}

// zipCreate: POST /api/v1/files/zip {area, path, names, name}.
func (a *API) zipCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Area  string   `json:"area"`
		Path  string   `json:"path"`
		Names []string `json:"names"`
		Name  string   `json:"name"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := a.Files.CheckFolder(r.Context(), actor(r), req.Area, req.Path); err != nil {
		fileError(w, r, err)
		return
	}
	a.archiveStart(w, r, "zip", req.Area, req.Path, func(ctx context.Context, act files.Actor, p files.ArchiveProgress) (*files.ArchiveResult, error) {
		return a.Files.CreateZip(ctx, act, req.Area, req.Path, req.Names, req.Name, p)
	})
}

// zipExtract: POST /api/v1/files/unzip {area, path}.
func (a *API) zipExtract(w http.ResponseWriter, r *http.Request) {
	var req pathReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if _, err := a.Files.Stat(r.Context(), actor(r), req.Area, req.Path); err != nil {
		fileError(w, r, err)
		return
	}
	a.archiveStart(w, r, "unzip", req.Area, req.Path, func(ctx context.Context, act files.Actor, p files.ArchiveProgress) (*files.ArchiveResult, error) {
		return a.Files.ExtractZip(ctx, act, req.Area, req.Path, p)
	})
}

func (a *API) archiveStatus(w http.ResponseWriter, r *http.Request) {
	a.archives.mu.Lock()
	defer a.archives.mu.Unlock()
	id := actor(r).ID
	j := a.archives.jobs[id]
	if j == nil || (j.FinishedAt != nil && time.Since(*j.FinishedAt) > archiveKeep) {
		delete(a.archives.jobs, id)
		writeJSON(w, http.StatusOK, map[string]any{"state": "none"})
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// archiveCancel stops the caller's running operation (its temporary file or folder
// is removed) or forgets the finished one.
func (a *API) archiveCancel(w http.ResponseWriter, r *http.Request) {
	a.archives.mu.Lock()
	defer a.archives.mu.Unlock()
	id := actor(r).ID
	if j := a.archives.jobs[id]; j != nil {
		if j.cancel != nil {
			j.cancel()
		} else {
			delete(a.archives.jobs, id)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
