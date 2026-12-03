package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const askRewriteRule = `Rewrite the user question into one canonical question.
Return JSON {"canonical":"..."} only.
Do not include measurements, estimates, or results.
You may keep filters the user stated: last N where N is 1 to 50, since or until YYYY-MM-DD, a thread count, an object size such as 1MiB, and run labels from the id list.
If a follow-up omits the metric, copy it from the previous user question.
Do not invent a metric or a window.
Canonical shapes include: what does p99 latency mean; average write iops across the last 5 runs; median write iops across all runs; stddev of read bandwidth across the last 5 runs; highest 3 runs by write iops in the last 5; trend of write iops over the last 5 runs; compare base and slow throughput; current read bandwidth; is the current write iops above the last 5 runs; details of the base run; write iops per thread for the base run; read write split of bandwidth for the base run; convert write bandwidth of the base run to mb/s; which runs had warnings; biggest write iops regression versus the base run; thread scaling efficiency of write iops; p99 to p50 tail ratio for the base run.`

var reAskNumber = regexp.MustCompile(`\d+(?:\.\d+)?`)

func (c *llmClient) rewrite(ctx context.Context, cfg askConfig, question string, history []string, meta string) (string, error) {
	user := "Previous questions:\n"
	if len(history) == 0 {
		user += "(none)\n"
	}
	for _, turn := range history {
		user += "- " + turn + "\n"
	}
	user += "\nQuestion:\n" + question + "\n\nRun ids and labels, no measurements:\n" + meta
	payload := chatPayload(cfg, []chatMessage{
		{Role: "system", Content: askRewriteRule},
		{Role: "user", Content: user},
	}, nil, "", true)
	msg, err := c.complete(ctx, cfg, payload, false)
	var pe *askProviderError
	if errors.As(err, &pe) && pe.Kind == "bad_response" && pe.Status == 400 {
		payload = chatPayload(cfg, []chatMessage{
			{Role: "system", Content: askRewriteRule},
			{Role: "user", Content: user},
		}, nil, "", false)
		msg, err = c.complete(ctx, cfg, payload, false)
	}
	if err != nil {
		return "", err
	}
	raw := extractJSONObject(msg.Content)
	if raw == nil {
		return "", &askProviderError{Kind: askErrEmpty, secret: cfg.APIKey}
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var body struct {
		Canonical string `json:"canonical"`
	}
	if err := dec.Decode(&body); err != nil {
		return "", fmt.Errorf("rewrite was not a canonical question: %w", err)
	}
	return strings.TrimSpace(body.Canonical), nil
}

func validateCanonical(text string, runs []catalogRun) error {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 400 {
		return errors.New("rewrite was empty or too long")
	}
	if rewriteHasForbiddenNumber(text) {
		return errors.New("rewrite included a measurement")
	}
	intent := resolveAskIntent(matchAskQuestion(text), runs)
	if intent.Tool == askToolClarify && intent.Missing == askMissingUnknown {
		return errors.New("rewrite did not match a known question")
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	if intent.Tool != askToolClarify {
		if _, err := validateAskIntent(raw, runs); err != nil {
			return err
		}
	}
	return nil
}

func rewriteHasForbiddenNumber(text string) bool {
	stripped := regexpAskDate.ReplaceAllString(text, " ")
	stripped = reAskSize.ReplaceAllString(stripped, " ")
	stripped = strings.NewReplacer("p99", " ", "p90", " ", "p50", " ").Replace(stripped)
	for _, match := range reAskNumber.FindAllString(stripped, -1) {
		if strings.Contains(match, ".") {
			return true
		}
		n := 0
		for _, r := range match {
			n = n*10 + int(r-'0')
		}
		if n < 1 || n > 64 {
			return true
		}
	}
	return false
}

func boundAskHistory(history []string) []string {
	const maxTurns = 4
	const maxLen = 240
	if len(history) > maxTurns {
		history = history[len(history)-maxTurns:]
	}
	out := make([]string, 0, len(history))
	for _, turn := range history {
		turn = strings.TrimSpace(turn)
		if turn == "" {
			continue
		}
		if len(turn) > maxLen {
			turn = turn[:maxLen]
		}
		out = append(out, turn)
	}
	return out
}
