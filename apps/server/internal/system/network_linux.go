//go:build linux

package system

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// netCounters sums /proc/net/dev for interfaces backed by a device
// (/sys/class/net/<if>/device) whose operstate is "up".
func netCounters() (rx, tx uint64, n int, err error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue // header lines
		}
		name = strings.TrimSpace(name)
		if !physicalUp(name) {
			continue
		}
		fs := strings.Fields(rest)
		if len(fs) < 9 {
			continue
		}
		r, err1 := strconv.ParseUint(fs[0], 10, 64)
		t, err2 := strconv.ParseUint(fs[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		rx, tx, n = rx+r, tx+t, n+1
	}
	if err := sc.Err(); err != nil {
		return 0, 0, 0, err
	}
	if n == 0 {
		return 0, 0, 0, errNoAdapter
	}
	return rx, tx, n, nil
}

func physicalUp(name string) bool {
	if name == "" || strings.ContainsAny(name, "/.") {
		return false
	}
	if _, err := os.Stat("/sys/class/net/" + name + "/device"); err != nil {
		return false
	}
	st, err := os.ReadFile("/sys/class/net/" + name + "/operstate")
	return err == nil && strings.TrimSpace(string(st)) == "up"
}
