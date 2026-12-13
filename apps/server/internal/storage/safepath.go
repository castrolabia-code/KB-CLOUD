// Package storage manages registered storage areas and safe path handling.
package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Errors returned by path validation. They map to API error codes.
var (
	ErrInvalidPath    = errors.New("invalid path")
	ErrPathTraversal  = errors.New("path escapes the storage area")
	ErrLinkNotAllowed = errors.New("symbolic links, junctions and reparse points are not allowed")
)

// MaxComponentBytes is the maximum length of one path component.
const MaxComponentBytes = 255

// MaxPathDepth limits nesting to defend against pathological trees.
const MaxPathDepth = 128

var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"COM¹": true, "COM²": true, "COM³": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	"LPT¹": true, "LPT²": true, "LPT³": true,
}

// ValidateName checks a single file or folder name. Names are validated
// against the strictest common rules (Windows) so that a tree created from
// Android or the web can always be stored on an NTFS disk. Unicode is preserved
// as-is (no normalisation) so names round-trip byte for byte.
func ValidateName(name string) error {
	if name == "" || name == "." || name == ".." {
		return fmt.Errorf("%w: empty or relative component", ErrInvalidPath)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: name is not valid UTF-8", ErrInvalidPath)
	}
	if len(name) > MaxComponentBytes {
		return fmt.Errorf("%w: name longer than %d bytes", ErrInvalidPath, MaxComponentBytes)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: control character in name", ErrInvalidPath)
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return fmt.Errorf("%w: character %q not allowed", ErrInvalidPath, r)
		}
	}
	last, _ := utf8.DecodeLastRuneInString(name)
	if last == '.' || unicode.IsSpace(last) {
		return fmt.Errorf("%w: name cannot end with a dot or space", ErrInvalidPath)
	}
	if unicode.IsSpace([]rune(name)[0]) {
		return fmt.Errorf("%w: name cannot start with a space", ErrInvalidPath)
	}
	stem := name
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if windowsReserved[strings.ToUpper(strings.TrimRight(stem, " "))] {
		return fmt.Errorf("%w: %q is a reserved device name on Windows", ErrInvalidPath, name)
	}
	return nil
}

// CleanRelative validates a client-supplied path relative to a storage area
// and returns its components. Both "/" and "\" are treated as separators. A
// leading separator is allowed ("/docs/a.txt"). "." and ".." are rejected
// rather than resolved, so a request never silently means something else.
func CleanRelative(rel string) ([]string, error) {
	if strings.ContainsRune(rel, 0) {
		return nil, fmt.Errorf("%w: NUL byte", ErrInvalidPath)
	}
	rel = strings.ReplaceAll(rel, `\`, "/")
	if strings.HasPrefix(rel, "//") {
		return nil, fmt.Errorf("%w: UNC paths are not allowed", ErrInvalidPath)
	}
	rel = strings.TrimPrefix(rel, "/")
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" {
		return nil, nil // area root
	}
	parts := strings.Split(rel, "/")
	if len(parts) > MaxPathDepth {
		return nil, fmt.Errorf("%w: path too deep", ErrInvalidPath)
	}
	for _, p := range parts {
		if p == ".." {
			return nil, ErrPathTraversal
		}
		if err := ValidateName(p); err != nil {
			return nil, err
		}
	}
	return parts, nil
}

// Resolve maps a relative path inside root to an absolute path, rejecting
// traversal and any existing component that is a symlink, junction or other
// reparse point. root must be an absolute, already-validated area path.
//
// Resolve is a defence-in-depth check; file operations themselves must also
// go through os.Root (Go ≥1.24), which prevents escapes even if the tree
// changes between the check and the use (TOCTOU).
func Resolve(root, rel string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("%w: root is not absolute", ErrInvalidPath)
	}
	parts, err := CleanRelative(rel)
	if err != nil {
		return "", err
	}
	cur := filepath.Clean(root)
	for _, p := range parts {
		cur = filepath.Join(cur, p)
		fi, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			break // remaining components do not exist yet: nothing to follow
		}
		if err != nil {
			return "", err
		}
		if isLinkLike(fi) {
			return "", ErrLinkNotAllowed
		}
	}
	out := filepath.Join(append([]string{filepath.Clean(root)}, parts...)...)
	if !within(filepath.Clean(root), out) {
		return "", ErrPathTraversal
	}
	return out, nil
}

// within reports whether p is root or lies beneath it (lexically).
func within(root, p string) bool {
	if p == root {
		return true
	}
	r, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

// Overlaps reports whether a and b are the same directory or one contains the other.
func Overlaps(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if caseInsensitiveFS {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	return within(a, b) || within(b, a)
}
