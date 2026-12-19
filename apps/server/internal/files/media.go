package files

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// MaxMediaScan bounds one gallery listing: at most this many photos and videos are
// collected (newest kept), so a huge library cannot exhaust the server's memory.
const MaxMediaScan = 50_000

var mediaKinds = map[string]string{
	".jpg": "image", ".jpeg": "image", ".png": "image", ".gif": "image", ".webp": "image",
	".heic": "image", ".heif": "image", ".bmp": "image", ".tif": "image", ".tiff": "image",
	".mp4": "video", ".mov": "video", ".m4v": "video", ".3gp": "video", ".webm": "video", ".mkv": "video", ".avi": "video",
}

// MediaKind returns "image", "video" or "" for a file name.
func MediaKind(name string) string { return mediaKinds[strings.ToLower(filepath.Ext(name))] }

// MediaItem is a photo or video in a gallery listing.
type MediaItem struct {
	Entry
	Kind string `json:"kind"`
}

// MediaPage is one page of a gallery listing, newest first.
type MediaPage struct {
	AreaID string      `json:"areaId"`
	Path   string      `json:"path"`
	Items  []MediaItem `json:"items"`
	Total  int         `json:"total"`
	Offset int         `json:"offset"`
	// Truncated: the folder holds more than MaxMediaScan items; only the newest are listed.
	Truncated bool `json:"truncated"`
}

// Media lists the photos and videos under a folder and all its subfolders, newest
// first. Like List it needs read access to the folder; grants only widen access
// below a folder, so everything found is readable. Links are never followed, and
// the area's own folders (trash, partial uploads) are skipped.
func (s *Service) Media(ctx context.Context, a Actor, areaID, rel string, offset, limit int) (*MediaPage, error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, areaID, parts, Read); err != nil {
		return nil, err
	}
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noLinks(root, parts); err != nil {
		return nil, err
	}
	if fi, err := root.Lstat(osPath(parts)); err != nil {
		return nil, mapErr(err)
	} else if !fi.IsDir() {
		return nil, ErrNotDirectory
	}

	var items []MediaItem
	truncated := false
	stack := [][]string{parts}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if len(dir) > storage.MaxPathDepth {
			continue
		}
		f, err := root.Open(osPath(dir))
		if err != nil {
			continue // vanished or unreadable meanwhile: skip, do not fail the gallery
		}
		des, err := f.ReadDir(-1)
		f.Close()
		if err != nil {
			continue
		}
		for _, de := range des {
			name := de.Name()
			if (len(dir) == 0 && reserved(name)) || hiddenTemp(name) {
				continue
			}
			info, err := de.Info()
			if err != nil || storage.IsLinkLike(info) {
				continue
			}
			if info.IsDir() {
				stack = append(stack, join(dir, name))
				continue
			}
			kind := MediaKind(name)
			if kind == "" || !info.Mode().IsRegular() {
				continue
			}
			items = append(items, MediaItem{Entry: entryOf(dir, info), Kind: kind})
			if len(items) > 2*MaxMediaScan { // keep memory bounded: drop the oldest as we go
				sortMedia(items)
				items = items[:MaxMediaScan]
				truncated = true
			}
		}
	}
	sortMedia(items)
	if len(items) > MaxMediaScan {
		items = items[:MaxMediaScan]
		truncated = true
	}
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	offset = max(0, offset)
	page := []MediaItem{}
	if offset < len(items) {
		page = items[offset:min(offset+limit, len(items))]
	}
	return &MediaPage{AreaID: areaID, Path: apiPath(parts), Items: page, Total: len(items), Offset: offset, Truncated: truncated}, nil
}

func sortMedia(items []MediaItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Modified != items[j].Modified {
			return items[i].Modified > items[j].Modified // RFC3339 UTC sorts as text
		}
		return items[i].Path < items[j].Path
	})
}
