package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRewriteValidationRejectsMeasurements(t *testing.T) {
	runs := []catalogRun{{ID: "run-a", Label: "base"}}
	if err := validateCanonical("average write iops across the last 5 runs", runs); err != nil {
		t.Fatal(err)
	}
	if err := validateCanonical("the average iops is 999999", runs); err == nil {
		t.Fatal("accepted a measurement")
	}
	if err := validateCanonical("please ponder the universe", runs); err == nil {
		t.Fatal("accepted an unknown question")
	}
}

func TestRewriteSuccessInvalidAndFailure(t *testing.T) {
	a := newCatalogApp(t)
	const rewriteInvalid = "invalid-rewrite"
	mode := "ok"
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = readBody(t, r)
		switch mode {
		case rewriteInvalid:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"canonical\":\"average iops is 999999\"}"}}]}`))
		case "down":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"down"}}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"canonical\":\"average write iops across the last 10 runs\"}"}}]}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SPITFIRE_ASK_API_KEY", askTestKey)
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openrouter")
	t.Setenv("SPITFIRE_ASK_MODEL", "example-model")
	t.Setenv("SPITFIRE_ASK_BASE_URL", srv.URL)
	a.askHTTP = srv.Client()

	status, resp := postAskHistory(t, a, "and for the last 10?", []string{"what was the average write IOPS across my last 5 runs?"})
	if status != http.StatusOK || resp.InterpretedAs != "average write iops across the last 10 runs" || resp.Mode != askModeModel {
		t.Fatalf("follow-up %#v", resp)
	}
	if !strings.Contains(resp.Answer, "newest 10") || strings.Contains(body, "163") || !strings.Contains(body, "last 5") {
		t.Fatalf("answer %s body included measurements or dropped history: %s", resp.Answer, body)
	}

	mode = rewriteInvalid
	status, resp = postAskHistory(t, a, "what was the average write IOPS across my last 5 runs?", nil)
	if status != http.StatusOK || resp.InterpretedAs != "" || !strings.Contains(resp.Notice, "original wording") || strings.Contains(resp.Answer, "999999") {
		t.Fatalf("invalid rewrite %#v", resp)
	}

	mode = "down"
	status, resp = postAskHistory(t, a, "what does p99 latency mean?", nil)
	if status != http.StatusOK || resp.Mode != askModeOffline || resp.InterpretedAs != "" || !strings.Contains(resp.Notice, "502") || !strings.Contains(resp.Answer, "99th percentile") {
		t.Fatalf("failed call %#v", resp)
	}

	t.Setenv("SPITFIRE_ASK_API_KEY", "")
	status, resp = postAskHistory(t, a, "what does p99 latency mean?", nil)
	if status != http.StatusOK || resp.Mode != askModeOffline || resp.InterpretedAs != "" || !strings.Contains(resp.Answer, "99th percentile") {
		t.Fatalf("offline %#v", resp)
	}
}

func TestMessyPhrasesRewriteToCanonicalForms(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	cases := []struct{ messy, canonical string }{
		{"p99 thingy, whats that mean??", "what does p99 latency mean?"},
		{"how quick were the writes lately", "average write iops across the last 5 runs"},
		{"and for the last 10?", "average write iops across the last 10 runs"},
		{"whos the slowest read bw lately", "worst 2 runs by read bandwidth across all runs"},
		{"is this one quicker than recently on writes", "is the current run faster than the last 5 runs in write iops?"},
	}
	for _, tc := range cases {
		if err := validateCanonical(tc.canonical, runs); err != nil {
			t.Fatalf("%s: %v", tc.canonical, err)
		}
		want := resolveAskIntent(matchAskQuestion(tc.canonical), runs)
		got := resolveAskIntent(matchAskQuestion(tc.messy), runs)
		if got.Tool == want.Tool && got.Metric == want.Metric && got.LastN == want.LastN {
			t.Fatalf("messy %q already matched the canonical tool; the rewriter case is not distinct", tc.messy)
		}
	}
}

func postAskHistory(t *testing.T, a *app, question string, history []string) (int, askResponse) {
	t.Helper()
	payload := map[string]any{"question": question}
	if history != nil {
		payload["history"] = history
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/ask", strings.NewReader(string(raw)))
	req.Host = "127.0.0.1:" + a.port
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleAsk(rec, req)
	var resp askResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Code, resp
}
