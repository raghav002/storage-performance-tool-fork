package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAskEnvFileLoadsOwnerOnlyFile(t *testing.T) {
	clearAskEnv(t)
	path := filepath.Join(t.TempDir(), "ask.env")
	body := strings.Join([]string{
		"SPITFIRE_ASK_PRIMARY=nim",
		askEnvOpenRouterKey + "=" + askOpenRouterTestKey,
		askEnvOpenRouterModel + "=or-file-model",
		askEnvNIMKey + "=" + askNIMTestKey,
		askEnvNIMModel + "=nim-file-model",
		"UNRELATED_SECRET=should-not-be-loaded",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(askEnvFile, path)
	app := newCatalogApp(t)
	plan := app.currentAskPlan()
	if !plan.Enabled || len(plan.Endpoints) != 2 || plan.Endpoints[0].Provider != askProviderNIM || plan.Endpoints[0].APIKey != askNIMTestKey || plan.Endpoints[0].Model != "nim-file-model" {
		t.Fatalf("plan %#v notice %s", plan.Endpoints, plan.Notice)
	}
	if plan.Endpoints[1].APIKey != askOpenRouterTestKey {
		t.Fatal("openrouter key was not read from the file")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/ask", nil)
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	app.handleAskStatus(rec, req)
	text := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(text, "nim-file-model") || !strings.Contains(text, `"primary":"nim"`) {
		t.Fatalf("%d %s", rec.Code, text)
	}
	assertNoAskSecrets(t, text)
	if strings.Contains(text, "UNRELATED_SECRET") || strings.Contains(text, "should-not-be-loaded") {
		t.Fatalf("unrelated file value leaked: %s", text)
	}
}

func TestAskEnvFileRejectsLoosePermissionsAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	loose := filepath.Join(dir, "loose.env")
	const looseKey = "sk-or-LOOSE-SECRET"
	if err := os.WriteFile(loose, []byte(askEnvOpenRouterKey+"="+looseKey+"\n"+askEnvOpenRouterModel+"=loose-model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clearAskEnv(t)
	t.Setenv(askEnvFile, loose)
	app := newCatalogApp(t)
	plan := app.currentAskPlan()
	if plan.Enabled || !strings.Contains(plan.ConfigError+plan.Notice, "0600") {
		t.Fatalf("loose file was used: %#v", plan)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/ask", nil)
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	app.handleAskStatus(rec, req)
	if strings.Contains(rec.Body.String(), looseKey) || strings.Contains(rec.Body.String(), "loose-model") {
		t.Fatalf("loose file contents were exposed: %s", rec.Body.String())
	}

	tight := filepath.Join(dir, "tight.env")
	if err := os.WriteFile(tight, []byte(askEnvOpenRouterKey+"="+askOpenRouterTestKey+"\n"+askEnvOpenRouterModel+"=from-target\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.env")
	if err := os.Symlink(tight, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv(askEnvFile, link)
	plan = app.currentAskPlan()
	if plan.Enabled || !strings.Contains(plan.ConfigError+plan.Notice, "symlink") {
		t.Fatalf("symlink was followed: %#v notice %s err %s", plan.Endpoints, plan.Notice, plan.ConfigError)
	}
}

func TestAskEnvFileProcessEnvironmentWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ask.env")
	body := strings.Join([]string{
		"SPITFIRE_ASK_PRIMARY=openrouter",
		askEnvOpenRouterKey + "=sk-or-FILE-SECRET",
		askEnvOpenRouterModel + "=file-model",
		askEnvNIMKey + "=" + askNIMTestKey,
		askEnvNIMModel + "=nim-file-model",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	clearAskEnv(t)
	t.Setenv(askEnvFile, path)
	t.Setenv(askEnvOpenRouterKey, askOpenRouterTestKey)
	t.Setenv(askEnvOpenRouterModel, "os-model")
	var calls []seenAskCall
	openRouter := newRecordingAskServer(t, &calls, func(w http.ResponseWriter, _ *http.Request, _ string) {
		writeCanonical(t, w, "what does p99 latency mean?")
	})
	t.Setenv(askEnvOpenRouterBase, openRouter.URL)
	app := newCatalogApp(t)
	app.askHTTP = askTestClient()
	app.askWait = noAskWait
	status, resp := postAsk(t, app, "what does p99 latency mean?")
	if status != http.StatusOK || resp.Mode != askModeModel || resp.Provider != askProviderOpenRouter || resp.Model != "os-model" {
		t.Fatalf("status %d resp %#v", status, resp)
	}
	if len(calls) == 0 || calls[0].auth != "Bearer "+askOpenRouterTestKey {
		t.Fatalf("auth used the file key: %+v", calls)
	}
	for _, call := range calls {
		if strings.Contains(call.auth, "sk-or-FILE-SECRET") || strings.Contains(call.body, "sk-or-FILE-SECRET") {
			t.Fatal("file key was sent even though the environment key was set")
		}
	}
	assertNoAskSecrets(t, mustResp(t, resp))
	if strings.Contains(mustResp(t, resp), "sk-or-FILE-SECRET") {
		t.Fatal("file key leaked into the response")
	}
}
