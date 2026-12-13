//go:build windows

package system

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// MIB_IF_ROW2.InterfaceAndOperStatusFlags bits (netioapi.h).
const (
	ifFlagHardwareInterface = 0x01
	ifFlagFilterInterface   = 0x02
)

// netCounters sums the octet counters of hardware interfaces that are up.
// Filter interfaces (e.g. WFP LightWeight Filter rows) repeat the counters of
// the adapter they sit on and are skipped.
func netCounters() (rx, tx uint64, n int, err error) {
	var t *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfTableNormal, &t); err != nil {
		return 0, 0, 0, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(t))
	rows := unsafe.Slice(&t.Table[0], t.NumEntries)
	for i := range rows {
		r := &rows[i]
		if r.InterfaceAndOperStatusFlags&ifFlagHardwareInterface == 0 ||
			r.InterfaceAndOperStatusFlags&ifFlagFilterInterface != 0 ||
			r.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK ||
			r.OperStatus != windows.IfOperStatusUp {
			continue
		}
		rx, tx, n = rx+r.InOctets, tx+r.OutOctets, n+1
	}
	if n == 0 {
		return 0, 0, 0, errNoAdapter
	}
	return rx, tx, n, nil
}
