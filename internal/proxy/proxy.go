// Package proxy is the I/O half of the system: it parses the incoming
// request, asks the router for a decision, rewrites only the model field,
// forwards to the real upstream with the server-held key, and streams the
// response back token-by-token.
//
// All routing *logic* lives in package router; this package must contain
// none of it (guide §4).
package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/utsavkumar/llm-router/internal/cache"
	"github.com/utsavkumar/llm-router/internal/config"
	"github.com/utsavkumar/llm-router/internal/providers"
	"github.com/utsavkumar/llm-router/internal/router"
)

// Server is the HTTP proxy.
type Server struct {
	cfg      config.Config
	client   *http.Client
	logger   *log.Logger
	registry *providers.Registry
	cache    *cache.Cache
	webIndex []byte // demo frontend HTML, nil if none embedded
}

// New builds a Server. The http.Client has no overall timeout because
// LLM responses stream for a long time; connection-level timeouts guard
// against a dead upstream instead.
func New(cfg config.Config, logger *log.Logger) *Server {
	c, err := cache.Open(cfg.Cache)
	if err != nil {
		logger.Printf("semantic cache disabled: could not open %s: %v", cfg.Cache.Path, err)
		c = &cache.Cache{} // zero value: Lookup always misses, Store is a no-op
	}
	return &Server{
		cfg: cfg,
		client: &http.Client{
			Timeout: 0, // streaming: no whole-response deadline
		},
		logger:   logger,
		registry: providers.New(cfg.Providers),
		cache:    c,
	}
}

// Close releases resources the server opened (currently: the cache file).
func (s *Server) Close() error {
	return s.cache.Close()
}

// WithWebUI attaches the embedded demo frontend, served at "/". Optional:
// a Server built without this call still serves the API with no page
// mounted at "/".
func (s *Server) WithWebUI(indexHTML []byte) *Server {
	s.webIndex = indexHTML
	return s
}

// Handler returns the router's HTTP mux. /v1/route, /v1/decide, and
// /v1/models carry permissive CORS headers: intended callers include the
// hosted web frontend (a different origin once deployed, e.g. Vercel
// calling a Render-hosted API) and the browser extension's content script
// (which runs on whatever third-party chat site the user has open). None
// of that is protected by a same-origin policy in the first place — the
// API key stays server-held either way, and these endpoints don't accept
// or expose credentials, so there's no cross-origin secret to leak.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", s.handleMessages)
	mux.HandleFunc("POST /v1/route", withCORS(s.handleRoute))
	mux.HandleFunc("OPTIONS /v1/route", withCORS(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	mux.HandleFunc("POST /v1/decide", withCORS(s.handleDecide))
	mux.HandleFunc("OPTIONS /v1/decide", withCORS(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	mux.HandleFunc("GET /v1/models", withCORS(s.handleModels))
	mux.HandleFunc("GET /healthz", s.handleHealth)
	if s.webIndex != nil {
		mux.HandleFunc("GET /", s.handleIndex)
	}
	return mux
}

func withCORS(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		h(w, r)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(s.webIndex)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"status":"ok"}`)
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	// 1. Read the raw body exactly once.
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "could not read request body: "+err.Error())
		return
	}
	_ = r.Body.Close()

	// 2a. Parse into a generic map so EVERY field the caller sent is
	//     preserved on forward — rebuilding JSON from a narrow struct is a
	//     classic proxy bug that silently drops tools/system/images
	//     (guide §5, step 2).
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		s.writeError(w, http.StatusBadRequest, "request body is not valid JSON: "+err.Error())
		return
	}

	// 2b. Parse the same bytes again into the narrow typed view the
	//     router needs. If this fails we do NOT abort — we fail safe to
	//     the expensive tier (PRD 7) and still forward.
	var typed router.ChatRequest
	if err := json.Unmarshal(raw, &typed); err != nil {
		typed = router.ChatRequest{ForceTier: "expensive"}
	}

	// 3. Pure routing decision — no I/O.
	decision := router.Route(typed, s.cfg.Router)

	// 4. Rewrite ONLY the model. Strip force_tier: it is a router-specific
	//    field and would make the real Anthropic API reject the request.
	envelope["model"] = decision.Model
	delete(envelope, "force_tier")

	streaming, _ := envelope["stream"].(bool)

	rewritten, err := json.Marshal(envelope)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "could not re-marshal request: "+err.Error())
		return
	}

	// 5. Forward upstream with the server-held key.
	upstream, err := s.forward(r, rewritten)
	if err != nil {
		// Upstream unreachable: report it, don't pretend success.
		s.writeError(w, http.StatusBadGateway, "upstream request failed: "+err.Error())
		s.log(decision, streaming, 0, err)
		return
	}
	defer upstream.Body.Close()

	// 6. Routing metadata on every response, set BEFORE the body is
	//    written (headers can't change once streaming starts).
	h := w.Header()
	h.Set("X-Router-Tier", string(decision.Tier))
	h.Set("X-Router-Model", decision.Model)
	h.Set("X-Router-Reason", decision.Reason)
	if ct := upstream.Header.Get("Content-Type"); ct != "" {
		h.Set("Content-Type", ct)
	}
	if reqID := upstream.Header.Get("Request-Id"); reqID != "" {
		h.Set("X-Upstream-Request-Id", reqID)
	}
	w.WriteHeader(upstream.StatusCode)

	// 7. Stream the body back with an explicit Flush after every chunk —
	//    without this, Go buffers and the client gets nothing until the
	//    whole response is done, defeating streaming (guide §5, step 5).
	s.stream(w, upstream.Body)

	s.log(decision, streaming, upstream.StatusCode, nil)
}

// routeRequest is the body shape for POST /v1/route: the same
// tier-relevant fields router.ChatRequest already parses, plus two
// optional multi-provider escape hatches. It is intentionally simpler
// than the full Anthropic Messages shape — this endpoint powers the demo
// frontend and simple ask/route use, not a second full passthrough.
type routeRequest struct {
	router.ChatRequest
	ForceProvider string `json:"force_provider"`
	ForceModel    string `json:"force_model"`
}

type routeResponse struct {
	Tier       string  `json:"tier"`
	Provider   string  `json:"provider"`
	Model      string  `json:"model"`
	Reason     string  `json:"reason"`
	Text       string  `json:"text"`
	LatencyMS  int64   `json:"latency_ms"`
	CacheHit   bool    `json:"cache_hit"`
	Similarity float64 `json:"similarity,omitempty"`
}

// handleRoute is the multi-provider demo path: run the same tier
// heuristics as /v1/messages, then resolve that tier (or an explicit
// force_provider/force_model override) to a concrete provider — Anthropic,
// Gemini, or a locally installed Ollama model. Before paying for a real
// call, check the semantic cache for a similar-enough prior prompt to the
// same tier+provider and reuse it; otherwise call the provider for real
// and cache the result. Non-streaming by design (simplicity over the full
// SSE passthrough that /v1/messages already provides for Anthropic).
func (s *Server) handleRoute(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "could not read request body: "+err.Error())
		return
	}
	_ = r.Body.Close()

	var req routeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "request body is not valid JSON: "+err.Error())
		return
	}

	decision := router.Route(req.ChatRequest, s.cfg.Router)
	prompt := router.FlattenPrompt(req.ChatRequest)
	if prompt == "" {
		s.writeError(w, http.StatusBadRequest, "no prompt text found in messages")
		return
	}

	ctx := r.Context()
	provider, model, resolveReason, err := s.registry.Resolve(ctx, providers.Tier(decision.Tier), providers.Kind(req.ForceProvider), req.ForceModel)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if hit, ok := s.cache.Lookup(prompt, string(decision.Tier), string(provider)); ok {
		s.logger.Printf("route tier=%s provider=%s model=%s cache=hit similarity=%.3f",
			decision.Tier, provider, model, hit.Similarity)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(routeResponse{
			Tier: string(decision.Tier), Provider: string(provider), Model: hit.Model,
			Reason: decision.Reason + "; " + resolveReason + fmt.Sprintf("; served from cache (%.0f%% similar to a prior prompt)", hit.Similarity*100),
			Text:   hit.Response, LatencyMS: 0, CacheHit: true, Similarity: hit.Similarity,
		})
		return
	}

	start := time.Now()
	result, err := s.registry.Dispatch(ctx, provider, model, prompt)
	latency := time.Since(start)
	if err != nil {
		s.logger.Printf("route tier=%s provider=%s model=%s err=%q", decision.Tier, provider, model, err.Error())
		s.writeError(w, http.StatusBadGateway, string(provider)+" call failed: "+err.Error())
		return
	}

	s.cache.Store(prompt, string(decision.Tier), string(provider), model, result.Text)

	s.logger.Printf("route tier=%s provider=%s model=%s latency_ms=%d cache=miss reason=%q",
		decision.Tier, provider, model, result.LatencyMS, resolveReason)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(routeResponse{
		Tier:      string(decision.Tier),
		Provider:  string(provider),
		Model:     model,
		Reason:    decision.Reason + "; " + resolveReason,
		Text:      result.Text,
		LatencyMS: latency.Milliseconds(),
		CacheHit:  false,
	})
}

// decideResponse is the payload for POST /v1/decide: routing metadata
// only, no generation call. This is what the browser extension calls —
// it fires on every "analyze this prompt" click, so it must never itself
// spend API credits; the extension is advisory-only (it recommends, the
// host page's own chat UI still generates the actual reply).
type decideResponse struct {
	Tier     string `json:"tier"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Reason   string `json:"reason"`
}

func (s *Server) handleDecide(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "could not read request body: "+err.Error())
		return
	}
	_ = r.Body.Close()

	var req routeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "request body is not valid JSON: "+err.Error())
		return
	}

	decision := router.Route(req.ChatRequest, s.cfg.Router)
	provider, model, resolveReason, err := s.registry.Resolve(r.Context(), providers.Tier(decision.Tier), providers.Kind(req.ForceProvider), req.ForceModel)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(decideResponse{
		Tier:     string(decision.Tier),
		Provider: string(provider),
		Model:    model,
		Reason:   decision.Reason + "; " + resolveReason,
	})
}

// handleModels lists every known model across every configured/detected
// provider, for the frontend's model picker and the `router model` CLI's
// server-backed variant.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	models := s.registry.List(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
}

// forward builds and sends the upstream request. The caller's own
// Authorization / x-api-key are ignored: we always inject the
// server-held key so callers never need a real upstream key (PRD 7).
func (s *Server) forward(orig *http.Request, body []byte) (*http.Response, error) {
	url := strings.TrimRight(s.cfg.UpstreamBaseURL, "/") + "/v1/messages"
	req, err := http.NewRequestWithContext(orig.Context(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", s.cfg.APIKey)

	// Respect a caller-supplied anthropic-version if present; else default.
	if v := orig.Header.Get("anthropic-version"); v != "" {
		req.Header.Set("anthropic-version", v)
	} else {
		req.Header.Set("anthropic-version", s.cfg.AnthropicVersion)
	}
	// Pass through beta opt-ins if the caller set any.
	if beta := orig.Header.Get("anthropic-beta"); beta != "" {
		req.Header.Set("anthropic-beta", beta)
	}
	req.Header.Set("Accept", orig.Header.Get("Accept"))

	return s.client.Do(req)
}

// stream copies upstream -> client, flushing after each read so tokens
// arrive incrementally.
func (s *Server) stream(w http.ResponseWriter, body io.Reader) {
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 8*1024)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return // client went away
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return // io.EOF or upstream error: done streaming
		}
	}
}

func (s *Server) writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "error",
		"error": map[string]string{
			"type":    "router_error",
			"message": msg,
		},
	})
}

func (s *Server) log(d router.Decision, streaming bool, status int, err error) {
	if err != nil {
		s.logger.Printf("route tier=%s model=%s streaming=%t upstream=error reason=%q err=%q",
			d.Tier, d.Model, streaming, d.Reason, err.Error())
		return
	}
	s.logger.Printf("route tier=%s model=%s streaming=%t upstream=%d reason=%q",
		d.Tier, d.Model, streaming, status, d.Reason)
}
