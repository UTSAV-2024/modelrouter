// Package router holds the routing decision logic and nothing else.
//
// It has NO network, HTTP, or I/O dependencies on purpose. Route is a
// pure function: the same ChatRequest + Config always yields the same
// Decision, so it is trivially unit-testable in isolation, and it is the
// exact seam where a learned classifier (V3) will later be swapped in
// behind the same signature without touching the proxy (guide §4).
package router

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Tier is a coarse capability/cost bucket. V1 has exactly two.
type Tier string

const (
	TierCheap     Tier = "cheap"
	TierExpensive Tier = "expensive"
)

// Config is the pure routing configuration: which concrete model backs
// each tier, and the word-count threshold above which a request is
// treated as expensive. All of this comes from env vars via the config
// package — never hardcoded here.
type Config struct {
	CheapModel     string
	ExpensiveModel string
	WordThreshold  int
}

// ChatRequest is the *narrow* typed view of an Anthropic Messages
// request — just the fields Route needs to make a decision. The proxy
// parses the body a second time into a generic map so that every other
// field (tools, images, system prompt, metadata, ...) is forwarded
// untouched; this struct deliberately does not model them.
type ChatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	// System may be a plain string or an array of content blocks in the
	// Anthropic API, so it is captured raw and flattened by extractText.
	System json.RawMessage `json:"system"`
	// ForceTier is a router-specific escape hatch, not part of the
	// Anthropic API. When set to "cheap" or "expensive" it bypasses every
	// heuristic. The proxy strips this field before forwarding upstream.
	ForceTier string `json:"force_tier"`
}

// Message is one turn. Content is raw because it may be a string or an
// array of typed blocks (text, image, tool_use, ...).
type Message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// Decision is the result of routing: which model to actually call, which
// tier that model belongs to, and a human-readable reason for the log
// and the X-Router-Reason header.
type Decision struct {
	Model  string
	Tier   Tier
	Reason string
}

// complexityKeywords are cheap, noisy signals that a task likely needs
// more careful reasoning. False positives and negatives both happen —
// this is a heuristic baseline, not a validated classifier (guide §6).
// Matched as whole words (case-insensitive) except the hyphenated
// phrases, which are matched as substrings.
var complexityKeywords = map[string]struct{}{
	"architecture": {}, "architect": {}, "prove": {}, "proving": {}, "proof": {},
	"debug": {}, "debugging": {}, "refactor": {}, "refactoring": {},
	"optimize": {}, "optimise": {}, "optimizing": {}, "optimising": {},
	"concurrency": {}, "concurrent": {}, "algorithm": {}, "algorithms": {},
	"benchmark": {}, "benchmarking": {}, "throughput": {}, "latency": {},
	"distributed": {}, "scalable": {}, "scalability": {},
	"migrate": {}, "migrating": {}, "migration": {},
	"analyze": {}, "analyse": {}, "analyzing": {}, "analysing": {},
	"reasoning": {}, "derive": {}, "deriving": {}, "theorem": {},
}

var complexityPhrases = []string{
	"trade-off", "trade off", "tradeoff",
	"step by step", "step-by-step",
	"edge case", "race condition", "big-o", "time complexity",
}

// Route applies the V1 heuristics and returns a deterministic Decision.
//
// Precedence:
//  1. force_tier (explicit caller override) wins over everything.
//  2. code fence present            -> expensive
//  3. complexity keyword/phrase     -> expensive
//  4. word count > threshold        -> expensive
//  5. none of the above             -> cheap
//
// Reliability rule (PRD 7): when uncertain, fail toward the expensive/
// safe tier rather than silently downgrading. An unrecognized force_tier
// value therefore resolves to expensive, not cheap.
func Route(req ChatRequest, cfg Config) Decision {
	// 1. Explicit override — always ship one, or the first wrong guess
	//    kills trust (guide §6).
	switch normalizeTier(req.ForceTier) {
	case TierCheap:
		return decide(cfg, TierCheap, "force_tier override: cheap")
	case TierExpensive:
		return decide(cfg, TierExpensive, "force_tier override: expensive")
	default:
		if strings.TrimSpace(req.ForceTier) != "" {
			// Caller asked to force a tier we don't recognize. Fail safe.
			return decide(cfg, TierExpensive,
				fmt.Sprintf("force_tier %q unrecognized; failing safe to expensive", req.ForceTier))
		}
	}

	text := extractText(req)

	// 2. Code fences tend to accompany tasks that need careful reasoning.
	if strings.Contains(text, "```") {
		return decide(cfg, TierExpensive, "code fence detected")
	}

	// 3. Complexity keywords/phrases — noisy but useful.
	if kw := findComplexitySignal(text); kw != "" {
		return decide(cfg, TierExpensive, "complexity signal: "+kw)
	}

	// 4. Long prompts correlate (imperfectly) with harder tasks.
	if n := wordCount(text); n > cfg.WordThreshold {
		return decide(cfg, TierExpensive,
			fmt.Sprintf("word count %d > threshold %d", n, cfg.WordThreshold))
	}

	// 5. Default: short, plain-text asks are usually simple.
	return decide(cfg, TierCheap, "no expensive signals; short plain-text request")
}

func decide(cfg Config, tier Tier, reason string) Decision {
	model := cfg.CheapModel
	if tier == TierExpensive {
		model = cfg.ExpensiveModel
	}
	return Decision{Model: model, Tier: tier, Reason: reason}
}

func normalizeTier(s string) Tier {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "cheap":
		return TierCheap
	case "expensive":
		return TierExpensive
	default:
		return ""
	}
}

// extractText flattens all human-authored text in the request (system
// prompt + every message's text) into one lowercased blob for the
// heuristics. Non-text content blocks (images, tool_use, ...) are
// ignored — they carry no words to reason about here.
func extractText(req ChatRequest) string {
	var b strings.Builder
	writeRawText(&b, req.System)
	for _, m := range req.Messages {
		writeRawText(&b, m.Content)
	}
	return strings.ToLower(b.String())
}

// FlattenPrompt is the exported, case-preserving counterpart to
// extractText: it joins system + every message's text into one plain
// string, for callers (like the multi-provider dispatch path) that need
// the actual prompt text rather than a lowercased heuristics blob.
func FlattenPrompt(req ChatRequest) string {
	var b strings.Builder
	writeRawText(&b, req.System)
	for _, m := range req.Messages {
		writeRawText(&b, m.Content)
	}
	return strings.TrimSpace(b.String())
}

// writeRawText appends the text carried by an Anthropic content field,
// which may be a JSON string or an array of typed blocks.
func writeRawText(b *strings.Builder, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	// Case 1: a plain JSON string.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		b.WriteString(s)
		b.WriteByte(' ')
		return
	}
	// Case 2: an array of blocks; pull the text out of text blocks.
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		for _, blk := range blocks {
			if blk.Text != "" {
				b.WriteString(blk.Text)
				b.WriteByte(' ')
			}
		}
	}
	// Anything else (unexpected shape) contributes no text — that just
	// biases toward the cheap default, which the other signals and the
	// fail-safe override still guard against.
}

func findComplexitySignal(loweredText string) string {
	for _, p := range complexityPhrases {
		if strings.Contains(loweredText, p) {
			return p
		}
	}
	for _, w := range tokenize(loweredText) {
		if _, ok := complexityKeywords[w]; ok {
			return w
		}
	}
	return ""
}

// tokenize splits on any non-letter so keyword matching is whole-word
// (avoids "prove" matching inside "improve", etc.).
func tokenize(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z')
	})
}

// wordCount counts whitespace-separated words.
func wordCount(s string) int {
	return len(strings.Fields(s))
}
