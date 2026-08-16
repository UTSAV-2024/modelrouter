# LLM Routing Proxy — V1

A drop-in proxy that sits in front of the Anthropic Messages API, inspects
each request, and forwards it to the **cheapest model tier that can
plausibly handle it** — transparently, with an explicit override for
callers who want to bypass routing.

> This is a focused, honestly-scoped learning build, not a competitor to
> LiteLLM / Portkey / Bifrost / Azure Model Router. The wedge is: rule-based
> routing, built by hand so every decision is explainable, CLI-first, one
> static binary. See [`docs`](#scope) for what's deliberately out of scope.

## Architecture

```
 client (curl,     ┌─────────────┐   /v1/messages    ┌──────────────────┐
 SDK, CLI) ───────▶│  Go proxy   │──────────────────▶│  Anthropic API   │
                   │  (I/O only) │◀──────────────────│  (real upstream) │
                   └──────┬──────┘   streamed SSE     └──────────────────┘
                          │ ChatRequest -> Decision
                          ▼
                   ┌─────────────┐
                   │   router    │  pure function, no network/HTTP:
                   │  (pure pkg) │  {model, tier, reason}
                   └─────────────┘
```

The split is deliberate:

- **`internal/router`** — pure logic. No network, no HTTP. `Route()` is a
  pure function, so it is trivially unit-tested, and it is the exact seam
  where a learned classifier (V3) will later drop in behind the same
  signature without touching the proxy.
- **`internal/proxy`** — all the I/O: read the body, ask the router,
  rewrite only `model`, forward with the server-held key, stream back.
- **`cmd/router`** — one binary, three faces: `serve`, `route`, `ask`.

### Three details worth knowing (they're the point of the exercise)

1. **The body is parsed twice** — once into a narrow typed `ChatRequest`
   (just the fields routing needs) and once into a generic `map[string]any`.
   The map is what gets forwarded, so every field the caller sent (tools,
   system prompt, images, metadata) survives untouched. Rebuilding JSON from
   a narrow struct is a classic proxy bug that silently drops fields.
2. **Every streamed chunk is explicitly `Flush()`ed.** Without this, Go
   buffers and the client gets nothing until the whole response finishes —
   which defeats streaming. The integration test asserts a chunk arrives
   before the next is even sent.
3. **`router` has no HTTP dependency** so routing is deterministic and
   unit-testable in isolation, and swappable later.

## Routing heuristics (V1)

| Signal | Rule |
|---|---|
| `force_tier` set (`cheap`/`expensive`) | caller wins, bypasses everything |
| code fence <code>```</code> present | → expensive |
| complexity keyword/phrase (architecture, debug, trade-off, …) | → expensive |
| word count > `ROUTER_WORD_THRESHOLD` (default 400) | → expensive |
| none of the above | → cheap |

This is a **heuristic baseline, not a validated classifier** — there's no
accuracy number yet because there's no labeled eval set yet. When routing is
uncertain (unparseable request, unrecognized `force_tier`) it **fails safe
to the expensive tier**, never silently downgrades.

## Quick start

```bash
go build -o router ./cmd/router

# 1. See a routing decision — no API key needed:
./router route "what is 15% of 340"          # -> cheap
./router route 'fix this ```go … ```'          # -> expensive
./router route --tier cheap "anything"         # -> forced cheap

# 2. Run the proxy (needs a key):
export ANTHROPIC_API_KEY=sk-ant-...
./router serve                                 # listens on :8080

# 3. Point any Anthropic client at it, or use the built-in CLI:
./router ask "summarize this paragraph in one line"
```

Drop-in for the SDK — just change `base_url`:

```python
from anthropic import Anthropic
client = Anthropic(base_url="http://localhost:8080", api_key="unused")
# the proxy holds the real key; the caller's key is ignored
```

Every response carries `X-Router-Tier`, `X-Router-Model`, and
`X-Router-Reason` headers, and every decision is logged to stdout.

## Configuration

All via environment variables (see [`.env.example`](.env.example)); nothing
is hardcoded. `ANTHROPIC_API_KEY` is the only one required for `serve`.

## Tests

```bash
go test ./...
```

- `internal/router` — the five documented heuristic cases + system/array
  content extraction.
- `internal/proxy` — model rewrite, `force_tier` stripping, field
  preservation, server-key injection, incremental streaming, invalid-JSON
  rejection.

## Scope

**In (V1):** single Anthropic upstream, two-tier rule-based routing,
streaming passthrough, shared CLI/server binary, per-request decision logs.

**Out, on purpose:** semantic cache (V2, highest-value next step),
multi-provider (V2/V3), learned classifier (V3, needs labeled data), savings
dashboard (V2), MCP server (V2), browser extension (V4, advisory-only),
auth / multi-tenant billing (only if real users need it).
