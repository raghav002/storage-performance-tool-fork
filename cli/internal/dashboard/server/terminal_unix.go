//go:build unix

package server

import (
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

func startTerminalPTY(cmd *exec.Cmd, cols, rows uint16) (*os.File, error) {
	return pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
}

func resizeTerminal(master *os.File, cols, rows uint16) error {
	return pty.Setsize(master, &pty.Winsize{Cols: cols, Rows: rows})
}

func signalGroup(pid int, sig syscall.Signal) error {
	if err := syscall.Kill(-pid, sig); err != nil {
		return syscall.Kill(pid, sig)
	}
	return nil
}

// terminateTerminal signals the TUI's process group, then kills it if it is
// still running after the grace period. Closing the PTY unblocks readers.
// Processes that leave the group (a double-fork, or a container held by
// dockerd) are not children of this PTY and are not stopped here.
func terminateTerminal(cmd *exec.Cmd, master *os.File) {
	if master != nil {
		_ = master.Close()
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	_ = signalGroup(pid, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	timer := time.NewTimer(terminalKillGrace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = signalGroup(pid, syscall.SIGKILL)
		<-done
	}
	// Children the TUI did not wait for can be reparented here when this
	// process is a child subreaper. Reap that group so they do not stay zombies.
	reapProcessGroup(pid)
}

func reapProcessGroup(pid int) {
	deadline := time.Now().Add(200 * time.Millisecond)
	for {
		var status syscall.WaitStatus
		wpid, _ := syscall.Wait4(-pid, &status, syscall.WNOHANG, nil)
		if wpid > 0 {
			continue
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
