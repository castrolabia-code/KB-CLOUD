//go:build windows && amd64

package system

import (
	"testing"
	"unsafe"
)

func TestDiskPerformanceSize(t *testing.T) {
	if s := unsafe.Sizeof(diskPerformance{}); s != 88 {
		t.Fatalf("DISK_PERFORMANCE size %d, want 88", s)
	}
}
