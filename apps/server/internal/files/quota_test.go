package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const gib = int64(1) << 30

func (f *fixture) used(user string) int64 {
	f.t.Helper()
	n, err := f.svc.userUsed(f.ctx, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestSafetyFloor(t *testing.T) {
	for _, c := range []struct{ total, want int64 }{
		{10 * gib, 256 << 20}, {100 * gib, gib}, {2000 * gib, 4 * gib},
	} {
		if got := safetyFloor(c.total); got != c.want {
			t.Errorf("floor(%d) = %d, want %d", c.total, got, c.want)
		}
	}
}

func TestDiskFullRefusesBeforeWriting(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "big.bin", strings.Repeat("x", 4096))
	// 100 GiB volume (floor 1 GiB) with exactly 1 GiB + 1 KiB free: a 4 KiB copy does not fit.
	f.svc.DiskFree = func(string) (int64, int64, error) { return gib + 1024, 100 * gib, nil }
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "big.bin", f.areaB.ID, "", PolicyFail); !errors.Is(err, ErrDiskFull) {
		t.Fatalf("want ErrDiskFull, got %v", err)
	}
	if exists(f.pathB, "big.bin") {
		t.Fatal("nothing may be written when space is refused")
	}
	entries, _ := os.ReadDir(f.pathB)
	for _, e := range entries {
		if strings.Contains(e.Name(), tmpMarker) {
			t.Fatal("temp file left behind")
		}
	}
}

func TestConcurrentReservationsAddUp(t *testing.T) {
	f := setup(t)
	// 2 GiB free over the 1 GiB floor: one 800 MiB reservation fits, two fit, a third does not.
	f.svc.DiskFree = func(string) (int64, int64, error) { return 3 * gib, 100 * gib, nil }
	const n = 800 << 20
	var wg sync.WaitGroup
	var mu sync.Mutex
	var ok, full int
	releases := []func(){}
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel, err := f.svc.reserve(f.ctx, f.areaA, f.user.ID, n)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
				releases = append(releases, rel)
			case errors.Is(err, ErrDiskFull):
				full++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok != 2 || full != 1 {
		t.Fatalf("ok=%d full=%d, want 2/1", ok, full)
	}
	if f.svc.Reserved(f.areaA.ID) != 2*n {
		t.Fatalf("reserved = %d", f.svc.Reserved(f.areaA.ID))
	}
	for _, r := range releases {
		r()
		r() // idempotent
	}
	if f.svc.Reserved(f.areaA.ID) != 0 {
		t.Fatal("reservations not released")
	}
}

func TestUserQuotaAccounting(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "src/a.bin", strings.Repeat("a", 600))
	f.write(f.pathA, "src/sub/b.bin", strings.Repeat("b", 400))
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaB.ID, f.user.ID, "", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DB.Exec(`UPDATE users SET quota_bytes=1500 WHERE id=?`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Copy(f.ctx, f.user, f.areaA.ID, "src", f.areaB.ID, "", PolicyFail); err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 1000 {
		t.Fatalf("used after copy = %d", got)
	}
	// A second copy would reach 2000 > 1500.
	if _, err := f.svc.Copy(f.ctx, f.user, f.areaA.ID, "src", f.areaB.ID, "", PolicyRename); !errors.Is(err, ErrUserQuota) {
		t.Fatalf("want ErrUserQuota, got %v", err)
	}
	if exists(f.pathB, "src (2)") {
		t.Fatal("refused copy must not write")
	}
	// Admin copies are not attributed to the user.
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "src/a.bin", f.areaB.ID, "", PolicyFail); err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 1000 {
		t.Fatalf("admin copy attributed to user: %d", got)
	}
	// Rename and move keep the attribution; trash keeps counting; restore too.
	if _, err := f.svc.Rename(f.ctx, f.user, f.areaB.ID, "src", "Proyecto", PolicyFail); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Mkdir(f.ctx, f.user, f.areaB.ID, "", "Archivo", PolicyFail); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Move(f.ctx, f.user, f.areaB.ID, "Proyecto/sub", f.areaB.ID, "Archivo", PolicyFail); err != nil {
		t.Fatal(err)
	}
	item, err := f.svc.Trash(f.ctx, f.user, f.areaB.ID, "Archivo")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 1000 {
		t.Fatalf("used after rename/move/trash = %d", got)
	}
	var keys []string
	rows, _ := f.svc.DB.Query(`SELECT path_key FROM file_usage WHERE user_id=? ORDER BY path_key`, f.user.ID)
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		keys = append(keys, k)
	}
	rows.Close()
	want := []string{".kbcloud-trash/" + item.ID + "/item/sub/b.bin", pathKey([]string{"Proyecto", "a.bin"})}
	if strings.Join(keys, "|") != strings.Join(want, "|") {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	// Purge frees the user's bytes.
	if err := f.svc.Purge(f.ctx, f.admin, item.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 600 {
		t.Fatalf("used after purge = %d", got)
	}
	// An external deletion is reconciled by the next scan.
	if err := os.Remove(filepath.Join(f.pathB, "Proyecto", "a.bin")); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ScanArea(f.ctx, f.areaB.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.used(f.user.ID); got != 0 {
		t.Fatalf("used after external delete + scan = %d", got)
	}
}

func TestAreaQuota(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "a.bin", strings.Repeat("a", 1000))
	f.write(f.pathB, "existing.bin", strings.Repeat("e", 3000))
	if _, err := f.svc.DB.Exec(`UPDATE storage_areas SET quota_bytes=5000 WHERE id=?`, f.areaB.ID); err != nil {
		t.Fatal(err)
	}
	// Quota set but never measured: refuse rather than guess.
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "a.bin", f.areaB.ID, "", PolicyFail); !errors.Is(err, ErrAreaQuota) {
		t.Fatalf("unmeasured: %v", err)
	}
	if err := f.svc.ScanArea(f.ctx, f.areaB.ID); err != nil {
		t.Fatal(err)
	}
	us, err := f.svc.Usage(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var b *AreaUsage
	for i := range us {
		if us[i].AreaID == f.areaB.ID {
			b = &us[i]
		}
	}
	// 3000 bytes of the file + the marker written at registration.
	if b == nil || b.UsedBytes == nil || *b.UsedBytes < 3000 || b.ScannedAt == nil || *b.FileCount != 2 {
		t.Fatalf("usage after scan: %+v", b)
	}
	base := *b.UsedBytes
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "a.bin", f.areaB.ID, "", PolicyFail); err != nil {
		t.Fatal(err)
	}
	used, _, _, _ := f.svc.areaUsed(f.ctx, f.areaB.ID)
	if used != base+1000 {
		t.Fatalf("delta not applied: %d vs %d", used, base+1000)
	}
	// base+1000+1000 > 5000 only when base > 3000, which it is (marker).
	if _, err := f.svc.Copy(f.ctx, f.admin, f.areaA.ID, "a.bin", f.areaB.ID, "", PolicyRename); !errors.Is(err, ErrAreaQuota) {
		t.Fatalf("over area quota: %v", err)
	}
	// A rescan keeps the total (delta folded into the measurement).
	if err := f.svc.ScanArea(f.ctx, f.areaB.ID); err != nil {
		t.Fatal(err)
	}
	if again, _, _, _ := f.svc.areaUsed(f.ctx, f.areaB.ID); again != used {
		t.Fatalf("rescan changed total: %d vs %d", again, used)
	}
}
