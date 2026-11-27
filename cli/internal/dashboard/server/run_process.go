package server

import (
	"io"
	"os"
	"os/exec"
)

// startRunProcess starts the dashboard's spt run. When the in-dashboard TUI
// is on, the process gets a PTY so the panel can show that same run. If a
// PTY cannot be created, the run still starts with piped output.
func (a *app) startRunProcess(cmd *exec.Cmd, lock *os.File, runID, logPath string) (io.Reader, *runTTY, error) {
	_ = logPath
	if a.terminalEnabled {
		prepareProcess(cmd, lock)
		master, err := startRunPTY(cmd, defaultTerminalCols, defaultTerminalRows)
		if err == nil {
			return master, newRunTTY(runID, master), nil
		}
		// Fall back to a pipe so the run still starts. The TUI panel will
		// open a standalone spt session instead of attaching to this run.
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = cmd.Stdout
	prepareProcess(cmd, lock)
	if err = cmd.Start(); err != nil {
		return nil, nil, err
	}
	return stdout, nil, nil
}
