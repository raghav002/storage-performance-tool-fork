//go:build unix

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if os.Getenv("SPT_TERMINAL_HELPER") == "1" {
		runTerminalHelper()
		os.Exit(0)
	}
	terminalKillGrace = 300 * time.Millisecond
	os.Exit(m.Run())
}

func runTerminalHelper() {
	if os.Getenv("SPT_TERMINAL_HELPER_CHILD") == "1" {
		signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
		select {}
	}
	fmt.Printf("args %s\n", strings.Join(os.Args, "\x1f"))
	_ = os.Stdout.Sync()
	switch os.Getenv("SPT_TERMINAL_HELPER_MODE") {
	case "ignore-signals":
		signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "SPT_TERMINAL_HELPER_CHILD=1")
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "child: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("ready %d %d\n", os.Getpid(), child.Process.Pid)
		_ = os.Stdout.Sync()
		select {}
	case "hold-metrics":
		fmt.Printf("ready %d\n", os.Getpid())
		fmt.Print("\x1b[2J\x1b[HCreate  345 ops/s     21.6 MiB/s\nRead    120 ops/s      7.5 MiB/s\nLatency  2.40 ms\n")
		_ = os.Stdout.Sync()
		select {}
	case "exit":
		signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
		fmt.Printf("ready %d\n", os.Getpid())
		fmt.Println("bye")
		_ = os.Stdout.Sync()
		os.Exit(0)
	case "resize":
		signals := make(chan os.Signal, 4)
		signal.Notify(signals, syscall.SIGWINCH)
		report := func() {
			size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
			if err != nil {
				fmt.Printf("size error\n")
			} else {
				fmt.Printf("size %d %d\n", size.Row, size.Col)
			}
			_ = os.Stdout.Sync()
		}
		report()
		for range signals {
			report()
		}
	default:
		fmt.Printf("ready %d\n", os.Getpid())
		_ = os.Stdout.Sync()
		in := bufio.NewReader(os.Stdin)
		for {
			line, err := in.ReadString('\n')
			if line != "" {
				fmt.Print("echo " + line)
				_ = os.Stdout.Sync()
			}
			if err != nil {
				os.Exit(0)
			}
		}
	}
}

func helperCommand(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "SPT_TERMINAL_HELPER=1", "SPT_TERMINAL_HELPER_MODE="+mode)
	return cmd
}

type startCount struct {
	mu sync.Mutex
	n  int
}

func (s *startCount) inc() {
	s.mu.Lock()
	s.n++
	s.mu.Unlock()
}

func (s *startCount) get() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

type termServer struct {
	app    *app
	url    string
	port   string
	starts *startCount
}

func startTermServer(t *testing.T, enabled bool, mode string) *termServer {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	starts := &startCount{}
	selected := mode
	if selected == "" {
		selected = "echo"
	}
	app, err := newApp(Options{
		WorkDir:  root,
		StateDir: filepath.Join(root, "state"),
		Port:     "0",
		Output:   io.Discard,
		Terminal: enabled,
		terminalCommand: func() *exec.Cmd {
			starts.inc()
			if !enabled {
				t.Errorf("started a TUI process while the panel was disabled")
			}
			return helperCommand(selected)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tcp, ok := listener.Addr().(*net.TCPAddr)
	if !ok || !tcp.IP.IsLoopback() {
		t.Fatalf("terminal server listened on %v", listener.Addr())
	}
	app.port = strconv.Itoa(tcp.Port)
	server := app.httpServer()
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		app.stopTerminalSessions()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
		assertNoHelpers(t)
	})
	return &termServer{app: app, url: "http://127.0.0.1:" + app.port, port: app.port, starts: starts}
}

func dialTerminal(t *testing.T, port, host, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	if host == "" {
		host = "127.0.0.1:" + port
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	header := http.Header{}
	if origin != "omit" {
		if origin == "" {
			origin = "http://" + host
		}
		header.Set("Origin", origin)
	}
	return websocket.Dial(ctx, "ws://127.0.0.1:"+port+"/api/terminal/ws", &websocket.DialOptions{
		Host:       host,
		HTTPHeader: header,
	})
}

func mustDial(t *testing.T, port string) *websocket.Conn {
	t.Helper()
	conn, resp, err := dialTerminal(t, port, "", "")
	if err != nil {
		t.Fatalf("dial terminal: %v (%s)", err, responseBody(resp))
	}
	return conn
}

func responseBody(resp *http.Response) string {
	if resp == nil || resp.Body == nil {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	_ = resp.Body.Close()
	return string(body)
}

func wsWrite(t *testing.T, conn *websocket.Conn, kind websocket.MessageType, data []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := conn.Write(ctx, kind, data); err != nil {
		t.Fatal(err)
	}
}

func readUntil(t *testing.T, conn *websocket.Conn, needle string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var buf strings.Builder
	for !strings.Contains(normalizeTerminal(buf.String()), needle) {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %q: %v; got %q", needle, err, normalizeTerminal(buf.String()))
		}
		buf.Write(data)
	}
	return normalizeTerminal(buf.String())
}

func normalizeTerminal(text string) string {
	return strings.ReplaceAll(text, "\r", "")
}

func assertSingleArgument(t *testing.T, text string) {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "args ") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(line, "args "), "\x1f")
		if len(parts) != 1 || parts[0] == "" || strings.Contains(parts[0], "/bin/sh") || strings.Contains(parts[0], "bash") {
			t.Fatalf("process arguments = %#v", parts)
		}
		return
	}
	t.Fatalf("process did not report its arguments in %q", text)
}

func readyPIDs(t *testing.T, text string) (int, int) {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "ready" {
			continue
		}
		parent, err := strconv.Atoi(fields[1])
		if err != nil {
			t.Fatal(err)
		}
		child := 0
		if len(fields) >= 3 {
			child, err = strconv.Atoi(fields[2])
			if err != nil {
				t.Fatal(err)
			}
		}
		return parent, child
	}
	t.Fatalf("no ready line in %q", text)
	return 0, 0
}

// requireProc skips checks that read process state from /proc. Without it,
// macOS would treat every process as already gone and pass vacuously.
func requireProc(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("process checks need /proc (Linux); CI runs them on ubuntu")
	}
}

func procState(pid int) (string, bool) {
	body, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "State:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return fields[1], true
			}
		}
	}
	return "", true
}

func waitExited(t *testing.T, pid int) {
	t.Helper()
	requireProc(t)
	if pid <= 0 {
		t.Fatalf("invalid pid %d", pid)
	}
	deadline := time.Now().Add(4 * time.Second)
	state := ""
	for time.Now().Before(deadline) {
		next, alive := procState(pid)
		if !alive {
			return
		}
		state = next
		time.Sleep(15 * time.Millisecond)
	}
	if state == "Z" {
		t.Fatalf("pid %d was not reaped", pid)
	}
	t.Fatalf("pid %d still alive (state %s)", pid, state)
}

func processGroup(t *testing.T, pid int) int {
	t.Helper()
	requireProc(t)
	body, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	end := strings.LastIndex(text, ")")
	if end < 0 || end+2 >= len(text) {
		t.Fatalf("unparsed stat %q", text)
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) < 3 {
		t.Fatalf("short stat %q", text)
	}
	group, err := strconv.Atoi(fields[2])
	if err != nil {
		t.Fatal(err)
	}
	return group
}

func findHelperPIDs() []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	self := os.Getpid()
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		env, err := os.ReadFile("/proc/" + entry.Name() + "/environ")
		if err != nil {
			continue
		}
		if bytes.Contains(env, []byte("SPT_TERMINAL_HELPER=1")) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func assertNoHelpers(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		return // helper scan needs /proc; the Linux CI run checks this
	}
	deadline := time.Now().Add(4 * time.Second)
	left := findHelperPIDs()
	for len(left) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		left = findHelperPIDs()
	}
	if len(left) > 0 {
		t.Fatalf("orphaned TUI helper processes: %v", left)
	}
}

func statusJSON(t *testing.T, rawURL string) (int, map[string]any) {
	t.Helper()
	response, err := http.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}

func jsonNumber(t *testing.T, body map[string]any, key string) int {
	t.Helper()
	value, ok := body[key].(float64)
	if !ok {
		t.Fatalf("%s = %#v", key, body[key])
	}
	return int(value)
}

func TestTerminalDisabledByDefault(t *testing.T) {
	if maxTerminalSessions != 2 {
		t.Fatalf("session limit = %d, want 2", maxTerminalSessions)
	}
	// The environment variable is applied by the cobra command, not by the
	// server. A server started without Options.Terminal stays off.
	t.Setenv("DASHBOARD_TERMINAL", "1")
	srv := startTermServer(t, false, "echo")
	status, body := statusJSON(t, srv.url+"/api/terminal")
	if status != http.StatusOK || body["enabled"] != false || jsonNumber(t, body, "active_sessions") != 0 || jsonNumber(t, body, "session_limit") != maxTerminalSessions {
		t.Fatalf("status %d body %#v", status, body)
	}
	conn, resp, err := dialTerminal(t, srv.port, "", "")
	if err == nil {
		_ = conn.CloseNow()
		t.Fatal("disabled terminal accepted a websocket")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden || !strings.Contains(responseBody(resp), terminalDisabledError) {
		t.Fatalf("disabled dial: %v status %v", err, resp)
	}
	if srv.starts.get() != 0 {
		t.Fatalf("disabled terminal started %d processes", srv.starts.get())
	}
	if pids := findHelperPIDs(); len(pids) != 0 {
		t.Fatalf("disabled terminal left helpers %v", pids)
	}
}

func TestTerminalAccessRestriction(t *testing.T) {
	srv := startTermServer(t, true, "echo")
	port := srv.port
	cases := []struct {
		name   string
		host   string
		origin string
		status int
	}{
		{name: "evil host", host: "evil.example", origin: "http://evil.example", status: http.StatusForbidden},
		{name: "rebind host", host: "127.0.0.1.evil.example", origin: "http://127.0.0.1.evil.example", status: http.StatusForbidden},
		{name: "wrong port", host: "127.0.0.1:1", origin: "http://127.0.0.1:1", status: http.StatusForbidden},
		{name: "cross origin", host: "127.0.0.1:" + port, origin: "http://evil.example", status: http.StatusForbidden},
		{name: "missing origin", host: "127.0.0.1:" + port, origin: "omit", status: http.StatusForbidden},
		{name: "localhost origin on ipv4 host", host: "127.0.0.1:" + port, origin: "http://localhost:" + port, status: http.StatusForbidden},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			before := srv.starts.get()
			conn, resp, err := dialTerminal(t, port, test.host, test.origin)
			if err == nil {
				_ = conn.CloseNow()
				t.Fatal("connection was accepted")
			}
			if resp == nil || resp.StatusCode != test.status {
				got := 0
				if resp != nil {
					got = resp.StatusCode
				}
				t.Fatalf("status = %d, want %d (%v %s)", got, test.status, err, responseBody(resp))
			}
			if srv.starts.get() != before {
				t.Fatalf("rejected connection started a process (%d -> %d)", before, srv.starts.get())
			}
		})
	}

	t.Run("localhost host", func(t *testing.T) {
		conn, _, err := dialTerminal(t, port, "localhost:"+port, "http://localhost:"+port)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.CloseNow()
		text := readUntil(t, conn, "ready ")
		assertSingleArgument(t, text)
		if srv.starts.get() != 1 {
			t.Fatalf("starts = %d, want 1", srv.starts.get())
		}
	})
}

func TestTerminalRejectsCommandInjection(t *testing.T) {
	srv := startTermServer(t, true, "echo")
	queries := []string{
		"/api/terminal/ws?cmd=/bin/sh",
		"/api/terminal/ws?args=-c&args=id",
		"/api/terminal/ws?command=bash",
	}
	for _, path := range queries {
		request, err := http.NewRequest(http.MethodGet, srv.url+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = "127.0.0.1:" + srv.port
		request.Header.Set("Origin", "http://127.0.0.1:"+srv.port)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status = %d body %s", path, response.StatusCode, body)
		}
	}
	request, err := http.NewRequest(http.MethodPost, srv.url+"/api/terminal/ws", strings.NewReader(`{"cmd":"/bin/sh"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "127.0.0.1:" + srv.port
	request.Header.Set("Origin", "http://127.0.0.1:"+srv.port)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed && response.StatusCode != http.StatusNotFound {
		t.Fatalf("POST status = %d", response.StatusCode)
	}
	if srv.starts.get() != 0 {
		t.Fatalf("injection requests started %d processes", srv.starts.get())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws://127.0.0.1:"+srv.port+"/api/terminal/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Origin":                 []string{"http://127.0.0.1:" + srv.port},
			"X-Terminal-Command":     []string{"/bin/sh"},
			"X-Terminal-Args":        []string{"-c", "id"},
			"Sec-WebSocket-Protocol": []string{"/bin/sh"},
		},
	})
	if err != nil {
		t.Fatalf("dial: %v %s", err, responseBody(resp))
	}
	defer conn.CloseNow()
	text := readUntil(t, conn, "ready ")
	assertSingleArgument(t, text)
	wsWrite(t, conn, websocket.MessageText, []byte(`{"type":"exec","cmd":"/bin/sh"}`))
	wsWrite(t, conn, websocket.MessageText, []byte(`{"type":"resize","cols":80,"rows":24,"cmd":"/bin/sh"}`))
	wsWrite(t, conn, websocket.MessageBinary, []byte("/bin/sh -c id\n"))
	echoed := readUntil(t, conn, "echo /bin/sh -c id")
	if strings.Contains(echoed, "uid=") {
		t.Fatalf("shell output appeared: %q", echoed)
	}
	if srv.starts.get() != 1 {
		t.Fatalf("control messages started extra processes: %d", srv.starts.get())
	}
}

func TestTerminalResize(t *testing.T) {
	srv := startTermServer(t, true, "resize")
	conn := mustDial(t, srv.port)
	defer conn.CloseNow()
	initial := readUntil(t, conn, "size ")
	assertSingleArgument(t, initial)
	if !strings.Contains(initial, "size 24 80") {
		t.Fatalf("initial size = %q", initial)
	}
	wsWrite(t, conn, websocket.MessageText, []byte(`{"type":"resize","cols":0,"rows":24}`))
	wsWrite(t, conn, websocket.MessageText, []byte(`{"type":"resize","cols":1001,"rows":24}`))
	wsWrite(t, conn, websocket.MessageText, []byte(`{"type":"exec","cmd":"/bin/sh"}`))
	wsWrite(t, conn, websocket.MessageText, []byte(`{"type":"resize","cols":120,"rows":40}`))
	resized := readUntil(t, conn, "size 40 120")
	if strings.Contains(resized, "size 0 ") || strings.Contains(resized, "size 1001 ") {
		t.Fatalf("rejected resize was applied: %q", resized)
	}
	if srv.starts.get() != 1 {
		t.Fatalf("resize started %d processes", srv.starts.get())
	}
}

func TestTerminalProcessExitAndReconnect(t *testing.T) {
	srv := startTermServer(t, true, "exit")
	conn := mustDial(t, srv.port)
	text := readUntil(t, conn, `"type":"exit"`)
	if !strings.Contains(text, "bye") || !strings.Contains(text, `"code":0`) {
		t.Fatalf("exit transcript = %q", text)
	}
	assertSingleArgument(t, text)
	parent, _ := readyPIDs(t, text)
	waitExited(t, parent)
	_ = conn.CloseNow()
	_, body := statusJSON(t, srv.url+"/api/terminal")
	deadline := time.Now().Add(2 * time.Second)
	for jsonNumber(t, body, "active_sessions") != 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		_, body = statusJSON(t, srv.url+"/api/terminal")
	}
	if jsonNumber(t, body, "active_sessions") != 0 {
		t.Fatalf("session was not released after exit: %#v", body)
	}

	srv.app.terminalCommand = func() *exec.Cmd {
		srv.starts.inc()
		return helperCommand("echo")
	}
	again := mustDial(t, srv.port)
	defer again.CloseNow()
	next := readUntil(t, again, "ready ")
	pid, _ := readyPIDs(t, next)
	if pid == parent {
		t.Fatalf("reconnect reused pid %d", pid)
	}
	wsWrite(t, again, websocket.MessageBinary, []byte("again\n"))
	if !strings.Contains(readUntil(t, again, "echo again"), "echo again") {
		t.Fatal("reconnect did not reach a new TUI process")
	}
	_ = again.CloseNow()
	waitExited(t, pid)
}

func TestTerminalSocketCloseKillsProcessGroup(t *testing.T) {
	for _, test := range []struct {
		name  string
		close func(t *testing.T, conn *websocket.Conn)
	}{
		{name: "page unload close frame", close: func(t *testing.T, conn *websocket.Conn) {
			t.Helper()
			_ = conn.Close(websocket.StatusNormalClosure, "pagehide")
		}},
		{name: "discarded page", close: func(t *testing.T, conn *websocket.Conn) {
			t.Helper()
			_ = conn.CloseNow()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			srv := startTermServer(t, true, "ignore-signals")
			conn := mustDial(t, srv.port)
			text := readUntil(t, conn, "ready ")
			parent, child := readyPIDs(t, text)
			if processGroup(t, parent) != parent || processGroup(t, child) != parent {
				t.Fatalf("child is not in the TUI process group: parent %d child %d child group %d", parent, child, processGroup(t, child))
			}
			test.close(t, conn)
			waitExited(t, parent)
			waitExited(t, child)
			assertNoHelpers(t)
		})
	}
}

func TestTerminalServerShutdownKillsProcessGroup(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{
			WorkDir:  root,
			StateDir: filepath.Join(root, "state"),
			Port:     "0",
			Output:   writer,
			Terminal: true,
			terminalCommand: func() *exec.Cmd {
				return helperCommand("ignore-signals")
			},
		})
		_ = writer.Close()
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	rawURL := strings.TrimSpace(strings.TrimPrefix(line, "Dashboard running at "))
	if !strings.HasPrefix(rawURL, "http://127.0.0.1:") {
		t.Fatalf("dashboard URL = %q", rawURL)
	}
	port := strings.TrimPrefix(rawURL, "http://127.0.0.1:")
	var conns []*websocket.Conn
	var parents, children []int
	for range 2 {
		conn := mustDial(t, port)
		conns = append(conns, conn)
		text := readUntil(t, conn, "ready ")
		parent, child := readyPIDs(t, text)
		if processGroup(t, child) != parent {
			t.Fatalf("session child %d left the TUI process group %d", child, parent)
		}
		parents = append(parents, parent)
		children = append(children, child)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("dashboard did not return after shutdown")
	}
	for _, pid := range append(parents, children...) {
		waitExited(t, pid)
	}
	assertNoHelpers(t)
	for _, conn := range conns {
		_ = conn.CloseNow()
	}
}

func TestTerminalSessionLimit(t *testing.T) {
	srv := startTermServer(t, true, "echo")
	first := mustDial(t, srv.port)
	defer first.CloseNow()
	second := mustDial(t, srv.port)
	defer second.CloseNow()
	firstText := readUntil(t, first, "ready ")
	secondText := readUntil(t, second, "ready ")
	firstPID, _ := readyPIDs(t, firstText)
	secondPID, _ := readyPIDs(t, secondText)
	if firstPID == secondPID {
		t.Fatalf("sessions shared pid %d", firstPID)
	}
	wsWrite(t, first, websocket.MessageBinary, []byte("alpha\n"))
	wsWrite(t, second, websocket.MessageBinary, []byte("beta\n"))
	if text := readUntil(t, first, "echo alpha"); strings.Contains(text, "echo beta") {
		t.Fatalf("first session received the other session: %q", text)
	}
	if text := readUntil(t, second, "echo beta"); strings.Contains(text, "echo alpha") {
		t.Fatalf("second session received the other session: %q", text)
	}
	conn, resp, err := dialTerminal(t, srv.port, "", "")
	if err == nil {
		_ = conn.CloseNow()
		t.Fatal("session limit allowed a third TUI")
	}
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(responseBody(resp), terminalLimitError) {
		t.Fatalf("third dial: %v body %s", err, responseBody(resp))
	}
	if srv.starts.get() != 2 {
		t.Fatalf("starts = %d, want 2", srv.starts.get())
	}
	_ = first.Close(websocket.StatusNormalClosure, "panel closed")
	deadline := time.Now().Add(3 * time.Second)
	_, body := statusJSON(t, srv.url+"/api/terminal")
	for jsonNumber(t, body, "active_sessions") != 1 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		_, body = statusJSON(t, srv.url+"/api/terminal")
	}
	if jsonNumber(t, body, "active_sessions") != 1 {
		t.Fatalf("slot was not released: %#v", body)
	}
	waitExited(t, firstPID)
	third := mustDial(t, srv.port)
	defer third.CloseNow()
	thirdText := readUntil(t, third, "ready ")
	thirdPID, _ := readyPIDs(t, thirdText)
	if thirdPID == firstPID || thirdPID == secondPID {
		t.Fatalf("new session pid %d collided", thirdPID)
	}
	if srv.starts.get() != 3 {
		t.Fatalf("starts after reconnect = %d, want 3", srv.starts.get())
	}
}

func TestTerminalSurvivesServerReadWriteDeadlines(t *testing.T) {
	requireProc(t)
	srv := startTermServer(t, true, "echo")
	conn := mustDial(t, srv.port)
	defer conn.CloseNow()
	text := readUntil(t, conn, "ready ")
	pid, _ := readyPIDs(t, text)
	// Production http.Server uses a 10s read timeout and a 15s write timeout.
	// Those deadlines must not apply after the WebSocket upgrade.
	time.Sleep(16 * time.Second)
	wsWrite(t, conn, websocket.MessageBinary, []byte("late\n"))
	if !strings.Contains(readUntil(t, conn, "echo late"), "echo late") {
		t.Fatal("terminal did not answer after the HTTP timeouts")
	}
	state, alive := procState(pid)
	if !alive || state == "Z" {
		t.Fatalf("TUI process did not stay alive (state %q alive %v)", state, alive)
	}
}

func TestTerminalRunStaysOffWithoutOption(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("DASHBOARD_TERMINAL", "1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	go func() {
		_ = Run(ctx, Options{
			WorkDir: root, StateDir: filepath.Join(root, "state"), Port: "0", Output: writer,
			terminalCommand: func() *exec.Cmd {
				t.Errorf("Run started a TUI without Options.Terminal")
				return helperCommand("exit")
			},
		})
		_ = writer.Close()
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	rawURL := strings.TrimSpace(strings.TrimPrefix(line, "Dashboard running at "))
	status, body := statusJSON(t, rawURL+"/api/terminal")
	if status != http.StatusOK || body["enabled"] != false {
		t.Fatalf("status %d body %#v", status, body)
	}
	port := strings.TrimPrefix(rawURL, "http://127.0.0.1:")
	conn, resp, err := dialTerminal(t, port, "", "")
	if err == nil {
		_ = conn.CloseNow()
		t.Fatal("Options.Terminal false accepted a websocket while DASHBOARD_TERMINAL=1")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("dial status: %v", resp)
	}
	assertNoHelpers(t)
}

func TestTerminalAttachesToDashboardRun(t *testing.T) {
	srv := startTermServer(t, true, "echo")
	cmd := helperCommand("echo")
	prepareProcess(cmd, nil)
	master, err := startRunPTY(cmd, defaultTerminalCols, defaultTerminalRows)
	if err != nil {
		t.Fatal(err)
	}
	runID := "mt-dashboard-20261127T180000-abcd"
	tty := newRunTTY(runID, master)
	srv.app.mu.Lock()
	srv.app.runTTY = tty
	srv.app.activeCmd = cmd
	srv.app.mu.Unlock()
	go pumpRunPTY(master, filepath.Join(t.TempDir(), "run.log"), tty)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		srv.app.closeRunTTY(runID, -1)
	})

	status, body := statusJSON(t, srv.url+"/api/terminal")
	if status != http.StatusOK || body["enabled"] != true || body["run_id"] != runID {
		t.Fatalf("status %d body %#v", status, body)
	}

	starts := srv.starts.get()
	conn := mustDial(t, srv.port)
	out := readUntil(t, conn, "ready")
	if srv.starts.get() != starts {
		t.Fatalf("attaching to the dashboard run started a new TUI process")
	}
	parent, _ := readyPIDs(t, out)
	if parent != cmd.Process.Pid {
		t.Fatalf("panel attached to pid %d, want dashboard run pid %d", parent, cmd.Process.Pid)
	}

	_ = conn.Close(websocket.StatusNormalClosure, "hide")
	time.Sleep(200 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("hiding the TUI panel stopped the dashboard run: %v", err)
	}
	_, still := statusJSON(t, srv.url+"/api/terminal")
	if still["run_id"] != runID {
		t.Fatalf("run_id after hide = %#v", still["run_id"])
	}
}

func TestTerminalReplaysDashboardRunScreen(t *testing.T) {
	srv := startTermServer(t, true, "echo")
	cmd := helperCommand("hold-metrics")
	prepareProcess(cmd, nil)
	master, err := startRunPTY(cmd, defaultTerminalCols, defaultTerminalRows)
	if err != nil {
		t.Fatal(err)
	}
	runID := "mt-dashboard-hold-metrics"
	tty := newRunTTY(runID, master)
	srv.app.mu.Lock()
	srv.app.runTTY = tty
	srv.app.activeCmd = cmd
	srv.app.mu.Unlock()
	go pumpRunPTY(master, filepath.Join(t.TempDir(), "run.log"), tty)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		srv.app.closeRunTTY(runID, -1)
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !bytes.Contains(tty.snapshot(), []byte("345 ops/s")) {
		time.Sleep(20 * time.Millisecond)
	}
	if !bytes.Contains(tty.snapshot(), []byte("345 ops/s")) {
		t.Fatalf("helper never painted the TUI: %q", tty.snapshot())
	}
	// The helper stays quiet after the first paint, like a mid-run attach
	// between TUI redraws. The viewer must still receive the painted screen.
	starts := srv.starts.get()
	conn := mustDial(t, srv.port)
	out := readUntil(t, conn, "345 ops/s")
	if !strings.Contains(normalizeTerminal(out), "21.6 MiB/s") {
		t.Fatalf("replay missing bandwidth: %q", normalizeTerminal(out))
	}
	if srv.starts.get() != starts {
		t.Fatalf("attaching to the dashboard run started a new TUI process")
	}
}

func TestTerminalStatusHasEmptyRunIDWithoutRun(t *testing.T) {
	srv := startTermServer(t, true, "echo")
	status, body := statusJSON(t, srv.url+"/api/terminal")
	if status != http.StatusOK || body["run_id"] != "" {
		t.Fatalf("status %d body %#v", status, body)
	}
}
