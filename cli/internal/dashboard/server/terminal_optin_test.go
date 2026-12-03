package server

import (
	"strings"
	"testing"
)

func TestTerminalOptIn(t *testing.T) {
	for _, test := range []struct {
		name  string
		set   bool
		value bool
		env   string
		want  bool
	}{
		{name: "default", want: false},
		{name: "empty", env: "", want: false},
		{name: "zero", env: "0", want: false},
		{name: "false", env: "false", want: false},
		{name: "no", env: "no", want: false},
		{name: "off", env: "off", want: false},
		{name: "garbage", env: "enable", want: false},
		{name: "one", env: "1", want: true},
		{name: "true", env: "true", want: true},
		{name: "yes padded", env: " YES ", want: true},
		{name: "on", env: "on", want: true},
		{name: "flag off beats env", set: true, value: false, env: "1", want: false},
		{name: "flag on beats env", set: true, value: true, env: "0", want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := TerminalOptIn(test.set, test.value, test.env); got != test.want {
				t.Fatalf("TerminalOptIn(%v, %v, %q) = %v, want %v", test.set, test.value, test.env, got, test.want)
			}
		})
	}
}

func TestSPTTerminalCommandHasNoArguments(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("SPT_TERMINAL_ARGS", "/bin/sh -c echo")
	cmd := sptTerminalCommand("/usr/local/bin/spt")
	if cmd.Path != "/usr/local/bin/spt" || len(cmd.Args) != 1 || cmd.Args[0] != "/usr/local/bin/spt" {
		t.Fatalf("command = path %q args %#v", cmd.Path, cmd.Args)
	}
	term := 0
	for _, entry := range cmd.Env {
		if entry == "TERM=dumb" {
			t.Fatal("TERM=dumb was passed to the TUI")
		}
		if strings.HasPrefix(entry, "TERM=") && entry != "TERM=xterm-256color" {
			t.Fatalf("unexpected TERM entry %s", entry)
		}
		if entry == "TERM=xterm-256color" {
			term++
		}
	}
	if term != 1 {
		t.Fatalf("TERM=xterm-256color appeared %d times", term)
	}
	// The operator's environment is inherited. It is not turned into arguments,
	// and the browser has no way to add to it.
	if strings.Join(cmd.Args, " ") != "/usr/local/bin/spt" {
		t.Fatalf("args joined = %q", strings.Join(cmd.Args, " "))
	}
}

func TestNewTerminalCommandUsesBinaryOnly(t *testing.T) {
	root := t.TempDir()
	app := &app{root: root, sptBin: "/opt/spt/spt", terminals: newTerminalHub()}
	cmd := app.newTerminalCommand()
	if cmd.Path != app.sptBin || len(cmd.Args) != 1 || cmd.Args[0] != app.sptBin || cmd.Dir != root {
		t.Fatalf("command = path %q args %#v dir %q", cmd.Path, cmd.Args, cmd.Dir)
	}
}
