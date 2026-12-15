//go:build !unix

package session

import "os"

// appendHandleKept reports that append handles may stay open between appends.
// Platforms without a portable link-count probe keep the historical
// open/write/close per append instead.
func appendHandleKept() bool { return false }

func fileRemoved(*os.File) bool { return false }
