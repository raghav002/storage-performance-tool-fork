package server

import (
	"slices"
	"testing"
)

func TestBuildArgvOmitsHeadlessWhenTerminalEnabled(t *testing.T) {
	a := &app{sptBin: "/spt", terminalEnabled: true}
	o := options{Driver: driverMock, ObjectCount: 10, ObjectSize: "64KiB", Threads: 1, MaxRuntimeSeconds: 60}
	target := map[string]any{}
	got := a.buildArgv("/results", "mt-dashboard-tui", o, target)
	if slices.Contains(got, "--headless") {
		t.Fatalf("terminal mock argv included --headless: %q", got)
	}
	if got[0] != "/spt" || got[1] != "run" || got[2] != "mock" {
		t.Fatalf("argv prefix = %q", got[:3])
	}

	a.terminalEnabled = false
	got = a.buildArgv("/results", "mt-dashboard-tui", o, target)
	if !slices.Contains(got, "--headless") {
		t.Fatalf("headless mock argv missing --headless: %q", got)
	}

	a.terminalEnabled = true
	s3 := options{ObjectCount: 10, ObjectSize: "64KiB", Threads: 1, MaxRuntimeSeconds: 60}
	got = a.buildArgv("/results", "mt-dashboard-tui", s3, map[string]any{"endpoint": "https://s3.example", "bucket": "b"})
	if slices.Contains(got, "--headless") {
		t.Fatalf("terminal S3 argv included --headless: %q", got)
	}
}
