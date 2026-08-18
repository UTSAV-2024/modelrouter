# LLM Routing Proxy — PRD v2 (multi-provider + cache + extension)

Status as of **2026-08-18**. This supersedes the scope in
`docs/llm_router_prd_progress_roadmap.pdf` (the original V1 PRD) for
anything it contradicts; that PDF is still useful for the original V1
rationale but is no longer the current plan. Read this file top to bottom
before doing anything else in a new session — it's written to be
self-contained.

## 1. What this project is

A Go proxy that sits in front of chat-model APIs, looks at each incoming
prompt, and decides which model tier — and now which *provider* — should
answer it: Anthropic, Google Gemini, or a model installed locally via
Ollama. One static binary (`cmd/router`), zero external Go dependencies
(`go.mod` has no `require` block — stdlib only, intentional, keep it that
way unless there's a strong reason not to).

Repo root: `D:\MODELROUTER`. GitHub: `https://github.com/UTSAV-2024/modelrouter`
(pushed, `main` branch). Not a monorepo — this is the whole project.

## 2. What's built and verified working

All of this compiles, is unit-tested, and was exercised live in this
session (either via `curl`, the CLI, or the in-browser demo UI):

| Area | Where | Status |
|---|---|---|
| Tier heuristics (force_tier, code fence, keywords, word count) | `internal/router` | done, tested, unchanged from V1 |
| Anthropic-only streaming passthrough | `internal/proxy` `POST /v1/messages` | done, unchanged from V1 |
| Multi-provider dispatch (Anthropic/Gemini/Ollama) | `internal/providers` | done, tested |
| Tier→provider resolution (prefer-local, expensive-always-cloud, explicit override) | `internal/providers/registry.go` | done, tested |
| Multi-provider demo endpoint | `POST /v1/route` | done, tested, returns normalized JSON |
| Decision-only endpoint (no generation, no cost) | `POST /v1/decide` | done, tested — used by the browser extension |
| Live model listing | `GET /v1/models` | done, tested |
| CLI model listing | `router model` | done, works standalone, no server needed |
| Semantic cache (cosine similarity, no embeddings) | `internal/cache` | done, tested, wired into `/v1/route` |
| Demo web UI (embedded, single binary) | `web/index.html` via `go:embed` | done, exercised live in-browser |
| Browser extension (advisory-only) | `browser-extension/` | built, **not yet tested in a real loaded browser** — see §5 |
| Held-out eval set | `eval/holdout.jsonl` | done, 18/19 (the 1 miss is an intentional documented limitation, same pattern as `golden.jsonl` code-4/code-5) |

Full test suite: `go test ./...` — all green as of last run this session.

## 3. Architecture (package map)

```
internal/router     — pure tier heuristics (cheap/expensive). No I/O. Unchanged from V1.
internal/providers   — tier -> concrete (provider, model) resolution + per-provider HTTP clients
                        (AnthropicClient, GeminiClient, OllamaClient). Registry.List/Resolve/Dispatch.
internal/cache       — bag-of-words cosine-similarity response cache, JSONL-persisted.
internal/proxy       — HTTP layer: /v1/messages (V1 passthrough), /v1/route, /v1/decide, /v1/models,
                        CORS for the extension, cache lookup/store, embeds+serves web/index.html.
internal/config      — env var loading, one Config struct assembling Router+Providers+Cache config.
web/                 — go:embed'd single-file HTML/CSS/JS demo frontend, served at GET /.
browser-extension/   — standalone Manifest V3 extension (NOT part of the Go build).
cmd/router           — CLI entry point: serve / route / ask / model.
eval/                — golden.jsonl (original) + holdout.jsonl (fresh, unseen-prompt regression set).
```

Dependency direction is one-way: `proxy` depends on `router`, `providers`,
`cache`, `config`; none of those depend back on `proxy` or on each other
except `config` (which assembles the other three's Config structs).

## 4. Environment / secrets — READ THIS FIRST

- Real secrets live in `.env` (gitignored). **`.env.example` must only ever
  contain placeholders** (`sk-ant-...`, empty `GEMINI_API_KEY=`) — it's the
  tracked template. Earlier this session a real Anthropic key was
  accidentally written into `.env.example` and caught before it was
  committed; it was moved to `.env` and `.env.example` was reverted. Stay
  vigilant about this distinction going forward.
- Current `.env` state (do not print/paste the actual key value in chat):
  - `ANTHROPIC_API_KEY` — set, but **the account has no credit balance**.
    Every real Anthropic call returns `400: "Your credit balance is too
    low"`. This is a billing issue on console.anthropic.com, not a bug —
    confirmed multiple times this session. **Add credits before expecting
    any real model output**, from either `/v1/messages` or `/v1/route`.
  - `GEMINI_API_KEY` — placeholder line added, **still empty**. User said
    they have a key ready but never pasted it in. Needs to be filled in
    `.env` before Gemini routing can be tested for real.
  - Ollama — **not installed/running** on this machine as of last check
    (`router model` reported "ollama unreachable at
    http://localhost:11434"). Local-tier routing is implemented and unit
    tested (via an `httptest` stub), but never exercised against a real
    local Ollama install.

## 5. Known gaps / next steps (prioritized)

1. **Get a real end-to-end model response working.** Blocked purely on
   Anthropic billing — add credits, then re-run `./router serve` and hit
   `/v1/route` or the web UI to see an actual generated reply instead of
   the billing error. This has been the single blocker all session.
2. **Add the Gemini key to `.env` and test the Gemini path for real** —
   currently only unit-tested with a fake HTTP server, never hit the real
   `generativelanguage.googleapis.com` endpoint.
3. **Install Ollama and pull a small model** (e.g. `ollama pull
   llama3.2`) to test local-tier routing against a real local server —
   currently only unit-tested with a stub.
4. **Load the browser extension in a real Chrome/Edge window and click
   through it** (`chrome://extensions` → Developer mode → Load unpacked →
   `browser-extension/`) — it was written and reviewed but never actually
   loaded/clicked in a live browser this session. Check: does the pill
   button render on a real page, does `/v1/decide` get called correctly,
   does CORS actually work from a real extension background context (it
   should, per Manifest V3 host_permissions semantics, but hasn't been
   physically verified).
5. **Decide whether the semantic cache needs a real database.** Current
   implementation is a local JSONL file — intentional (zero-dependency,
   single-instance). If multi-instance/shared caching becomes a real
   requirement, that's new scope (Postgres/SQLite/Redis), not a small
   change — was explicitly flagged to the user as a call to make.
6. **Unresolved from a garbled voice-to-text request last session:** the
   user mentioned "clear the version... for the browser extension" —
   never got a clear answer on what this meant. Possibly about the
   README's old roadmap line describing the extension as a future/V4 item
   (now partially built) — worth asking directly rather than guessing
   again.

## 6. Design decisions worth knowing (so they don't get re-litigated)

- **`/v1/messages` (V1 Anthropic passthrough) is untouched and must stay
  untouched.** It's the original, well-tested streaming SSE contract.
  Multi-provider routing lives entirely on the separate `/v1/route` /
  `/v1/decide` endpoints, which are non-streaming JSON by design —
  normalizing three providers' SSE shapes into one Anthropic-compatible
  stream was explicitly scoped out as not worth the complexity for this
  project's size.
- **Cheap tier prefers local, expensive tier never goes local.** A local
  model is assumed weaker; the expensive tier's whole point is "this needs
  the strongest available model," so it always resolves to a cloud
  provider (`ROUTER_EXPENSIVE_PROVIDER`, default `anthropic`).
- **Browser extension is advisory-only, not auto-switching.** Deliberately
  chosen over hand-maintaining per-site DOM selectors to click a target
  site's own model picker — fragile across redesigns and acts on a
  third-party page without that site's consent. It shows a recommendation
  and lets the person act on it. If the user pushes back on this and wants
  real auto-switching for a specific named site, that's a real scope
  discussion to have, not an autonomous decision.
- **Semantic cache uses cosine similarity over bag-of-words term
  frequency, not real embeddings.** No external embedding API, no new
  dependency, works offline. It's explicitly documented as a baseline
  that a real embedding model could later replace behind the same
  `Lookup`/`Store` signature — same pattern as the router's own heuristic
  being a swappable seam for a future learned classifier.
- **No new Go dependencies were added anywhere.** Every provider client,
  the cache, and the frontend are stdlib/vanilla-JS only. If a future
  request seems to require a third-party package, flag it rather than
  silently adding one — this was an implicit project value the whole
  session, not stated as a hard rule but consistently upheld.

## 7. How to pick this up tomorrow

Paste this into a new chat, or just point Claude at this file:

> Read `docs/PRD_v2.md` in D:\MODELROUTER for full context on where this
> project is. Then [do X].

Sanity-check commands to run first in a new session:

```bash
cd D:\MODELROUTER
go build -o router.exe ./cmd/router && go vet ./... && go test ./...
./router.exe model                       # see what's live right now
```

If picking up on the Anthropic billing blocker specifically: check
console.anthropic.com billing status before assuming it's still broken —
it may have been resolved outside this session.

## 8. Testing reference

```bash
go test ./...                            # full unit suite
go run ./eval -f eval/golden.jsonl -v    # original tier-heuristic eval
go run ./eval -f eval/holdout.jsonl -v   # fresh held-out prompts, same eval harness
./router.exe route "<prompt>"            # tier decision only, no key needed
./router.exe model                       # live provider/model availability
./router.exe serve                       # full server + demo UI at http://localhost:8080/
```
