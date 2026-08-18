// Package cache is a semantic response cache: before paying for a real
// provider call, check whether a sufficiently *similar* prompt (not just
// an identical one) already got answered for the same tier+provider, and
// reuse that answer instead of re-running the query.
//
// Similarity is plain bag-of-words cosine similarity over term frequency
// vectors — no embedding model, no external service, no dependency. It's
// a deliberately simple baseline (same spirit as the router's heuristics):
// good enough to catch near-duplicate phrasing ("what is 15% of 340" vs
// "what's 15 percent of 340"), not a semantic embedding space. Swapping in
// a real embedding model later is a drop-in behind the same Lookup/Store
// signature, same as router's V3 note about the heuristic being a seam.
package cache

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"strings"
	"sync"
	"time"
)

// Entry is one cached prompt/response pair, persisted as one JSON line.
type Entry struct {
	Prompt    string             `json:"prompt"`
	Tier      string             `json:"tier"`
	Provider  string             `json:"provider"`
	Model     string             `json:"model"`
	Response  string             `json:"response"`
	CreatedAt time.Time          `json:"created_at"`
	vector    map[string]float64 // term frequency, not persisted — rebuilt on load
	norm      float64
}

// Cache is a thread-safe, append-only, file-backed store of Entry. Safe
// for concurrent use across requests.
type Cache struct {
	mu        sync.Mutex
	entries   []Entry
	path      string
	threshold float64
	file      *os.File
}

// Config controls whether/how the cache runs.
type Config struct {
	Enabled   bool
	Path      string  // JSONL file the cache persists to
	Threshold float64 // cosine similarity in [0,1] above which a hit counts; e.g. 0.90
}

// Open loads any existing entries from Path (if the file exists) and
// keeps it open for append-only writes. A Cache with Enabled=false is
// still safe to call — Lookup always misses and Store is a no-op — so
// callers don't need to branch on whether caching is on.
func Open(cfg Config) (*Cache, error) {
	c := &Cache{path: cfg.Path, threshold: cfg.Threshold}
	if !cfg.Enabled {
		return c, nil
	}

	if f, err := os.Open(cfg.Path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var e Entry
			if err := json.Unmarshal([]byte(line), &e); err == nil {
				e.vector, e.norm = vectorize(e.Prompt)
				c.entries = append(c.entries, e)
			}
		}
		_ = f.Close()
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	f, err := os.OpenFile(cfg.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	c.file = f
	return c, nil
}

func (c *Cache) Close() error {
	if c.file == nil {
		return nil
	}
	return c.file.Close()
}

// Hit is a successful cache lookup, including the similarity score so
// callers can be transparent about it (e.g. a UI badge showing "97%
// similar to a cached prompt" rather than silently pretending it's fresh).
type Hit struct {
	Entry
	Similarity float64
}

// Lookup returns the best cached entry for the same tier+provider whose
// cosine similarity to prompt is at or above the configured threshold.
// Cache scope is intentionally tier+provider-specific: a "cheap" answer
// and an "expensive" answer to a similar prompt are not interchangeable,
// and neither are two different providers' phrasing/quality.
func (c *Cache) Lookup(prompt, tier, provider string) (Hit, bool) {
	if c == nil || c.file == nil {
		return Hit{}, false
	}
	qVec, qNorm := vectorize(prompt)
	if qNorm == 0 {
		return Hit{}, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	var best Hit
	var found bool
	for _, e := range c.entries {
		if e.Tier != tier || e.Provider != provider {
			continue
		}
		sim := cosine(qVec, qNorm, e.vector, e.norm)
		if sim >= c.threshold && (!found || sim > best.Similarity) {
			best = Hit{Entry: e, Similarity: sim}
			found = true
		}
	}
	return best, found
}

// Store appends a new prompt/response pair to the in-memory index and the
// backing file. Called after a real provider call succeeds.
func (c *Cache) Store(prompt, tier, provider, model, response string) {
	if c == nil || c.file == nil {
		return
	}
	vec, norm := vectorize(prompt)
	e := Entry{
		Prompt: prompt, Tier: tier, Provider: provider, Model: model,
		Response: response, CreatedAt: time.Now(),
		vector: vec, norm: norm,
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = append(c.entries, e)

	line, err := json.Marshal(e) // vector/norm are unexported, so this only writes the persisted fields
	if err != nil {
		return
	}
	_, _ = c.file.Write(append(line, '\n'))
}

// Size returns the number of cached entries, for status/debug display.
func (c *Cache) Size() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// vectorize builds a term-frequency vector and its L2 norm from lowercased
// word tokens. Same "split on non-letters" tokenization as the router
// heuristics, for consistency and because it's simple and dependency-free.
func vectorize(s string) (map[string]float64, float64) {
	vec := map[string]float64{}
	for _, tok := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}) {
		vec[tok]++
	}
	var sumSq float64
	for _, v := range vec {
		sumSq += v * v
	}
	return vec, math.Sqrt(sumSq)
}

func cosine(a map[string]float64, normA float64, b map[string]float64, normB float64) float64 {
	if normA == 0 || normB == 0 {
		return 0
	}
	// Iterate the smaller map for a cheap dot product.
	if len(b) < len(a) {
		a, b = b, a
	}
	var dot float64
	for term, va := range a {
		if vb, ok := b[term]; ok {
			dot += va * vb
		}
	}
	return dot / (normA * normB)
}
