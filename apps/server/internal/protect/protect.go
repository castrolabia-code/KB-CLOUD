// Package protect pauses a client that makes a burst of destructive changes
// (moving to the trash, moving, renaming, deleting for good), as ransomware or
// a broken sync would (ADR-0036). A paused client keeps reading and uploading
// but its destructive changes are refused until an administrator lets it go on.
// Browser sessions are not watched: a person deleting many photos in the panel
// is a deliberate action.
package protect

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
)

// ErrPaused is returned for a change from a paused client.
var ErrPaused = errors.New("this device was paused after many deletions or moves in a short time; an administrator must let it continue")

const tsLayout = "2006-01-02T15:04:05.000Z"

// Guard counts destructive changes per client in a sliding window.
type Guard struct {
	DB     *sql.DB
	Limit  int           // changes allowed in Window (default 200)
	Window time.Duration // default 10 minutes
	Notify func(typ string, v any)
	Now    func() time.Time

	mu     sync.Mutex
	hits   map[string][]time.Time
	paused map[string]bool
	loaded bool
}

// Pause is a paused client.
type Pause struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	UserID   *string `json:"userId"`
	Items    int     `json:"items"`
	PausedAt string  `json:"pausedAt"`
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now().UTC()
	}
	return time.Now().UTC()
}

func (g *Guard) load(ctx context.Context) {
	if g.loaded {
		return
	}
	g.hits, g.paused = map[string][]time.Time{}, map[string]bool{}
	rows, err := g.DB.QueryContext(ctx, `SELECT key FROM protection_pauses`)
	if err != nil {
		return // retried on the next call
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			g.paused[k] = true
		}
	}
	g.loaded = rows.Err() == nil
}

// Hit records one destructive change by the client key (label names it for
// people). It fails with ErrPaused if the client is paused; the change that
// crosses the limit still goes through and pauses the client.
func (g *Guard) Hit(ctx context.Context, key, label, userID string) error {
	if key == "" {
		return nil
	}
	limit, window := g.Limit, g.Window
	if limit <= 0 {
		limit = 200
	}
	if window <= 0 {
		window = 10 * time.Minute
	}
	g.mu.Lock()
	g.load(ctx)
	if g.paused[key] {
		g.mu.Unlock()
		return ErrPaused
	}
	now := g.now()
	h := g.hits[key]
	keep := h[:0]
	for _, t := range h {
		if now.Sub(t) < window {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	g.hits[key] = keep
	n := len(keep)
	if n <= limit {
		g.mu.Unlock()
		return nil
	}
	g.paused[key] = true
	delete(g.hits, key)
	g.mu.Unlock()

	at := now.Format(tsLayout)
	var uid any
	if userID != "" {
		uid = userID
	}
	wctx := context.WithoutCancel(ctx)
	_, _ = g.DB.ExecContext(wctx, `INSERT OR REPLACE INTO protection_pauses(key,label,user_id,items,paused_at) VALUES (?,?,?,?,?)`, key, label, uid, n, at)
	_ = audit.Record(wctx, g.DB, audit.Entry{Actor: "system", Action: "protect.paused", Target: key, Success: true,
		Details: map[string]any{"label": label, "changes": n, "minutes": int(window / time.Minute)}})
	if g.Notify != nil {
		g.Notify("protect.paused", map[string]any{"key": key, "label": label, "items": n})
	}
	return nil
}

// List returns the paused clients, oldest first.
func (g *Guard) List(ctx context.Context) ([]Pause, error) {
	rows, err := g.DB.QueryContext(ctx, `SELECT key,label,user_id,items,paused_at FROM protection_pauses ORDER BY paused_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Pause{}
	for rows.Next() {
		var p Pause
		var uid sql.NullString
		if err := rows.Scan(&p.Key, &p.Label, &uid, &p.Items, &p.PausedAt); err != nil {
			return nil, err
		}
		if uid.Valid {
			p.UserID = &uid.String
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ErrNotPaused: no pause with that key.
var ErrNotPaused = errors.New("that device is not paused")

// Resume lets a paused client continue; its count starts over.
func (g *Guard) Resume(ctx context.Context, actor, key string) error {
	res, err := g.DB.ExecContext(ctx, `DELETE FROM protection_pauses WHERE key=?`, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotPaused
	}
	g.mu.Lock()
	if g.loaded {
		delete(g.paused, key)
		delete(g.hits, key)
	}
	g.mu.Unlock()
	_ = audit.Record(ctx, g.DB, audit.Entry{Actor: actor, Action: "protect.resumed", Target: key, Success: true})
	return nil
}
