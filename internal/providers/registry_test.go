package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testConfig(ollamaURL string, preferLocal bool, expensiveProvider Kind) Config {
	return Config{
		AnthropicAPIKey:         "test-key",
		AnthropicBaseURL:        "https://unused.example",
		AnthropicVersion:        "2023-06-01",
		AnthropicCheapModel:     "anthropic-cheap",
		AnthropicExpensiveModel: "anthropic-expensive",

		GeminiAPIKey:         "gemini-key",
		GeminiBaseURL:        "https://unused.example",
		GeminiCheapModel:     "gemini-cheap",
		GeminiExpensiveModel: "gemini-expensive",

		OllamaBaseURL: ollamaURL,

		ExpensiveProvider: expensiveProvider,
		PreferLocal:       preferLocal,
	}
}

func ollamaStub(t *testing.T, models []string) *httptest.Server {
	t.Helper()
	type tagsModel struct {
		Name string `json:"name"`
	}
	var list []tagsModel
	for _, m := range models {
		list = append(list, tagsModel{Name: m})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"models": list})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestResolveCheapPrefersLocalWhenAvailable is the core promise of the
// "route to whatever's installed locally" feature: with PreferLocal on
// and an Ollama model actually installed, the cheap tier goes local, free
// of any cloud call.
func TestResolveCheapPrefersLocalWhenAvailable(t *testing.T) {
	ollama := ollamaStub(t, []string{"llama3.2"})
	reg := New(testConfig(ollama.URL, true, KindAnthropic))

	provider, model, _, err := reg.Resolve(context.Background(), TierCheap, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if provider != KindOllama || model != "llama3.2" {
		t.Fatalf("got provider=%s model=%s, want ollama/llama3.2", provider, model)
	}
}

// TestResolveCheapFallsBackWithoutLocal: no Ollama reachable => falls back
// to the configured cheap cloud model instead of erroring.
func TestResolveCheapFallsBackWithoutLocal(t *testing.T) {
	reg := New(testConfig("http://127.0.0.1:1", true, KindAnthropic)) // nothing listens here

	provider, model, _, err := reg.Resolve(context.Background(), TierCheap, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if provider != KindAnthropic || model != "anthropic-cheap" {
		t.Fatalf("got provider=%s model=%s, want anthropic/anthropic-cheap", provider, model)
	}
}

// TestResolveCheapIgnoresLocalWhenDisabled: PreferLocal=false must never
// route to Ollama even if a model is installed.
func TestResolveCheapIgnoresLocalWhenDisabled(t *testing.T) {
	ollama := ollamaStub(t, []string{"llama3.2"})
	reg := New(testConfig(ollama.URL, false, KindAnthropic))

	provider, _, _, err := reg.Resolve(context.Background(), TierCheap, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if provider != KindAnthropic {
		t.Fatalf("got provider=%s, want anthropic (PreferLocal disabled)", provider)
	}
}

// TestResolveExpensiveNeverGoesLocal: the expensive tier always uses the
// configured cloud provider, regardless of what's installed locally.
func TestResolveExpensiveNeverGoesLocal(t *testing.T) {
	ollama := ollamaStub(t, []string{"llama3.2"})

	cases := []struct {
		provider  Kind
		wantModel string
	}{
		{KindAnthropic, "anthropic-expensive"},
		{KindGemini, "gemini-expensive"},
	}
	for _, c := range cases {
		reg := New(testConfig(ollama.URL, true, c.provider))
		provider, model, _, err := reg.Resolve(context.Background(), TierExpensive, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if provider != c.provider || model != c.wantModel {
			t.Fatalf("expensive provider=%s: got provider=%s model=%s, want %s/%s",
				c.provider, provider, model, c.provider, c.wantModel)
		}
	}
}

// TestResolveForceModelOverridesEverything is the "switch to the model
// itself" escape hatch: an explicit force_provider/force_model bypasses
// tier logic entirely, even for the cheap tier with a local model ready.
func TestResolveForceModelOverridesEverything(t *testing.T) {
	ollama := ollamaStub(t, []string{"llama3.2"})
	reg := New(testConfig(ollama.URL, true, KindAnthropic))

	provider, model, _, err := reg.Resolve(context.Background(), TierCheap, KindGemini, "gemini-expensive")
	if err != nil {
		t.Fatal(err)
	}
	if provider != KindGemini || model != "gemini-expensive" {
		t.Fatalf("got provider=%s model=%s, want gemini/gemini-expensive", provider, model)
	}
}

// TestResolveForceModelWithoutProviderErrors: force_model needs a
// force_provider alongside it — a bare model name is ambiguous across
// three providers.
func TestResolveForceModelWithoutProviderErrors(t *testing.T) {
	reg := New(testConfig("http://127.0.0.1:1", true, KindAnthropic))
	if _, _, _, err := reg.Resolve(context.Background(), TierCheap, "", "some-model"); err == nil {
		t.Fatal("expected an error for force_model without force_provider, got nil")
	}
}

// TestListReportsAvailability sanity-checks the registry listing used by
// the frontend and `router model`: Anthropic/Gemini available (keys set),
// Ollama's installed model listed and available.
func TestListReportsAvailability(t *testing.T) {
	ollama := ollamaStub(t, []string{"llama3.2", "mistral"})
	reg := New(testConfig(ollama.URL, true, KindAnthropic))

	models := reg.List(context.Background())
	seen := map[string]ModelInfo{}
	for _, m := range models {
		seen[string(m.Provider)+"/"+m.ID] = m
	}

	if !seen["anthropic/anthropic-cheap"].Available {
		t.Error("anthropic cheap model should be available (key set)")
	}
	if !seen["gemini/gemini-expensive"].Available {
		t.Error("gemini expensive model should be available (key set)")
	}
	if !seen["ollama/llama3.2"].Available || !seen["ollama/mistral"].Available {
		t.Error("both installed ollama models should be listed as available")
	}
}
