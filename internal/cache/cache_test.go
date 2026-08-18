package cache

import (
	"os"
	"path/filepath"
	"testing"
)

func openTestCache(t *testing.T, threshold float64) *Cache {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cache.jsonl")
	c, err := Open(Config{Enabled: true, Path: path, Threshold: threshold})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// TestNearDuplicatePromptHitsCache is the core promise: two differently
// worded but semantically-near-identical prompts should hit the same
// cache entry, not just byte-identical ones.
func TestNearDuplicatePromptHitsCache(t *testing.T) {
	c := openTestCache(t, 0.75)
	c.Store("what is 15% of 340", "cheap", "anthropic", "haiku", "51")

	hit, ok := c.Lookup("what is 15 percent of 340", "cheap", "anthropic")
	if !ok {
		t.Fatal("expected a cache hit for a near-duplicate phrasing")
	}
	if hit.Response != "51" {
		t.Fatalf("response = %q, want 51", hit.Response)
	}
	if hit.Similarity <= 0 || hit.Similarity > 1 {
		t.Fatalf("similarity out of range: %f", hit.Similarity)
	}
}

// TestUnrelatedPromptMisses proves the cache isn't just always-hit —
// a genuinely different prompt should not match.
func TestUnrelatedPromptMisses(t *testing.T) {
	c := openTestCache(t, 0.75)
	c.Store("what is 15% of 340", "cheap", "anthropic", "haiku", "51")

	if _, ok := c.Lookup("write a haiku about the ocean", "cheap", "anthropic"); ok {
		t.Fatal("expected a miss for an unrelated prompt")
	}
}

// TestCacheIsScopedByTierAndProvider: the same prompt text must not hit
// across a different tier or provider — a cheap-tier local answer and an
// expensive-tier cloud answer to "the same" prompt are not interchangeable.
func TestCacheIsScopedByTierAndProvider(t *testing.T) {
	c := openTestCache(t, 0.75)
	c.Store("summarize this", "cheap", "anthropic", "haiku", "cheap answer")

	if _, ok := c.Lookup("summarize this", "expensive", "anthropic"); ok {
		t.Fatal("must not hit across a different tier")
	}
	if _, ok := c.Lookup("summarize this", "cheap", "gemini"); ok {
		t.Fatal("must not hit across a different provider")
	}
}

// TestDisabledCacheAlwaysMisses: Enabled=false must be a safe no-op, not
// an error — every proxy handler calls Lookup/Store unconditionally.
func TestDisabledCacheAlwaysMisses(t *testing.T) {
	c, err := Open(Config{Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	c.Store("anything", "cheap", "anthropic", "haiku", "response")
	if _, ok := c.Lookup("anything", "cheap", "anthropic"); ok {
		t.Fatal("a disabled cache must never report a hit")
	}
}

// TestCachePersistsAcrossReopen: entries written in one process must be
// loaded back on the next `router serve` start — "store somewhere so we
// don't have to reiterate" only works if it survives a restart.
func TestCachePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.jsonl")

	c1, err := Open(Config{Enabled: true, Path: path, Threshold: 0.75})
	if err != nil {
		t.Fatal(err)
	}
	c1.Store("what is the capital of Peru", "cheap", "anthropic", "haiku", "Lima")
	_ = c1.Close()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected cache file to exist at %s: %v", path, err)
	}

	c2, err := Open(Config{Enabled: true, Path: path, Threshold: 0.75})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c2.Close() })

	hit, ok := c2.Lookup("what's the capital of Peru?", "cheap", "anthropic")
	if !ok {
		t.Fatal("expected the reopened cache to still have the entry")
	}
	if hit.Response != "Lima" {
		t.Fatalf("response = %q, want Lima", hit.Response)
	}
}

// TestNilCacheIsSafe: proxy.New falls back to &cache.Cache{} on an open
// error; calling Lookup/Store on that zero value must not panic.
func TestZeroValueCacheIsSafe(t *testing.T) {
	var c Cache
	if _, ok := c.Lookup("x", "cheap", "anthropic"); ok {
		t.Fatal("zero-value cache must never hit")
	}
	c.Store("x", "cheap", "anthropic", "m", "r") // must not panic
	if c.Size() != 0 {
		t.Fatalf("zero-value cache Size() = %d, want 0", c.Size())
	}
}
