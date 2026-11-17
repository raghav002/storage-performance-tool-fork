//go:build windows

package server

import (
	"errors"
	"os"
	"os/exec"
)

func startTerminalPTY(_ *exec.Cmd, _, _ uint16) (*os.File, error) {
	return nil, errors.New("the dashboard TUI panel needs a POSIX PTY")
}

func resizeTerminal(_ *os.File, _, _ uint16) error {
	return errors.New("the dashboard TUI panel needs a POSIX PTY")
}

func terminateTerminal(cmd *exec.Cmd, master *os.File) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	if master != nil {
		_ = master.Close()
	}
}
