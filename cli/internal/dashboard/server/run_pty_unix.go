//go:build unix

package server

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

// startRunPTY starts cmd on a PTY so spt run draws the same TUI it would in a
// real terminal. Setpgid is cleared because pty.StartWithSize already calls
// Setsid, which creates a new session and process group.
func startRunPTY(cmd *exec.Cmd, cols, rows uint16) (*os.File, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = false
	return pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
}
