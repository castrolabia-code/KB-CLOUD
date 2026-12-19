package files

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Search limits: a search walks the folder live (no index, so results are never
// stale and nothing about private files is copied into a database). These bounds
// keep one search from tying up a small server.
const (
	MaxSearchResults = 1000
	MaxSearchScan    = 500_000
)

// ErrInvalidSearch reports a malformed search (bad type, size range or pattern).
var ErrInvalidSearch = errors.New("invalid search parameters")

var fileKinds = map[string]string{
	".mp3": "audio", ".m4a": "audio", ".aac": "audio", ".ogg": "audio", ".oga": "audio", ".opus": "audio",
	".flac": "audio", ".wav": "audio", ".wma": "audio",
	".pdf": "document", ".doc": "document", ".docx": "document", ".xls": "document", ".xlsx": "document",
	".ppt": "document", ".pptx": "document", ".odt": "document", ".ods": "document", ".odp": "document",
	".txt": "document", ".md": "document", ".rtf": "document", ".csv": "document",
	".zip": "archive", ".rar": "archive", ".7z": "archive", ".tar": "archive", ".gz": "archive",
	".tgz": "archive", ".bz2": "archive", ".xz": "archive",
}

// SearchKinds are the accepted values of SearchQuery.Kind.
var SearchKinds = []string{"image", "video", "audio", "document", "archive", "folder"}

// FileKind classifies a file name by extension: image, video, audio, document,
// archive or "" (other).
func FileKind(name string) string {
	if k := MediaKind(name); k != "" {
		return k
	}
	return fileKinds[strings.ToLower(filepath.Ext(name))]
}

// SearchQuery filters a search. Zero values mean "any".
type SearchQuery struct {
	// Name: case-insensitive; a plain text matches anywhere in the name, a text with
	// * or ? is a whole-name pattern.
	Name    string
	Exts    []string // without dot, case-insensitive
	Kind    string   // one of SearchKinds
	MinSize int64    // bytes; files only
	MaxSize int64    // bytes; 0 = no limit
	After   time.Time
	Before  time.Time
}

// SearchResult lists matches, newest first.
type SearchResult struct {
	AreaID  string  `json:"areaId"`
	Path    string  `json:"path"`
	Items   []Entry `json:"items"`
	Scanned int     `json:"scanned"`
	// Truncated: more than MaxSearchResults matched or the walk stopped at
	// MaxSearchScan entries; narrow the search.
	Truncated bool `json:"truncated"`
}

func (q *SearchQuery) normalize() error {
	q.Name = strings.ToLower(strings.TrimSpace(q.Name))
	if q.Name != "" && strings.ContainsAny(q.Name, "*?") {
		if _, err := path.Match(q.Name, ""); err != nil {
			return ErrInvalidSearch
		}
	}
	for i, e := range q.Exts {
		q.Exts[i] = "." + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(e), "."))
	}
	if q.Kind != "" {
		ok := false
		for _, k := range SearchKinds {
			ok = ok || k == q.Kind
		}
		if !ok {
			return ErrInvalidSearch
		}
	}
	if q.MinSize < 0 || q.MaxSize < 0 || (q.MaxSize > 0 && q.MaxSize < q.MinSize) {
		return ErrInvalidSearch
	}
	if !q.After.IsZero() && !q.Before.IsZero() && q.Before.Before(q.After) {
		return ErrInvalidSearch
	}
	return nil
}

func (q *SearchQuery) match(info fs.FileInfo) bool {
	name := strings.ToLower(info.Name())
	if q.Name != "" {
		if strings.ContainsAny(q.Name, "*?") {
			if ok, _ := path.Match(q.Name, name); !ok {
				return false
			}
		} else if !strings.Contains(name, q.Name) {
			return false
		}
	}
	mod := info.ModTime()
	if (!q.After.IsZero() && mod.Before(q.After)) || (!q.Before.IsZero() && !mod.Before(q.Before)) {
		return false
	}
	if info.IsDir() {
		// Folders match only on name and date, and never when a file-only filter is set.
		return q.Kind == "folder" || (q.Kind == "" && len(q.Exts) == 0 && q.MinSize == 0 && q.MaxSize == 0 && q.Name != "")
	}
	if q.Kind == "folder" || (q.Kind != "" && FileKind(name) != q.Kind) {
		return false
	}
	if len(q.Exts) > 0 {
		ext, ok := filepath.Ext(name), false
		for _, e := range q.Exts {
			ok = ok || e == ext
		}
		if !ok {
			return false
		}
	}
	return info.Size() >= q.MinSize && (q.MaxSize == 0 || info.Size() <= q.MaxSize)
}

// Search finds files and folders below a folder by name, extension, type, size and
// date. It needs read access to the folder (grants only widen access below a
// folder, so everything found is readable). File contents are not searched.
func (s *Service) Search(ctx context.Context, a Actor, areaID, rel string, q SearchQuery) (*SearchResult, error) {
	if err := q.normalize(); err != nil {
		return nil, err
	}
	root, parts, err := s.openTree(ctx, a, areaID, rel)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	res := &SearchResult{AreaID: areaID, Path: apiPath(parts), Items: []Entry{}}
	err = walkTree(ctx, root, parts, func(dir []string, info fs.FileInfo) bool {
		res.Scanned++
		if res.Scanned > MaxSearchScan {
			res.Truncated = true
			return false
		}
		if q.match(info) {
			res.Items = append(res.Items, entryOf(dir, info))
			if len(res.Items) > 4*MaxSearchResults { // keep memory bounded: keep the newest
				sortEntries(res.Items)
				res.Items = res.Items[:MaxSearchResults]
				res.Truncated = true
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	sortEntries(res.Items)
	if len(res.Items) > MaxSearchResults {
		res.Items = res.Items[:MaxSearchResults]
		res.Truncated = true
	}
	return res, nil
}

func sortEntries(items []Entry) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Modified != items[j].Modified {
			return items[i].Modified > items[j].Modified // RFC3339 UTC sorts as text
		}
		return items[i].Path < items[j].Path
	})
}
