// Command eval scores the router's rule-based heuristic against a
// hand-labeled golden dataset (eval/golden.jsonl). Unlike the unit tests in
// internal/router, the labels here are independent human judgments of what
// SHOULD happen — not derived from running the heuristic — so this measures
// whether the rules match reality, not whether the code matches the rules.
//
// Usage:
//
//	go run ./eval                                  # score eval/golden.jsonl
//	go run ./eval -f path/to/other.jsonl            # score a different file
//	go run ./eval -v                                # print every case
//	go run ./eval -min-accuracy 0.9                 # non-zero exit if below 90%
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/utsavkumar/llm-router/internal/router"
)

// turn is one message in a multi-turn conversation. Most cases only need a
// single implicit user turn (via the "prompt" field); "messages" is for
// cases that specifically need conversation history — e.g. proving a code
// fence earlier in the thread still forces the expensive tier on a later,
// otherwise-trivial turn, since the Anthropic API is stateless and the full
// history is resent on every call.
type turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// goldenCase is one labeled example. Labels come from human judgment, not
// from the current implementation — that's what makes this an eval and not
// just another regression test.
type goldenCase struct {
	ID           string `json:"id"`
	Prompt       string `json:"prompt,omitempty"`   // single-turn shorthand
	Messages     []turn `json:"messages,omitempty"` // full history; overrides Prompt if set
	System       string `json:"system,omitempty"`
	ForceTier    string `json:"force_tier,omitempty"`
	ExpectedTier string `json:"expected_tier"`
	Category     string `json:"category"`
	Subjective   bool   `json:"subjective,omitempty"` // excluded from the scored accuracy
	Note         string `json:"note,omitempty"`
}

type outcome struct {
	goldenCase
	GotTier router.Tier
	Reason  string
	Match   bool
}

func main() {
	path := flag.String("f", "eval/golden.jsonl", "path to the golden dataset (JSONL)")
	minAccuracy := flag.Float64("min-accuracy", 0, "exit non-zero if scored accuracy falls below this (0-1); 0 disables the check")
	verbose := flag.Bool("v", false, "print every case, not just mismatches and judgment calls")
	flag.Parse()

	cases, err := loadGolden(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if len(cases) == 0 {
		fmt.Fprintln(os.Stderr, "no cases loaded from", *path)
		os.Exit(1)
	}

	// A fixed, model-name-agnostic config: this eval is about tier
	// selection, not about which concrete model backs each tier.
	cfg := router.Config{CheapModel: "cheap-model", ExpensiveModel: "expensive-model", WordThreshold: 400}

	var results []outcome
	for _, c := range cases {
		req := router.ChatRequest{ForceTier: c.ForceTier}
		if c.System != "" {
			req.System = mustJSON(c.System)
		}
		if len(c.Messages) > 0 {
			for _, m := range c.Messages {
				req.Messages = append(req.Messages, router.Message{Role: m.Role, Content: mustJSON(m.Text)})
			}
		} else {
			req.Messages = []router.Message{{Role: "user", Content: mustJSON(c.Prompt)}}
		}
		d := router.Route(req, cfg)
		results = append(results, outcome{
			goldenCase: c,
			GotTier:    d.Tier,
			Reason:     d.Reason,
			Match:      string(d.Tier) == c.ExpectedTier,
		})
	}

	acc := report(results, *verbose)

	if *minAccuracy > 0 && acc < *minAccuracy {
		fmt.Fprintf(os.Stderr, "\nFAIL: scored accuracy %.1f%% is below minimum %.1f%%\n", acc*100, *minAccuracy*100)
		os.Exit(1)
	}
}

func loadGolden(path string) ([]goldenCase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var cases []goldenCase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var c goldenCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}
		cases = append(cases, c)
	}
	return cases, sc.Err()
}

// report prints a breakdown and returns the scored accuracy (subjective
// cases excluded from the denominator).
func report(results []outcome, verbose bool) float64 {
	var scored, correct int
	var misses, waste []outcome // dangerous: expected expensive got cheap / wasteful: expected cheap got expensive
	var judgmentCalls []outcome
	byCategory := map[string]struct{ total, correct int }{}

	for _, r := range results {
		if r.Subjective {
			judgmentCalls = append(judgmentCalls, r)
			continue
		}
		scored++
		stat := byCategory[r.Category]
		stat.total++
		if r.Match {
			correct++
			stat.correct++
		} else if r.ExpectedTier == "expensive" && string(r.GotTier) == "cheap" {
			misses = append(misses, r)
		} else if r.ExpectedTier == "cheap" && string(r.GotTier) == "expensive" {
			waste = append(waste, r)
		}
		byCategory[r.Category] = stat
	}

	fmt.Printf("Golden set: %d cases (%d scored, %d judgment calls)\n\n", len(results), scored, len(judgmentCalls))

	fmt.Println("By category:")
	cats := make([]string, 0, len(byCategory))
	for c := range byCategory {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		s := byCategory[c]
		fmt.Printf("  %-24s %d/%d\n", c, s.correct, s.total)
	}

	var acc float64
	if scored > 0 {
		acc = float64(correct) / float64(scored)
	}
	fmt.Printf("\nOverall accuracy: %d/%d (%.1f%%)\n", correct, scored, acc*100)

	if len(misses) > 0 {
		fmt.Printf("\nDangerous misses — expected expensive, routed cheap (%d):\n", len(misses))
		for _, r := range misses {
			fmt.Printf("  [%s] %q\n    got: %s (%s)\n    why expensive was expected: %s\n",
				r.ID, truncate(promptOf(r.goldenCase), 70), r.GotTier, r.Reason, r.Note)
		}
	}
	if len(waste) > 0 {
		fmt.Printf("\nWasteful over-routes — expected cheap, routed expensive (%d):\n", len(waste))
		for _, r := range waste {
			fmt.Printf("  [%s] %q\n    got: %s (%s)\n    why cheap was expected: %s\n",
				r.ID, truncate(promptOf(r.goldenCase), 70), r.GotTier, r.Reason, r.Note)
		}
	}
	if len(judgmentCalls) > 0 {
		fmt.Printf("\nJudgment calls — not scored (%d):\n", len(judgmentCalls))
		for _, r := range judgmentCalls {
			fmt.Printf("  [%s] %q -> got %s: %s\n", r.ID, truncate(promptOf(r.goldenCase), 60), r.GotTier, r.Note)
		}
	}
	if verbose {
		fmt.Println("\nAll cases:")
		for _, r := range results {
			mark := "MATCH"
			if r.Subjective {
				mark = "SUBJ "
			} else if !r.Match {
				mark = "MISS "
			}
			fmt.Printf("  %s [%s] expected=%s got=%s\n", mark, r.ID, r.ExpectedTier, r.GotTier)
		}
	}

	return acc
}

// promptOf returns a display string for a case, whether it used the
// single-turn "prompt" shorthand or a full "messages" history.
func promptOf(c goldenCase) string {
	if len(c.Messages) > 0 {
		var parts []string
		for _, m := range c.Messages {
			parts = append(parts, m.Role+": "+m.Text)
		}
		return strings.Join(parts, " | ")
	}
	return c.Prompt
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
