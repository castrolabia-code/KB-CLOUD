package storage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
)

// TrashDirName is the per-area trash folder (ADR-0014). Like MarkerName it is
// hidden from listings and unreachable through the file API.
const TrashDirName = ".kbcloud-trash"

// UploadsDirName holds partial uploads of an area (ADR-0016). Reserved like TrashDirName.
const UploadsDirName = ".kbcloud-uploads"

// VersionsDirName holds previous contents of replaced files (ADR-0030). Reserved like TrashDirName.
const VersionsDirName = ".kbcloud-versions"

// VaultDirName holds encrypted vault blobs (ADR-0033); reserved like the trash.
const VaultDirName = ".kbcloud-vault"

// ErrAreaUnavailable means the area is disabled, disconnected or its marker
// does not match: file operations are paused (never treated as empty).
var ErrAreaUnavailable = errors.New("storage area is not available")

// IsLinkLike reports symlinks, junctions and other reparse points/special files.
func IsLinkLike(fi os.FileInfo) bool { return isLinkLike(fi) }

// CaseInsensitiveFS reports whether path comparisons ignore case on this OS.
func CaseInsensitiveFS() bool { return caseInsensitiveFS }

// OpenRoot opens an area for file operations. The marker is read through the
// opened root itself, so the handle provably points at this area (not at a
// different disk that took its drive letter between a check and the open).
// The caller must Close the root.
func (m *Manager) OpenRoot(ctx context.Context, id string) (*os.Root, *Area, error) {
	a, err := m.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if a.Status == StatusDisabled {
		return nil, a, ErrAreaUnavailable
	}
	fi, err := os.Lstat(a.Path)
	if err != nil || !fi.IsDir() || isLinkLike(fi) {
		return nil, a, ErrAreaUnavailable
	}
	r, err := os.OpenRoot(a.Path)
	if err != nil {
		return nil, a, ErrAreaUnavailable
	}
	b, err := r.ReadFile(MarkerName)
	var mk Marker
	if err != nil || json.Unmarshal(b, &mk) != nil || mk.AreaID != a.ID {
		r.Close()
		return nil, a, ErrAreaUnavailable
	}
	return r, a, nil
}
