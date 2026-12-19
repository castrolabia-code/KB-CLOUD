package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"sort"
)

// Duplicate scan limits.
const (
	MaxDupScanFiles = 500_000
	MaxDupGroups    = 2000
	dupHeadBytes    = 64 << 10
)

// DupGroup is a set of files with identical content (same size and SHA-256).
type DupGroup struct {
	Size  int64   `json:"size"`
	Hash  string  `json:"sha256"`
	Items []Entry `json:"items"`
}

// DupReport is the result of a duplicate scan. Nothing is ever deleted by a scan.
type DupReport struct {
	AreaID      string     `json:"areaId"`
	Path        string     `json:"path"`
	Groups      []DupGroup `json:"groups"`
	Files       int        `json:"files"`       // files examined
	HashedBytes int64      `json:"hashedBytes"` // bytes read to confirm candidates
	// Reclaimable: bytes that would be freed by keeping one file per group.
	Reclaimable int64 `json:"reclaimableBytes"`
	Truncated   bool  `json:"truncated"`
}

// DupProgress reports how many candidate bytes have been hashed out of the total.
type DupProgress func(done, total int64)

type dupFile struct {
	dir  []string
	info fs.FileInfo
}

// Duplicates finds files with identical content below a folder: files are first
// grouped by size, then by a hash of their first 64 KiB, and only then confirmed by
// a SHA-256 of the whole file. Names are never compared. Files smaller than minSize
// (at least 1 byte) are ignored. It needs read access to the folder.
func (s *Service) Duplicates(ctx context.Context, a Actor, areaID, rel string, minSize int64, progress DupProgress) (*DupReport, error) {
	minSize = max(minSize, 1)
	root, parts, err := s.openTree(ctx, a, areaID, rel)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	rep := &DupReport{AreaID: areaID, Path: apiPath(parts), Groups: []DupGroup{}}
	bySize := map[int64][]dupFile{}
	err = walkTree(ctx, root, parts, func(dir []string, info fs.FileInfo) bool {
		if info.IsDir() {
			return true
		}
		rep.Files++
		if rep.Files > MaxDupScanFiles {
			rep.Truncated = true
			return false
		}
		if info.Size() >= minSize {
			bySize[info.Size()] = append(bySize[info.Size()], dupFile{dir, info})
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	var total int64
	sizes := make([]int64, 0, len(bySize))
	for size, fs := range bySize {
		if len(fs) > 1 {
			sizes = append(sizes, size)
			total += size * int64(len(fs))
		}
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i] > sizes[j] }) // biggest savings first
	var done int64
	report := func(n int64) {
		done += n
		if progress != nil {
			progress(done, total)
		}
	}
	report(0)
	for _, size := range sizes {
		if len(rep.Groups) >= MaxDupGroups {
			rep.Truncated = true
			break
		}
		cands := bySize[size]
		// Stage 1: the first 64 KiB (the whole file when smaller) splits most look-alikes cheaply.
		byHead := map[string][]dupFile{}
		for _, f := range cands {
			h, n, err := hashFile(ctx, root, f, dupHeadBytes)
			rep.HashedBytes += n
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				continue // vanished or unreadable meanwhile
			}
			byHead[h] = append(byHead[h], f)
		}
		report(min(size, dupHeadBytes) * int64(len(cands)))
		for head, fs := range byHead {
			if len(fs) < 2 {
				continue
			}
			byFull := map[string][]dupFile{}
			if size <= dupHeadBytes {
				byFull[head] = fs // the head hash already covered the whole file
			} else {
				for _, f := range fs {
					h, n, err := hashFile(ctx, root, f, -1)
					rep.HashedBytes += n
					report(size - dupHeadBytes)
					if err != nil {
						if ctx.Err() != nil {
							return nil, ctx.Err()
						}
						continue
					}
					byFull[h] = append(byFull[h], f)
				}
			}
			for h, same := range byFull {
				if len(same) < 2 {
					continue
				}
				g := DupGroup{Size: size, Hash: h}
				for _, f := range same {
					g.Items = append(g.Items, entryOf(f.dir, f.info))
				}
				sort.Slice(g.Items, func(i, j int) bool { return g.Items[i].Path < g.Items[j].Path })
				rep.Groups = append(rep.Groups, g)
				rep.Reclaimable += size * int64(len(same)-1)
			}
		}
	}
	sort.SliceStable(rep.Groups, func(i, j int) bool {
		wi := rep.Groups[i].Size * int64(len(rep.Groups[i].Items)-1)
		wj := rep.Groups[j].Size * int64(len(rep.Groups[j].Items)-1)
		if wi != wj {
			return wi > wj
		}
		return rep.Groups[i].Items[0].Path < rep.Groups[j].Items[0].Path
	})
	return rep, nil
}

// hashFile returns the hex SHA-256 of the first limit bytes of a file (all of it
// when limit < 0) and how many bytes were read. A file whose size changed since the
// walk is reported as an error so it is left out of the results.
func hashFile(ctx context.Context, root *os.Root, f dupFile, limit int64) (string, int64, error) {
	fh, err := root.Open(osPath(join(f.dir, f.info.Name())))
	if err != nil {
		return "", 0, err
	}
	defer fh.Close()
	if fi, err := fh.Stat(); err != nil || fi.Size() != f.info.Size() || !fi.Mode().IsRegular() {
		return "", 0, ErrNotFound
	}
	var r io.Reader = ctxReader{ctx: ctx, r: fh}
	if limit >= 0 {
		r = io.LimitReader(r, limit)
	}
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
