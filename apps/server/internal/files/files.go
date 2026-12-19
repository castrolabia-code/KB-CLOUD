// Package files implements the file explorer over storage areas (ADR-0014):
// unified browsing, per-folder grants, trash, copy/move with conflict
// policies. Every disk access goes through os.Root opened on the area and
// additionally refuses links (ADR-0009). Nothing here deletes user data
// except the explicit, admin-only trash purge.
package files

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Errors (mapped to stable API codes by httpapi).
var (
	ErrNotFound      = errors.New("file or folder not found")
	ErrExists        = errors.New("an item with that name already exists")
	ErrNotDirectory  = errors.New("not a folder")
	ErrIsDirectory   = errors.New("is a folder")
	ErrAccessDenied  = errors.New("access denied")
	ErrInvalidMove   = errors.New("invalid move or copy (into itself, or the area root)")
	ErrTrashNotFound = errors.New("trash item not found")
	ErrInvalidGrant  = errors.New("invalid grant")
	ErrTooDeep       = errors.New("folder tree too deep")
)

// Roles, as stored in users.role.
const (
	RoleAdmin = "admin"
	RoleGuest = "guest"
)

// Actor is who performs an operation.
type Actor struct {
	ID   string
	Role string
	// Client identifies the device or integration for preventive protection
	// (ADR-0036): "" for browser sessions and server tasks, which are not watched.
	Client      string
	ClientLabel string
	// Scope, when set, replaces every other permission: the actor (an
	// integration credential, ADR-0036) reaches only that folder, with that
	// access, whatever the user's role or grants.
	Scope *Scope
}

// guard records a destructive change by the actor's client.
func (s *Service) guard(ctx context.Context, a Actor) error {
	if s.Guard == nil || a.Client == "" {
		return nil
	}
	return s.Guard.Hit(ctx, a.Client, a.ClientLabel, a.ID)
}

// inScope reports whether a folder is inside the actor's scope (always true
// without one). An integration shares its creator's account, so this keeps it
// from seeing the creator's own upload sessions elsewhere.
func (a Actor) inScope(areaID, dir string) bool {
	if a.Scope == nil {
		return true
	}
	parts, err := clean(dir)
	return err == nil && areaID == a.Scope.AreaID && within(a.Scope.Parts, parts)
}

// Scope is the one folder an integration credential may reach.
type Scope struct {
	AreaID string
	Parts  []string
	Access Access
}

func (a Actor) admin() bool { return a.Scope == nil && a.Role == RoleAdmin }

// Access level on a path.
type Access int

// Access levels.
const (
	None Access = iota
	Read
	Write
)

func (a Access) String() string {
	switch a {
	case Read:
		return "read"
	case Write:
		return "write"
	}
	return "none"
}

// ParseAccess parses "read" or "write".
func ParseAccess(s string) (Access, bool) {
	switch s {
	case "read":
		return Read, true
	case "write":
		return Write, true
	}
	return None, false
}

// Policy decides what happens when the target name exists. There is no
// overwrite policy on purpose: replacing requires an explicit delete (to the
// trash) first, so no operation silently destroys data.
type Policy string

// Conflict policies.
const (
	PolicyFail   Policy = "fail"
	PolicyRename Policy = "rename"
)

// ParsePolicy accepts "", "fail" or "rename".
func ParsePolicy(s string) (Policy, bool) {
	switch Policy(s) {
	case "", PolicyFail:
		return PolicyFail, true
	case PolicyRename:
		return PolicyRename, true
	}
	return "", false
}

// Entry is one item of a listing.
type Entry struct {
	Name     string `json:"name"`
	Path     string `json:"path"` // relative to the area, "/"-separated
	IsDir    bool   `json:"isDir"`
	Size     *int64 `json:"size"` // files only
	Modified string `json:"modified"`
	Link     bool   `json:"link"` // symlink/junction: shown, never followed
}

// Service performs file operations.
type Service struct {
	DB      *sql.DB
	Storage *storage.Manager
	Log     *slog.Logger

	// DiskFree overrides the free/total space probe (tests); nil = real volume.
	DiskFree func(path string) (free, total int64, err error)

	// MaxTransfers caps concurrent chunk writes (limits.maxConcurrentTransfers).
	MaxTransfers int

	// Guard counts destructive changes per client and refuses them once the
	// client is paused (ADR-0036); nil disables it.
	Guard interface {
		Hit(ctx context.Context, key, label, userID string) error
	}

	locks   sync.Map // area id -> *sync.Mutex
	q       quotaState
	uploads sync.Map // upload id -> *uploadRT
	semOnce sync.Once
	sem     chan struct{}
}

const (
	tmpMarker   = ".kbtmp-"
	maxTreeDeep = 256
	dirPerm     = 0o755
	filePerm    = 0o644
	// MaxPageSize caps one listing page.
	MaxPageSize = 1000
)

// ---- paths -------------------------------------------------------------

// clean parses a client path. Reserved names (marker, trash) at the area top
// level are reported as not found: they are not part of the user's space.
func clean(rel string) ([]string, error) {
	parts, err := storage.CleanRelative(rel)
	if err != nil {
		return nil, err
	}
	if len(parts) > 0 && reserved(parts[0]) {
		return nil, ErrNotFound
	}
	return parts, nil
}

func reserved(name string) bool {
	return strings.EqualFold(name, storage.MarkerName) || strings.EqualFold(name, storage.TrashDirName) ||
		strings.EqualFold(name, storage.UploadsDirName) || strings.EqualFold(name, storage.VersionsDirName) ||
		strings.EqualFold(name, storage.VaultDirName)
}

func hiddenTemp(name string) bool {
	return strings.HasPrefix(name, ".") && strings.Contains(name, tmpMarker)
}

func osPath(parts []string) string {
	if len(parts) == 0 {
		return "."
	}
	return filepath.Join(parts...)
}

func apiPath(parts []string) string { return strings.Join(parts, "/") }

func join(dir []string, name string) []string {
	out := make([]string, 0, len(dir)+1)
	return append(append(out, dir...), name)
}

func sameName(a, b string) bool {
	if storage.CaseInsensitiveFS() {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// within reports whether p equals prefix or lies below it (component-wise).
func within(prefix, p []string) bool {
	if len(p) < len(prefix) {
		return false
	}
	for i := range prefix {
		if !sameName(prefix[i], p[i]) {
			return false
		}
	}
	return true
}

// noLinks refuses any existing component that is a link or reparse point.
func noLinks(root *os.Root, parts []string) error {
	for i := range parts {
		fi, err := root.Lstat(osPath(parts[:i+1]))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return mapErr(err)
		}
		if storage.IsLinkLike(fi) {
			return storage.ErrLinkNotAllowed
		}
	}
	return nil
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return ErrNotFound
	case errors.Is(err, fs.ErrExist):
		return ErrExists
	case errors.Is(err, fs.ErrPermission):
		return ErrAccessDenied
	}
	return err
}

func entryOf(dir []string, fi fs.FileInfo) Entry {
	link := storage.IsLinkLike(fi)
	e := Entry{Name: fi.Name(), Path: apiPath(join(dir, fi.Name())), IsDir: fi.IsDir() && !link,
		Modified: fi.ModTime().UTC().Format(time.RFC3339), Link: link}
	if !e.IsDir && !link {
		n := fi.Size()
		e.Size = &n
	}
	return e
}

// ---- locking -----------------------------------------------------------

func (s *Service) lock(ids ...string) func() {
	sort.Strings(ids)
	var held []*sync.Mutex
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		v, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
		mu := v.(*sync.Mutex)
		mu.Lock()
		held = append(held, mu)
	}
	return func() {
		for i := len(held) - 1; i >= 0; i-- {
			held[i].Unlock()
		}
	}
}

// ---- roots and listing ---------------------------------------------------

// Root is an entry point of the unified space: an area, or a granted folder
// inside one.
type Root struct {
	AreaID   string `json:"areaId"`
	AreaName string `json:"areaName"`
	Path     string `json:"path"`
	Name     string `json:"name"`
	Access   string `json:"access"`
	Status   string `json:"status"`
}

// Roots lists the entry points visible to the actor, ordered by name.
func (s *Service) Roots(ctx context.Context, a Actor) ([]Root, error) {
	areas, err := s.Storage.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []Root{}
	if a.Scope != nil {
		for _, ar := range areas {
			if ar.ID == a.Scope.AreaID {
				name := ar.Name
				if n := len(a.Scope.Parts); n > 0 {
					name = a.Scope.Parts[n-1]
				}
				out = append(out, Root{AreaID: ar.ID, AreaName: ar.Name, Path: apiPath(a.Scope.Parts), Name: name, Access: a.Scope.Access.String(), Status: ar.Status})
			}
		}
		return out, nil
	}
	for _, ar := range areas {
		if a.admin() {
			out = append(out, Root{AreaID: ar.ID, AreaName: ar.Name, Name: ar.Name, Access: Write.String(), Status: ar.Status})
			continue
		}
		gs, err := s.grantsFor(ctx, a.ID, ar.ID)
		if err != nil {
			return nil, err
		}
		for _, g := range gs {
			covered := false
			for _, o := range gs {
				if len(o.parts) < len(g.parts) && within(o.parts, g.parts) {
					covered = true
					break
				}
			}
			if covered {
				continue
			}
			name := ar.Name
			if len(g.parts) > 0 {
				name = g.parts[len(g.parts)-1]
			}
			acc, _ := s.access(ctx, a, ar.ID, g.parts)
			out = append(out, Root{AreaID: ar.ID, AreaName: ar.Name, Path: apiPath(g.parts), Name: name, Access: acc.String(), Status: ar.Status})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Listing is one page of a folder.
type Listing struct {
	AreaID  string  `json:"areaId"`
	Path    string  `json:"path"`
	Access  string  `json:"access"`
	Entries []Entry `json:"entries"`
	Total   int     `json:"total"`
	Offset  int     `json:"offset"`
}

// List returns a page of a folder: folders first, then files, by name.
func (s *Service) List(ctx context.Context, a Actor, areaID, rel string, offset, limit int) (*Listing, error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, err
	}
	acc, err := s.need(ctx, a, areaID, parts, Read)
	if err != nil {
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
	f, err := root.Open(osPath(parts))
	if err != nil {
		return nil, mapErr(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, mapErr(err)
	}
	if !fi.IsDir() {
		return nil, ErrNotDirectory
	}
	des, err := f.ReadDir(-1)
	if err != nil {
		return nil, mapErr(err)
	}
	entries := make([]Entry, 0, len(des))
	for _, de := range des {
		name := de.Name()
		if (len(parts) == 0 && reserved(name)) || hiddenTemp(name) {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue // vanished meanwhile
		}
		entries = append(entries, entryOf(parts, info))
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
	if limit <= 0 || limit > MaxPageSize {
		limit = MaxPageSize
	}
	if offset < 0 {
		offset = 0
	}
	total := len(entries)
	page := []Entry{}
	if offset < total {
		end := min(offset+limit, total)
		page = entries[offset:end]
	}
	return &Listing{AreaID: areaID, Path: apiPath(parts), Access: acc.String(), Entries: page, Total: total, Offset: offset}, nil
}

// Stat returns one item.
func (s *Service) Stat(ctx context.Context, a Actor, areaID, rel string) (*Entry, error) {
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
	fi, err := root.Lstat(osPath(parts))
	if err != nil {
		return nil, mapErr(err)
	}
	e := entryOf(parts[:max(0, len(parts)-1)], fi)
	if len(parts) == 0 {
		e.Name, e.Path = "", ""
	}
	return &e, nil
}

// Open opens a file for download. The caller closes the file.
func (s *Service) Open(ctx context.Context, a Actor, areaID, rel string) (*os.File, fs.FileInfo, error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, nil, err
	}
	if len(parts) == 0 {
		return nil, nil, ErrIsDirectory
	}
	if _, err := s.need(ctx, a, areaID, parts, Read); err != nil {
		return nil, nil, err
	}
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close() // an open *os.File stays valid after its root closes
	if err := noLinks(root, parts); err != nil {
		return nil, nil, err
	}
	f, err := root.Open(osPath(parts))
	if err != nil {
		return nil, nil, mapErr(err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, mapErr(err)
	}
	if fi.IsDir() {
		f.Close()
		return nil, nil, ErrIsDirectory
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, storage.ErrLinkNotAllowed
	}
	return f, fi, nil
}

// ---- mutations -----------------------------------------------------------

// available returns name, or a free "name (n).ext" variant under PolicyRename.
func available(root *os.Root, dir []string, name string, p Policy) (string, error) {
	exists := func(n string) (bool, error) {
		_, err := root.Lstat(osPath(join(dir, n)))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return err == nil, mapErr(err)
	}
	ok, err := exists(name)
	if err != nil || !ok {
		return name, err
	}
	if p != PolicyRename {
		return "", ErrExists
	}
	stem, ext := name, ""
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		stem, ext = name[:i], name[i:]
	}
	for n := 2; n < 1000; n++ {
		cand := stem + " (" + itoa(n) + ")" + ext
		if storage.ValidateName(cand) != nil {
			break
		}
		if ok, err := exists(cand); err != nil {
			return "", err
		} else if !ok {
			return cand, nil
		}
	}
	return "", ErrExists
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func (s *Service) audit(ctx context.Context, a Actor, action, areaID, path string, err error, details map[string]any) {
	_ = audit.Record(ctx, s.DB, audit.Entry{Actor: a.ID, Action: action, Target: areaID + ":" + path, Success: err == nil, Details: details})
}

// requireDir checks that parts is an existing folder.
func requireDir(root *os.Root, parts []string) error {
	fi, err := root.Lstat(osPath(parts))
	if err != nil {
		return mapErr(err)
	}
	if !fi.IsDir() || storage.IsLinkLike(fi) {
		return ErrNotDirectory
	}
	return nil
}

// Mkdir creates a folder inside parent.
func (s *Service) Mkdir(ctx context.Context, a Actor, areaID, parent, name string, p Policy) (e *Entry, err error) {
	dir, err := clean(parent)
	if err != nil {
		return nil, err
	}
	if err := storage.ValidateName(name); err != nil {
		return nil, err
	}
	if (len(dir) == 0 && reserved(name)) || hiddenTemp(name) {
		return nil, storage.ErrInvalidPath
	}
	if _, err := s.need(ctx, a, areaID, join(dir, name), Write); err != nil {
		return nil, err
	}
	defer s.lock(areaID)()
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	defer func() { s.audit(ctx, a, "file.mkdir", areaID, apiPath(join(dir, name)), err, nil) }()
	if err := noLinks(root, dir); err != nil {
		return nil, err
	}
	if err := requireDir(root, dir); err != nil {
		return nil, err
	}
	final, err := available(root, dir, name, p)
	if err != nil {
		return nil, err
	}
	if err := root.Mkdir(osPath(join(dir, final)), dirPerm); err != nil {
		return nil, mapErr(err)
	}
	fi, err := root.Lstat(osPath(join(dir, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	out := entryOf(dir, fi)
	return &out, nil
}

// Rename changes the name of an item in place.
func (s *Service) Rename(ctx context.Context, a Actor, areaID, rel, newName string, p Policy) (e *Entry, err error) {
	parts, err := clean(rel)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, ErrInvalidMove
	}
	if err := s.guard(ctx, a); err != nil {
		return nil, err
	}
	if err := storage.ValidateName(newName); err != nil {
		return nil, err
	}
	dir := parts[:len(parts)-1]
	if (len(dir) == 0 && reserved(newName)) || hiddenTemp(newName) {
		return nil, storage.ErrInvalidPath
	}
	if _, err := s.need(ctx, a, areaID, parts, Write); err != nil {
		return nil, err
	}
	if _, err := s.need(ctx, a, areaID, join(dir, newName), Write); err != nil {
		return nil, err
	}
	defer s.lock(areaID)()
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	defer func() {
		s.audit(ctx, a, "file.rename", areaID, apiPath(parts), err, map[string]any{"newName": newName})
	}()
	if err := noLinks(root, parts); err != nil {
		return nil, err
	}
	if _, err := root.Lstat(osPath(parts)); err != nil {
		return nil, mapErr(err)
	}
	old := parts[len(parts)-1]
	final := newName
	switch {
	case old == newName:
		// nothing to do
	case sameName(old, newName):
		// case-only change on a case-insensitive filesystem: the "existing"
		// item is the item itself.
	default:
		if final, err = available(root, dir, newName, p); err != nil {
			return nil, err
		}
	}
	if old != final {
		if err := root.Rename(osPath(parts), osPath(join(dir, final))); err != nil {
			return nil, mapErr(err)
		}
		s.movePrefix(ctx, areaID, pathKey(parts), pathKey(join(dir, final)))
	}
	fi, err := root.Lstat(osPath(join(dir, final)))
	if err != nil {
		return nil, mapErr(err)
	}
	out := entryOf(dir, fi)
	return &out, nil
}
