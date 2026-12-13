package system

import (
	"errors"
	"runtime"
	"testing"
	"time"
)

func TestNetSampler(t *testing.T) {
	var s NetSampler
	t0 := time.Unix(1000, 0)
	feed := func(rx, tx uint64, n int, err error) func() (uint64, uint64, int, error) {
		return func() (uint64, uint64, int, error) { return rx, tx, n, err }
	}
	if s.sampleAt(t0, feed(100, 50, 1, nil)) != nil {
		t.Fatal("first sample must be nil")
	}
	v := s.sampleAt(t0.Add(2*time.Second), feed(2100, 1050, 1, nil))
	if v == nil || v.RxBytesPerSec != 1000 || v.TxBytesPerSec != 500 || v.Adapters != 1 {
		t.Fatalf("rates: %+v", v)
	}
	// An adapter appeared: no spike, just one skipped sample.
	if s.sampleAt(t0.Add(4*time.Second), feed(9e9, 9e9, 2, nil)) != nil {
		t.Fatal("adapter change must yield nil")
	}
	// Counter went backwards (adapter removed / reset): nil, never negative.
	if s.sampleAt(t0.Add(6*time.Second), feed(10, 10, 2, nil)) != nil {
		t.Fatal("counter drop must yield nil")
	}
	if s.sampleAt(t0.Add(8*time.Second), feed(0, 0, 0, errors.New("x"))) != nil {
		t.Fatal("error must yield nil")
	}
	if s.sampleAt(t0.Add(10*time.Second), feed(10, 10, 2, nil)) != nil {
		t.Fatal("first sample after an error must be nil")
	}
}

func TestNetCountersReal(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("not implemented")
	}
	rx, tx, n, err := netCounters()
	if errors.Is(err, errNoAdapter) {
		t.Skipf("unavailable here: %v", err)
	}
	if err != nil || n == 0 {
		t.Fatalf("counters: %d %d %d %v", rx, tx, n, err)
	}
	t.Logf("%d physical adapters up, rx=%d tx=%d", n, rx, tx)
}
