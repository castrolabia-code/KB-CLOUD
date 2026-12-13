//go:build !windows

package storage

import "os"

const caseInsensitiveFS = false

func isLinkLike(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket) != 0
}
