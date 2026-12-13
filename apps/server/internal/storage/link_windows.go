//go:build windows

package storage

import (
	"os"
	"syscall"
)

const caseInsensitiveFS = true

// isLinkLike reports symlinks, junctions (mount points) and any other reparse
// point. Since Go 1.23, junctions are no longer reported as ModeSymlink, so
// the raw FILE_ATTRIBUTE_REPARSE_POINT attribute is checked as well.
func isLinkLike(fi os.FileInfo) bool {
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return true
	}
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}
