package router

import (
	"encoding/json"
	"strings"
	"testing"
)

var testCfg = Config{
	CheapModel:     "cheap-model",
	ExpensiveModel: "expensive-model",
	WordThreshold:  400,
}

// userMsg builds a single-user-message request with a plain string body.
func userMsg(text string) ChatRequest {
	return ChatRequest{
		Messages: []Message{{Role: "user", Content: json.RawMessage(mustJSON(text))}},
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// 1. A trivially short factual prompt routes to cheap.
func TestRoute_ShortPromptIsCheap(t *testing.T) {
	got := Route(userMsg("what is 15% of 340"), testCfg)
	if got.Tier != TierCheap {
		t.Fatalf("tier = %q, want cheap (reason: %s)", got.Tier, got.Reason)
	}
	if got.Model != testCfg.CheapModel {
		t.Fatalf("model = %q, want %q", got.Model, testCfg.CheapModel)
	}
}

// 2. A prompt containing a code fence routes to expensive.
func TestRoute_CodeFenceIsExpensive(t *testing.T) {
	prompt := "fix this:\n```go\nfmt.Println(x)\n```"
	got := Route(userMsg(prompt), testCfg)
	if got.Tier != TierExpensive {
		t.Fatalf("tier = %q, want expensive (reason: %s)", got.Tier, got.Reason)
	}
	if got.Model != testCfg.ExpensiveModel {
		t.Fatalf("model = %q, want %q", got.Model, testCfg.ExpensiveModel)
	}
}

// 3. A complexity keyword routes to expensive.
func TestRoute_ComplexityKeywordIsExpensive(t *testing.T) {
	got := Route(userMsg("help me design the system architecture"), testCfg)
	if got.Tier != TierExpensive {
		t.Fatalf("tier = %q, want expensive (reason: %s)", got.Tier, got.Reason)
	}
	// Guard against false-positive substring matches ("improve" must not
	// trip the "prove" keyword).
	safe := Route(userMsg("please improve the wording of this sentence"), testCfg)
	if safe.Tier != TierCheap {
		t.Fatalf("'improve' tripped a keyword: tier = %q (reason: %s)", safe.Tier, safe.Reason)
	}
}

// 4. A long prompt (over the word threshold) routes to expensive.
func TestRoute_LongPromptIsExpensive(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("lorem ", testCfg.WordThreshold+5))
	got := Route(userMsg(long), testCfg)
	if got.Tier != TierExpensive {
		t.Fatalf("tier = %q, want expensive (reason: %s)", got.Tier, got.Reason)
	}
}

// 5. force_tier overrides content-based heuristics in both directions.
func TestRoute_ForceTierOverrides(t *testing.T) {
	// Content screams "expensive" (code fence) but caller forces cheap.
	req := userMsg("```go\nfmt.Println(1)\n```")
	req.ForceTier = "cheap"
	if got := Route(req, testCfg); got.Tier != TierCheap {
		t.Fatalf("force cheap ignored: tier = %q (reason: %s)", got.Tier, got.Reason)
	}

	// Content is trivially cheap but caller forces expensive.
	req2 := userMsg("hi")
	req2.ForceTier = "expensive"
	if got := Route(req2, testCfg); got.Tier != TierExpensive {
		t.Fatalf("force expensive ignored: tier = %q (reason: %s)", got.Tier, got.Reason)
	}

	// An unrecognized force_tier fails safe to expensive (PRD 7).
	req3 := userMsg("hi")
	req3.ForceTier = "banana"
	if got := Route(req3, testCfg); got.Tier != TierExpensive {
		t.Fatalf("unknown force_tier should fail safe to expensive: tier = %q", got.Tier)
	}
}

// System prompts and array-shaped content are also inspected.
func TestRoute_SystemAndArrayContent(t *testing.T) {
	req := ChatRequest{
		System: json.RawMessage(mustJSON("you are a debugging assistant")),
		Messages: []Message{{
			Role: "user",
			Content: json.RawMessage(mustJSON([]map[string]string{
				{"type": "text", "text": "hello there"},
			})),
		}},
	}
	if got := Route(req, testCfg); got.Tier != TierExpensive {
		t.Fatalf("system-prompt keyword ignored: tier = %q (reason: %s)", got.Tier, got.Reason)
	}
}
