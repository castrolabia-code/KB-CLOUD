package system

import "time"

// DiskIO is the activity of the volume holding a path, averaged over the
// sampling interval.
type DiskIO struct {
	ReadBytesPerSec  float64  `json:"readBytesPerSec"`
	WriteBytesPerSec float64  `json:"writeBytesPerSec"`
	BusyPercent      *float64 `json:"busyPercent"` // share of time with I/O in flight; nil if unknown
}

// diskCounters are cumulative values for one volume/device.
type diskCounters struct {
	readBytes, writeBytes uint64
	busy                  time.Duration // cumulative time with I/O in flight; <0 if unknown
	clock                 time.Duration // the counters' own clock (Windows QueryTime) or monotonic time
}

// DiskIOSampler computes DiskIO between successive calls for one path.
type DiskIOSampler struct {
	Path string
	last diskCounters
	ok   bool
}

// Sample returns activity since the previous call, nil on the first call or
// when the platform/volume does not expose counters (e.g. Windows with disk
// performance counters disabled, or Linux overlay filesystems).
func (s *DiskIOSampler) Sample() *DiskIO { return s.sample(readDiskCounters) }

func (s *DiskIOSampler) sample(read func(string) (diskCounters, error)) *DiskIO {
	c, err := read(s.Path)
	if err != nil {
		s.ok = false
		return nil
	}
	defer func() { s.last, s.ok = c, true }()
	dt := c.clock - s.last.clock
	if !s.ok || dt <= 0 || c.readBytes < s.last.readBytes || c.writeBytes < s.last.writeBytes {
		return nil
	}
	sec := dt.Seconds()
	out := &DiskIO{
		ReadBytesPerSec:  float64(c.readBytes-s.last.readBytes) / sec,
		WriteBytesPerSec: float64(c.writeBytes-s.last.writeBytes) / sec,
	}
	if c.busy >= 0 && s.last.busy >= 0 && c.busy >= s.last.busy {
		v := float64(c.busy-s.last.busy) / float64(dt) * 100
		if v > 100 {
			v = 100
		}
		out.BusyPercent = &v
	}
	return out
}
