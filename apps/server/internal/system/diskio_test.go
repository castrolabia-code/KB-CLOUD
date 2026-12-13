package system

import (
	"errors"
	"runtime"
	"testing"
	"time"
)

func TestDiskIOSampler(t *testing.T) {
	s := DiskIOSampler{Path: "x"}
	c := diskCounters{readBytes: 1000, writeBytes: 0, busy: time.Second, clock: 10 * time.Second}
	feed := func(c diskCounters, err error) func(string) (diskCounters, error) {
		return func(string) (diskCounters, error) { return c, err }
	}
	if s.sample(feed(c, nil)) != nil {
		t.Fatal("first sample must be nil")
	}
	c2 := diskCounters{readBytes: 5000, writeBytes: 2000, busy: 2 * time.Second, clock: 12 * time.Second}
	v := s.sample(feed(c2, nil))
	if v == nil || v.ReadBytesPerSec != 2000 || v.WriteBytesPerSec != 1000 || v.BusyPercent == nil || *v.BusyPercent != 50 {
		t.Fatalf("got %+v", v)
	}
	// Unknown busy time: rates only.
	c3 := diskCounters{readBytes: 5000, writeBytes: 2000, busy: -1, clock: 14 * time.Second}
	if v := s.sample(feed(c3, nil)); v == nil || v.BusyPercent != nil {
		t.Fatalf("unknown busy: %+v", v)
	}
	if s.sample(feed(diskCounters{}, errors.New("x"))) != nil {
		t.Fatal("error must yield nil")
	}
}

func TestDiskCountersReal(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("not implemented")
	}
	dir := t.TempDir()
	c, err := readDiskCounters(dir)
	if err != nil {
		if runtime.GOOS == "windows" {
			t.Fatalf("windows disk counters: %v", err) // the CI runner must expose them
		}
		t.Skipf("unavailable here: %v", err)
	}
	t.Logf("read=%d written=%d busy=%v clock=%v", c.readBytes, c.writeBytes, c.busy, c.clock)
	if c.clock <= 0 {
		t.Fatal("clock not set")
	}
	// A second sample must give sane, non-negative rates.
	time.Sleep(50 * time.Millisecond)
	s := DiskIOSampler{Path: dir}
	s.Sample()
	time.Sleep(50 * time.Millisecond)
	if v := s.Sample(); v != nil && (v.ReadBytesPerSec < 0 || v.WriteBytesPerSec < 0 || (v.BusyPercent != nil && (*v.BusyPercent < 0 || *v.BusyPercent > 100))) {
		t.Fatalf("insane sample: %+v busy=%v", v, v.BusyPercent)
	}
}
