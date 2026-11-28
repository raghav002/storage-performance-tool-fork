package server

import (
	"bytes"
	"testing"
)

func TestAppendRunScreenKeepsLatestReset(t *testing.T) {
	first := append([]byte("\x1b[2Jold frame\n"), bytes.Repeat([]byte("a"), 100)...)
	second := []byte("\x1b[2JCreate  345 ops/s     21.6 MiB/s\n")
	got := appendRunScreen(first, second)
	if !bytes.HasPrefix(got, []byte("\x1b[2JCreate  345 ops/s")) {
		t.Fatalf("kept stale output: %q", got)
	}
	if bytes.Contains(got, []byte("old frame")) {
		t.Fatalf("did not trim at the latest clear: %q", got)
	}
}

func TestAppendRunScreenCapsWithoutReset(t *testing.T) {
	chunk := bytes.Repeat([]byte("x"), runTTYScreenCap+2048)
	got := appendRunScreen(nil, chunk)
	if len(got) > runTTYScreenCap {
		t.Fatalf("len = %d, want <= %d", len(got), runTTYScreenCap)
	}
	if !bytes.Equal(got, chunk[len(chunk)-len(got):]) {
		t.Fatal("cap did not keep the trailing bytes")
	}
}

func TestLastScreenResetFindsCSIAndRIS(t *testing.T) {
	if lastScreenReset([]byte("plain text")) != -1 {
		t.Fatal("expected no reset in plain text")
	}
	full := []byte("pre\x1b[2Jmid\x1bcend")
	got := lastScreenReset(full)
	want := bytes.LastIndex(full, []byte("\x1bc"))
	if got != want {
		t.Fatalf("lastScreenReset = %d, want %d", got, want)
	}
}

func TestRunTTYSubscribeReplaysScreen(t *testing.T) {
	tty := newRunTTY("mt-dashboard-hold", nil)
	tty.publish([]byte("\x1b[2JCreate  345 ops/s     21.6 MiB/s\n"))
	tty.publish([]byte("Read    120 ops/s      7.5 MiB/s\n"))
	snap, live, unsub := tty.subscribe()
	defer unsub()
	if !bytes.Contains(snap, []byte("345 ops/s")) || !bytes.Contains(snap, []byte("7.5 MiB/s")) {
		t.Fatalf("snapshot missing painted TUI: %q", snap)
	}
	later := []byte("Create  410 ops/s     25.6 MiB/s\n")
	tty.publish(later)
	got := <-live
	if !bytes.Equal(got, later) {
		t.Fatalf("live = %q, want only the new chunk", got)
	}
	select {
	case extra := <-live:
		t.Fatalf("live replayed buffered output: %q", extra)
	default:
	}
	if !bytes.Contains(tty.snapshot(), later) {
		t.Fatal("snapshot was not updated with later output")
	}
}

func TestRunTTYRefreshDoesNotPanicWithoutMaster(t *testing.T) {
	tty := newRunTTY("mt-dashboard-hold", nil)
	tty.refresh()
}

func TestRunTTYSubscribeAfterFinishIsEmpty(t *testing.T) {
	tty := newRunTTY("done", nil)
	tty.publish([]byte("Create  345 ops/s\n"))
	tty.finish(0)
	snap, live, unsub := tty.subscribe()
	unsub()
	if !bytes.Contains(snap, []byte("345 ops/s")) {
		t.Fatalf("finished session should still replay the last screen, got %q", snap)
	}
	if _, ok := <-live; ok {
		t.Fatal("live channel should be closed after finish")
	}
}
