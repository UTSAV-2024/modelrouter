package proxy

import (
	"bufio"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/utsavkumar/llm-router/internal/config"
	"github.com/utsavkumar/llm-router/internal/providers"
	"github.com/utsavkumar/llm-router/internal/router"
)

// newTestServer wires the proxy to a mock upstream and returns both the
// proxy test server and a channel that receives the exact JSON body the
// upstream saw (so we can assert on rewrite/preservation).
func newTestServer(t *testing.T, upstream http.HandlerFunc) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)

	cfg := config.Config{
		UpstreamBaseURL:  up.URL,
		APIKey:           "test-key",
		AnthropicVersion: "2023-06-01",
		Router: router.Config{
			CheapModel:     "cheap-model",
			ExpensiveModel: "expensive-model",
			WordThreshold:  400,
		},
	}
	srv := New(cfg, log.New(io.Discard, "", 0))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// TestForwardRewritesModelAndPreservesFields checks the core proxy
// contract: only `model` changes, `force_tier` is stripped, everything
// else the caller sent survives, and the server-held key is injected.
func TestForwardRewritesModelAndPreservesFields(t *testing.T) {
	var seenBody map[string]any
	var seenKey, seenVersion string

	ts := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.Header.Get("x-api-key")
		seenVersion = r.Header.Get("anthropic-version")
		_ = json.NewDecoder(r.Body).Decode(&seenBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	// Caller sends a cheap-looking request plus extra fields that must be
	// preserved untouched, and a force_tier that must be stripped.
	reqBody := `{
		"model": "auto",
		"max_tokens": 512,
		"system": "you are helpful",
		"force_tier": "expensive",
		"tools": [{"name": "get_weather"}],
		"messages": [{"role": "user", "content": "hi"}]
	}`
	resp, err := http.Post(ts.URL+"/v1/messages", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// force_tier=expensive => model rewritten to the expensive model.
	if resp.Header.Get("X-Router-Tier") != "expensive" {
		t.Fatalf("X-Router-Tier = %q, want expensive", resp.Header.Get("X-Router-Tier"))
	}
	if resp.Header.Get("X-Router-Model") != "expensive-model" {
		t.Fatalf("X-Router-Model = %q, want expensive-model", resp.Header.Get("X-Router-Model"))
	}

	// Upstream must have seen the rewritten model...
	if seenBody["model"] != "expensive-model" {
		t.Fatalf("upstream model = %v, want expensive-model", seenBody["model"])
	}
	// ...no force_tier leaked to the real API...
	if _, ok := seenBody["force_tier"]; ok {
		t.Fatal("force_tier was forwarded upstream; it must be stripped")
	}
	// ...and every other field preserved.
	if seenBody["max_tokens"].(float64) != 512 {
		t.Fatalf("max_tokens not preserved: %v", seenBody["max_tokens"])
	}
	if seenBody["system"] != "you are helpful" {
		t.Fatalf("system not preserved: %v", seenBody["system"])
	}
	if _, ok := seenBody["tools"]; !ok {
		t.Fatal("tools field dropped")
	}
	// Server-held key injected; caller never supplied one.
	if seenKey != "test-key" {
		t.Fatalf("x-api-key = %q, want test-key", seenKey)
	}
	if seenVersion != "2023-06-01" {
		t.Fatalf("anthropic-version = %q, want default", seenVersion)
	}
}

// TestStreamingIsIncremental proves tokens are flushed as they arrive,
// not buffered until the upstream finishes. The mock upstream emits two
// SSE chunks with a gap; the client must observe the first chunk before
// the second is even sent.
func TestStreamingIsIncremental(t *testing.T) {
	release := make(chan struct{})
	ts := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Error("upstream ResponseWriter is not a Flusher")
			return
		}
		_, _ = io.WriteString(w, "data: chunk-1\n\n")
		fl.Flush()
		<-release // hold the second chunk until the client has the first
		_, _ = io.WriteString(w, "data: chunk-2\n\n")
		fl.Flush()
	})

	resp, err := http.Get(ts.URL + "/healthz") // warm the client/transport
	if err == nil {
		resp.Body.Close()
	}

	r, err := http.Post(ts.URL+"/v1/messages", "application/json",
		strings.NewReader(`{"model":"auto","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()

	if ct := r.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	br := bufio.NewReader(r.Body)
	first := make(chan string, 1)
	go func() {
		line, _ := br.ReadString('\n')
		first <- line
	}()

	select {
	case line := <-first:
		if !strings.Contains(line, "chunk-1") {
			t.Fatalf("first line = %q, want chunk-1", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not receive first chunk before second was sent: streaming is buffered")
	}

	// We got chunk-1 while chunk-2 is still held => genuinely incremental.
	close(release)
	rest, _ := io.ReadAll(br)
	if !strings.Contains(string(rest), "chunk-2") {
		t.Fatalf("did not receive chunk-2, got %q", rest)
	}
}

// TestModelsEndpointListsProviders checks GET /v1/models surfaces every
// provider's availability, matching what the frontend and `router model`
// rely on.
func TestModelsEndpointListsProviders(t *testing.T) {
	cfg := config.Config{
		Router: router.Config{CheapModel: "cheap-model", ExpensiveModel: "expensive-model", WordThreshold: 400},
		Providers: providers.Config{
			AnthropicAPIKey:         "test-key",
			AnthropicCheapModel:     "cheap-model",
			AnthropicExpensiveModel: "expensive-model",
			GeminiCheapModel:        "gemini-cheap",
			GeminiExpensiveModel:    "gemini-expensive",
			OllamaBaseURL:           "http://127.0.0.1:1", // nothing listens here
		},
	}
	srv := New(cfg, log.New(io.Discard, "", 0))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Get(ts.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var body struct {
		Models []providers.ModelInfo `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}

	var anthropicAvailable, geminiAvailable bool
	for _, m := range body.Models {
		if m.Provider == providers.KindAnthropic && m.Available {
			anthropicAvailable = true
		}
		if m.Provider == providers.KindGemini && m.Available {
			geminiAvailable = true
		}
	}
	if !anthropicAvailable {
		t.Error("anthropic should be reported available (key set)")
	}
	if geminiAvailable {
		t.Error("gemini should be reported unavailable (no key set)")
	}
}

// TestRouteEndpointDispatchesAndNormalizes checks POST /v1/route end to
// end: it runs the tier heuristics, resolves a provider, calls it, and
// returns one normalized JSON reply instead of a raw provider payload.
func TestRouteEndpointDispatchesAndNormalizes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"15% of 340 is 51"}]}`)
	}))
	t.Cleanup(upstream.Close)

	cfg := config.Config{
		Router: router.Config{CheapModel: "cheap-model", ExpensiveModel: "expensive-model", WordThreshold: 400},
		Providers: providers.Config{
			AnthropicAPIKey:         "test-key",
			AnthropicBaseURL:        upstream.URL,
			AnthropicVersion:        "2023-06-01",
			AnthropicCheapModel:     "cheap-model",
			AnthropicExpensiveModel: "expensive-model",
			OllamaBaseURL:           "http://127.0.0.1:1", // no local models => stays on cloud
			PreferLocal:             true,
		},
	}
	srv := New(cfg, log.New(io.Discard, "", 0))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	reqBody := `{"messages":[{"role":"user","content":"what is 15% of 340"}]}`
	resp, err := http.Post(ts.URL+"/v1/route", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body = %s", resp.StatusCode, b)
	}

	var got struct {
		Tier     string `json:"tier"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Text     string `json:"text"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Tier != "cheap" {
		t.Errorf("tier = %q, want cheap", got.Tier)
	}
	if got.Provider != "anthropic" || got.Model != "cheap-model" {
		t.Errorf("provider/model = %s/%s, want anthropic/cheap-model", got.Provider, got.Model)
	}
	if got.Text != "15% of 340 is 51" {
		t.Errorf("text = %q, not normalized from upstream content blocks", got.Text)
	}
}

// TestInvalidJSONRejected: a non-JSON body is a 400, not a silent forward.
func TestInvalidJSONRejected(t *testing.T) {
	ts := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called for invalid JSON")
	})
	resp, err := http.Post(ts.URL+"/v1/messages", "application/json", strings.NewReader("not json"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}
