// Command router is a single binary with two faces (guide §4):
//
//	router serve             start the HTTP proxy (the server face)
//	router ask "<prompt>"    send a prompt through a running proxy (CLI face)
//	router route "<prompt>"  print the routing decision only, no upstream call
//
// One binary, several entry points, is a deliberate distribution choice:
// no separate runtime to install, and the CLI just points at localhost
// instead of exposing a port.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/utsavkumar/llm-router/internal/config"
	"github.com/utsavkumar/llm-router/internal/proxy"
	"github.com/utsavkumar/llm-router/internal/router"
)

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}

	var err error
	switch cmd {
	case "serve":
		err = runServe()
	case "route":
		err = runRoute(args)
	case "ask":
		err = runAsk(args)
	case "help", "-h", "--help":
		usage(os.Stdout)
	default:
		usage(os.Stderr)
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// runServe starts the proxy server.
func runServe() error {
	cfg := config.Load()
	if err := cfg.RequireAPIKey(); err != nil {
		return err
	}
	logger := log.New(os.Stdout, "[router] ", log.LstdFlags)
	srv := proxy.New(cfg, logger)

	logger.Printf("listening on %s -> %s (cheap=%s expensive=%s threshold=%d)",
		cfg.Addr, cfg.UpstreamBaseURL,
		cfg.Router.CheapModel, cfg.Router.ExpensiveModel, cfg.Router.WordThreshold)

	return http.ListenAndServe(cfg.Addr, srv.Handler())
}

// runRoute prints the routing decision for a prompt without contacting
// any upstream — no API key required. This is the fastest way to eyeball
// the heuristics (and mirrors what the unit tests assert).
func runRoute(args []string) error {
	prompt, forceTier, err := readPromptArgs(args)
	if err != nil {
		return err
	}
	cfg := config.Load()
	req := router.ChatRequest{
		ForceTier: forceTier,
		Messages:  []router.Message{{Role: "user", Content: json.RawMessage(mustJSON(prompt))}},
	}
	d := router.Route(req, cfg.Router)
	fmt.Printf("tier:   %s\nmodel:  %s\nreason: %s\n", d.Tier, d.Model, d.Reason)
	return nil
}

// runAsk sends a prompt through a running proxy and streams the reply to
// stdout, printing the routing headers to stderr first.
func runAsk(args []string) error {
	prompt, forceTier, err := readPromptArgs(args)
	if err != nil {
		return err
	}
	base := getenv("ROUTER_URL", "http://localhost:8080")

	body := map[string]any{
		"model":      "auto", // ignored; the proxy picks the real model
		"max_tokens": 1024,
		"stream":     true,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
	}
	if forceTier != "" {
		body["force_tier"] = forceTier
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
		strings.TrimRight(base, "/")+"/v1/messages", bytes.NewReader(mustJSON(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	fmt.Fprintf(os.Stderr, "[routed] tier=%s model=%s reason=%q\n",
		resp.Header.Get("X-Router-Tier"),
		resp.Header.Get("X-Router-Model"),
		resp.Header.Get("X-Router-Reason"))

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("proxy returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	// Print the raw SSE stream so streaming is visible token-by-token.
	_, err = io.Copy(os.Stdout, resp.Body)
	fmt.Println()
	return err
}

// readPromptArgs pulls the prompt from a positional arg, or from stdin if
// none is given, and recognizes a leading `--tier cheap|expensive` flag.
func readPromptArgs(args []string) (prompt, forceTier string, err error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--tier", "-tier":
			if i+1 >= len(args) {
				return "", "", fmt.Errorf("--tier needs a value (cheap|expensive)")
			}
			forceTier = args[i+1]
			i++
		default:
			positional = append(positional, args[i])
		}
	}

	if len(positional) > 0 {
		return strings.Join(positional, " "), forceTier, nil
	}

	// No positional prompt: read stdin.
	info, _ := os.Stdin.Stat()
	if (info.Mode() & os.ModeCharDevice) == 0 {
		var sb strings.Builder
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			sb.WriteString(sc.Text())
			sb.WriteByte('\n')
		}
		if s := strings.TrimSpace(sb.String()); s != "" {
			return s, forceTier, nil
		}
	}
	return "", "", fmt.Errorf("no prompt given (pass it as an argument or pipe it via stdin)")
}

func usage(w io.Writer) {
	fmt.Fprint(w, `router — LLM routing proxy (V1)

Usage:
  router serve                    start the HTTP proxy server
  router route "<prompt>"         print the routing decision only (no API key needed)
  router ask "<prompt>"           send a prompt through a running proxy and stream the reply

Flags (route/ask):
  --tier cheap|expensive          force a tier, bypassing the heuristics

Environment:
  ANTHROPIC_API_KEY               upstream key (required for `+"`serve`"+`)
  ANTHROPIC_BASE_URL              upstream base URL (default https://api.anthropic.com)
  ROUTER_ADDR                     listen address (default :8080)
  ROUTER_CHEAP_MODEL              model backing the cheap tier
  ROUTER_EXPENSIVE_MODEL          model backing the expensive tier
  ROUTER_WORD_THRESHOLD           word count above which a request is expensive (default 400)
  ROUTER_URL                      proxy URL used by `+"`ask`"+` (default http://localhost:8080)
`)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
