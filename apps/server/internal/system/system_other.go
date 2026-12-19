//go:build !linux && !windows

package system

import (
	"errors"
	"os"
	"time"
)

var errUnsupported = errors.New("metric not supported on this platform")

func pid() int                           { return os.Getpid() }
func cpuTimes() (uint64, uint64, error)  { return 0, 0, errUnsupported }
func readMemory() (*Memory, error)       { return nil, errUnsupported }
func readDisk(string) (*Disk, error)     { return nil, errUnsupported }
func volumeID(string) string             { return "" }
func residentBytes() (uint64, error)     { return 0, errUnsupported }
func hostUptime() (time.Duration, error) { return 0, errUnsupported }

func netCounters() (uint64, uint64, int, error) { return 0, 0, 0, errUnsupported }

func readDiskCounters(string) (diskCounters, error) { return diskCounters{}, errUnsupported }

func physicalDisks(string) []string { return nil }
