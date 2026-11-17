package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const askTestKey = "sk-test-SECRET-VALUE"

func TestAskProviderDefaultsMatchDocumentedEndpoints(t *testing.T) {
	t.Setenv("SPITFIRE_ASK_API_KEY", askTestKey)
	t.Setenv("SPITFIRE_ASK_MODEL", "example-model")
	t.Setenv("SPITFIRE_ASK_BASE_URL", "")
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openrouter")
	cfg := loadAskConfig(os.Getenv)
	if !cfg.Enabled || cfg.BaseURL != askOpenRouterURL || strings.Contains(cfg.BaseURL, askTestKey) {
		t.Fatalf("%#v", cfg)
	}
	t.Setenv("SPITFIRE_ASK_PROVIDER", "nim")
	cfg = loadAskConfig(os.Getenv)
	if cfg.BaseURL != askNIMURL {
		t.Fatalf("nim base %s", cfg.BaseURL)
	}
	t.Setenv("SPITFIRE_ASK_PROVIDER", "nvidia")
	if loadAskConfig(os.Getenv).Provider != askProviderNIM {
		t.Fatal("nvidia alias")
	}
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openai-compatible")
	cfg = loadAskConfig(os.Getenv)
	if cfg.Enabled || !strings.Contains(cfg.ConfigError, "SPITFIRE_ASK_BASE_URL") {
		t.Fatalf("compatible without base: %#v", cfg)
	}
	t.Setenv("SPITFIRE_ASK_API_KEY", "")
	if loadAskConfig(os.Getenv).Enabled {
		t.Fatal("empty key should stay offline")
	}
}

func TestAskProvidersToolCallAndJSONFallback(t *testing.T) {
	for _, provider := range []string{askProviderOpenRouter, askProviderNIM, askProviderCompatible} {
		t.Run(provider+" tool", func(t *testing.T) {
			var sawTool, sawAuth, sawTitle bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					t.Errorf("path %s", r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer "+askTestKey {
					t.Errorf("auth %q", r.Header.Get("Authorization"))
				}
				sawAuth = true
				if provider == askProviderOpenRouter && r.Header.Get("X-OpenRouter-Title") == "SPiTfire" {
					sawTitle = true
				}
				body := readBody(t, r)
				if strings.Contains(body, `"tools"`) {
					sawTool = true
				}
				if strings.Contains(body, askTestKey) {
					t.Error("key was written into the request body")
				}
				writeTool(w, askToolExplain, `{"metric":"p99"}`)
			}))
			t.Cleanup(srv.Close)
			raw, err := (&llmClient{httpClient: srv.Client()}).interpret(context.Background(), askConfig{
				Provider: provider, APIKey: askTestKey, Model: "example-model", BaseURL: srv.URL, Enabled: true,
			}, "what does p99 latency mean?", `{"runs":[]}`, "")
			if err != nil || !sawTool || !sawAuth {
				t.Fatalf("raw %s err %v tool %v auth %v", raw, err, sawTool, sawAuth)
			}
			if provider == askProviderOpenRouter && !sawTitle {
				t.Fatal("missing OpenRouter title header")
			}
			intent, err := validateAskIntent(raw, nil)
			if err != nil || intent.Metric != "p99" {
				t.Fatalf("intent %#v %v", intent, err)
			}
		})
		t.Run(provider+" json", func(t *testing.T) {
			var calls int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				body := readBody(t, r)
				if calls == 1 {
					if !strings.Contains(body, `"tools"`) {
						t.Fatal("first call should try tools")
					}
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":{"message":"tools are not supported"}}`))
					return
				}
				if strings.Contains(body, `"tools"`) || !strings.Contains(body, "json_object") {
					t.Fatalf("json fallback body %s", body)
				}
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"The average is 999999\n{\"tool\":\"explain_metric\",\"metric\":\"iops\"}"}}]}`))
			}))
			t.Cleanup(srv.Close)
			raw, err := (&llmClient{httpClient: srv.Client()}).interpret(context.Background(), askConfig{
				Provider: provider, APIKey: askTestKey, Model: "example-model", BaseURL: srv.URL, Enabled: true,
			}, "what is IOPS?", `{"runs":[]}`, "")
			if err != nil || calls != 2 {
				t.Fatalf("calls %d raw %s err %v", calls, raw, err)
			}
			if strings.Contains(string(raw), "999999") {
				t.Fatalf("measurement leaked into tool json %s", raw)
			}
		})
	}
}

func TestAskProviderErrorClasses(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		hang   bool
		kind   string
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":{"message":"bad ` + askTestKey + `"}}`, kind: "unauthorized"},
		{name: "forbidden", status: http.StatusForbidden, body: `{"error":{"message":"no"}}`, kind: "forbidden"},
		{name: "rate limit", status: http.StatusTooManyRequests, body: `{"error":{"message":"slow down"}}`, kind: "rate_limit"},
		{name: "server", status: http.StatusBadGateway, body: `{"error":{"message":"down"}}`, kind: "server"},
		{name: "empty", status: http.StatusOK, body: `{"choices":[]}`, kind: "empty"},
		{name: "truncated", status: http.StatusOK, body: `{"choices":[{"finish_reason":"length","message":{"content":"{\"tool\":"}}]}`, kind: "truncated"},
		{name: "timeout", hang: true, kind: askErrTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.hang {
					select {
					case <-r.Context().Done():
					case <-time.After(2 * time.Second):
					}
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			client := &llmClient{httpClient: srv.Client(), wait: func(context.Context, time.Duration) error { return nil }}
			_, err := client.interpret(ctx, askConfig{Provider: askProviderOpenRouter, APIKey: askTestKey, Model: "m", BaseURL: srv.URL, Enabled: true}, "hello", "{}", "")
			var pe *askProviderError
			if !errorsAs(err, &pe) || pe.Kind != tc.kind {
				t.Fatalf("kind %v err %v", pe, err)
			}
			if strings.Contains(pe.Error(), askTestKey) || strings.Contains(pe.Public(), askTestKey) {
				t.Fatalf("secret leaked: %s", pe.Error())
			}
		})
	}
}

func TestAskHandlerHidesTheKeyAndIgnoresModelNumbers(t *testing.T) {
	a := newCatalogApp(t)
	const sentinel = "999999"
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body := readBody(t, r)
		if strings.Contains(body, `"tools"`) || strings.Contains(body, sentinel) {
			t.Fatalf("rewrite request carried tools or a measurement: %s", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"canonical\":\"what does p99 latency mean?\"}"}}]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SPITFIRE_ASK_API_KEY", askTestKey)
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openrouter")
	t.Setenv("SPITFIRE_ASK_MODEL", "example-model")
	t.Setenv("SPITFIRE_ASK_BASE_URL", srv.URL)
	a.askHTTP = srv.Client()
	status, resp := postAsk(t, a, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeModel || resp.Intent != askToolExplain || resp.InterpretedAs != "what does p99 latency mean?" || strings.Contains(resp.Answer, sentinel) {
		t.Fatalf("status %d resp %#v", status, resp)
	}
	if strings.Contains(mustResp(t, resp), askTestKey) {
		t.Fatal("response contains the api key")
	}
	t.Setenv("SPITFIRE_ASK_API_KEY", "")
	status, resp = postAsk(t, a, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeOffline || !strings.Contains(resp.Answer, "99th percentile") {
		t.Fatalf("offline %#v", resp)
	}
}

func TestAskHandlerReportsAuthAndRateLimit(t *testing.T) {
	a := newCatalogApp(t)
	statusCode := http.StatusUnauthorized
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid ` + askTestKey + `"}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SPITFIRE_ASK_API_KEY", askTestKey)
	t.Setenv("SPITFIRE_ASK_PROVIDER", "nim")
	t.Setenv("SPITFIRE_ASK_MODEL", "nvidia/nemotron-3.5-bolt-e4b")
	t.Setenv("SPITFIRE_ASK_BASE_URL", srv.URL)
	a.askHTTP = srv.Client()
	status, resp := postAsk(t, a, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeOffline || !strings.Contains(resp.Notice, "401") || strings.Contains(mustResp(t, resp), askTestKey) {
		t.Fatalf("glossary should survive a bad key: %d %#v", status, resp)
	}
	status, resp = postAsk(t, a, "please do something completely unspecified")
	if status != http.StatusUnauthorized || strings.Contains(mustResp(t, resp), askTestKey) || !strings.Contains(resp.Error, "401") {
		t.Fatalf("unmatched question: %d %#v", status, resp)
	}
	statusCode = http.StatusTooManyRequests
	status, resp = postAsk(t, a, "please do something completely unspecified")
	if status != http.StatusTooManyRequests || !strings.Contains(resp.Error, "429") {
		t.Fatalf("rate limit: %d %#v", status, resp)
	}
}

func TestAskStatusDoesNotReturnTheKey(t *testing.T) {
	a := newCatalogApp(t)
	t.Setenv("SPITFIRE_ASK_API_KEY", askTestKey)
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openrouter")
	t.Setenv("SPITFIRE_ASK_MODEL", "openrouter/free")
	req := httptest.NewRequest(http.MethodGet, "/api/ask", nil)
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	a.handleAskStatus(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), askTestKey) || !strings.Contains(rec.Body.String(), "openrouter.ai") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func postAsk(t *testing.T, a *app, question string) (int, askResponse) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/ask", strings.NewReader(`{"question":`+mustQuote(t, question)+`}`))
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

func writeTool(w http.ResponseWriter, name, args string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []any{map[string]any{
			"finish_reason": "tool_calls",
			"message": map[string]any{
				"role": "assistant", "content": "I think the number is 999999",
				"tool_calls": []any{map[string]any{
					"id": "call-1", "type": "function",
					"function": map[string]any{"name": name, "arguments": args},
				}},
			},
		}},
	})
}

func readBody(t *testing.T, r *http.Request) string {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustResp(t *testing.T, resp askResponse) string {
	t.Helper()
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustQuote(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func errorsAs(err error, target **askProviderError) bool {
	return errors.As(err, target)
}
