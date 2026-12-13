package system

import (
	"errors"
	"time"
)

// Network is the aggregate throughput of the physical network adapters that
// are up. Virtual adapters (loopback, containers, WFP filter rows) are
// excluded so traffic is not counted twice.
type Network struct {
	RxBytesPerSec float64 `json:"rxBytesPerSec"`
	TxBytesPerSec float64 `json:"txBytesPerSec"`
	Adapters      int     `json:"adapters"`
}

// errNoAdapter means no physical adapter is up: the metric is unavailable
// rather than "0 B/s".
var errNoAdapter = errors.New("no physical network adapter is up")

// NetSampler computes throughput between successive calls.
type NetSampler struct {
	lastRx, lastTx uint64
	lastN          int
	last           time.Time
	ok             bool
}

// Sample returns throughput since the previous call. It returns nil on the
// first call, when counters are unavailable, and when the set of adapters
// changed (a counter drop or a new adapter would produce a false spike).
func (s *NetSampler) Sample() *Network {
	return s.sampleAt(time.Now(), netCounters)
}

func (s *NetSampler) sampleAt(now time.Time, read func() (rx, tx uint64, n int, err error)) *Network {
	rx, tx, n, err := read()
	if err != nil {
		s.ok = false
		return nil
	}
	defer func() { s.lastRx, s.lastTx, s.lastN, s.last, s.ok = rx, tx, n, now, true }()
	dt := now.Sub(s.last).Seconds()
	if !s.ok || n != s.lastN || rx < s.lastRx || tx < s.lastTx || dt <= 0 {
		return nil
	}
	return &Network{RxBytesPerSec: float64(rx-s.lastRx) / dt, TxBytesPerSec: float64(tx-s.lastTx) / dt, Adapters: n}
}
