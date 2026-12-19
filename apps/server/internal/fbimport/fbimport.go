// Package fbimport finds an existing FileBrowser Quantum installation and
// describes its folders so they can be brought into KB-CLOUD (ADR-0035).
//
// Detection is strictly read-only: it reads FileBrowser's config.yaml, never its
// database (accounts and passwords are not reused), and never writes, moves or
// deletes anything in FileBrowser's folder or in its sources.
package fbimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

var (
	ErrNotFound = errors.New("no FileBrowser configuration found in that folder")
	ErrSource   = errors.New("not a folder FileBrowser serves, or it overlaps the destination")
	ErrBusy     = errors.New("an import is already running")
)

const maxConfig = 1 << 20

// DefaultDir is where FileBrowser is usually unpacked on Windows.
func DefaultDir() string {
	if runtime.GOOS == "windows" {
		return `C:\FileBrowser`
	}
	return ""
}

// Source is one folder FileBrowser serves.
type Source struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	ReadOnly bool   `json:"readOnly"`
	Disabled bool   `json:"disabled"`
	// Area is the KB-CLOUD area already holding (or held by) this folder.
	AreaID    *string `json:"areaId"`
	AreaName  *string `json:"areaName"`
	Protected bool    `json:"protected"` // a system folder: can be copied from, never authorized as an area
	Problem   *string `json:"problem"`
}

// Report is what was found. Nothing in it was changed.
type Report struct {
	Dir        string   `json:"dir"`
	ConfigFile string   `json:"configFile"`
	Port       *int     `json:"port"`
	Listen     string   `json:"listen"`
	PortInUse  *bool    `json:"portInUse"` // FileBrowser (or something) is listening there now
	KBPort     int      `json:"kbPort"`
	Conflict   bool     `json:"conflict"` // same port as KB-CLOUD
	Database   *string  `json:"database"` // never opened; shown so the user knows it stays untouched
	Sources    []Source `json:"sources"`
	Notes      []string `json:"notes"`
}

type config struct {
	HTTP struct {
		Port   int    `yaml:"port"`
		Listen string `yaml:"listen"`
	} `yaml:"http"`
	Server struct {
		Port    int `yaml:"port"` // older Quantum releases
		Sources []struct {
			Path   string `yaml:"path"`
			Name   string `yaml:"name"`
			Config struct {
				ReadOnly bool `yaml:"readOnly"`
				Disabled bool `yaml:"disabled"`
			} `yaml:"config"`
		} `yaml:"sources"`
		Root string `yaml:"root"` // older releases: a single folder
	} `yaml:"server"`
}

// parse reads the fields KB-CLOUD needs. database is a string in older releases
// and an object with "path" in newer ones, so it is read loosely.
func parse(data []byte) (*config, string, error) {
	var c config
	var loose struct {
		Server struct {
			Database yaml.Node `yaml:"database"`
		} `yaml:"server"`
	}
	if err := yaml.Unmarshal(data, &loose); err != nil {
		return nil, "", err
	}
	db := ""
	switch n := loose.Server.Database; n.Kind {
	case yaml.ScalarNode:
		db = n.Value
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "path" {
				db = n.Content[i+1].Value
			}
		}
	}
	// Decode everything else with database ignored.
	var rest struct {
		HTTP   yaml.Node `yaml:"http"`
		Server yaml.Node `yaml:"server"`
	}
	if err := yaml.Unmarshal(data, &rest); err != nil {
		return nil, "", err
	}
	if rest.HTTP.Kind != 0 {
		if err := rest.HTTP.Decode(&c.HTTP); err != nil {
			return nil, "", err
		}
	}
	if rest.Server.Kind == yaml.MappingNode {
		filtered := yaml.Node{Kind: yaml.MappingNode}
		for i := 0; i+1 < len(rest.Server.Content); i += 2 {
			if rest.Server.Content[i].Value != "database" {
				filtered.Content = append(filtered.Content, rest.Server.Content[i], rest.Server.Content[i+1])
			}
		}
		if err := filtered.Decode(&c.Server); err != nil {
			return nil, "", err
		}
	}
	return &c, db, nil
}

func abs(base, p string) string {
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p)
}

// Detect looks for FileBrowser Quantum's config.yaml in dir and describes it.
// areas are KB-CLOUD's current areas; kbPort is the port KB-CLOUD uses.
func Detect(dir string, areas []storage.Area, kbPort int) (*Report, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || !filepath.IsAbs(dir) {
		return nil, ErrNotFound
	}
	dir = filepath.Clean(dir)
	var cfgPath string
	var data []byte
	for _, name := range []string{"config.yaml", "config.yml"} {
		p := filepath.Join(dir, name)
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		data, err = io.ReadAll(io.LimitReader(f, maxConfig+1))
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		if len(data) > maxConfig {
			return nil, fmt.Errorf("%w: config file too large", ErrNotFound)
		}
		cfgPath = p
		break
	}
	if cfgPath == "" {
		return nil, ErrNotFound
	}
	c, dbPath, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: config.yaml could not be read: %v", ErrNotFound, err)
	}
	r := &Report{Dir: dir, ConfigFile: cfgPath, Listen: c.HTTP.Listen, KBPort: kbPort, Sources: []Source{}, Notes: []string{}}
	port := c.HTTP.Port
	if port == 0 {
		port = c.Server.Port
	}
	if port > 0 && port < 65536 {
		r.Port = &port
		used := inUse(port)
		r.PortInUse = &used
		r.Conflict = port == kbPort
	}
	candidates := []string{dbPath}
	if dbPath == "" { // defaults of different releases
		candidates = []string{"database.db", "filebrowser.sqlite", "database.sqlite"}
	}
	for _, c := range candidates {
		if p := abs(dir, c); p != "" {
			if _, err := os.Stat(p); err == nil {
				r.Database = &p
				break
			}
		}
	}
	type raw struct {
		path, name   string
		ro, disabled bool
	}
	var list []raw
	for _, s := range c.Server.Sources {
		list = append(list, raw{s.Path, s.Name, s.Config.ReadOnly, s.Config.Disabled})
	}
	if len(list) == 0 && c.Server.Root != "" {
		list = append(list, raw{path: c.Server.Root})
	}
	if len(list) == 0 {
		r.Notes = append(r.Notes, "no_sources")
	}
	for i, s := range list {
		src := Source{Index: i, Path: abs(dir, s.path), ReadOnly: s.ro, Disabled: s.disabled}
		src.Name = strings.TrimSpace(s.name)
		if src.Name == "" {
			src.Name = filepath.Base(src.Path)
		}
		fi, err := os.Stat(src.Path)
		switch {
		case err != nil:
			msg := "missing"
			src.Problem = &msg
		case !fi.IsDir():
			msg := "not_directory"
			src.Problem = &msg
		default:
			src.Exists = true
		}
		src.Protected = storage.IsProtected(src.Path)
		for _, a := range areas {
			if storage.Overlaps(a.Path, src.Path) {
				id, name := a.ID, a.Name
				src.AreaID, src.AreaName = &id, &name
				break
			}
		}
		r.Sources = append(r.Sources, src)
	}
	return r, nil
}

func inUse(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Progress of a running copy.
type Progress struct {
	Source    string `json:"source"`
	StartedAt string `json:"startedAt"`
	Bytes     int64  `json:"bytes"`
	Total     int64  `json:"total"`
}

// Result of the last copy.
type Result struct {
	Source  string       `json:"source"`
	Entry   *files.Entry `json:"entry"`
	Files   int          `json:"files"`
	Skipped int          `json:"skipped"`
	Error   *string      `json:"error"`
	At      string       `json:"at"`
}

// Importer copies a FileBrowser folder into an area, one copy at a time. The
// original folder is only read.
type Importer struct {
	Files  *files.Service
	Go     func(func(ctx context.Context))
	Notify func(typ string, v any)

	mu     sync.Mutex
	active *Progress
	last   *Result
}

// Status returns the copy running now and the last result.
func (im *Importer) Status() (*Progress, *Result) {
	im.mu.Lock()
	defer im.mu.Unlock()
	var a *Progress
	if im.active != nil {
		c := *im.active
		a = &c
	}
	return a, im.last
}

// Copy starts copying src (a folder FileBrowser serves, checked by the caller
// through Detect) into a new folder name inside targetArea/targetDir.
func (im *Importer) Copy(ctx context.Context, actor files.Actor, src string, target storage.Area, targetDir, name string) error {
	if storage.Overlaps(src, target.Path) {
		return ErrSource
	}
	if err := storage.ValidateName(name); err != nil {
		return storage.ErrInvalidPath
	}
	im.mu.Lock()
	if im.active != nil {
		im.mu.Unlock()
		return ErrBusy
	}
	im.active = &Progress{Source: src, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	im.mu.Unlock()
	run := func(ctx context.Context) {
		res, err := im.Files.ImportTree(ctx, actor, target.ID, targetDir, name, src, func(done, total int64) {
			im.mu.Lock()
			if im.active != nil {
				im.active.Bytes, im.active.Total = done, total
			}
			im.mu.Unlock()
		})
		out := &Result{Source: src, At: time.Now().UTC().Format(time.RFC3339)}
		if err != nil {
			msg := err.Error()
			out.Error = &msg
		} else {
			out.Entry, out.Files, out.Skipped = &res.Entry, res.Files, res.Skipped
		}
		im.mu.Lock()
		im.active, im.last = nil, out
		im.mu.Unlock()
		if im.Notify != nil {
			im.Notify("import.finished", map[string]any{"ok": err == nil})
		}
	}
	if im.Go != nil {
		im.Go(run)
	} else {
		go run(context.WithoutCancel(ctx))
	}
	return nil
}
