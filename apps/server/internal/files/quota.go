package files

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
)

// Quota errors (ADR-0015). They map to HTTP 507.
var (
	ErrDiskFull      = errors.New("not enough free space on the disk")
	ErrAreaQuota     = errors.New("storage area quota exceeded")
	ErrUserQuota     = errors.New("user quota exceeded")
	ErrScanRunning   = errors.New("a usage scan of this area is already running")
	errAreaUnmeasure = fmt.Errorf("%w: area usage not measured yet", ErrAreaQuota)
)

const (
	minFloor = 256 << 20
	maxFloor = 4 << 30
)

// safetyFloor is the free space always kept on a volume: 1 %, within [256 MiB, 4 GiB].
func safetyFloor(total int64) int64 {
	return min(max(total/100, minFloor), maxFloor)
}

type quotaState struct {
	mu        sync.Mutex
	total     int64            // all reservations (volumes may be shared by areas)
	byArea    map[string]int64 // area id -> reserved
	byUser    map[string]int64 // user id -> reserved
	scanning  map[string]bool
	scanDelay time.Duration // pause every scanBatch entries (tests set 0)
}

const scanBatch = 2000

func (s *Service) diskFree(path string) (free, total int64, err error) {
	if s.DiskFree != nil {
		return s.DiskFree(path)
	}
	d, err := system.ReadDisk(path)
	if err != nil {
		return 0, 0, err
	}
	return int64(d.FreeBytes), int64(d.TotalBytes), nil
}

// pathKey is the file_usage key for an area-relative path.
func pathKey(parts []string) string {
	k := strings.Join(parts, "/")
	if storage.CaseInsensitiveFS() {
		k = strings.ToLower(k)
	}
	return k
}

func trashKey(id string) string { return storage.TrashDirName + "/" + id + "/" + trashPayload }

// reserve claims n bytes on an area for a user, checking free space, the area
// quota and the user quota atomically with every other reservation in flight.
// The returned release must be called when the write ends (success or not).
func (s *Service) reserve(ctx context.Context, area *storage.Area, userID string, n int64) (release func(), err error) {
	c, err := s.claimSpace(ctx, area, userID, n, true)
	if err != nil {
		return nil, err
	}
	return c.release, nil
}

// claim is a reservation that can shrink as bytes land on disk (uploads).
type claim struct {
	q          *quotaState
	area, user string
	mu         sync.Mutex
	n          int64
}

// claimSpace reserves n bytes. With check=false the limits are not
// re-evaluated (restoring a reservation granted before a restart).
func (s *Service) claimSpace(ctx context.Context, area *storage.Area, userID string, n int64, check bool) (*claim, error) {
	q := &s.q
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.byArea == nil {
		q.byArea, q.byUser = map[string]int64{}, map[string]int64{}
	}
	if check {
		if err := s.checkLimits(ctx, area, userID, n); err != nil {
			return nil, err
		}
	}
	q.total += n
	q.byArea[area.ID] += n
	q.byUser[userID] += n
	return &claim{q: q, area: area.ID, user: userID, n: n}, nil
}

func (s *Service) checkLimits(ctx context.Context, area *storage.Area, userID string, n int64) error {
	q := &s.q
	free, total, err := s.diskFree(area.Path)
	if err != nil {
		return storage.ErrAreaUnavailable // cannot verify space: do not write
	}
	if free-q.total-n < safetyFloor(total) {
		return ErrDiskFull
	}
	if area.QuotaBytes != nil {
		used, measured, _, err := s.areaUsed(ctx, area.ID)
		if err != nil {
			return err
		}
		if !measured {
			return errAreaUnmeasure
		}
		if used+q.byArea[area.ID]+n > *area.QuotaBytes {
			return ErrAreaQuota
		}
	}
	if userID != "" {
		var quota sql.NullInt64
		if err := s.DB.QueryRowContext(ctx, `SELECT quota_bytes FROM users WHERE id=?`, userID).Scan(&quota); err != nil {
			return err
		}
		if quota.Valid {
			used, err := s.userUsed(ctx, userID)
			if err != nil {
				return err
			}
			if used+q.byUser[userID]+n > quota.Int64 {
				return ErrUserQuota
			}
		}
	}
	return nil
}

// shrink returns d bytes of the reservation (they are now on disk and accounted).
func (c *claim) shrink(d int64) {
	c.mu.Lock()
	d = min(d, c.n)
	c.n -= d
	c.mu.Unlock()
	c.q.mu.Lock()
	c.q.total -= d
	c.q.byArea[c.area] -= d
	c.q.byUser[c.user] -= d
	c.q.mu.Unlock()
}

// release returns whatever is left of the reservation. Idempotent.
func (c *claim) release() {
	c.mu.Lock()
	n := c.n
	c.mu.Unlock()
	c.shrink(n)
}

// IsScanning reports whether a usage scan of the area is running.
func (s *Service) IsScanning(areaID string) bool {
	s.q.mu.Lock()
	defer s.q.mu.Unlock()
	return s.q.scanning[areaID]
}

// Reserved reports the bytes currently reserved on an area.
func (s *Service) Reserved(areaID string) int64 {
	s.q.mu.Lock()
	defer s.q.mu.Unlock()
	return s.q.byArea[areaID]
}

func (s *Service) areaUsed(ctx context.Context, areaID string) (used int64, measured bool, scannedAt string, err error) {
	var scanned sql.NullInt64
	var delta int64
	var at sql.NullString
	err = s.DB.QueryRowContext(ctx, `SELECT scanned_bytes, delta_bytes, scanned_at FROM area_usage WHERE area_id=?`, areaID).Scan(&scanned, &delta, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, "", nil
	}
	if err != nil || !scanned.Valid {
		return 0, false, "", err
	}
	return max(scanned.Int64+delta, 0), true, at.String, nil
}

func (s *Service) userUsed(ctx context.Context, userID string) (int64, error) {
	var n int64
	// Files written through KB-CLOUD plus what open upload sessions already hold.
	err := s.DB.QueryRowContext(ctx, `SELECT (SELECT COALESCE(SUM(size_bytes),0) FROM file_usage WHERE user_id=?)
		+ (SELECT COALESCE(SUM(received_bytes),0) FROM uploads WHERE user_id=?)`, userID, userID).Scan(&n)
	return n, err
}

type usedFile struct {
	rel  []string // relative to the written item's root
	size int64
}

// recordWrite attributes newly written files to a user and adds them to the
// area delta. Failures only make accounting lag until the next scan.
func (s *Service) recordWrite(ctx context.Context, areaID, userID string, base []string, files []usedFile) {
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		var sum int64
		for _, f := range files {
			p := append(append([]string{}, base...), f.rel...)
			if _, err := tx.ExecContext(ctx, `INSERT INTO file_usage(area_id,path_key,user_id,size_bytes) VALUES(?,?,?,?)
				ON CONFLICT(area_id,path_key) DO UPDATE SET user_id=excluded.user_id, size_bytes=excluded.size_bytes`,
				areaID, pathKey(p), nullStr(userID), f.size); err != nil {
				return err
			}
			sum += f.size
		}
		return addDelta(ctx, tx, areaID, sum)
	}); err != nil {
		s.warn("quota: record write failed", "area", areaID, "err", err)
	}
}

func addDelta(ctx context.Context, tx *sql.Tx, areaID string, d int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO area_usage(area_id,delta_bytes) VALUES(?,?)
		ON CONFLICT(area_id) DO UPDATE SET delta_bytes=delta_bytes+excluded.delta_bytes`, areaID, d)
	return err
}

// movePrefix rewrites accounting rows when an item moves inside an area.
func (s *Service) movePrefix(ctx context.Context, areaID, from, to string) {
	if from == to {
		return
	}
	n := utf8.RuneCountInString(from)
	_, err := s.DB.ExecContext(ctx, `UPDATE OR REPLACE file_usage SET path_key = ? || substr(path_key, ?)
		WHERE area_id=? AND (path_key=? OR substr(path_key,1,?)=?)`,
		to, n+1, areaID, from, n+1, from+"/")
	if err != nil {
		s.warn("quota: move accounting failed", "area", areaID, "err", err)
	}
}

// dropPrefix removes accounting rows under a key and the given bytes from the area.
func (s *Service) dropPrefix(ctx context.Context, areaID, key string, freed int64) {
	n := utf8.RuneCountInString(key)
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM file_usage WHERE area_id=? AND (path_key=? OR substr(path_key,1,?)=?)`,
			areaID, key, n+1, key+"/"); err != nil {
			return err
		}
		return addDelta(ctx, tx, areaID, -freed)
	}); err != nil {
		s.warn("quota: purge accounting failed", "area", areaID, "err", err)
	}
}

func (s *Service) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Service) warn(msg string, args ...any) {
	if s.Log != nil {
		s.Log.Warn(msg, args...)
	}
}

// treeSize sums regular files under an item, never following links. It
// honours ctx and pauses briefly every scanBatch entries.
func (s *Service) treeSize(ctx context.Context, root *os.Root, parts []string, list *[]usedFile) (size, files int64, err error) {
	start := osPath(parts)
	fi, err := root.Lstat(start)
	if err != nil {
		return 0, 0, mapErr(err)
	}
	if !fi.IsDir() {
		if fi.Mode().IsRegular() {
			if list != nil {
				*list = append(*list, usedFile{size: fi.Size()})
			}
			return fi.Size(), 1, nil
		}
		return 0, 0, nil
	}
	var seen int
	err = fs.WalkDir(root.FS(), strings.ReplaceAll(start, `\`, "/"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry: skip, the scan is best-effort
		}
		if seen++; seen%scanBatch == 0 {
			if e := ctx.Err(); e != nil {
				return e
			}
			if s.q.scanDelay > 0 {
				time.Sleep(s.q.scanDelay)
			}
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || storage.IsLinkLike(info) {
			return nil
		}
		size += info.Size()
		files++
		if list != nil {
			rel := strings.TrimPrefix(strings.TrimPrefix(p, strings.ReplaceAll(start, `\`, "/")), "/")
			*list = append(*list, usedFile{rel: strings.Split(rel, "/"), size: info.Size()})
		}
		return nil
	})
	return size, files, err
}

// AreaUsage is the space accounting of one area.
type AreaUsage struct {
	AreaID        string  `json:"areaId"`
	UsedBytes     *int64  `json:"usedBytes"` // null until measured
	FileCount     *int64  `json:"fileCount"`
	QuotaBytes    *int64  `json:"quotaBytes"`
	ReservedBytes int64   `json:"reservedBytes"`
	ScannedAt     *string `json:"scannedAt"`
	Scanning      bool    `json:"scanning"`
}

// Usage returns the accounting of every area.
func (s *Service) Usage(ctx context.Context) ([]AreaUsage, error) {
	areas, err := s.Storage.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AreaUsage, 0, len(areas))
	for _, a := range areas {
		u := AreaUsage{AreaID: a.ID, QuotaBytes: a.QuotaBytes, ReservedBytes: s.Reserved(a.ID)}
		var count sql.NullInt64
		_ = s.DB.QueryRowContext(ctx, `SELECT file_count FROM area_usage WHERE area_id=?`, a.ID).Scan(&count)
		used, ok, at, err := s.areaUsed(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			u.UsedBytes, u.ScannedAt = &used, &at
			if count.Valid {
				u.FileCount = &count.Int64
			}
		}
		s.q.mu.Lock()
		u.Scanning = s.q.scanning[a.ID]
		s.q.mu.Unlock()
		out = append(out, u)
	}
	return out, nil
}

// UserBytes is the space attributed to one user.
type UserBytes struct {
	UserID    string `json:"userId"`
	UsedBytes int64  `json:"usedBytes"`
}

// UsersUsage returns the bytes attributed to each user that has any.
func (s *Service) UsersUsage(ctx context.Context) ([]UserBytes, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, SUM(size_bytes) FROM file_usage WHERE user_id IS NOT NULL GROUP BY user_id ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserBytes{}
	for rows.Next() {
		var u UserBytes
		if err := rows.Scan(&u.UserID, &u.UsedBytes); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserUsage is a user's own accounting.
type UserUsage struct {
	UsedBytes  int64  `json:"usedBytes"`
	QuotaBytes *int64 `json:"quotaBytes"`
}

// MyUsage returns the bytes attributed to a user and their quota.
func (s *Service) MyUsage(ctx context.Context, userID string) (*UserUsage, error) {
	var q sql.NullInt64
	if err := s.DB.QueryRowContext(ctx, `SELECT quota_bytes FROM users WHERE id=?`, userID).Scan(&q); err != nil {
		return nil, err
	}
	used, err := s.userUsed(ctx, userID)
	if err != nil {
		return nil, err
	}
	u := &UserUsage{UsedBytes: used}
	if q.Valid {
		u.QuotaBytes = &q.Int64
	}
	return u, nil
}

// ScanArea measures an area (including its trash) and reconciles per-user
// rows with what is actually on disk. Only one scan per area runs at a time.
func (s *Service) ScanArea(ctx context.Context, areaID string) (err error) {
	q := &s.q
	q.mu.Lock()
	if q.scanning == nil {
		q.scanning = map[string]bool{}
	}
	if q.scanning[areaID] {
		q.mu.Unlock()
		return ErrScanRunning
	}
	q.scanning[areaID] = true
	q.mu.Unlock()
	defer func() { q.mu.Lock(); delete(q.scanning, areaID); q.mu.Unlock() }()

	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return err
	}
	defer root.Close()
	var delta0 int64
	_ = s.DB.QueryRowContext(ctx, `SELECT delta_bytes FROM area_usage WHERE area_id=?`, areaID).Scan(&delta0)
	size, files, err := s.treeSize(ctx, root, nil, nil)
	if err != nil {
		return err
	}
	// Writes that happened during the walk stay in the delta.
	_, err = s.DB.ExecContext(ctx, `INSERT INTO area_usage(area_id,scanned_bytes,file_count,delta_bytes,scanned_at) VALUES(?,?,?,0,?)
		ON CONFLICT(area_id) DO UPDATE SET scanned_bytes=excluded.scanned_bytes, file_count=excluded.file_count,
		delta_bytes=delta_bytes-?, scanned_at=excluded.scanned_at`,
		areaID, size, files, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), delta0)
	if err != nil {
		return err
	}
	return s.reconcile(ctx, root, areaID)
}

// reconcile drops rows of files that no longer exist and fixes changed sizes.
func (s *Service) reconcile(ctx context.Context, root *os.Root, areaID string) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT path_key, size_bytes FROM file_usage WHERE area_id=?`, areaID)
	if err != nil {
		return err
	}
	type row struct {
		key  string
		size int64
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.key, &r.size); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	return s.tx(ctx, func(tx *sql.Tx) error {
		for i, r := range all {
			if i%scanBatch == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			fi, err := root.Lstat(osPath(strings.Split(r.key, "/")))
			switch {
			case err != nil || !fi.Mode().IsRegular():
				if errors.Is(err, fs.ErrNotExist) || err == nil {
					if _, err := tx.ExecContext(ctx, `DELETE FROM file_usage WHERE area_id=? AND path_key=?`, areaID, r.key); err != nil {
						return err
					}
				}
			case fi.Size() != r.size:
				if _, err := tx.ExecContext(ctx, `UPDATE file_usage SET size_bytes=? WHERE area_id=? AND path_key=?`, fi.Size(), areaID, r.key); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ScanAll measures every available area, one at a time.
func (s *Service) ScanAll(ctx context.Context) {
	areas, err := s.Storage.List(ctx)
	if err != nil {
		return
	}
	for _, a := range areas {
		if ctx.Err() != nil {
			return
		}
		if a.Status != storage.StatusAvailable {
			continue
		}
		if err := s.ScanArea(ctx, a.ID); err != nil && !errors.Is(err, ErrScanRunning) && ctx.Err() == nil {
			s.warn("usage scan failed", "area", a.ID, "err", err)
		}
	}
}
