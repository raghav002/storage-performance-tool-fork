package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// runTTY is the PTY of a dashboard-started spt run. Terminal viewers attach
// to this session so they see the same TUI as a CLI `spt run`, including the
// same run ID and live progress. Closing a viewer does not stop the run.
type runTTY struct {
	runID  string
	master *os.File
	mu     sync.Mutex
	subs   map[chan []byte]struct{}
	screen []byte
	cols   uint16
	rows   uint16
	exit   int
	done   chan struct{}
}

// runTTYScreenCap is the most PTY output kept so a late viewer can be shown
// the current TUI rather than a blank panel until the next redraw.
const runTTYScreenCap = 256 * 1024

func newRunTTY(runID string, master *os.File) *runTTY {
	return &runTTY{
		runID:  runID,
		master: master,
		subs:   map[chan []byte]struct{}{},
		cols:   defaultTerminalCols,
		rows:   defaultTerminalRows,
		exit:   -1,
		done:   make(chan struct{}),
	}
}

func (t *runTTY) subscribe() (snapshot []byte, live <-chan []byte, unsub func()) {
	ch := make(chan []byte, 32)
	t.mu.Lock()
	snapshot = append([]byte(nil), t.screen...)
	if t.subs == nil {
		t.mu.Unlock()
		close(ch)
		return snapshot, ch, func() {}
	}
	t.subs[ch] = struct{}{}
	t.mu.Unlock()
	return snapshot, ch, func() {
		t.mu.Lock()
		if _, ok := t.subs[ch]; ok {
			delete(t.subs, ch)
			close(ch)
		}
		t.mu.Unlock()
	}
}

func (t *runTTY) snapshot() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.screen...)
}

func appendRunScreen(buf, chunk []byte) []byte {
	buf = append(buf, chunk...)
	if i := lastScreenReset(buf); i > 0 {
		out := make([]byte, len(buf)-i)
		copy(out, buf[i:])
		buf = out
	}
	if len(buf) <= runTTYScreenCap {
		return buf
	}
	out := make([]byte, runTTYScreenCap)
	copy(out, buf[len(buf)-runTTYScreenCap:])
	return out
}

func lastScreenReset(b []byte) int {
	last := -1
	for _, pat := range [][]byte{
		[]byte("\x1bc"),
		[]byte("\x1b[2J"),
		[]byte("\x1b[3J"),
	} {
		if i := bytes.LastIndex(b, pat); i > last {
			last = i
		}
	}
	return last
}

func (t *runTTY) publish(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	copied := append([]byte(nil), chunk...)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.screen = appendRunScreen(t.screen, copied)
	for ch := range t.subs {
		select {
		case ch <- copied:
		default:
			// A slow browser must not stall the run.
		}
	}
}

func (t *runTTY) write(p []byte) error {
	t.mu.Lock()
	master := t.master
	t.mu.Unlock()
	if master == nil {
		return io.ErrClosedPipe
	}
	_, err := master.Write(p)
	return err
}

func (t *runTTY) resize(cols, rows uint16) error {
	t.mu.Lock()
	master := t.master
	t.cols, t.rows = cols, rows
	t.mu.Unlock()
	if master == nil {
		return io.ErrClosedPipe
	}
	return resizeTerminal(master, cols, rows)
}

// refresh nudges the run TUI to repaint. A resize to the current size does
// not always deliver SIGWINCH, so the size is changed and restored.
func (t *runTTY) refresh() {
	t.mu.Lock()
	cols, rows := t.cols, t.rows
	t.mu.Unlock()
	if cols == 0 {
		cols = defaultTerminalCols
	}
	if rows == 0 {
		rows = defaultTerminalRows
	}
	alt := rows
	if alt < maxTerminalDim {
		alt++
	} else if alt > minTerminalDim {
		alt--
	}
	_ = t.resize(cols, alt)
	_ = t.resize(cols, rows)
}

func (t *runTTY) finish(code int) {
	t.mu.Lock()
	if t.subs == nil {
		t.mu.Unlock()
		return
	}
	t.exit = code
	for ch := range t.subs {
		close(ch)
	}
	t.subs = nil
	t.mu.Unlock()
	select {
	case <-t.done:
	default:
		close(t.done)
	}
}

func (a *app) liveRunTTY() *runTTY {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runTTY
}

func (a *app) runTTYInfo() string {
	tty := a.liveRunTTY()
	if tty == nil {
		return ""
	}
	return tty.runID
}

func (a *app) closeRunTTY(runID string, code int) {
	if a == nil {
		return
	}
	a.mu.Lock()
	tty := a.runTTY
	if tty == nil || tty.runID != runID {
		a.mu.Unlock()
		return
	}
	a.runTTY = nil
	a.mu.Unlock()
	tty.finish(code)
}

func pumpRunPTY(master *os.File, logPath string, tty *runTTY) {
	if master == nil {
		return
	}
	defer func() { _ = master.Close() }()
	var logW io.Writer = io.Discard
	if logPath != "" {
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600) // #nosec G304 -- state directory plus a server-generated run ID
		if err == nil {
			defer func() { _ = f.Close() }()
			logW = &limitedWriter{w: f, left: maxLogBytes}
		}
	}
	buf := make([]byte, 32*1024)
	for {
		n, err := master.Read(buf)
		if n > 0 {
			_, _ = logW.Write(buf[:n])
			tty.publish(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (a *app) serveRunTTY(conn *websocket.Conn, session *terminalSession, tty *runTTY) {
	defer a.terminals.release(session)
	// session.cmd stays nil so hiding the panel does not stop the dashboard run.
	if err := a.terminals.attach(session, nil, nil, conn); err != nil {
		_ = conn.Close(websocket.StatusGoingAway, terminalClosedError)
		return
	}
	conn.SetReadLimit(terminalMaxMessage)
	snapshot, output, unsub := tty.subscribe()
	defer unsub()
	outputErr := make(chan error, 1)
	inputErr := make(chan error, 1)
	go func() {
		if len(snapshot) > 0 {
			writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			werr := conn.Write(writeCtx, websocket.MessageBinary, snapshot)
			cancel()
			if werr != nil {
				outputErr <- werr
				return
			}
		}
		for chunk := range output {
			writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			werr := conn.Write(writeCtx, websocket.MessageBinary, chunk)
			cancel()
			if werr != nil {
				outputErr <- werr
				return
			}
		}
		outputErr <- io.EOF
	}()
	tty.refresh()
	go func() { inputErr <- pumpRunInput(a.terminals.ctx, conn, tty) }()
	select {
	case <-a.terminals.ctx.Done():
		session.closeConn()
		<-outputErr
		<-inputErr
	case err := <-outputErr:
		if err == io.EOF {
			writeTerminalExit(conn, tty.exit)
			_ = conn.Close(websocket.StatusNormalClosure, "TUI process exited")
		} else {
			session.closeConn()
		}
		<-inputErr
	case <-inputErr:
		session.closeConn()
		<-outputErr
	}
}

func pumpRunInput(ctx context.Context, conn *websocket.Conn, tty *runTTY) error {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		switch kind {
		case websocket.MessageBinary:
			if len(data) == 0 {
				continue
			}
			if err := tty.write(data); err != nil {
				return err
			}
		case websocket.MessageText:
			if err := applyRunControl(tty, data); err != nil {
				writeTerminalError(conn)
			}
		default:
			return errors.New("unsupported websocket message")
		}
	}
}

func applyRunControl(tty *runTTY, data []byte) error {
	return applyTerminalResize(data, tty.resize)
}
