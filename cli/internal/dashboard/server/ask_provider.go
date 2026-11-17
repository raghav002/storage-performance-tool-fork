package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	askProviderOpenRouter = "openrouter"
	askProviderNIM        = "nim"
	askProviderCompatible = "openai-compatible"
	askOpenRouterURL      = "https://openrouter.ai/api/v1"
	askNIMURL             = "https://integrate.api.nvidia.com/v1"
	askMaxResponseBytes   = 1 << 20
	askRateLimitWait      = 2 * time.Second
)

// Checked against the provider catalogs on 2026-11-05. Free models and trial endpoints change.
var askModelSuggestions = map[string][]string{
	askProviderOpenRouter: {
		"nvidia/nemotron-3-ultra-550b-a55b:free",
		"nvidia/nemotron-3.5-lightning:free",
		"google/gemma-4-31b-it:free",
		"openrouter/free",
	},
	askProviderNIM: {
		"nvidia/nemotron-3-ultra-550b-a55b",
		"nvidia/nemotron-3.5-lightning-30b-a3b",
		"nvidia/nemotron-3.5-bolt-e4b",
		"openai/gpt-oss-20b",
	},
}

type askConfig struct {
	Provider    string
	APIKey      string
	Model       string
	BaseURL     string
	Enabled     bool
	ConfigError string
}

type askProviderError struct {
	Kind   string
	Status int
	Detail string
	secret string
}

func (e *askProviderError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return e.Detail
	}
	return e.Kind
}

func (e *askProviderError) Public() string {
	switch e.Kind {
	case "unauthorized":
		return "The model API rejected the key (HTTP 401). Check SPITFIRE_ASK_API_KEY. The key is not shown."
	case "forbidden":
		return "The model API refused the key (HTTP 403). Check the provider and key. The key is not shown."
	case "rate_limit":
		return "The model API rate-limited this request (HTTP 429). Free tiers are often limited to a few dozen requests per minute. Wait and try again."
	case askErrTimeout:
		return "The model API did not answer before the dashboard timeout."
	case "server":
		return fmt.Sprintf("The model API returned a server error (HTTP %d).", e.Status)
	case askErrEmpty:
		return "The model API returned an empty response."
	case "truncated":
		return "The model API response was truncated before a complete tool call."
	case "not_found":
		return "The model endpoint was not found (HTTP 404). Check SPITFIRE_ASK_BASE_URL."
	case "config":
		return e.Detail
	default:
		return "The model API could not be used."
	}
}

func loadAskConfig(getenv func(string) string) askConfig {
	cfg := askConfig{
		Provider: strings.ToLower(strings.TrimSpace(getenv("SPITFIRE_ASK_PROVIDER"))),
		APIKey:   strings.TrimSpace(getenv("SPITFIRE_ASK_API_KEY")),
		Model:    strings.TrimSpace(getenv("SPITFIRE_ASK_MODEL")),
		BaseURL:  strings.TrimRight(strings.TrimSpace(getenv("SPITFIRE_ASK_BASE_URL")), "/"),
	}
	switch cfg.Provider {
	case "nvidia", "nvidia-nim":
		cfg.Provider = askProviderNIM
	}
	if cfg.APIKey == "" {
		return cfg
	}
	cfg.Enabled = true
	switch cfg.Provider {
	case askProviderOpenRouter:
		if cfg.BaseURL == "" {
			cfg.BaseURL = askOpenRouterURL
		}
	case askProviderNIM:
		if cfg.BaseURL == "" {
			cfg.BaseURL = askNIMURL
		}
	case askProviderCompatible:
		if cfg.BaseURL == "" {
			cfg.Enabled = false
			cfg.ConfigError = "Set SPITFIRE_ASK_BASE_URL to the OpenAI-compatible /v1 root."
		}
	case "":
		cfg.Enabled = false
		cfg.ConfigError = "Set SPITFIRE_ASK_PROVIDER to openrouter, nim, or openai-compatible."
	default:
		cfg.Enabled = false
		cfg.ConfigError = "SPITFIRE_ASK_PROVIDER must be openrouter, nim, or openai-compatible."
	}
	if cfg.Enabled && cfg.Model == "" {
		cfg.Enabled = false
		cfg.ConfigError = "Set SPITFIRE_ASK_MODEL. Recommended free models change; see the dashboard README."
	}
	if cfg.Enabled && !strings.HasPrefix(cfg.BaseURL, "https://") && !strings.HasPrefix(cfg.BaseURL, "http://") {
		cfg.Enabled = false
		cfg.ConfigError = "SPITFIRE_ASK_BASE_URL must start with http:// or https://."
	}
	return cfg
}

func redactSecret(text, secret string) string {
	if len(secret) < 8 || text == "" || !strings.Contains(text, secret) {
		return text
	}
	return strings.ReplaceAll(text, secret, "[redacted]")
}

type llmClient struct {
	httpClient *http.Client
	wait       func(context.Context, time.Duration) error
}

func (c *llmClient) client() *http.Client {
	if c != nil && c.httpClient != nil {
		return c.httpClient
	}
	return &http.Client{
		Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (c *llmClient) pause(ctx context.Context, d time.Duration) error {
	if c != nil && c.wait != nil {
		return c.wait(ctx, d)
	}
	if d > askRateLimitWait {
		d = askRateLimitWait
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type chatMessage struct {
	Role      string     `json:"role"`
	Content   string     `json:"content,omitempty"`
	ToolCalls []toolCall `json:"tool_calls,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

// interpret asks the model for one tool call. Native tools are tried first.
// A model that cannot call tools falls through to a JSON-only prompt.
func (c *llmClient) interpret(ctx context.Context, cfg askConfig, question, meta, prior string) ([]byte, error) {
	if prior != "" {
		return c.jsonTurn(ctx, cfg, question, meta, prior)
	}
	raw, err := c.toolsTurn(ctx, cfg, question, meta)
	if err == nil {
		return raw, nil
	}
	if !fallbackToJSON(err) {
		return nil, err
	}
	return c.jsonTurn(ctx, cfg, question, meta, "")
}

func fallbackToJSON(err error) bool {
	var pe *askProviderError
	if !errors.As(err, &pe) {
		return false
	}
	switch pe.Kind {
	case "tools_unsupported", "no_tool_call", "truncated", askErrEmpty:
		return true
	default:
		return false
	}
}

func (c *llmClient) toolsTurn(ctx context.Context, cfg askConfig, question, meta string) ([]byte, error) {
	payload := chatPayload(cfg, askMessages(question, meta, ""), askToolSchema(), "required", false)
	msg, err := c.complete(ctx, cfg, payload, true)
	if err != nil {
		return nil, err
	}
	return toolCallJSON(msg)
}

func (c *llmClient) jsonTurn(ctx context.Context, cfg askConfig, question, meta, prior string) ([]byte, error) {
	payload := chatPayload(cfg, askMessages(question, meta, prior), nil, "", true)
	msg, err := c.complete(ctx, cfg, payload, false)
	var pe *askProviderError
	if errors.As(err, &pe) && pe.Kind == "bad_response" && pe.Status == http.StatusBadRequest {
		payload = chatPayload(cfg, askMessages(question, meta, prior), nil, "", false)
		msg, err = c.complete(ctx, cfg, payload, false)
	}
	if err != nil {
		return nil, err
	}
	if raw := extractJSONObject(msg.Content); raw != nil {
		return raw, nil
	}
	return nil, &askProviderError{Kind: askErrEmpty, secret: cfg.APIKey, Detail: "The model API returned no JSON tool call."}
}

func askMessages(question, meta, prior string) []chatMessage {
	system := "You route one question about the SPiTfire storage performance dashboard to exactly one tool. Do not compute, estimate, or invent numbers or run ids. Use only run ids from the metadata. If the question lacks a metric, a run window, or two specific runs, call clarify. Measurements are computed by the server after this call."
	user := "Question:\n" + question + "\n\nMetadata:\n" + meta
	if prior != "" {
		user += "\n\nThe previous tool call was rejected: " + prior + "\nReturn one corrected JSON object and no measurements."
	}
	return []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}}
}

func chatPayload(cfg askConfig, messages []chatMessage, tools []map[string]any, toolChoice string, jsonMode bool) map[string]any {
	payload := map[string]any{
		"model": cfg.Model, "messages": messages, "temperature": 0, "max_tokens": 1024, "stream": false,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = toolChoice
	}
	if jsonMode {
		payload["response_format"] = map[string]string{"type": "json_object"}
		payload["messages"] = appendJSONRule(messages)
	}
	return payload
}

func appendJSONRule(messages []chatMessage) []chatMessage {
	out := append([]chatMessage(nil), messages...)
	rule := "Respond with one JSON object only, no markdown. Fields: tool, and only metric, stat, last_n, all, op, phase, run_ids, run_a, run_b, scope, missing as required by the tool. Tools: explain_metric, aggregate_metric, compare_runs, live_metric, list_warnings, catalog_summary, clarify. Do not include a measurement."
	out[len(out)-1].Content += "\n\n" + rule
	return out
}

func (c *llmClient) complete(ctx context.Context, cfg askConfig, payload map[string]any, tools bool) (chatMessage, error) {
	body, status, err := c.postRetry(ctx, cfg, payload)
	if err != nil {
		return chatMessage{}, err
	}
	msg, perr := decodeCompletion(body, status, cfg.APIKey, tools)
	return msg, perr
}

func (c *llmClient) postRetry(ctx context.Context, cfg askConfig, payload map[string]any) ([]byte, int, error) {
	body, status, err := c.post(ctx, cfg, payload)
	if err != nil {
		return nil, 0, err
	}
	if status == http.StatusTooManyRequests || status >= 500 {
		delay := askRateLimitWait
		if status != http.StatusTooManyRequests {
			delay = 200 * time.Millisecond
		}
		if waitErr := c.pause(ctx, delay); waitErr != nil {
			return nil, status, &askProviderError{Kind: askErrTimeout, Status: status, secret: cfg.APIKey}
		}
		body, status, err = c.post(ctx, cfg, payload)
	}
	return body, status, err
}

func (c *llmClient) post(ctx context.Context, cfg askConfig, payload map[string]any) ([]byte, int, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	if cfg.Provider == askProviderOpenRouter {
		req.Header.Set("X-OpenRouter-Title", "SPiTfire")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		kind := "transport"
		if isAskTimeout(err) {
			kind = askErrTimeout
		}
		return nil, 0, &askProviderError{Kind: kind, secret: cfg.APIKey, Detail: redactSecret(err.Error(), cfg.APIKey)}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, askMaxResponseBytes+1))
	if err != nil {
		return nil, resp.StatusCode, &askProviderError{Kind: "transport", Status: resp.StatusCode, secret: cfg.APIKey, Detail: redactSecret(err.Error(), cfg.APIKey)}
	}
	if len(body) > askMaxResponseBytes {
		return nil, resp.StatusCode, &askProviderError{Kind: "truncated", Status: resp.StatusCode, secret: cfg.APIKey}
	}
	return body, resp.StatusCode, nil
}

func decodeCompletion(body []byte, status int, secret string, tools bool) (chatMessage, error) {
	if status != http.StatusOK {
		return chatMessage{}, statusError(status, body, secret, tools)
	}
	var parsed struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   json.RawMessage `json:"content"`
				ToolCalls []toolCall      `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Choices) == 0 {
		return chatMessage{}, &askProviderError{Kind: askErrEmpty, Status: status, secret: secret}
	}
	choice := parsed.Choices[0]
	msg := chatMessage{Content: contentText(choice.Message.Content), ToolCalls: choice.Message.ToolCalls}
	if choice.FinishReason == "length" && len(msg.ToolCalls) == 0 && extractJSONObject(msg.Content) == nil {
		return chatMessage{}, &askProviderError{Kind: "truncated", Status: status, secret: secret}
	}
	if strings.TrimSpace(msg.Content) == "" && len(msg.ToolCalls) == 0 {
		return chatMessage{}, &askProviderError{Kind: askErrEmpty, Status: status, secret: secret}
	}
	return msg, nil
}

func contentText(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text
		}
	}
	if raw[0] == '[' {
		var parts []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &parts) == nil {
			var b strings.Builder
			for _, part := range parts {
				b.WriteString(part.Text)
			}
			return b.String()
		}
	}
	return ""
}

func statusError(status int, body []byte, secret string, tools bool) error {
	text := redactSecret(string(body), secret)
	switch status {
	case http.StatusUnauthorized:
		return &askProviderError{Kind: "unauthorized", Status: status, secret: secret}
	case http.StatusForbidden:
		return &askProviderError{Kind: "forbidden", Status: status, secret: secret}
	case http.StatusTooManyRequests:
		return &askProviderError{Kind: "rate_limit", Status: status, secret: secret}
	case http.StatusNotFound:
		return &askProviderError{Kind: "not_found", Status: status, secret: secret}
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if tools && (strings.Contains(strings.ToLower(text), "tool") || status == http.StatusUnprocessableEntity) {
			return &askProviderError{Kind: "tools_unsupported", Status: status, secret: secret}
		}
		return &askProviderError{Kind: "bad_response", Status: status, secret: secret}
	default:
		if status >= 500 {
			return &askProviderError{Kind: "server", Status: status, secret: secret}
		}
		return &askProviderError{Kind: "bad_response", Status: status, secret: secret}
	}
}

func toolCallJSON(msg chatMessage) ([]byte, error) {
	if len(msg.ToolCalls) != 1 {
		if raw := extractJSONObject(msg.Content); raw != nil {
			return raw, nil
		}
		return nil, &askProviderError{Kind: "no_tool_call"}
	}
	call := msg.ToolCalls[0]
	args := bytes.TrimSpace(call.Function.Arguments)
	if len(args) == 0 {
		return nil, &askProviderError{Kind: "no_tool_call"}
	}
	if args[0] == '"' {
		var encoded string
		if err := json.Unmarshal(args, &encoded); err != nil {
			return nil, &askProviderError{Kind: "no_tool_call"}
		}
		args = []byte(encoded)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return nil, &askProviderError{Kind: "no_tool_call"}
	}
	if _, ok := fields["tool"]; !ok && call.Function.Name != "" {
		name, err := json.Marshal(call.Function.Name)
		if err != nil {
			return nil, err
		}
		fields["tool"] = name
	}
	return json.Marshal(fields)
}

func extractJSONObject(content string) []byte {
	s := strings.TrimSpace(content)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```json")
		s = strings.TrimPrefix(s, "```")
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return nil
	}
	raw := []byte(s[start : end+1])
	var probe map[string]any
	if json.Unmarshal(raw, &probe) != nil {
		return nil
	}
	return raw
}

func isAskTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
