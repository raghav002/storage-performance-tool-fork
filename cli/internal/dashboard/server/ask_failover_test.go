package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	askOpenRouterTestKey = "sk-or-TEST-OPENROUTER-SECRET"
	askNIMTestKey        = "nvapi-TEST-NIM-SECRET"
)

func clearAskEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"SPITFIRE_ASK_PROVIDER", "SPITFIRE_ASK_API_KEY", "SPITFIRE_ASK_MODEL", "SPITFIRE_ASK_BASE_URL",
		askEnvOpenRouterKey, askEnvOpenRouterModel, askEnvOpenRouterBase,
		askEnvNIMKey, askEnvNIMModel, askEnvNIMBase,
		askEnvPrimary, askEnvFile,
	} {
		t.Setenv(key, "")
	}
}

func noAskWait(context.Context, time.Duration) error { return nil }

func askTestClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

type seenAskCall struct {
	host  string
	auth  string
	body  string
	title string
}

func newRecordingAskServer(t *testing.T, calls *[]seenAskCall, handle func(http.ResponseWriter, *http.Request, string)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		*calls = append(*calls, seenAskCall{
			host: r.Host, auth: r.Header.Get("Authorization"), body: string(body), title: r.Header.Get("X-OpenRouter-Title"),
		})
		handle(w, r, string(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeCanonical(t *testing.T, w http.ResponseWriter, canonical string) {
	t.Helper()
	content, err := json.Marshal(map[string]string{"canonical": canonical})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"finish_reason": "stop",
			"message":       map[string]any{"role": "assistant", "content": string(content)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(body)
}

func setDualAskEnv(t *testing.T, primary, openRouterBase, nimBase string) {
	t.Helper()
	clearAskEnv(t)
	t.Setenv(askEnvPrimary, primary)
	t.Setenv(askEnvOpenRouterKey, askOpenRouterTestKey)
	t.Setenv(askEnvOpenRouterModel, "or-test-model")
	t.Setenv(askEnvOpenRouterBase, openRouterBase)
	t.Setenv(askEnvNIMKey, askNIMTestKey)
	t.Setenv(askEnvNIMModel, "nim-test-model")
	t.Setenv(askEnvNIMBase, nimBase)
}

func callsTo(calls []seenAskCall, host string) []seenAskCall {
	out := make([]seenAskCall, 0)
	for _, call := range calls {
		if call.host == host {
			out = append(out, call)
		}
	}
	return out
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.URL.Host
}

func assertNoAskSecrets(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{askOpenRouterTestKey, askNIMTestKey, askTestKey, "legacy-shared-key"} {
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("response leaked a credential %q", secret)
		}
	}
}

func TestAskFailoverPrimarySuccessDoesNotCallTheOther(t *testing.T) {
	for _, primary := range []string{askProviderOpenRouter, askProviderNIM} {
		t.Run(primary, func(t *testing.T) {
			var calls []seenAskCall
			success := func(w http.ResponseWriter, _ *http.Request, _ string) {
				writeCanonical(t, w, "what does p99 latency mean?")
			}
			openRouter := newRecordingAskServer(t, &calls, success)
			nim := newRecordingAskServer(t, &calls, success)
			setDualAskEnv(t, primary, openRouter.URL, nim.URL)
			app := newCatalogApp(t)
			app.askHTTP = askTestClient()
			app.askWait = noAskWait
			status, resp := postAsk(t, app, "what does p99 latency mean?")
			if status != http.StatusOK || resp.Mode != askModeModel || resp.FallbackUsed || resp.Provider != primary || resp.InterpretedAs != "what does p99 latency mean?" {
				t.Fatalf("status %d resp %#v", status, resp)
			}
			assertNoAskSecrets(t, mustResp(t, resp))
			orHost, nimHost := hostOf(t, openRouter.URL), hostOf(t, nim.URL)
			if primary == askProviderOpenRouter {
				if len(callsTo(calls, orHost)) == 0 || len(callsTo(calls, nimHost)) != 0 {
					t.Fatalf("calls %+v", calls)
				}
			} else if len(callsTo(calls, nimHost)) == 0 || len(callsTo(calls, orHost)) != 0 {
				t.Fatalf("calls %+v", calls)
			}
		})
	}
}

func TestAskFailoverBothDirections(t *testing.T) {
	type failCase struct {
		name string
		fail func(http.ResponseWriter, *http.Request)
	}
	cases := []failCase{
		{name: "timeout", fail: func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		{name: "rate limit", fail: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"slow ` + askOpenRouterTestKey + ` ` + askNIMTestKey + `"}}`))
		}},
		{name: "server", fail: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"down ` + askOpenRouterTestKey + `"}}`))
		}},
		{name: "auth", fail: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad ` + askOpenRouterTestKey + ` ` + askNIMTestKey + `"}}`))
		}},
		{name: "malformed", fail: func(w http.ResponseWriter, _ *http.Request) {
			writeCanonical(t, w, "average iops is 999999")
		}},
		{name: "unsupported model", fail: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"no such model"}}`))
		}},
	}
	for _, primary := range []string{askProviderOpenRouter, askProviderNIM} {
		for _, tc := range cases {
			t.Run(primary+" "+tc.name, func(t *testing.T) {
				var calls []seenAskCall
				fail := func(w http.ResponseWriter, r *http.Request, _ string) { tc.fail(w, r) }
				success := func(w http.ResponseWriter, _ *http.Request, _ string) {
					writeCanonical(t, w, "what does p99 latency mean?")
				}
				var openRouter, nim *httptest.Server
				if primary == askProviderOpenRouter {
					openRouter = newRecordingAskServer(t, &calls, fail)
					nim = newRecordingAskServer(t, &calls, success)
				} else {
					openRouter = newRecordingAskServer(t, &calls, success)
					nim = newRecordingAskServer(t, &calls, fail)
				}
				setDualAskEnv(t, primary, openRouter.URL, nim.URL)
				app := newCatalogApp(t)
				app.askHTTP = askTestClient()
				app.askWait = noAskWait
				app.askAttempt = 200 * time.Millisecond
				status, resp := postAsk(t, app, "what does p99 latency mean?")
				if status != http.StatusOK || resp.Mode != askModeModel || !resp.FallbackUsed || resp.FallbackFrom != primary {
					t.Fatalf("status %d resp %#v", status, resp)
				}
				want := askProviderNIM
				if primary == askProviderNIM {
					want = askProviderOpenRouter
				}
				if resp.Provider != want || resp.InterpretedAs != "what does p99 latency mean?" || strings.Contains(resp.Answer, "999999") {
					t.Fatalf("resp %#v", resp)
				}
				assertNoAskSecrets(t, mustResp(t, resp))
				if !strings.Contains(resp.Notice, askProviderTitle(want)) {
					t.Fatalf("notice %q", resp.Notice)
				}
				orHost, nimHost := hostOf(t, openRouter.URL), hostOf(t, nim.URL)
				primaryHost, otherHost := orHost, nimHost
				if primary == askProviderNIM {
					primaryHost, otherHost = nimHost, orHost
				}
				if len(callsTo(calls, otherHost)) == 0 {
					t.Fatalf("fallback was not called: %+v", calls)
				}
				if tc.name == "rate limit" || tc.name == "server" {
					if len(callsTo(calls, primaryHost)) != 2 {
						t.Fatalf("same-provider retry count = %d, want 1 retry then failover", len(callsTo(calls, primaryHost)))
					}
				}
			})
		}
	}
}

func TestAskFailoverNetworkErrorUsesTheOtherProvider(t *testing.T) {
	for _, primary := range []string{askProviderOpenRouter, askProviderNIM} {
		t.Run(primary, func(t *testing.T) {
			var calls []seenAskCall
			success := func(w http.ResponseWriter, _ *http.Request, _ string) {
				writeCanonical(t, w, "what does p99 latency mean?")
			}
			live := newRecordingAskServer(t, &calls, success)
			dead := closedAskURL(t)
			openRouterBase, nimBase := live.URL, dead
			if primary == askProviderOpenRouter {
				openRouterBase, nimBase = dead, live.URL
			}
			setDualAskEnv(t, primary, openRouterBase, nimBase)
			app := newCatalogApp(t)
			app.askHTTP = askTestClient()
			app.askWait = noAskWait
			app.askAttempt = 500 * time.Millisecond
			status, resp := postAsk(t, app, "what does p99 latency mean?")
			if status != http.StatusOK || !resp.FallbackUsed || resp.Mode != askModeModel || resp.FallbackFrom != primary {
				t.Fatalf("status %d resp %#v", status, resp)
			}
			assertNoAskSecrets(t, mustResp(t, resp))
			if len(calls) == 0 {
				t.Fatal("fallback provider was not called")
			}
		})
	}
}

func TestAskFailoverBothProvidersFailUsesOffline(t *testing.T) {
	var calls []seenAskCall
	fail := func(w http.ResponseWriter, _ *http.Request, _ string) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad ` + askOpenRouterTestKey + ` ` + askNIMTestKey + `"}}`))
	}
	openRouter := newRecordingAskServer(t, &calls, fail)
	nim := newRecordingAskServer(t, &calls, fail)
	setDualAskEnv(t, askProviderOpenRouter, openRouter.URL, nim.URL)
	app := newCatalogApp(t)
	app.askHTTP = askTestClient()
	app.askWait = noAskWait

	status, resp := postAsk(t, app, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeOffline || resp.FallbackUsed || resp.InterpretedAs != "" || !strings.Contains(resp.Answer, "99th percentile") {
		t.Fatalf("glossary status %d resp %#v", status, resp)
	}
	if !strings.Contains(resp.Notice, "OpenRouter") || !strings.Contains(resp.Notice, "NVIDIA NIM") || !strings.Contains(resp.Notice, "401") {
		t.Fatalf("notice %q", resp.Notice)
	}
	assertNoAskSecrets(t, mustResp(t, resp))

	status, resp = postAsk(t, app, "please do something completely unspecified")
	if status != http.StatusOK || resp.Mode != askModeOffline || resp.Mode == askModeModel {
		t.Fatalf("unknown status %d resp %#v", status, resp)
	}
	if strings.Contains(resp.Answer, "999999") || len(resp.Provenance) != 0 {
		t.Fatalf("invented a result %#v", resp)
	}
	if !strings.Contains(resp.Answer, "I can explain a metric") {
		t.Fatalf("answer %q", resp.Answer)
	}
	assertNoAskSecrets(t, mustResp(t, resp))
}

func TestAskFailoverKeysStayOnTheirOwnHost(t *testing.T) {
	var calls []seenAskCall
	fail := func(w http.ResponseWriter, _ *http.Request, _ string) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"no"}`)
	}
	success := func(w http.ResponseWriter, _ *http.Request, _ string) {
		writeCanonical(t, w, "what does p99 latency mean?")
	}
	openRouter := newRecordingAskServer(t, &calls, fail)
	nim := newRecordingAskServer(t, &calls, success)
	setDualAskEnv(t, askProviderOpenRouter, openRouter.URL, nim.URL)
	app := newCatalogApp(t)
	app.askHTTP = askTestClient()
	app.askWait = noAskWait
	if _, resp := postAsk(t, app, "what does p99 latency mean?"); !resp.FallbackUsed {
		t.Fatalf("expected failover %#v", resp)
	}
	orHost, nimHost := hostOf(t, openRouter.URL), hostOf(t, nim.URL)
	if len(callsTo(calls, orHost)) == 0 || len(callsTo(calls, nimHost)) == 0 {
		t.Fatalf("calls %+v", calls)
	}
	for _, call := range calls {
		if strings.Contains(call.body, askOpenRouterTestKey) || strings.Contains(call.body, askNIMTestKey) {
			t.Fatalf("key was written into the request body for %s", call.host)
		}
		switch call.host {
		case orHost:
			if call.auth != "Bearer "+askOpenRouterTestKey || call.title != "SPiTfire" {
				t.Fatalf("openrouter request auth %q title %q", call.auth, call.title)
			}
			if strings.Contains(call.auth, askNIMTestKey) {
				t.Fatal("nim key sent to openrouter")
			}
		case nimHost:
			if call.auth != "Bearer "+askNIMTestKey || call.title != "" {
				t.Fatalf("nim request auth %q title %q", call.auth, call.title)
			}
			if strings.Contains(call.auth, askOpenRouterTestKey) {
				t.Fatal("openrouter key sent to nim")
			}
		default:
			t.Fatalf("unexpected host %s", call.host)
		}
	}
}

func TestAskNoKeysStaysOfflineWithoutAProviderCall(t *testing.T) {
	clearAskEnv(t)
	app := newCatalogApp(t)
	app.askHTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("offline Ask called a provider")
		return nil, context.Canceled
	})}
	status, resp := postAsk(t, app, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeOffline || resp.Provider != "" || !strings.Contains(resp.Answer, "99th percentile") {
		t.Fatalf("status %d resp %#v", status, resp)
	}
	assertNoAskSecrets(t, mustResp(t, resp))
}

func TestAskLegacySingleProviderDoesNotFailOver(t *testing.T) {
	var calls []seenAskCall
	primary := newRecordingAskServer(t, &calls, func(w http.ResponseWriter, _ *http.Request, _ string) {
		writeCanonical(t, w, "what does p99 latency mean?")
	})
	other := newRecordingAskServer(t, &calls, func(http.ResponseWriter, *http.Request, string) {
		t.Fatal("legacy single-provider mode called a second host")
	})
	clearAskEnv(t)
	t.Setenv("SPITFIRE_ASK_PROVIDER", "openrouter")
	t.Setenv("SPITFIRE_ASK_API_KEY", askTestKey)
	t.Setenv("SPITFIRE_ASK_MODEL", "legacy-model")
	t.Setenv("SPITFIRE_ASK_BASE_URL", primary.URL)
	app := newCatalogApp(t)
	app.askHTTP = askTestClient()
	status, resp := postAsk(t, app, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeModel || resp.FallbackUsed || resp.Provider != askProviderOpenRouter {
		t.Fatalf("status %d resp %#v", status, resp)
	}
	if len(callsTo(calls, hostOf(t, primary.URL))) == 0 || len(callsTo(calls, hostOf(t, other.URL))) != 0 {
		t.Fatalf("calls %+v", calls)
	}
	assertNoAskSecrets(t, mustResp(t, resp))
}

func TestAskPlanKeyPrecedence(t *testing.T) {
	planFrom := func(values map[string]string) askPlan {
		return loadAskPlan(func(key string) string { return values[key] })
	}
	plan := planFrom(map[string]string{
		"SPITFIRE_ASK_PROVIDER": "openrouter",
		"SPITFIRE_ASK_API_KEY":  "legacy-shared-key",
		"SPITFIRE_ASK_MODEL":    "legacy-model",
		askEnvOpenRouterKey:     askOpenRouterTestKey,
		askEnvOpenRouterModel:   "or-model",
		askEnvNIMKey:            askNIMTestKey,
		askEnvNIMModel:          "nim-model",
		askEnvPrimary:           "nim",
	})
	if len(plan.Endpoints) != 2 || plan.Endpoints[0].Provider != askProviderNIM || plan.Endpoints[0].APIKey != askNIMTestKey {
		t.Fatalf("primary %#v", plan.Endpoints)
	}
	if plan.Endpoints[1].Provider != askProviderOpenRouter || plan.Endpoints[1].APIKey != askOpenRouterTestKey || plan.Endpoints[1].Model != "or-model" {
		t.Fatalf("fallback %#v", plan.Endpoints[1])
	}
	for _, endpoint := range plan.Endpoints {
		if endpoint.APIKey == "legacy-shared-key" {
			t.Fatal("legacy shared key was copied onto a provider that has its own key")
		}
	}

	legacy := planFrom(map[string]string{
		"SPITFIRE_ASK_PROVIDER": "nim",
		"SPITFIRE_ASK_API_KEY":  askNIMTestKey,
		"SPITFIRE_ASK_MODEL":    "nim-legacy",
	})
	if len(legacy.Endpoints) != 1 || legacy.Endpoints[0].Provider != askProviderNIM || legacy.Endpoints[0].BaseURL != askNIMURL {
		t.Fatalf("legacy %#v", legacy)
	}

	defaultPrimary := planFrom(map[string]string{
		askEnvOpenRouterKey:   askOpenRouterTestKey,
		askEnvOpenRouterModel: "or-model",
		askEnvNIMKey:          askNIMTestKey,
		askEnvNIMModel:        "nim-model",
	})
	if len(defaultPrimary.Endpoints) != 2 || defaultPrimary.Endpoints[0].Provider != askProviderOpenRouter {
		t.Fatalf("default primary %#v", defaultPrimary.Endpoints)
	}

	legacyPrimary := planFrom(map[string]string{
		"SPITFIRE_ASK_PROVIDER": "nim",
		"SPITFIRE_ASK_API_KEY":  "legacy-shared-key",
		"SPITFIRE_ASK_MODEL":    "legacy-nim-model",
		askEnvOpenRouterKey:     askOpenRouterTestKey,
		askEnvOpenRouterModel:   "or-model",
	})
	if len(legacyPrimary.Endpoints) != 2 || legacyPrimary.Endpoints[0].Provider != askProviderNIM || legacyPrimary.Endpoints[0].APIKey != "legacy-shared-key" {
		t.Fatalf("legacy provider should stay primary and keep its own key: %#v", legacyPrimary.Endpoints)
	}
	if legacyPrimary.Endpoints[1].APIKey != askOpenRouterTestKey {
		t.Fatal("openrouter received the legacy nim key")
	}
}

func TestAskPlanPartialConfigNoticeIsNotRepeated(t *testing.T) {
	plan := loadAskPlan(func(key string) string {
		switch key {
		case askEnvPrimary:
			return "openrouter"
		case askEnvOpenRouterModel:
			return "or-model"
		case askEnvNIMModel:
			return "nim-model"
		default:
			return ""
		}
	})
	if plan.Enabled {
		t.Fatal("models without keys should stay offline")
	}
	notice, _ := plan.publicStatus()["notice"].(string)
	if strings.Count(notice, "SPITFIRE_ASK_OPENROUTER_API_KEY") != 1 || strings.Count(notice, "SPITFIRE_ASK_NIM_API_KEY") != 1 {
		t.Fatalf("notice repeated or missing: %q", notice)
	}
}

func TestAskStatusShowsFailoverWithoutSecrets(t *testing.T) {
	clearAskEnv(t)
	t.Setenv(askEnvPrimary, "openrouter")
	t.Setenv(askEnvOpenRouterKey, askOpenRouterTestKey)
	t.Setenv(askEnvOpenRouterModel, "or-status-model")
	t.Setenv(askEnvNIMKey, askNIMTestKey)
	t.Setenv(askEnvNIMModel, "nim-status-model")
	app := newCatalogApp(t)
	req := httptest.NewRequest(http.MethodGet, "/api/ask", nil)
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	app.handleAskStatus(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "or-status-model") || !strings.Contains(body, "nim-status-model") || !strings.Contains(body, "openrouter.ai") || !strings.Contains(body, "integrate.api.nvidia.com") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	assertNoAskSecrets(t, body)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func closedAskURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return "http://" + addr
}
