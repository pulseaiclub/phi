//go:build !windows

package bashtool

import (
	"os/exec"
	"syscall"
)

// detachCaptureTTY runs the capture shell in a new session with no
// controlling terminal. The shell runs with `-i` to load the user's rc
// files; an interactive shell that can still see phi's tty would fight over
// the terminal and a tty read would SIGTTIN-suspend the whole bash-tool
// process group (observed as "zsh: suspended (tty input) phi"). Without a
// controlling terminal the shell just gets EOF on stdin and exits.
func detachCaptureTTY(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
