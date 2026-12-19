// Package system reads host metrics. Values that the platform cannot provide
// are reported as unavailable (nil) — never estimated or invented (spec §6.4).
package system

import (
	"runtime"
	"time"
)

// Memory describes physical memory in bytes.
type Memory struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
	UsedBytes      uint64 `json:"usedBytes"`
}

// Disk describes capacity of the volume containing a path.
type Disk struct {
	TotalBytes uint64 `json:"totalBytes"`
	FreeBytes  uint64 `json:"freeBytes"` // available to the server's account
}

// Process describes the server process itself.
type Process struct {
	PID           int     `json:"pid"`
	ResidentBytes *uint64 `json:"residentBytes"` // working set / RSS; nil if unavailable
	GoHeapBytes   uint64  `json:"goHeapBytes"`
	GoSysBytes    uint64  `json:"goSysBytes"`
	Goroutines    int     `json:"goroutines"`
}

// CPUSampler computes system-wide CPU utilisation between successive calls.
type CPUSampler struct {
	lastIdle, lastTotal uint64
	ok                  bool
}

// Sample returns utilisation (0-100) since the previous call. The first call
// primes the sampler and returns nil.
func (s *CPUSampler) Sample() *float64 {
	idle, total, err := cpuTimes()
	if err != nil {
		return nil
	}
	defer func() { s.lastIdle, s.lastTotal, s.ok = idle, total, true }()
	if !s.ok || total <= s.lastTotal {
		return nil
	}
	di, dt := float64(idle-s.lastIdle), float64(total-s.lastTotal)
	v := (1 - di/dt) * 100
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return &v
}

// ReadMemory returns physical memory statistics.
func ReadMemory() (*Memory, error) { return readMemory() }

// ReadDisk returns capacity of the volume containing path.
func ReadDisk(path string) (*Disk, error) { return readDisk(path) }

// VolumeID returns an OS identifier for the volume holding path (Windows
// volume GUID path), or "" when unavailable. Informative only.
func VolumeID(path string) string { return volumeID(path) }

// ReadProcess returns metrics for the current process.
func ReadProcess() Process {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	p := Process{
		PID:         pid(),
		GoHeapBytes: ms.HeapAlloc,
		GoSysBytes:  ms.Sys,
		Goroutines:  runtime.NumGoroutine(),
	}
	if rss, err := residentBytes(); err == nil {
		p.ResidentBytes = &rss
	}
	return p
}

// Uptime of the host, or nil if unavailable.
func HostUptime() *time.Duration {
	d, err := hostUptime()
	if err != nil {
		return nil
	}
	return &d
}

// PhysicalDisks names the physical disks holding path ("disk0" on Windows,
// "sda" on Linux), or nil when it cannot be told (network share, container
// overlay, unsupported platform). Used to warn when a backup would land on
// the same disk as the data it protects.
func PhysicalDisks(path string) []string { return physicalDisks(path) }

// SameDisk reports whether a and b share a physical disk; known is false when
// either could not be resolved.
func SameDisk(a, b string) (same, known bool) {
	da, db := PhysicalDisks(a), PhysicalDisks(b)
	if len(da) == 0 || len(db) == 0 {
		return false, false
	}
	for _, x := range da {
		for _, y := range db {
			if x == y {
				return true, true
			}
		}
	}
	return false, true
}
