//go:build windows

package bashtool

import "os/exec"

// detachCaptureTTY is a no-op on Windows: the snapshot is skipped there
// (no login shell), so nothing needs terminal isolation.
func detachCaptureTTY(*exec.Cmd) {}
