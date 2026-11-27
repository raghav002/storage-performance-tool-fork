package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	// maxTerminalSessions is the number of live TUI processes the dashboard
	// will keep at once. A browser cannot raise it.
	maxTerminalSessions = 2
	defaultTerminalCols = 80
	defaultTerminalRows = 24
	minTerminalDim      = 1
	maxTerminalDim      = 1000
	terminalMaxMessage  = 64 * 1024

	terminalDisabledError = "The dashboard TUI is off. Start spt dashboard with --terminal or set DASHBOARD_TERMINAL=1."
	terminalLimitError    = "The dashboard TUI session limit has been reached. Close another panel and reconnect."
	terminalClosedError   = "The dashboard is shutting down."
	terminalStartError    = "Could not start the spt TUI."
	terminalControlError  = "The terminal rejected that control message."
)

// terminalKillGrace is how long a TUI may take to exit after SIGTERM before
// the session kills its process group. Tests shorten it.
var terminalKillGrace = 2 * time.Second

var (
	errTerminalLimit  = errors.New("terminal session limit reached")
	errTerminalClosed = errors.New("terminal hub closed")
)

// TerminalOptIn reports whether the operator turned the in-dashboard TUI on.
// An explicit flag wins over DASHBOARD_TERMINAL. Accepted environment values
// are 1, true, yes, and on. Everything else, including an empty value, is off.
func TerminalOptIn(flagSet, flagValue bool, env string) bool {
	if flagSet {
		return flagValue
	}
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// sptTerminalCommand is the only process the dashboard TUI panel starts.
// The request cannot change the path, arguments, or environment.
func sptTerminalCommand(binary string) *exec.Cmd {
	cmd := exec.Command(binary)
	cmd.Env = terminalEnviron()
	return cmd
}

func terminalEnviron() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if strings.HasPrefix(entry, "TERM=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "TERM=xterm-256color")
}

// terminalHijacker clears the server's read and write deadlines after the
// WebSocket upgrade. Those deadlines are meant for short HTTP requests and
// would otherwise drop a live TUI.
type terminalHijacker struct {
	http.ResponseWriter
}

func (h terminalHijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := h.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("dashboard connection cannot be upgraded")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, rw, nil
}

type terminalSession struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	master   *os.File
	conn     *websocket.Conn
	procOnce sync.Once
	connOnce sync.Once
}

func (s *terminalSession) exitCode() int {
	s.mu.Lock()
	cmd := s.cmd
	s.mu.Unlock()
	if cmd == nil || cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}

func (s *terminalSession) stopProcess() {
	s.procOnce.Do(func() {
		s.mu.Lock()
		cmd, master := s.cmd, s.master
		s.mu.Unlock()
		terminateTerminal(cmd, master)
	})
}

func (s *terminalSession) stop() {
	s.stopProcess()
	s.closeConn()
}

func (s *terminalSession) closeConn() {
	s.connOnce.Do(func() {
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		if conn != nil {
			_ = conn.CloseNow()
		}
	})
}

type terminalHub struct {
	mu       sync.Mutex
	sessions map[*terminalSession]struct{}
	ctx      context.Context
	cancel   context.CancelFunc
}

func newTerminalHub() *terminalHub {
	ctx, cancel := context.WithCancel(context.Background())
	return &terminalHub{sessions: map[*terminalSession]struct{}{}, ctx: ctx, cancel: cancel}
}

func (h *terminalHub) reserve() (*terminalSession, error) {
	if h == nil {
		return nil, errTerminalClosed
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx.Err() != nil {
		return nil, errTerminalClosed
	}
	if len(h.sessions) >= maxTerminalSessions {
		return nil, errTerminalLimit
	}
	session := &terminalSession{}
	h.sessions[session] = struct{}{}
	return session, nil
}

func (h *terminalHub) attach(session *terminalSession, cmd *exec.Cmd, master *os.File, conn *websocket.Conn) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx.Err() != nil {
		return errTerminalClosed
	}
	session.mu.Lock()
	session.cmd = cmd
	session.master = master
	session.conn = conn
	session.mu.Unlock()
	return nil
}

func (h *terminalHub) release(session *terminalSession) {
	if h == nil || session == nil {
		return
	}
	h.mu.Lock()
	delete(h.sessions, session)
	h.mu.Unlock()
}

func (h *terminalHub) active() int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions)
}

func (h *terminalHub) shutdown() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.cancel()
	list := make([]*terminalSession, 0, len(h.sessions))
	for session := range h.sessions {
		list = append(list, session)
	}
	h.mu.Unlock()
	var wg sync.WaitGroup
	for _, session := range list {
		wg.Add(1)
		go func(session *terminalSession) {
			defer wg.Done()
			session.stop()
		}(session)
	}
	wg.Wait()
}

func (a *app) stopTerminalSessions() {
	if a == nil || a.terminals == nil {
		return
	}
	a.terminals.shutdown()
}

func (a *app) newTerminalCommand() *exec.Cmd {
	var cmd *exec.Cmd
	if a.terminalCommand != nil {
		cmd = a.terminalCommand()
	} else {
		cmd = sptTerminalCommand(a.sptBin)
	}
	if cmd.Dir == "" && a.root != "" {
		cmd.Dir = a.root
	}
	return cmd
}

func (a *app) handleTerminalStatus(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || r.URL.Path != "/api/terminal" {
		writeJSON(w, http.StatusNotFound, map[string]any{keyError: msgEndpointNotFound})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":         a.terminalEnabled,
		"session_limit":   maxTerminalSessions,
		"active_sessions": a.terminals.active(),
		"run_id":          a.runTTYInfo(),
	})
}

func (a *app) terminalSocketStatus(r *http.Request) (int, string) {
	if r.URL.RawQuery != "" || r.URL.Path != "/api/terminal/ws" {
		return http.StatusNotFound, msgEndpointNotFound
	}
	if !a.terminalEnabled {
		return http.StatusForbidden, terminalDisabledError
	}
	if !a.sameOrigin(r) {
		return http.StatusForbidden, msgLoopbackOnly
	}
	return 0, ""
}

func (a *app) handleTerminalSocket(w http.ResponseWriter, r *http.Request) {
	if status, msg := a.terminalSocketStatus(r); status != 0 {
		writeJSON(w, status, map[string]any{keyError: msg})
		return
	}
	session, err := a.terminals.reserve()
	if err != nil {
		status, body := terminalReserveStatus(err)
		writeJSON(w, status, body)
		return
	}
	conn, err := websocket.Accept(terminalHijacker{ResponseWriter: w}, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		a.terminals.release(session)
		return
	}
	a.serveTerminal(conn, session)
}

func terminalReserveStatus(err error) (int, map[string]any) {
	switch {
	case errors.Is(err, errTerminalLimit):
		return http.StatusTooManyRequests, map[string]any{keyError: terminalLimitError}
	default:
		return http.StatusServiceUnavailable, map[string]any{keyError: terminalClosedError}
	}
}

func (a *app) serveTerminal(conn *websocket.Conn, session *terminalSession) {
	if tty := a.liveRunTTY(); tty != nil {
		a.serveRunTTY(conn, session, tty)
		return
	}
	defer a.terminals.release(session)
	cmd := a.newTerminalCommand()
	master, err := startTerminalPTY(cmd, defaultTerminalCols, defaultTerminalRows)
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, terminalStartError)
		return
	}
	if err := a.terminals.attach(session, cmd, master, conn); err != nil {
		terminateTerminal(cmd, master)
		_ = conn.Close(websocket.StatusGoingAway, terminalClosedError)
		return
	}
	conn.SetReadLimit(terminalMaxMessage)
	outputErr := make(chan error, 1)
	inputErr := make(chan error, 1)
	go func() { outputErr <- pumpTerminalOutput(conn, master) }()
	go func() { inputErr <- pumpTerminalInput(a.terminals.ctx, conn, master) }()
	select {
	case <-a.terminals.ctx.Done():
		session.stop()
		<-outputErr
		<-inputErr
	case <-outputErr:
		session.stopProcess()
		writeTerminalExit(conn, session.exitCode())
		_ = conn.Close(websocket.StatusNormalClosure, "TUI process exited")
		<-inputErr
	case <-inputErr:
		session.stop()
		<-outputErr
	}
}

func pumpTerminalOutput(conn *websocket.Conn, master *os.File) error {
	buf := make([]byte, 32*1024)
	for {
		n, err := master.Read(buf)
		if n > 0 {
			writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			werr := conn.Write(writeCtx, websocket.MessageBinary, buf[:n])
			cancel()
			if werr != nil {
				return werr
			}
		}
		if err != nil {
			return err
		}
	}
}

func pumpTerminalInput(ctx context.Context, conn *websocket.Conn, master *os.File) error {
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
			if _, err := master.Write(data); err != nil {
				return err
			}
		case websocket.MessageText:
			if err := applyTerminalControl(master, data); err != nil {
				writeTerminalError(conn)
			}
		default:
			return errors.New("unsupported websocket message")
		}
	}
}

func applyTerminalControl(master *os.File, data []byte) error {
	return applyTerminalResize(data, func(cols, rows uint16) error {
		return resizeTerminal(master, cols, rows)
	})
}

func applyTerminalResize(data []byte, resize func(cols, rows uint16) error) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var msg struct {
		Type string `json:"type"`
		Cols int    `json:"cols"`
		Rows int    `json:"rows"`
	}
	if err := dec.Decode(&msg); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("extra terminal control data")
	}
	if msg.Type != "resize" {
		return errors.New("unsupported terminal control message")
	}
	if msg.Cols < minTerminalDim || msg.Cols > maxTerminalDim || msg.Rows < minTerminalDim || msg.Rows > maxTerminalDim {
		return errors.New("terminal size is out of range")
	}
	return resize(uint16(msg.Cols), uint16(msg.Rows))
}

func writeTerminalExit(conn *websocket.Conn, code int) {
	payload, err := json.Marshal(struct {
		Type string `json:"type"`
		Code int    `json:"code"`
	}{Type: "exit", Code: code})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Write(ctx, websocket.MessageText, payload)
}

func writeTerminalError(conn *websocket.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"error","error":"`+terminalControlError+`"}`))
}
