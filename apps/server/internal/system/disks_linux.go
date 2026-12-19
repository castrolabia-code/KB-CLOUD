//go:build linux

package system

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// physicalDisks resolves the block device holding path to its parent disk
// through sysfs (/sys/dev/block/MAJ:MIN -> .../block/sda/sda1).
func physicalDisks(path string) []string {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return nil
	}
	link, err := os.Readlink(fmt.Sprintf("/sys/dev/block/%d:%d", unix.Major(st.Dev), unix.Minor(st.Dev)))
	if err != nil {
		return nil
	}
	parts := strings.Split(link, "/")
	for i, p := range parts {
		if p == "block" && i+1 < len(parts) {
			return []string{parts[i+1]}
		}
	}
	return nil
}
