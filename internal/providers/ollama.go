package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OllamaClient talks to a local Ollama install (https://ollama.com) — the
// standard way to run open models (Llama, Mistral, Qwen, ...) on a
// developer's own machine with zero per-token cost. Availability and the
// model list are both discovered live: whatever the user has pulled with
// `ollama pull <model>` shows up automatically, no manual config needed.
type OllamaClient struct {
	BaseURL string // default http://localhost:11434
	HTTP    *http.Client
}

func (c OllamaClient) Kind() Kind { return KindOllama }

// probeClient is a short-timeout client for availability/listing checks so
// "is Ollama running?" never hangs the registry or CLI when it isn't.
func (c OllamaClient) probeClient() *http.Client {
	return &http.Client{Timeout: 1500 * time.Millisecond}
}

func (c OllamaClient) Available(ctx context.Context) (bool, string) {
	models, err := c.ListModels(ctx)
	if err != nil {
		return false, "ollama unreachable at " + c.BaseURL + " (" + err.Error() + ")"
	}
	if len(models) == 0 {
		return false, "ollama running but no models pulled (try: ollama pull llama3.2)"
	}
	return true, fmt.Sprintf("%d model(s) installed", len(models))
}

func (c OllamaClient) ListModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.probeClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("ollama %d", resp.StatusCode)
	}

	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		names = append(names, m.Name)
	}
	return names, nil
}

func (c OllamaClient) Send(ctx context.Context, model, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model":  model,
		"stream": false,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	})

	client := c.HTTP
	if client == nil {
		client = &http.Client{}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("ollama %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("ollama: could not parse response: %w", err)
	}
	return parsed.Message.Content, nil
}
