//go:build linux

package system

import (
	"bufio"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

var monoStart = time.Now()

// readDiskCounters reads /proc/diskstats for the block device (or partition)
// that holds path. Sectors in diskstats are always 512 bytes.
func readDiskCounters(path string) (diskCounters, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return diskCounters{}, err
	}
	maj, min := unix.Major(st.Dev), unix.Minor(st.Dev)
	if maj == 0 {
		return diskCounters{}, errors.New("not a block device (overlay/tmpfs)")
	}
	f, err := os.Open("/proc/diskstats")
	if err != nil {
		return diskCounters{}, err
	}
	defer f.Close()
	want := strconv.FormatUint(uint64(maj), 10) + " " + strconv.FormatUint(uint64(min), 10)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 13 || fs[0]+" "+fs[1] != want {
			continue
		}
		u := func(i int) uint64 { v, _ := strconv.ParseUint(fs[i], 10, 64); return v }
		return diskCounters{
			readBytes:  u(5) * 512,
			writeBytes: u(9) * 512,
			busy:       time.Duration(u(12)) * time.Millisecond, // io_ticks
			clock:      time.Since(monoStart),
		}, nil
	}
	if err := sc.Err(); err != nil {
		return diskCounters{}, err
	}
	return diskCounters{}, errors.New("device not in /proc/diskstats")
}
