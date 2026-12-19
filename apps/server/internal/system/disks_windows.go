//go:build windows

package system

import (
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
)

const ioctlVolumeGetVolumeDiskExtents = 0x00560000

// physicalDisks asks the volume holding path which physical disks it spans
// (IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS). Two drive letters on one disk give
// the same answer, which a volume ID cannot tell.
func physicalDisks(path string) []string {
	guid := volumeID(path) // \\?\Volume{...}\
	if guid == "" {
		return nil
	}
	dev, err := windows.UTF16PtrFromString(strings.TrimSuffix(guid, `\`))
	if err != nil {
		return nil
	}
	h, err := windows.CreateFile(dev, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	buf := make([]byte, 8+24*16) // NumberOfDiskExtents (+pad) and up to 16 DISK_EXTENTs
	var n uint32
	if err := windows.DeviceIoControl(h, ioctlVolumeGetVolumeDiskExtents, nil, 0, &buf[0], uint32(len(buf)), &n, nil); err != nil || n < 8 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(buf[0:4]))
	var out []string
	for i := 0; i < count && 8+24*(i+1) <= int(n); i++ {
		out = append(out, fmt.Sprintf("disk%d", binary.LittleEndian.Uint32(buf[8+24*i:])))
	}
	return out
}
