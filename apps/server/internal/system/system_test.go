package system

import (
	"runtime"
	"testing"
	"time"
)

func TestMetricsAvailableOnSupportedPlatforms(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("metrics not implemented")
	}
	m, err := ReadMemory()
	if err != nil || m.TotalBytes == 0 || m.AvailableBytes > m.TotalBytes {
		t.Fatalf("memory: %+v %v", m, err)
	}
	d, err := ReadDisk(t.TempDir())
	if err != nil || d.TotalBytes == 0 || d.FreeBytes > d.TotalBytes {
		t.Fatalf("disk: %+v %v", d, err)
	}
	p := ReadProcess()
	if p.ResidentBytes == nil || *p.ResidentBytes == 0 {
		t.Fatal("rss unavailable")
	}
	var s CPUSampler
	if s.Sample() != nil {
		t.Fatal("first sample must be nil")
	}
	time.Sleep(50 * time.Millisecond)
	if v := s.Sample(); v != nil && (*v < 0 || *v > 100) {
		t.Fatalf("cpu out of range: %v", *v)
	}
}
