package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	askBudget       = 11 * time.Second
	askMaxQuestion  = 2000
	askMetaRunLimit = 20
)

type askLiveSnap struct {
	Active  bool
	RunID   string
	Phase   string
	Status  string
	Metrics map[string]any
}

type askRequest struct {
	Question string   `json:"question"`
	History  []string `json:"history,omitempty"`
}

const msgAskOff = "Ask is off. Start the dashboard with --ask or DASHBOARD_ASK=1 to turn it on."

// ExperimentOptIn reports whether the operator turned an experimental
// dashboard feature on. An explicit flag wins over the environment variable.
// Accepted environment values are 1, true, yes, and on; anything else is off.
func ExperimentOptIn(flagSet, flagValue bool, env string) bool {
	if flagSet {
		return flagValue
	}
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (a *app) handleAskStatus(w http.ResponseWriter, r *http.Request) {
	if !a.loopbackHost(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{keyError: msgLoopbackOnly})
		return
	}
	if a.askOff {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "notice": msgAskOff})
		return
	}
	status := a.currentAskPlan().publicStatus()
	status["enabled"] = true
	writeJSON(w, http.StatusOK, status)
}

func askEndpointHost(cfg askConfig) string {
	if cfg.BaseURL == "" || (cfg.APIKey != "" && strings.Contains(cfg.BaseURL, cfg.APIKey)) {
		return ""
	}
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return ""
	}
	return parsed.Host
}

func (a *app) handleAsk(w http.ResponseWriter, r *http.Request) {
	if !a.loopbackHost(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{keyError: msgLoopbackOnly})
		return
	}
	if a.askOff {
		writeJSON(w, http.StatusForbidden, map[string]any{keyError: msgAskOff})
		return
	}
	if !isJSONRequest(r) {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{keyError: "Send a JSON question."})
		return
	}
	var req askRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{keyError: "Send a JSON object with a question."})
		return
	}
	question := strings.TrimSpace(req.Question)
	if question == "" || len(question) > askMaxQuestion {
		writeJSON(w, http.StatusBadRequest, map[string]any{keyError: "Ask a question of 1 to 2000 characters."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askBudget)
	defer cancel()
	resp, status := a.answerQuestion(ctx, question, boundAskHistory(req.History))
	writeJSON(w, status, resp)
}

func (a *app) answerQuestion(ctx context.Context, question string, history []string) (askResponse, int) {
	runs, _ := a.scanCatalog()
	plan := a.currentAskPlan()
	question = expandFollowUp(question, history)
	if combined, ok := compoundAsk(a, question, runs); ok {
		combined.Mode = askModeOffline
		if !plan.Enabled || len(plan.Endpoints) == 0 {
			combined.Notice = plan.ConfigError
			if combined.Notice == "" {
				combined.Notice = plan.Notice
			}
		}
		return combined, http.StatusOK
	}
	original := resolveAskIntent(matchAskQuestion(question), runs)
	if !plan.Enabled || len(plan.Endpoints) == 0 {
		resp := a.validatedExecute(original, runs)
		resp.Mode = askModeOffline
		resp.Notice = plan.ConfigError
		if resp.Notice == "" {
			resp.Notice = plan.Notice
		}
		return resp, http.StatusOK
	}
	if len(plan.Endpoints) == 1 {
		return a.answerWithOne(ctx, plan.Endpoints[0].asConfig(), original, runs, question, history)
	}
	return a.answerWithFailover(ctx, plan, original, runs, question, history)
}

// answerWithOne is the legacy single-provider path. Its HTTP statuses and
// notices stay as they were before failover existed.
func (a *app) answerWithOne(ctx context.Context, cfg askConfig, original askIntent, runs []catalogRun, question string, history []string) (askResponse, int) {
	client := &llmClient{httpClient: a.askHTTP, wait: a.askWait}
	canonical, err := client.rewrite(ctx, cfg, question, history, a.askMetadata(runs))
	chosen := original
	interpreted := ""
	if err == nil {
		if vErr := validateCanonical(canonical, runs); vErr == nil {
			chosen = resolveAskIntent(matchAskQuestion(canonical), runs)
			if dropsAskedPhase(question, chosen) {
				chosen = original
				canonical = question
			}
			interpreted = canonical
		} else {
			err = vErr
		}
	}
	if interpreted == "" && err != nil && !offlineUseful(original) {
		msg := askPublicError(err)
		return askResponse{OK: false, Mode: askModeError, Error: msg, Answer: msg, Provider: cfg.Provider, Model: cfg.Model, Provenance: []askPoint{}}, askHTTPStatus(err)
	}
	resp := a.validatedExecute(chosen, runs)
	resp.Provider = cfg.Provider
	resp.Model = cfg.Model
	if interpreted != "" {
		resp.Mode = askModeModel
		resp.InterpretedAs = interpreted
		return resp, http.StatusOK
	}
	resp.Mode = askModeOffline
	if err != nil {
		var pe *askProviderError
		if errors.As(err, &pe) {
			resp.Notice = pe.Public()
		} else {
			resp.Notice = "The model rewrite was not a usable question, so the original wording was used."
		}
	}
	return resp, http.StatusOK
}

func offlineUseful(intent askIntent) bool {
	return intent.Tool != askToolClarify || intent.Missing != "unknown"
}

func askPublicError(err error) string {
	var pe *askProviderError
	if errors.As(err, &pe) {
		return pe.Public()
	}
	return "The model did not return a valid tool call. No model text was used."
}

func askHTTPStatus(err error) int {
	var pe *askProviderError
	if !errors.As(err, &pe) {
		return http.StatusBadGateway
	}
	switch pe.Kind {
	case "unauthorized":
		return http.StatusUnauthorized
	case "forbidden":
		return http.StatusForbidden
	case "rate_limit":
		return http.StatusTooManyRequests
	case askErrTimeout:
		return http.StatusGatewayTimeout
	default:
		return http.StatusBadGateway
	}
}

func (a *app) validatedExecute(intent askIntent, runs []catalogRun) askResponse {
	if intent.Tool == askToolClarify {
		return clarifyIntent(intent)
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return clarifyAsk(askMissingUnknown)
	}
	checked, err := validateAskIntent(raw, runs)
	if err != nil {
		return clarifyAsk(askMissingUnknown)
	}
	return executeAsk(a, checked, runs)
}

func (a *app) askMetadata(runs []catalogRun) string {
	limit := askMetaRunLimit
	if len(runs) < limit {
		limit = len(runs)
	}
	listed := make([]map[string]any, 0, limit)
	for _, run := range runs[:limit] {
		phases := make([]string, 0, len(run.Phases))
		for _, phase := range run.Phases {
			phases = append(phases, phase.Key)
		}
		listed = append(listed, map[string]any{
			"id": run.ID, "label": run.Label, "name": run.Name, "started_at": run.StartedAt, "status": run.Status, "phases": phases,
		})
	}
	a.mu.Lock()
	live := map[string]any{"active": false}
	if a.attachedHost != "" || (a.activeJob != nil && str(a.activeJob[keyStatus]) == jobRunning) {
		runID, phase, status := "", "", jobRunning
		if a.activeJob != nil {
			runID = str(a.activeJob[keyRunID])
			phase = str(a.activeJob[keyPhase])
			status = str(a.activeJob[keyStatus])
		}
		if runID == "" {
			runID = a.attachedRunID
		}
		live = map[string]any{"active": true, "run_id": runID, "phase": phase, "status": status}
	}
	a.mu.Unlock()
	payload := map[string]any{
		"catalog_run_count": len(runs),
		"listed_runs":       limit,
		"note":              "Run ids only. No measurements are included. Older runs are omitted from this list; use last_n or all for a window, or ask the user for an id.",
		"runs":              listed,
		"live":              live,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(body)
}

func (a *app) liveSnapshot() (askLiveSnap, error) {
	if a == nil {
		return askLiveSnap{}, nil
	}
	a.mu.Lock()
	attached := a.attachedHost != ""
	running := a.activeJob != nil && str(a.activeJob[keyStatus]) == jobRunning
	a.mu.Unlock()
	if !attached && !running && !a.lockBusy() {
		return askLiveSnap{}, nil
	}
	var state map[string]any
	var err error
	if attached {
		state, err = a.attachedState()
	} else {
		state, err = a.currentState()
	}
	if err != nil {
		return askLiveSnap{}, err
	}
	job := mapValue(state[keyJob])
	metrics, _ := state["metrics"].(map[string]any)
	return askLiveSnap{
		Active:  strings.EqualFold(str(job[keyStatus]), jobRunning),
		RunID:   str(job[keyRunID]),
		Phase:   str(job[keyPhase]),
		Status:  str(job[keyStatus]),
		Metrics: metrics,
	}, nil
}
