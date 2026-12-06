package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthorizationCredentialsAbsentFromLogAndArtifactResponses(t *testing.T) {
	for _, header := range []string{
		"Authorization: Bearer CANARY_BEARER",
		"Proxy-Authorization: Basic CANARY_BASIC",
		"Authorization: AWS4-HMAC-SHA256 Credential=CANARY_KEY, SignedHeaders=host, Signature=CANARY_SIGNATURE",
	} {
		t.Run(strings.Fields(header)[1], func(t *testing.T) {
			a := newCatalogApp(t)
			run, ok := a.findCatalogRun(fixtureDashboard)
			if !ok {
				t.Fatal("missing catalog fixture")
			}
			const name = "authorization.messages.log"
			text := "2026-12-04T12:00:00Z | WARN | request | " + header + "\nordinary diagnostic remains\n"
			path := filepath.Join(run.dir, name)
			if err := os.WriteFile(path, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(a.stateDir, fixtureDashboardRunID+".log"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			for _, endpoint := range []struct {
				name, target string
				handler      http.HandlerFunc
			}{
				{"console", "/api/runs/" + fixtureDashboardRunID + "/log", a.handleRunLog},
				{"results", "/api/runs/" + fixtureDashboardRunID + "/log?source=results", a.handleRunLog},
				{"catalog", "/api/catalog/log?id=" + fixtureDashboard, a.handleCatalogLog},
				{"download", "/api/catalog/artifact?id=" + fixtureDashboard + "&file=" + name, a.handleCatalogArtifact},
			} {
				t.Run(endpoint.name, func(t *testing.T) {
					req := httptest.NewRequest(http.MethodGet, endpoint.target, nil)
					req.Host = "127.0.0.1:8000"
					req.SetPathValue("runID", fixtureDashboardRunID)
					rec := httptest.NewRecorder()
					endpoint.handler(rec, req)
					body := rec.Body.String()
					if rec.Code != http.StatusOK {
						t.Fatalf("status=%d: %s", rec.Code, body)
					}
					if strings.Contains(body, "CANARY_") || !strings.Contains(body, "[redacted]") {
						t.Fatalf("authorization was not fully redacted: %s", body)
					}
					if !strings.Contains(body, "ordinary diagnostic remains") {
						t.Fatalf("ordinary diagnostic disappeared: %s", body)
					}
					if endpoint.name == "download" && !strings.Contains(rec.Header().Get("Content-Disposition"), name) {
						t.Fatal("missing artifact download disposition")
					}
				})
			}
			// Scrubbing is a response operation; do not rewrite the user's artifacts.
			original, err := os.ReadFile(path)
			if err != nil || string(original) != text {
				t.Fatalf("source log changed: %q, %v", original, err)
			}
		})
	}
}
