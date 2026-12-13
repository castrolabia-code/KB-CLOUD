// Package audit writes the basic activity log (spec §8.6). Details are
// redacted with the same rules as the diagnostic log; callers must still never
// pass passwords, tokens or file contents.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/logging"
)

// Entry is one activity record.
type Entry struct {
	Actor    string // user id or "system"
	Action   string // e.g. "storage.registered"
	Target   string // object affected
	Success  bool
	RemoteIP string
	Details  map[string]any // redacted before storage
}

// Execer is satisfied by *sql.DB and *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Record stores an entry.
func Record(ctx context.Context, db Execer, e Entry) error {
	var details any
	if len(e.Details) > 0 {
		clean := make(map[string]any, len(e.Details))
		for k, v := range e.Details {
			if logging.IsSensitiveKey(k) {
				v = logging.Redacted
			}
			clean[k] = v
		}
		b, err := json.Marshal(clean)
		if err != nil {
			return err
		}
		details = string(b)
	}
	outcome := "failure"
	if e.Success {
		outcome = "success"
	}
	_, err := db.ExecContext(ctx, `INSERT INTO activity_log(actor, action, target, outcome, remote_ip, details) VALUES (?,?,?,?,?,?)`,
		nullable(e.Actor), e.Action, nullable(e.Target), outcome, nullable(e.RemoteIP), details)
	return err
}

// Prune deletes entries older than the retention window.
func Prune(ctx context.Context, db Execer, retain time.Duration) (int64, error) {
	cutoff := time.Now().UTC().Add(-retain).Format("2006-01-02T15:04:05.000Z")
	res, err := db.ExecContext(ctx, `DELETE FROM activity_log WHERE at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
