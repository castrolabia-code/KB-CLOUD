package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
)

// MarkerName is the file written at the root of every registered area. It
// proves that the directory at a given path is the area we registered, so a
// missing or replaced disk is never mistaken for an empty folder.
const MarkerName = ".kbcloud-area.json"

// Area statuses.
const (
	StatusAvailable      = "available"
	StatusUnavailable    = "unavailable"
	StatusMarkerMismatch = "marker_mismatch"
	StatusDisabled       = "disabled"
)

// Kinds of storage.
var Kinds = []string{"internal_ssd", "internal_hdd", "external_ssd", "external_hdd", "usb", "folder", "unknown"}

// Errors.
var (
	ErrAreaNotFound     = errors.New("storage area not found")
	ErrAreaExists       = errors.New("a storage area with that name already exists")
	ErrAreaOverlap      = errors.New("path overlaps an existing storage area or the server data directory")
	ErrForbiddenPath    = errors.New("path is a protected system location")
	ErrForeignMarker    = errors.New("folder already belongs to another KB-CLOUD storage area")
	ErrMarkerMismatch   = errors.New("folder does not contain the expected storage area marker")
	ErrNotDirectory     = errors.New("path does not exist or is not a directory")
	ErrInvalidAreaInput = errors.New("invalid storage area parameters")
)

// Marker is the JSON content of MarkerName.
type Marker struct {
	Product   string    `json:"product"`
	AreaID    string    `json:"areaId"`
	ServerID  string    `json:"serverId"`
	CreatedAt time.Time `json:"createdAt"`
}

// Area is a registered storage area.
type Area struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Path          string       `json:"path"`
	Kind          string       `json:"kind"`
	Status        string       `json:"status"`
	VolumeHint    string       `json:"volumeHint,omitempty"`
	QuotaBytes    *int64       `json:"quotaBytes"`
	CreatedAt     string       `json:"createdAt"`
	LastSeenAt    *string      `json:"lastSeenAt"`
	LastCheckedAt *string      `json:"lastCheckedAt"`
	Capacity      *system.Disk `json:"capacity"`
}

// Manager registers and monitors storage areas.
type Manager struct {
	DB       *sql.DB
	DataDir  string
	ServerID string
	Log      *slog.Logger
}

// NewUUID returns a random RFC 4122 version 4 UUID.
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// protectedPaths returns locations that must never become storage areas.
func protectedPaths() []string {
	if runtime.GOOS == "windows" {
		var ps []string
		for _, env := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "SystemDrive"} {
			if v := os.Getenv(env); v != "" {
				if env == "SystemDrive" {
					v += `\`
				}
				ps = append(ps, v)
			}
		}
		return ps
	}
	return []string{"/", "/bin", "/boot", "/dev", "/etc", "/lib", "/proc", "/sbin", "/sys", "/usr", "/var"}
}

func isProtected(p string) bool {
	for _, x := range protectedPaths() {
		a, b := filepath.Clean(x), filepath.Clean(p)
		if caseInsensitiveFS {
			a, b = strings.ToLower(a), strings.ToLower(b)
		}
		// Exact match only: a subfolder of ProgramData may be legitimate on
		// some setups, but the data dir itself is excluded via overlap below.
		if a == b {
			return true
		}
	}
	return false
}

// Register authorises a directory as a storage area. The directory must
// already exist: the server never creates the root of an area, so a missing
// external disk can never cause data to be written to the system drive.
func (m *Manager) Register(ctx context.Context, actor, name, path, kind string) (*Area, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 || !validKind(kind) || !filepath.IsAbs(path) {
		return nil, ErrInvalidAreaInput
	}
	path = filepath.Clean(path)
	if isProtected(path) {
		return nil, ErrForbiddenPath
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() {
		return nil, ErrNotDirectory
	}
	if isLinkLike(fi) {
		return nil, ErrLinkNotAllowed
	}
	if m.DataDir != "" {
		dd, err := filepath.Abs(m.DataDir)
		if err != nil || Overlaps(path, dd) {
			return nil, ErrAreaOverlap
		}
	}
	existing, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range existing {
		if strings.EqualFold(a.Name, name) {
			return nil, ErrAreaExists
		}
		if Overlaps(a.Path, path) {
			return nil, ErrAreaOverlap
		}
	}
	if _, err := readMarker(path); err == nil {
		return nil, ErrForeignMarker
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read marker: %w", err)
	}

	id := NewUUID()
	mk := Marker{Product: "KB-CLOUD", AreaID: id, ServerID: m.ServerID, CreatedAt: time.Now().UTC()}
	b, _ := json.MarshalIndent(mk, "", "  ")
	if err := config.WriteFileAtomic(filepath.Join(path, MarkerName), append(b, '\n'), 0o600); err != nil {
		return nil, fmt.Errorf("write marker (is the folder writable by the service account?): %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = m.DB.ExecContext(ctx, `INSERT INTO storage_areas(id,name,path,kind,status,volume_hint,last_seen_at,last_checked_at) VALUES (?,?,?,?,?,?,?,?)`,
		id, name, path, kind, StatusAvailable, nullStr(system.VolumeID(path)), now, now)
	if err != nil {
		_ = os.Remove(filepath.Join(path, MarkerName))
		return nil, err
	}
	_ = audit.Record(ctx, m.DB, audit.Entry{Actor: actor, Action: "storage.registered", Target: id, Success: true, Details: map[string]any{"name": name, "kind": kind}})
	return m.Get(ctx, id)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func readMarker(dir string) (*Marker, error) {
	b, err := os.ReadFile(filepath.Join(dir, MarkerName))
	if err != nil {
		return nil, err
	}
	var mk Marker
	if err := json.Unmarshal(b, &mk); err != nil {
		return nil, fmt.Errorf("corrupt marker: %w", err)
	}
	return &mk, nil
}

const areaCols = `id,name,path,kind,status,COALESCE(volume_hint,''),quota_bytes,created_at,last_seen_at,last_checked_at`

func scanArea(sc interface{ Scan(...any) error }) (*Area, error) {
	var a Area
	var q sql.NullInt64
	var seen, checked sql.NullString
	if err := sc.Scan(&a.ID, &a.Name, &a.Path, &a.Kind, &a.Status, &a.VolumeHint, &q, &a.CreatedAt, &seen, &checked); err != nil {
		return nil, err
	}
	if q.Valid {
		a.QuotaBytes = &q.Int64
	}
	if seen.Valid {
		a.LastSeenAt = &seen.String
	}
	if checked.Valid {
		a.LastCheckedAt = &checked.String
	}
	if a.Status == StatusAvailable {
		if d, err := system.ReadDisk(a.Path); err == nil {
			a.Capacity = d
		}
	}
	return &a, nil
}

// Get returns one area.
func (m *Manager) Get(ctx context.Context, id string) (*Area, error) {
	a, err := scanArea(m.DB.QueryRowContext(ctx, `SELECT `+areaCols+` FROM storage_areas WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAreaNotFound
	}
	return a, err
}

// List returns all areas ordered by name.
func (m *Manager) List(ctx context.Context) ([]Area, error) {
	rows, err := m.DB.QueryContext(ctx, `SELECT `+areaCols+` FROM storage_areas ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Area{}
	for rows.Next() {
		a, err := scanArea(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// probe determines the live status of an area from the filesystem.
func probe(a *Area) string {
	fi, err := os.Lstat(a.Path)
	if err != nil || !fi.IsDir() || isLinkLike(fi) {
		return StatusUnavailable
	}
	mk, err := readMarker(a.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Directory exists but marker is gone: maybe a different disk now
			// has this drive letter. Never treat it as the (empty) area.
			return StatusMarkerMismatch
		}
		return StatusUnavailable
	}
	if mk.AreaID != a.ID {
		return StatusMarkerMismatch
	}
	return StatusAvailable
}

// CheckAll probes every non-disabled area, persists status changes and logs
// transitions. It returns the areas whose status changed.
func (m *Manager) CheckAll(ctx context.Context) ([]Area, error) {
	areas, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var changed []Area
	for i := range areas {
		a := &areas[i]
		if a.Status == StatusDisabled {
			continue
		}
		st := probe(a)
		var err error
		if st == StatusAvailable {
			_, err = m.DB.ExecContext(ctx, `UPDATE storage_areas SET status=?, last_seen_at=?, last_checked_at=? WHERE id=?`, st, now, now, a.ID)
		} else {
			_, err = m.DB.ExecContext(ctx, `UPDATE storage_areas SET status=?, last_checked_at=? WHERE id=?`, st, now, a.ID)
		}
		if err != nil {
			return changed, err
		}
		if st != a.Status {
			prev := a.Status
			a.Status = st
			changed = append(changed, *a)
			if m.Log != nil {
				m.Log.Warn("storage area status changed", "area", a.ID, "name", a.Name, "from", prev, "to", st)
			}
			_ = audit.Record(ctx, m.DB, audit.Entry{Actor: "system", Action: "storage.status_changed", Target: a.ID, Success: st == StatusAvailable,
				Details: map[string]any{"from": prev, "to": st}})
		}
	}
	return changed, nil
}

// Relocate updates the path of an area after its disk was mounted elsewhere
// (e.g. a new drive letter). The new location must contain the area's marker.
func (m *Manager) Relocate(ctx context.Context, actor, id, newPath string) (*Area, error) {
	if !filepath.IsAbs(newPath) {
		return nil, ErrInvalidAreaInput
	}
	newPath = filepath.Clean(newPath)
	a, err := m.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	mk, err := readMarker(newPath)
	if err != nil || mk.AreaID != a.ID {
		return nil, ErrMarkerMismatch
	}
	others, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, o := range others {
		if o.ID != id && Overlaps(o.Path, newPath) {
			return nil, ErrAreaOverlap
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := m.DB.ExecContext(ctx, `UPDATE storage_areas SET path=?, status=?, volume_hint=?, last_seen_at=?, last_checked_at=? WHERE id=?`,
		newPath, StatusAvailable, nullStr(system.VolumeID(newPath)), now, now, id); err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, m.DB, audit.Entry{Actor: actor, Action: "storage.relocated", Target: id, Success: true})
	return m.Get(ctx, id)
}

// SetQuota sets or removes (nil) the area's quota in bytes (ADR-0015).
func (m *Manager) SetQuota(ctx context.Context, actor, id string, quota *int64) (*Area, error) {
	if quota != nil && *quota < 0 {
		return nil, ErrInvalidAreaInput
	}
	var v any
	if quota != nil {
		v = *quota
	}
	res, err := m.DB.ExecContext(ctx, `UPDATE storage_areas SET quota_bytes=? WHERE id=?`, v, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrAreaNotFound
	}
	_ = audit.Record(ctx, m.DB, audit.Entry{Actor: actor, Action: "storage.quota_set", Target: id, Success: true, Details: map[string]any{"quotaBytes": v}})
	return m.Get(ctx, id)
}

// Unregister removes an area from the registry. Files and the marker are left
// untouched (the server never deletes user data implicitly).
func (m *Manager) Unregister(ctx context.Context, actor, id string) error {
	res, err := m.DB.ExecContext(ctx, `DELETE FROM storage_areas WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAreaNotFound
	}
	_ = audit.Record(ctx, m.DB, audit.Entry{Actor: actor, Action: "storage.unregistered", Target: id, Success: true})
	return nil
}

// IsProtected reports whether p is a system location that must never hold
// KB-CLOUD data (an area or a backup destination).
func IsProtected(p string) bool { return isProtected(p) }
