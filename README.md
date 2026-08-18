# LLM Routing Proxy

A drop-in proxy that sits in front of the Anthropic Messages API, inspects
each request, and forwards it to the **cheapest model tier that can
plausibly handle it** — transparently, with an explicit override for
callers who want to bypass routing.

It now also routes *across providers*, not just across Anthropic models:
Anthropic, Google Gemini, and any model installed locally via
[Ollama](https://ollama.com) are all candidates, and the cheap tier
prefers a free local model when one is installed. A demo web UI is bundled
into the binary so you can see a request come in, watch the routing
decision, and see which provider/model actually answered.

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
- **`internal/providers`** — the multi-backend dispatch layer. Where
  `router` decides *which tier*, this decides *which concrete provider +
  model* serves that tier — Anthropic, Gemini, or a locally installed
  Ollama model — and knows how to call each one and normalize the reply.
- **`web`** — the demo frontend, embedded into the binary via `go:embed`
  so there's still nothing to deploy separately.
- **`cmd/router`** — one binary, four faces: `serve`, `route`, `ask`, `model`.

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

## Multi-provider routing

The heuristics above decide a *tier* (cheap/expensive). A second, separate
step decides which *provider* actually serves that tier:

| Tier | Resolution |
|---|---|
| `cheap` | an installed local Ollama model, if `ROUTER_PREFER_LOCAL=true` (default) and one is available — it's free; else the configured cheap cloud model |
| `expensive` | always cloud: `ROUTER_EXPENSIVE_PROVIDER` (`anthropic` default, or `gemini`) |
| explicit `force_provider` + `force_model` | bypasses tier resolution entirely — "switch to this exact model," same escape-hatch spirit as `force_tier` |

None of this changes `POST /v1/messages`, which stays the exact, unchanged
V1 Anthropic-only streaming passthrough. Multi-provider routing lives on a
separate endpoint, since normalizing three different providers' response
shapes into byte-identical Anthropic SSE isn't attempted here:

- `POST /v1/route` — body is `{messages, system, force_tier, force_provider,
  force_model}`; returns one normalized, non-streaming JSON reply:
  `{tier, provider, model, reason, text, latency_ms}`.
- `GET /v1/models` — live availability of every model across every
  provider (Anthropic/Gemini available iff their key is set; Ollama's list
  is discovered by querying the local server right now).

No guarantees are made that the local or Gemini path produces equivalent
answer quality to Anthropic — this is routing plumbing, not a quality
claim.

## Semantic cache

`POST /v1/route` checks a similarity cache before paying for a real
provider call. It's plain bag-of-words cosine similarity over term
frequency — no embedding model, no external service — scoped per
tier+provider (a cheap-tier answer and an expensive-tier answer to
similar-sounding prompts are not treated as interchangeable, and neither
are two different providers' phrasing). A hit costs nothing and returns
instantly; a miss calls the provider for real and stores the result.
Entries persist to a local JSONL file (`ROUTER_CACHE_PATH`, default
`.router_cache.jsonl`) so they survive a restart. Off entirely with
`ROUTER_CACHE_ENABLED=false`; similarity bar tunable via
`ROUTER_CACHE_THRESHOLD` (default `0.90`). Response payloads carry
`cache_hit` and `similarity` so callers (including the web UI) can be
transparent about it rather than silently returning a stale-feeling reply.

This is a deliberately simple baseline, same spirit as the tier
heuristics — swapping in real embeddings later is a drop-in behind the
same `Lookup`/`Store` signature.

## Browser extension

[`browser-extension/`](browser-extension/) is an advisory-only Manifest V3
extension: a floating "🧭 Route this prompt" button on any page. Click it,
and it reads whatever's in your focused chat box, calls your local
router's `POST /v1/decide` (routing metadata only — no generation, no API
cost), and shows the tier/provider/model it would pick. It never touches
the host page's own model selector and never sends your prompt anywhere
but your own `router serve` instance. See its own
[README](browser-extension/README.md) for load-unpacked install steps.

## Quick start

```bash
go build -o router ./cmd/router

# 1. See a routing decision — no API key needed:
./router route "what is 15% of 340"          # -> cheap
./router route 'fix this ```go … ```'          # -> expensive
./router route --tier cheap "anything"         # -> forced cheap

# 2. See what's actually available right now — no server needed:
./router model                                 # Anthropic/Gemini (by key) + Ollama (live query)

# 3. Run the proxy + demo web UI (needs a key):
export ANTHROPIC_API_KEY=sk-ant-...
./router serve                                 # listens on :8080, UI at http://localhost:8080/

# 4. Point any Anthropic client at it, or use the built-in CLI:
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
`GEMINI_API_KEY` and a running Ollama install are both optional — the
router runs Anthropic-only with neither set.

**Never put real secrets in `.env.example`** — it's the tracked template
(hence the placeholder `sk-ant-...`); copy it to `.env`, which is
gitignored, and put real keys there.

**Cache:** `ROUTER_CACHE_ENABLED` (default `true`), `ROUTER_CACHE_PATH`
(default `.router_cache.jsonl`, itself gitignored), `ROUTER_CACHE_THRESHOLD`
(default `0.90`).

## Tests

```bash
go test ./...
```

- `internal/router` — the five documented heuristic cases + system/array
  content extraction.
- `internal/proxy` — model rewrite, `force_tier` stripping, field
  preservation, server-key injection, incremental streaming, invalid-JSON
  rejection, `/v1/route` dispatch + normalization, `/v1/models` listing.
- `internal/providers` — tier→provider resolution (local-preferred,
  expensive-always-cloud, explicit override), per-provider availability.

## Scope

**In:** single-Anthropic-shaped streaming passthrough (`/v1/messages`),
two-tier rule-based routing, multi-provider dispatch across
Anthropic/Gemini/Ollama (`/v1/route`), a bundled demo web UI, shared
CLI/server binary, per-request decision logs.

**Out, on purpose:** semantic cache (highest-value next step), a learned
classifier (needs labeled data), savings dashboard, MCP server, browser
extension (advisory-only), auth / multi-tenant billing (only if real users
need it), streaming for the multi-provider `/v1/route` path (non-streaming
by design — see [Multi-provider routing](#multi-provider-routing)).
