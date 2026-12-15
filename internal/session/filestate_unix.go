//go:build unix

package session

import (
	"os"
	"syscall"
)

// appendHandleKept reports that append handles may stay open between appends.
func appendHandleKept() bool { return true }

// fileRemoved reports whether the underlying file was unlinked while the
// handle stayed open (link count dropped to zero). Writes would then land in
// a ghost inode, so callers must treat it as a failed append instead.
func fileRemoved(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return true // unreadable handle: force a reopen and let open decide
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 0
}
