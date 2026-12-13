//go:build windows

package system

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ioctlDiskPerformance is CTL_CODE(IOCTL_DISK_BASE, 0x0008, METHOD_BUFFERED,
// FILE_ANY_ACCESS) from winioctl.h. It needs no read/write access to the volume.
const ioctlDiskPerformance = 0x00070020

// diskPerformance mirrors DISK_PERFORMANCE (winioctl.h); Go's alignment of
// int64/uint32 matches the C layout (88 bytes on x64).
type diskPerformance struct {
	BytesRead           int64
	BytesWritten        int64
	ReadTime            int64
	WriteTime           int64
	IdleTime            int64 // 100 ns units
	ReadCount           uint32
	WriteCount          uint32
	QueueDepth          uint32
	SplitCount          uint32
	QueryTime           int64 // 100 ns units, system clock at the query
	StorageDeviceNumber uint32
	StorageManagerName  [8]uint16
}

// readDiskCounters queries the volume holding path. It fails (metric null)
// when disk performance counters are disabled ("diskperf -n").
func readDiskCounters(path string) (diskCounters, error) {
	vol := volumeID(path) // \\?\Volume{GUID}\
	if vol == "" {
		return diskCounters{}, windows.ERROR_PATH_NOT_FOUND
	}
	name, err := windows.UTF16PtrFromString(strings.TrimSuffix(vol, `\`))
	if err != nil {
		return diskCounters{}, err
	}
	// Desired access 0: query-only handle, allowed for unprivileged accounts.
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return diskCounters{}, err
	}
	defer windows.CloseHandle(h)
	var p diskPerformance
	var n uint32
	if err := windows.DeviceIoControl(h, ioctlDiskPerformance, nil, 0, (*byte)(unsafe.Pointer(&p)), uint32(unsafe.Sizeof(p)), &n, nil); err != nil {
		return diskCounters{}, err
	}
	busy := time.Duration(p.QueryTime-p.IdleTime) * 100
	return diskCounters{
		readBytes:  uint64(p.BytesRead),
		writeBytes: uint64(p.BytesWritten),
		busy:       busy,
		clock:      time.Duration(p.QueryTime) * 100,
	}, nil
}
