package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// AnthropicClient calls the real Anthropic Messages API non-streaming.
// It reuses the same server-held key and base URL as the /v1/messages
// passthrough — this is a second, simpler caller for the multi-provider
// demo path, not a replacement for that passthrough.
type AnthropicClient struct {
	APIKey  string
	BaseURL string // e.g. https://api.anthropic.com
	Version string // anthropic-version header
	HTTP    *http.Client
}

func (c AnthropicClient) Kind() Kind { return KindAnthropic }

func (c AnthropicClient) Available(_ context.Context) (bool, string) {
	if strings.TrimSpace(c.APIKey) == "" {
		return false, "ANTHROPIC_API_KEY not set"
	}
	return true, "configured"
}

// ListModels returns nothing dynamic — Anthropic has no public "list
// installed models" concept relevant here; the configured cheap/expensive
// model IDs are what the registry already knows about.
func (c AnthropicClient) ListModels(_ context.Context) ([]string, error) {
	return nil, nil
}

func (c AnthropicClient) Send(ctx context.Context, model, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model":      model,
		"max_tokens": 1024,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	})

	url := strings.TrimRight(c.BaseURL, "/") + "/v1/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.APIKey)
	req.Header.Set("anthropic-version", c.Version)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("anthropic %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("anthropic: could not parse response: %w", err)
	}
	var b strings.Builder
	for _, blk := range parsed.Content {
		if blk.Type == "text" {
			b.WriteString(blk.Text)
		}
	}
	return b.String(), nil
}
