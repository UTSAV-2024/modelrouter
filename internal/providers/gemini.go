package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// GeminiClient calls the Google Generative Language API
// (generativelanguage.googleapis.com), Google's cloud alternative to
// Anthropic. Included alongside Anthropic so the router can pick whichever
// cloud provider is actually configured, not just Anthropic.
type GeminiClient struct {
	APIKey  string
	BaseURL string // default https://generativelanguage.googleapis.com/v1beta
	HTTP    *http.Client
}

func (c GeminiClient) Kind() Kind { return KindGemini }

func (c GeminiClient) Available(_ context.Context) (bool, string) {
	if strings.TrimSpace(c.APIKey) == "" {
		return false, "GEMINI_API_KEY not set"
	}
	return true, "configured"
}

func (c GeminiClient) ListModels(_ context.Context) ([]string, error) {
	return nil, nil
}

func (c GeminiClient) Send(ctx context.Context, model, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]any{{"text": prompt}}},
		},
	})

	base := strings.TrimRight(c.BaseURL, "/")
	endpoint := fmt.Sprintf("%s/models/%s:generateContent?key=%s", base, model, url.QueryEscape(c.APIKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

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
		return "", fmt.Errorf("gemini %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("gemini: could not parse response: %w", err)
	}
	var b strings.Builder
	for _, cand := range parsed.Candidates {
		for _, p := range cand.Content.Parts {
			b.WriteString(p.Text)
		}
	}
	return b.String(), nil
}
