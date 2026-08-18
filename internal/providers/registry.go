package providers

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Config is the pure configuration needed to build every provider client
// and to resolve a tier into a concrete (provider, model) pair. Like
// router.Config, it holds no secrets logic beyond passing through what
// config.Load() already read from the environment.
type Config struct {
	AnthropicAPIKey         string
	AnthropicBaseURL        string
	AnthropicVersion        string
	AnthropicCheapModel     string
	AnthropicExpensiveModel string

	GeminiAPIKey         string
	GeminiBaseURL        string
	GeminiCheapModel     string
	GeminiExpensiveModel string

	OllamaBaseURL string

	// ExpensiveProvider picks which cloud provider serves the expensive
	// tier: KindAnthropic (default) or KindGemini. Local models are never
	// used for the expensive tier — the whole point of that tier is "this
	// needs the strongest model available."
	ExpensiveProvider Kind
	// PreferLocal, when true (default), routes the cheap tier to an
	// installed Ollama model when one is available, since a local model
	// costs nothing to run. Falls back to the configured cheap cloud
	// model when no local model is installed or reachable.
	PreferLocal bool
}

// Registry is the live, queryable set of every configured/detected
// backend. Build one per process (or per request if you want fresh
// Ollama discovery every time — it's a cheap local call).
type Registry struct {
	cfg       Config
	anthropic AnthropicClient
	gemini    GeminiClient
	ollama    OllamaClient
}

func New(cfg Config) *Registry {
	httpClient := &http.Client{Timeout: 60 * time.Second}
	return &Registry{
		cfg: cfg,
		anthropic: AnthropicClient{
			APIKey:  cfg.AnthropicAPIKey,
			BaseURL: cfg.AnthropicBaseURL,
			Version: cfg.AnthropicVersion,
			HTTP:    httpClient,
		},
		gemini: GeminiClient{
			APIKey:  cfg.GeminiAPIKey,
			BaseURL: cfg.GeminiBaseURL,
			HTTP:    httpClient,
		},
		ollama: OllamaClient{
			BaseURL: cfg.OllamaBaseURL,
			HTTP:    httpClient,
		},
	}
}

// List returns every known model across every provider, each tagged with
// live availability. Ollama's list is discovered by querying the local
// server right now; Anthropic/Gemini are "available" iff their API key is
// set (no network call — there's no cheap "is this key valid" probe worth
// making here).
func (r *Registry) List(ctx context.Context) []ModelInfo {
	var out []ModelInfo

	anthOK, anthReason := r.anthropic.Available(ctx)
	out = append(out,
		ModelInfo{ID: r.cfg.AnthropicCheapModel, Provider: KindAnthropic, Tier: TierCheap, Available: anthOK, Reason: anthReason},
		ModelInfo{ID: r.cfg.AnthropicExpensiveModel, Provider: KindAnthropic, Tier: TierExpensive, Available: anthOK, Reason: anthReason},
	)

	gemOK, gemReason := r.gemini.Available(ctx)
	out = append(out,
		ModelInfo{ID: r.cfg.GeminiCheapModel, Provider: KindGemini, Tier: TierCheap, Available: gemOK, Reason: gemReason},
		ModelInfo{ID: r.cfg.GeminiExpensiveModel, Provider: KindGemini, Tier: TierExpensive, Available: gemOK, Reason: gemReason},
	)

	models, err := r.ollama.ListModels(ctx)
	switch {
	case err != nil:
		out = append(out, ModelInfo{ID: "(none)", Provider: KindOllama, Tier: TierLocal, Available: false,
			Reason: "ollama unreachable at " + r.cfg.OllamaBaseURL})
	case len(models) == 0:
		out = append(out, ModelInfo{ID: "(none)", Provider: KindOllama, Tier: TierLocal, Available: false,
			Reason: "ollama running but no models pulled (try: ollama pull llama3.2)"})
	default:
		for _, m := range models {
			out = append(out, ModelInfo{ID: m, Provider: KindOllama, Tier: TierLocal, Available: true, Reason: "installed locally"})
		}
	}

	return out
}

// Resolve turns a router tier (plus optional explicit overrides) into a
// concrete (provider, model). This is the "switch to the model itself"
// escape hatch: pass forceProvider+forceModel to bypass tier logic
// entirely and dispatch straight to a named model, same spirit as
// router.ChatRequest.ForceTier but one level more specific.
func (r *Registry) Resolve(ctx context.Context, tier Tier, forceProvider Kind, forceModel string) (Kind, string, string, error) {
	if forceModel != "" {
		if forceProvider == "" {
			return "", "", "", fmt.Errorf("force_model %q given without force_provider", forceModel)
		}
		if forceProvider != KindAnthropic && forceProvider != KindGemini && forceProvider != KindOllama {
			return "", "", "", fmt.Errorf("unknown force_provider %q", forceProvider)
		}
		return forceProvider, forceModel, "explicit override: " + string(forceProvider) + "/" + forceModel, nil
	}

	if tier == TierCheap && r.cfg.PreferLocal {
		models, err := r.ollama.ListModels(ctx)
		if err == nil && len(models) > 0 {
			return KindOllama, models[0], "cheap tier, local model available (free): " + models[0], nil
		}
	}

	if tier == TierCheap {
		return KindAnthropic, r.cfg.AnthropicCheapModel, "cheap tier, no local model available; using configured cheap cloud model", nil
	}

	// Expensive tier (and local-tier requests that fell through without a
	// force_model — treated the same as expensive, since "give me a
	// specific local model" should go through force_model instead).
	switch r.cfg.ExpensiveProvider {
	case KindGemini:
		return KindGemini, r.cfg.GeminiExpensiveModel, "expensive tier, configured provider: gemini", nil
	default:
		return KindAnthropic, r.cfg.AnthropicExpensiveModel, "expensive tier, configured provider: anthropic", nil
	}
}

// Dispatch calls the resolved provider and returns a normalized result.
func (r *Registry) Dispatch(ctx context.Context, provider Kind, model, prompt string) (ChatResult, error) {
	var client Client
	switch provider {
	case KindAnthropic:
		client = r.anthropic
	case KindGemini:
		client = r.gemini
	case KindOllama:
		client = r.ollama
	default:
		return ChatResult{}, fmt.Errorf("unknown provider %q", provider)
	}

	start := time.Now()
	text, err := client.Send(ctx, model, prompt)
	latency := time.Since(start)
	if err != nil {
		return ChatResult{}, err
	}
	return ChatResult{Text: text, Provider: provider, Model: model, LatencyMS: latency.Milliseconds()}, nil
}
