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
}

// Load reads configuration from the environment, applying defaults for
// everything except the API key. The API key is only required to run the
// server (forward real requests); the `route` CLI subcommand and the unit
// tests exercise pure routing with no key, so Load never fails on a
// missing key — RequireAPIKey enforces it where it actually matters.
func Load() Config {
	return Config{
		Addr:             getenv("ROUTER_ADDR", defaultAddr),
		UpstreamBaseURL:  getenv("ANTHROPIC_BASE_URL", defaultBaseURL),
		APIKey:           os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicVersion: getenv("ANTHROPIC_VERSION", defaultAnthropicVer),
		Router: router.Config{
			CheapModel:     getenv("ROUTER_CHEAP_MODEL", defaultCheapModel),
			ExpensiveModel: getenv("ROUTER_EXPENSIVE_MODEL", defaultExpensiveModel),
			WordThreshold:  getenvInt("ROUTER_WORD_THRESHOLD", defaultWordThreshold),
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
