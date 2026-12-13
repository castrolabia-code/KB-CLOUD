package auth

import (
	"sync"
	"time"
)

// Throttle limits login attempts per account name and per client IP. It is
// keyed by the *submitted* username, so existing and non-existing accounts
// behave identically (no account enumeration through lockouts).
type Throttle struct {
	mu      sync.Mutex
	entries map[string]*throttleEntry
	now     func() time.Time
}

type throttleEntry struct {
	failures     int
	windowStart  time.Time
	blockedUntil time.Time
}

const (
	userFreeFailures = 5                // failures before backoff starts
	userMaxBackoff   = time.Hour        // cap for exponential backoff
	ipWindow         = 15 * time.Minute // sliding window for IP failures
	ipMaxFailures    = 30               // per IP per window
)

// NewThrottle returns an empty throttle.
func NewThrottle() *Throttle {
	return &Throttle{entries: map[string]*throttleEntry{}, now: time.Now}
}

// Check returns the time until which the user/IP pair is blocked (zero if allowed).
func (t *Throttle) Check(username, ip string) time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	var until time.Time
	for _, k := range []string{"u:" + username, "ip:" + ip} {
		if e := t.entries[k]; e != nil && e.blockedUntil.After(now) && e.blockedUntil.After(until) {
			until = e.blockedUntil
		}
	}
	return until
}

// Fail records a failed attempt.
func (t *Throttle) Fail(username, ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	u := t.entry("u:" + username)
	u.failures++
	if u.failures >= userFreeFailures {
		backoff := time.Minute << min(u.failures-userFreeFailures, 6)
		u.blockedUntil = now.Add(min(backoff, userMaxBackoff))
	}
	ipE := t.entry("ip:" + ip)
	if now.Sub(ipE.windowStart) > ipWindow {
		ipE.windowStart, ipE.failures = now, 0
	}
	ipE.failures++
	if ipE.failures >= ipMaxFailures {
		ipE.blockedUntil = ipE.windowStart.Add(ipWindow)
	}
}

// Succeed clears the account counter (the IP window keeps counting).
func (t *Throttle) Succeed(username string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, "u:"+username)
}

func (t *Throttle) entry(k string) *throttleEntry {
	e := t.entries[k]
	if e == nil {
		e = &throttleEntry{windowStart: t.now()}
		t.entries[k] = e
	}
	return e
}

// Prune drops idle entries to bound memory.
func (t *Throttle) Prune() {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for k, e := range t.entries {
		if e.blockedUntil.Before(now) && now.Sub(e.windowStart) > 2*userMaxBackoff {
			delete(t.entries, k)
		}
	}
}
