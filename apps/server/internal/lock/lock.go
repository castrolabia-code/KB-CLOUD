// Package lock prevents two server processes from using the same data
// directory, which could corrupt state.
package lock

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrLocked is returned when another process holds the lock.
var ErrLocked = errors.New("another KB-CLOUD server instance is already using this data directory")

// Lock is a held exclusive lock.
type Lock struct{ f *os.File }

// Acquire takes an exclusive, non-blocking lock on dataDir/server.lock. The
// OS releases it automatically if the process dies, so stale locks are not
// possible.
func Acquire(dataDir string) (*Lock, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dataDir, "server.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, ErrLocked
	}
	return &Lock{f: f}, nil
}

// Release frees the lock.
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	_ = unlockFile(l.f)
	err := l.f.Close()
	l.f = nil
	return err
}
