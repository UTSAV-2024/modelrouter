// Package providers is the multi-backend dispatch layer. Where package
// router decides *which tier* a request needs, this package decides
// *which concrete provider + model* actually serves that tier — including
// providers that are not Anthropic at all (Gemini, or a local Ollama
// install) — and knows how to call each one and normalize its reply.
//
// Like package router, this package is deliberately narrow: it does not
// know about tiers, heuristics, or HTTP routing. It answers exactly two
// questions: "what's available right now?" and "call this model with this
// prompt and hand back plain text."
package providers

import (
	"context"
)

// Kind identifies a backend family.
type Kind string

const (
	KindAnthropic Kind = "anthropic"
	KindGemini    Kind = "gemini"
	KindOllama    Kind = "ollama"
)

// Tier mirrors router.Tier as plain strings so this package doesn't need
// to import router (keeps the dependency direction one-way: proxy depends
// on both, they don't depend on each other).
type Tier string

const (
	TierLocal     Tier = "local"
	TierCheap     Tier = "cheap"
	TierExpensive Tier = "expensive"
)

// ModelInfo describes one candidate model for the registry and for the
// `router model` / GET /v1/models listing.
type ModelInfo struct {
	ID        string `json:"id"`
	Provider  Kind   `json:"provider"`
	Tier      Tier   `json:"tier"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"` // why (un)available: "configured", "no API key set", "ollama unreachable", ...
}

// ChatResult is a normalized reply from any provider.
type ChatResult struct {
	Text      string `json:"text"`
	Provider  Kind   `json:"provider"`
	Model     string `json:"model"`
	LatencyMS int64  `json:"latency_ms"`
}

// Client is the one thing every provider backend implements: send a flat
// prompt to a named model and get plain text back. Multi-turn structure,
// images, tools etc. are intentionally out of scope here — that richness
// stays on the native /v1/messages Anthropic passthrough path; this path
// exists for the routing demo and simple ask/route use, not to be a second
// full Anthropic API implementation per provider.
type Client interface {
	Kind() Kind
	// Available reports whether this client is configured/reachable right
	// now (has a key, or the local server responds), without making a
	// generation call.
	Available(ctx context.Context) (ok bool, reason string)
	// ListModels returns the concrete models this client can serve.
	ListModels(ctx context.Context) ([]string, error)
	// Send performs one non-streaming generation call.
	Send(ctx context.Context, model, prompt string) (string, error)
}
