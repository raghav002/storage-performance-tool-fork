package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// askDefaultAttempt is the most time one provider gets when another provider
// is configured. The handler's askBudget still caps the whole question.
const askDefaultAttempt = 5 * time.Second

func (a *app) answerWithFailover(ctx context.Context, plan askPlan, original askIntent, runs []catalogRun, question string, history []string) (askResponse, int) {
	client := &llmClient{httpClient: a.askHTTP, wait: a.askWait}
	meta := a.askMetadata(runs)
	reasons := make([]string, 0, len(plan.Endpoints))
	for i, endpoint := range plan.Endpoints {
		if ctx.Err() != nil {
			break
		}
		attempt, cancel := a.attemptContext(ctx, len(plan.Endpoints), i)
		canonical, err := client.rewrite(attempt, endpoint.asConfig(), question, history, meta)
		cancel()
		if err == nil {
			if invalid := validateCanonical(canonical, runs); invalid != nil {
				err = invalid
			} else {
				chosen := resolveAskIntent(matchAskQuestion(canonical), runs)
				if dropsAskedPhase(question, chosen) {
					chosen = original
					canonical = question
				}
				resp := a.validatedExecute(chosen, runs)
				resp.Provider = endpoint.Provider
				resp.Model = endpoint.Model
				resp.Mode = askModeModel
				resp.InterpretedAs = canonical
				if i > 0 {
					resp.FallbackUsed = true
					resp.FallbackFrom = plan.Endpoints[0].Provider
					resp.Notice = failoverSuccessNotice(reasons, endpoint.Provider)
				}
				return resp, http.StatusOK
			}
		}
		reasons = append(reasons, providerFailureReason(endpoint.Provider, err))
		if !shouldFailover(err) {
			break
		}
	}
	resp := a.validatedExecute(original, runs)
	resp.Mode = askModeOffline
	resp.Provider = ""
	resp.Model = ""
	resp.Notice = bothProvidersFailedNotice(reasons)
	return resp, http.StatusOK
}

func (a *app) attemptContext(parent context.Context, count, index int) (context.Context, context.CancelFunc) {
	if count < 2 {
		return context.WithCancel(parent)
	}
	budget := a.askAttempt
	if budget <= 0 {
		budget = askDefaultAttempt
	}
	if deadline, ok := parent.Deadline(); ok {
		remain := time.Until(deadline)
		slots := count - index
		if slots < 1 {
			slots = 1
		}
		share := remain / time.Duration(slots)
		if share < budget {
			budget = share
		}
	}
	if budget < 50*time.Millisecond {
		budget = 50 * time.Millisecond
	}
	return context.WithTimeout(parent, budget)
}

// shouldFailover reports whether a different provider may be tried once.
// Validation failures and provider faults qualify. A canceled caller does not.
func shouldFailover(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var providerErr *askProviderError
	if !errors.As(err, &providerErr) {
		return true
	}
	return providerErr.Kind != "config"
}

func providerFailureReason(provider string, err error) string {
	title := askProviderTitle(provider)
	var providerErr *askProviderError
	if errors.As(err, &providerErr) {
		return title + ": " + failoverPublic(providerErr)
	}
	return title + ": the interpretation was discarded because it was not a usable question"
}

func failoverPublic(err *askProviderError) string {
	if err == nil {
		return "the provider did not answer"
	}
	switch err.Kind {
	case "unauthorized", "forbidden":
		return "the provider rejected the key (HTTP " + strconv.Itoa(err.Status) + "). The key is not shown"
	case "rate_limit":
		return "the provider rate-limited the request (HTTP 429)"
	case "server":
		return "the provider returned HTTP " + strconv.Itoa(err.Status)
	case askErrTimeout:
		return "the provider timed out"
	case "transport":
		return "the provider could not be reached"
	case "not_found":
		return "the model or endpoint was not found (HTTP 404)"
	case askErrEmpty, "truncated", "no_tool_call", "tools_unsupported", "bad_response":
		return "the provider did not return a usable interpretation"
	default:
		return "the provider did not return a usable interpretation"
	}
}

func failoverSuccessNotice(reasons []string, used string) string {
	why := "the primary provider did not answer"
	if len(reasons) > 0 && reasons[0] != "" {
		why = reasons[0]
	}
	return why + ". " + askProviderTitle(used) + " interpreted the question instead. Every number was computed on the server, not by the model."
}

func bothProvidersFailedNotice(reasons []string) string {
	detail := "neither provider answered"
	if len(reasons) > 0 {
		detail = strings.Join(reasons, "; ")
	}
	return "Neither configured provider could interpret the question (" + detail + "). Showing the offline result. No model text was used. Missing measurements stay missing."
}
