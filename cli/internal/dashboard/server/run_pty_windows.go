//go:build windows

package server

import (
	"errors"
	"os"
	"os/exec"
)

var errNoRunPTY = errors.New("the in-dashboard TUI cannot attach to a run on Windows")

func startRunPTY(*exec.Cmd, uint16, uint16) (*os.File, error) {
	return nil, errNoRunPTY
}
