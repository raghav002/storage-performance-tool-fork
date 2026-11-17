package server

import (
	"os"
	"strings"
)

// Independent Ask settings. Legacy SPITFIRE_ASK_PROVIDER / API_KEY / MODEL /
// BASE_URL still select a single provider when none of these are set.
const (
	askEnvPrimary         = "SPITFIRE_ASK_PRIMARY"
	askEnvOpenRouterKey   = "SPITFIRE_ASK_OPENROUTER_API_KEY"
	askEnvOpenRouterModel = "SPITFIRE_ASK_OPENROUTER_MODEL"
	askEnvOpenRouterBase  = "SPITFIRE_ASK_OPENROUTER_BASE_URL"
	askEnvNIMKey          = "SPITFIRE_ASK_NIM_API_KEY"
	askEnvNIMModel        = "SPITFIRE_ASK_NIM_MODEL"
	askEnvNIMBase         = "SPITFIRE_ASK_NIM_BASE_URL"
	askEnvFile            = "SPITFIRE_ASK_ENV_FILE"
)

// askEndpoint is one configured model endpoint. The key is never serialized.
type askEndpoint struct {
	Provider string
	APIKey   string
	Model    string
	BaseURL  string
}

func (e askEndpoint) asConfig() askConfig {
	return askConfig{
		Provider: e.Provider,
		APIKey:   e.APIKey,
		Model:    e.Model,
		BaseURL:  e.BaseURL,
		Enabled:  e.APIKey != "" && e.Model != "" && e.BaseURL != "",
	}
}

// askPlan is the ordered list of providers for one question. Endpoints[0] is
// primary. A second entry is the only automatic failover.
type askPlan struct {
	Endpoints   []askEndpoint
	Notice      string
	ConfigError string
	Enabled     bool
}

func (a *app) currentAskPlan() askPlan {
	getenv := os.Getenv
	path := strings.TrimSpace(os.Getenv(askEnvFile))
	if path == "" {
		return loadAskPlan(getenv)
	}
	overlay, err := readAskEnvFile(path)
	if err != nil {
		plan := loadAskPlan(getenv)
		plan.Notice = joinAskNotice(plan.Notice, err.Error())
		if !plan.Enabled && plan.ConfigError == "" {
			plan.ConfigError = err.Error()
		}
		return plan
	}
	return loadAskPlan(func(key string) string {
		if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
			return value
		}
		if value := strings.TrimSpace(overlay[key]); value != "" {
			return value
		}
		return ""
	})
}

func loadAskPlan(getenv func(string) string) askPlan {
	if !independentAskConfigured(getenv) {
		return legacyAskPlan(getenv)
	}
	return dualAskPlan(getenv)
}

func legacyAskPlan(getenv func(string) string) askPlan {
	cfg := loadAskConfig(getenv)
	plan := askPlan{ConfigError: cfg.ConfigError, Enabled: cfg.Enabled}
	if cfg.Enabled {
		plan.Endpoints = []askEndpoint{{
			Provider: cfg.Provider,
			APIKey:   cfg.APIKey,
			Model:    cfg.Model,
			BaseURL:  cfg.BaseURL,
		}}
	}
	return plan
}

func independentAskConfigured(getenv func(string) string) bool {
	for _, key := range []string{
		askEnvPrimary,
		askEnvOpenRouterKey, askEnvOpenRouterModel, askEnvOpenRouterBase,
		askEnvNIMKey, askEnvNIMModel, askEnvNIMBase,
	} {
		if strings.TrimSpace(getenv(key)) != "" {
			return true
		}
	}
	return false
}

func dualAskPlan(getenv func(string) string) askPlan {
	openRouter, openNote := resolveAskEndpoint(getenv, askProviderOpenRouter)
	nim, nimNote := resolveAskEndpoint(getenv, askProviderNIM)
	usable := make([]askEndpoint, 0, 2)
	if openRouter.asConfig().Enabled {
		usable = append(usable, openRouter)
	}
	if nim.asConfig().Enabled {
		usable = append(usable, nim)
	}
	primary := normalizeAskProvider(getenv(askEnvPrimary))
	notice := joinAskNotice(openNote, nimNote)
	if strings.TrimSpace(getenv(askEnvPrimary)) != "" && primary != askProviderOpenRouter && primary != askProviderNIM {
		notice = joinAskNotice(notice, "SPITFIRE_ASK_PRIMARY must be openrouter or nim.")
		primary = ""
	}
	if primary == "" {
		legacy := normalizeAskProvider(getenv("SPITFIRE_ASK_PROVIDER"))
		if legacy == askProviderOpenRouter || legacy == askProviderNIM {
			primary = legacy
		} else {
			primary = askProviderOpenRouter
		}
	}
	ordered := orderAskEndpoints(usable, primary)
	plan := askPlan{Endpoints: ordered, Notice: notice, Enabled: len(ordered) > 0}
	if !plan.Enabled {
		if notice == "" {
			notice = "Ask is offline. Set an OpenRouter key and model, a NVIDIA NIM key and model, or the legacy SPITFIRE_ASK_* settings."
		}
		plan.ConfigError = notice
		plan.Notice = ""
		return plan
	}
	if len(ordered) > 0 && ordered[0].Provider != primary {
		plan.Notice = joinAskNotice(plan.Notice, "SPITFIRE_ASK_PRIMARY names "+primary+", which is not configured. Using "+ordered[0].Provider+" instead.")
	}
	return plan
}

func resolveAskEndpoint(getenv func(string) string, provider string) (askEndpoint, string) {
	var keyName, modelName, baseName, defaultBase string
	switch provider {
	case askProviderOpenRouter:
		keyName, modelName, baseName = askEnvOpenRouterKey, askEnvOpenRouterModel, askEnvOpenRouterBase
		defaultBase = askOpenRouterURL
	case askProviderNIM:
		keyName, modelName, baseName = askEnvNIMKey, askEnvNIMModel, askEnvNIMBase
		defaultBase = askNIMURL
	default:
		return askEndpoint{}, ""
	}
	key := strings.TrimSpace(getenv(keyName))
	model := strings.TrimSpace(getenv(modelName))
	base := strings.TrimRight(strings.TrimSpace(getenv(baseName)), "/")
	ownModel := model != ""
	ownKey := key != ""
	if normalizeAskProvider(getenv("SPITFIRE_ASK_PROVIDER")) == provider {
		if key == "" {
			key = strings.TrimSpace(getenv("SPITFIRE_ASK_API_KEY"))
		}
		if model == "" {
			model = strings.TrimSpace(getenv("SPITFIRE_ASK_MODEL"))
		}
		if base == "" {
			base = strings.TrimRight(strings.TrimSpace(getenv("SPITFIRE_ASK_BASE_URL")), "/")
		}
	}
	if base == "" {
		base = defaultBase
	}
	title := askProviderTitle(provider)
	if ownKey && model == "" {
		return askEndpoint{}, "Set " + modelName + " before Ask will call " + title + ". The key is not shown."
	}
	if ownModel && key == "" {
		return askEndpoint{}, "Set " + keyName + " before Ask will call " + title + "."
	}
	if key == "" || model == "" {
		return askEndpoint{}, ""
	}
	if !validAskBase(base) {
		return askEndpoint{}, baseName + " must start with http:// or https://."
	}
	return askEndpoint{Provider: provider, APIKey: key, Model: model, BaseURL: base}, ""
}

func orderAskEndpoints(usable []askEndpoint, primary string) []askEndpoint {
	if len(usable) < 2 || primary == "" {
		return usable
	}
	ordered := make([]askEndpoint, 0, len(usable))
	rest := make([]askEndpoint, 0, len(usable))
	for _, endpoint := range usable {
		if endpoint.Provider == primary {
			ordered = append(ordered, endpoint)
		} else {
			rest = append(rest, endpoint)
		}
	}
	return append(ordered, rest...)
}

func normalizeAskProvider(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "openrouter", "open-router":
		return askProviderOpenRouter
	case "nim", "nvidia", "nvidia-nim":
		return askProviderNIM
	case "openai-compatible", "compatible":
		return askProviderCompatible
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func askProviderTitle(provider string) string {
	switch provider {
	case askProviderOpenRouter:
		return "OpenRouter"
	case askProviderNIM:
		return "NVIDIA NIM"
	case askProviderCompatible:
		return "OpenAI-compatible"
	default:
		if provider == "" {
			return "the model provider"
		}
		return provider
	}
}

func validAskBase(base string) bool {
	return strings.HasPrefix(base, "https://") || strings.HasPrefix(base, "http://")
}

func joinAskNotice(parts ...string) string {
	var b strings.Builder
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(part)
	}
	return b.String()
}

func (p askPlan) publicStatus() map[string]any {
	primary := askEndpoint{}
	if len(p.Endpoints) > 0 {
		primary = p.Endpoints[0]
	}
	notice := p.Notice
	if !p.Enabled && p.ConfigError != "" {
		notice = joinAskNotice(p.ConfigError, p.Notice)
	}
	status := map[string]any{
		"configured":    p.Enabled,
		"offline":       !p.Enabled,
		"provider":      primary.Provider,
		"model":         primary.Model,
		"endpoint_host": askEndpointHost(primary.asConfig()),
		"primary":       primary.Provider,
		"notice":        notice,
		"suggestions":   askModelSuggestions,
		"note":          "Free model ids change. The model only interprets the question. Numbers are computed on the server from recorded runs.",
	}
	providers := make([]map[string]any, 0, len(p.Endpoints))
	for i, endpoint := range p.Endpoints {
		role := "primary"
		if i > 0 {
			role = "fallback"
		}
		providers = append(providers, map[string]any{
			"provider":      endpoint.Provider,
			"model":         endpoint.Model,
			"endpoint_host": askEndpointHost(endpoint.asConfig()),
			"role":          role,
		})
	}
	status["providers"] = providers
	if len(p.Endpoints) > 1 {
		fallback := p.Endpoints[1]
		status["fallback_provider"] = fallback.Provider
		status["fallback_model"] = fallback.Model
		status["fallback_endpoint_host"] = askEndpointHost(fallback.asConfig())
	}
	return status
}
