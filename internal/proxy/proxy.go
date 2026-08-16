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
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/utsavkumar/llm-router/internal/config"
	"github.com/utsavkumar/llm-router/internal/router"
)

// Server is the HTTP proxy.
type Server struct {
	cfg    config.Config
	client *http.Client
	logger *log.Logger
}

// New builds a Server. The http.Client has no overall timeout because
// LLM responses stream for a long time; connection-level timeouts guard
// against a dead upstream instead.
func New(cfg config.Config, logger *log.Logger) *Server {
	return &Server{
		cfg: cfg,
		client: &http.Client{
			Timeout: 0, // streaming: no whole-response deadline
		},
		logger: logger,
	}
}

// Handler returns the router's HTTP mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", s.handleMessages)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	return mux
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
