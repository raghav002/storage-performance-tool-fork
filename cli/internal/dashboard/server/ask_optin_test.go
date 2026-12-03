package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExperimentOptIn(t *testing.T) {
	for _, test := range []struct {
		set, value bool
		env        string
		want       bool
	}{
		{false, false, "", false},
		{false, false, "1", true},
		{false, false, " ON ", true},
		{false, false, "maybe", false},
		{true, false, "1", false},
		{true, true, "", true},
	} {
		if got := ExperimentOptIn(test.set, test.value, test.env); got != test.want {
			t.Errorf("ExperimentOptIn(%v, %v, %q) = %v, want %v", test.set, test.value, test.env, got, test.want)
		}
	}
}

// A dashboard started without --ask must neither advertise Ask nor answer,
// and must not reveal provider details while it is off.
func TestAskOffRefusesQuestionsAndHidesProvider(t *testing.T) {
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openrouter")
	t.Setenv("SPITFIRE_ASK_MODEL", "example/model")
	a := newCatalogApp(t)
	a.askOff = true
	status := catalogGET(t, a, a.handleAskStatus, "/api/ask", http.StatusOK)
	if status["enabled"] != false || status["provider"] != nil || status["model"] != nil {
		t.Fatalf("status while off = %#v", status)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/ask", strings.NewReader(`{"question":"What does p99 mean?"}`))
	req.Host = "127.0.0.1:8000"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleAsk(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "--ask") {
		t.Fatalf("POST while off = %d %s", rec.Code, rec.Body.String())
	}
	a.askOff = false
	if got := catalogGET(t, a, a.handleAskStatus, "/api/ask", http.StatusOK); got["enabled"] != true {
		t.Fatalf("status while on = %#v", got)
	}
}

func TestNewAppLeavesAskOffByDefault(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Options{WorkDir: dir, StateDir: t.TempDir(), ResultsRoot: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !a.askOff {
		t.Fatal("Ask was on without --ask")
	}
	b, err := newApp(Options{WorkDir: dir, StateDir: t.TempDir(), ResultsRoot: dir, Ask: true})
	if err != nil {
		t.Fatal(err)
	}
	if b.askOff {
		t.Fatal("Ask stayed off with Options.Ask")
	}
}
