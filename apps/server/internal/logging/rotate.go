// Package logging provides structured logging with size-based rotation,
// age-based retention and redaction of sensitive attributes (spec §8.6).
package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// RotatingFile is an io.WriteCloser that rotates the underlying file once it
// exceeds maxBytes, keeping at most maxFiles rotated files and deleting
// rotated files older than retain.
type RotatingFile struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	maxFiles int
	retain   time.Duration
	f        *os.File
	size     int64
	now      func() time.Time
}

// OpenRotating opens (or creates) path for appending.
func OpenRotating(path string, maxBytes int64, maxFiles int, retain time.Duration) (*RotatingFile, error) {
	if maxBytes <= 0 || maxFiles <= 0 {
		return nil, fmt.Errorf("invalid rotation parameters")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	r := &RotatingFile{path: path, maxBytes: maxBytes, maxFiles: maxFiles, retain: retain, now: time.Now}
	if err := r.open(); err != nil {
		return nil, err
	}
	r.prune()
	return r, nil
}

func (r *RotatingFile) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, fi.Size()
	return nil
}

// Write implements io.Writer.
func (r *RotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if r.size+int64(len(p)) > r.maxBytes && r.size > 0 {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *RotatingFile) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}
	stamp := r.now().UTC().Format("20060102T150405.000000000")
	if err := os.Rename(r.path, r.path+"."+stamp); err != nil {
		// Reopen the original file so logging keeps working.
		_ = r.open()
		return err
	}
	if err := r.open(); err != nil {
		return err
	}
	r.prune()
	return nil
}

// prune removes rotated files beyond maxFiles or older than retain.
func (r *RotatingFile) prune() {
	matches, _ := filepath.Glob(r.path + ".*")
	var rotated []string
	for _, m := range matches {
		if !strings.Contains(filepath.Base(m), ".tmp") {
			rotated = append(rotated, m)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(rotated))) // newest first (timestamp suffix)
	cutoff := r.now().Add(-r.retain)
	for i, m := range rotated {
		fi, err := os.Stat(m)
		if err != nil {
			continue
		}
		if i >= r.maxFiles || (r.retain > 0 && fi.ModTime().Before(cutoff)) {
			_ = os.Remove(m)
		}
	}
}

// Close closes the current file.
func (r *RotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
