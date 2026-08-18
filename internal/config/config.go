// Package config loads all runtime configuration from environment
// variables. Nothing about tiers, models, or upstream endpoints is
// hardcoded in the router or proxy — it all funnels through here so the
// same binary can be repointed at different models/providers without a
// recompile (PRD 6.2: "configurable via environment variables, not
// hardcoded").
package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/utsavkumar/llm-router/internal/cache"
	"github.com/utsavkumar/llm-router/internal/providers"
	"github.com/utsavkumar/llm-router/internal/router"
)

// Defaults. Every one of these is overridable via the matching env var.
const (
	defaultAddr           = ":8080"
	defaultBaseURL        = "https://api.anthropic.com"
	defaultCheapModel     = "claude-haiku-4-5-20251001"
	defaultExpensiveModel = "claude-sonnet-5"
	defaultWordThreshold  = 400
	defaultAnthropicVer   = "2023-06-01"

	// Multi-provider defaults (all optional — the proxy runs fine as
	// Anthropic-only if none of these are set).
	defaultGeminiBaseURL        = "https://generativelanguage.googleapis.com/v1beta"
	defaultGeminiCheapModel     = "gemini-2.0-flash"
	defaultGeminiExpensiveModel = "gemini-2.5-pro"
	defaultOllamaBaseURL        = "http://localhost:11434"
	defaultExpensiveProvider    = "anthropic"
	defaultPreferLocal          = true

	// Semantic cache defaults — on by default; a fresh install just gets
	// an empty cache file that fills up as it's used.
	defaultCacheEnabled   = true
	defaultCachePath      = ".router_cache.jsonl"
	defaultCacheThreshold = 0.90
)

// Config is the fully-resolved runtime configuration for the proxy.
type Config struct {
	// Addr is the TCP address the proxy server listens on, e.g. ":8080".
	Addr string
	// UpstreamBaseURL is the real provider base URL (no trailing slash),
	// e.g. "https://api.anthropic.com".
	UpstreamBaseURL string
	// APIKey is the server-held upstream API key. Callers never supply
	// their own — this is the single place the real key lives
	// (PRD 7: Security).
	APIKey string
	// AnthropicVersion is the default anthropic-version header used when
	// the caller does not send one.
	AnthropicVersion string
	// Router holds the pure routing configuration (models + threshold).
	Router router.Config
	// Providers holds the multi-backend configuration (Anthropic, Gemini,
	// Ollama) used by the /v1/route demo endpoint and the `router model`
	// CLI. The Anthropic-only /v1/messages passthrough does not use this.
	Providers providers.Config
	// Cache holds the semantic-cache configuration used by /v1/route: a
	// similar-enough prior prompt short-circuits a real provider call.
	Cache cache.Config
}

// Load reads configuration from the environment, applying defaults for
// everything except the API key. The API key is only required to run the
// server (forward real requests); the `route` CLI subcommand and the unit
// tests exercise pure routing with no key, so Load never fails on a
// missing key — RequireAPIKey enforces it where it actually matters.
func Load() Config {
	return Config{
		Addr:             resolveAddr(),
		UpstreamBaseURL:  getenv("ANTHROPIC_BASE_URL", defaultBaseURL),
		APIKey:           os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicVersion: getenv("ANTHROPIC_VERSION", defaultAnthropicVer),
		Router: router.Config{
			CheapModel:     getenv("ROUTER_CHEAP_MODEL", defaultCheapModel),
			ExpensiveModel: getenv("ROUTER_EXPENSIVE_MODEL", defaultExpensiveModel),
			WordThreshold:  getenvInt("ROUTER_WORD_THRESHOLD", defaultWordThreshold),
		},
		Providers: providers.Config{
			AnthropicAPIKey:         os.Getenv("ANTHROPIC_API_KEY"),
			AnthropicBaseURL:        getenv("ANTHROPIC_BASE_URL", defaultBaseURL),
			AnthropicVersion:        getenv("ANTHROPIC_VERSION", defaultAnthropicVer),
			AnthropicCheapModel:     getenv("ROUTER_CHEAP_MODEL", defaultCheapModel),
			AnthropicExpensiveModel: getenv("ROUTER_EXPENSIVE_MODEL", defaultExpensiveModel),

			GeminiAPIKey:         os.Getenv("GEMINI_API_KEY"),
			GeminiBaseURL:        getenv("GEMINI_BASE_URL", defaultGeminiBaseURL),
			GeminiCheapModel:     getenv("GEMINI_CHEAP_MODEL", defaultGeminiCheapModel),
			GeminiExpensiveModel: getenv("GEMINI_EXPENSIVE_MODEL", defaultGeminiExpensiveModel),

			OllamaBaseURL: getenv("OLLAMA_BASE_URL", defaultOllamaBaseURL),

			ExpensiveProvider: providers.Kind(getenv("ROUTER_EXPENSIVE_PROVIDER", defaultExpensiveProvider)),
			PreferLocal:       getenvBool("ROUTER_PREFER_LOCAL", defaultPreferLocal),
		},
		Cache: cache.Config{
			Enabled:   getenvBool("ROUTER_CACHE_ENABLED", defaultCacheEnabled),
			Path:      getenv("ROUTER_CACHE_PATH", defaultCachePath),
			Threshold: getenvFloat("ROUTER_CACHE_THRESHOLD", defaultCacheThreshold),
		},
	}
}

// RequireAPIKey returns an error if no upstream API key is configured.
// Call this before starting the server; skip it for pure-routing paths.
func (c Config) RequireAPIKey() error {
	if c.APIKey == "" {
		return fmt.Errorf("ANTHROPIC_API_KEY is not set: the proxy forwards with a server-held key and cannot start without one")
	}
	return nil
}

// resolveAddr picks the listen address: an explicit ROUTER_ADDR always
// wins; otherwise, if PORT is set (the convention Render, Heroku, and
// most PaaS hosts use to tell an app which port to bind), listen on
// ":$PORT"; otherwise fall back to the local-dev default.
func resolveAddr() string {
	if v := os.Getenv("ROUTER_ADDR"); v != "" {
		return v
	}
	if port := os.Getenv("PORT"); port != "" {
		return ":" + port
	}
	return defaultAddr
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getenvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

func getenvFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}
