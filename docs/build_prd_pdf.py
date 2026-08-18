#!/usr/bin/env python3
"""Renders docs/PRD_v2.md content into docs/PRD_v2.pdf with reportlab.
Not part of the Go build; a one-off doc-generation script."""

from reportlab.lib.pagesizes import letter
from reportlab.lib.units import inch
from reportlab.lib import colors
from reportlab.lib.styles import getSampleStyleSheet, ParagraphStyle
from reportlab.platypus import (
    SimpleDocTemplate, Paragraph, Spacer, Table, TableStyle,
    ListFlowable, ListItem, PageBreak, HRFlowable, KeepTogether
)
from reportlab.lib.enums import TA_LEFT

OUT = "docs/PRD_v2.pdf"

styles = getSampleStyleSheet()

title_style = ParagraphStyle('TitleX', parent=styles['Title'], fontSize=20, spaceAfter=4, textColor=colors.HexColor('#12151c'))
subtitle_style = ParagraphStyle('Subtitle', parent=styles['Normal'], fontSize=10, textColor=colors.HexColor('#5a6072'), spaceAfter=18)
h1 = ParagraphStyle('H1', parent=styles['Heading1'], fontSize=15, spaceBefore=18, spaceAfter=8, textColor=colors.HexColor('#1a2140'))
h2 = ParagraphStyle('H2', parent=styles['Heading2'], fontSize=12.5, spaceBefore=12, spaceAfter=6, textColor=colors.HexColor('#233078'))
body = ParagraphStyle('BodyX', parent=styles['Normal'], fontSize=9.7, leading=14, spaceAfter=6, alignment=TA_LEFT)
bullet = ParagraphStyle('BulletX', parent=body, leftIndent=14, spaceAfter=4)
code = ParagraphStyle('Code', parent=styles['Code'], fontSize=8.3, leading=11.5, backColor=colors.HexColor('#f4f5f8'),
                       borderPadding=8, leftIndent=4, spaceAfter=10, spaceBefore=4)
mono_inline = 'Courier'

def md_inline(text):
    # Source strings already contain hand-written reportlab markup
    # (<b>, &mdash;, <font ...>) and are trusted as-is; the only thing
    # this pass needs to do is turn `code` spans into styled inline text.
    out = []
    i = 0
    n = len(text)
    while i < n:
        if text[i] == '`':
            j = text.find('`', i + 1)
            if j != -1:
                span = text[i+1:j].replace('&', '&amp;').replace('<', '&lt;').replace('>', '&gt;')
                out.append('<font face="Courier" size="8.6" color="#a4144a">' + span + '</font>')
                i = j + 1
                continue
        out.append(text[i])
        i += 1
    return ''.join(out)

def P(text, style=body):
    return Paragraph(md_inline(text), style)

story = []

story.append(Paragraph("LLM Routing Proxy &mdash; PRD v2", title_style))
story.append(Paragraph("multi-provider routing + semantic cache + browser extension", subtitle_style))
story.append(HRFlowable(width="100%", thickness=0.8, color=colors.HexColor('#c7cbe0'), spaceAfter=14))

story.append(P("Status as of <b>2026-08-18</b>. This supersedes the scope in "
               "<font face=\"Courier\" size=\"8.6\">docs/llm_router_prd_progress_roadmap.pdf</font> "
               "(the original V1 PRD) for anything it contradicts; that PDF is still useful for the "
               "original V1 rationale but is no longer the current plan. Read this file top to bottom "
               "before doing anything else in a new session &mdash; it's written to be self-contained."))

story.append(Paragraph("1. What this project is", h1))
story.append(P("A Go proxy that sits in front of chat-model APIs, looks at each incoming prompt, and "
               "decides which model tier &mdash; and now which <b>provider</b> &mdash; should answer it: "
               "Anthropic, Google Gemini, or a model installed locally via Ollama. One static binary "
               "(`cmd/router`), zero external Go dependencies (`go.mod` has no `require` block &mdash; "
               "stdlib only, intentional, keep it that way unless there's a strong reason not to)."))
story.append(P("Repo root: `D:\\MODELROUTER`. GitHub: `https://github.com/UTSAV-2024/modelrouter` "
               "(pushed, `main` branch). Not a monorepo &mdash; this is the whole project."))

story.append(Paragraph("2. What's built and verified working", h1))
story.append(P("All of this compiles, is unit-tested, and was exercised live in this session (either via "
               "`curl`, the CLI, or the in-browser demo UI):"))

table_data = [
    [Paragraph('<b>Area</b>', body), Paragraph('<b>Where</b>', body), Paragraph('<b>Status</b>', body)],
    ["Tier heuristics (force_tier, code fence, keywords, word count)", "internal/router", "done, tested, unchanged from V1"],
    ["Anthropic-only streaming passthrough", "POST /v1/messages", "done, unchanged from V1"],
    ["Multi-provider dispatch (Anthropic/Gemini/Ollama)", "internal/providers", "done, tested"],
    ["Tier\u2192provider resolution (prefer-local, expensive-always-cloud, override)", "providers/registry.go", "done, tested"],
    ["Multi-provider demo endpoint", "POST /v1/route", "done, tested, normalized JSON"],
    ["Decision-only endpoint (no generation, no cost)", "POST /v1/decide", "done, tested \u2014 used by extension"],
    ["Live model listing", "GET /v1/models", "done, tested"],
    ["CLI model listing", "router model", "done, standalone, no server needed"],
    ["Semantic cache (cosine similarity, no embeddings)", "internal/cache", "done, tested, wired into /v1/route"],
    ["Demo web UI (embedded, single binary)", "web/index.html via go:embed", "done, exercised live in-browser"],
    ["Browser extension (advisory-only)", "browser-extension/", "built, NOT yet tested in a real browser"],
    ["Held-out eval set", "eval/holdout.jsonl", "done, 18/19 (1 miss = documented known limitation)"],
]
def wrap_cell(v):
    if isinstance(v, str):
        return Paragraph(md_inline(v), ParagraphStyle('cell', parent=body, fontSize=8.6, leading=11))
    return v
table_data = [table_data[0]] + [[wrap_cell(c) for c in row] for row in table_data[1:]]

t = Table(table_data, colWidths=[2.55*inch, 1.65*inch, 2.3*inch], repeatRows=1)
t.setStyle(TableStyle([
    ('BACKGROUND', (0,0), (-1,0), colors.HexColor('#1a2140')),
    ('TEXTCOLOR', (0,0), (-1,0), colors.white),
    ('GRID', (0,0), (-1,-1), 0.4, colors.HexColor('#d5d8e5')),
    ('VALIGN', (0,0), (-1,-1), 'TOP'),
    ('ROWBACKGROUNDS', (0,1), (-1,-1), [colors.white, colors.HexColor('#f6f7fb')]),
    ('TOPPADDING', (0,0), (-1,-1), 5),
    ('BOTTOMPADDING', (0,0), (-1,-1), 5),
    ('LEFTPADDING', (0,0), (-1,-1), 6),
]))
story.append(t)
story.append(Spacer(1, 6))
story.append(P("Full test suite: `go test ./...` &mdash; all green as of last run this session."))

story.append(Paragraph("3. Architecture (package map)", h1))
arch_code = """internal/router     - pure tier heuristics (cheap/expensive). No I/O. Unchanged from V1.
internal/providers  - tier -> concrete (provider, model) resolution + per-provider HTTP clients
                       (AnthropicClient, GeminiClient, OllamaClient). Registry.List/Resolve/Dispatch.
internal/cache      - bag-of-words cosine-similarity response cache, JSONL-persisted.
internal/proxy      - HTTP layer: /v1/messages (V1 passthrough), /v1/route, /v1/decide, /v1/models,
                       CORS for the extension, cache lookup/store, embeds+serves web/index.html.
internal/config     - env var loading, one Config struct assembling Router+Providers+Cache config.
web/                - go:embed'd single-file HTML/CSS/JS demo frontend, served at GET /.
browser-extension/  - standalone Manifest V3 extension (NOT part of the Go build).
cmd/router          - CLI entry point: serve / route / ask / model.
eval/               - golden.jsonl (original) + holdout.jsonl (fresh, unseen-prompt regression set)."""
story.append(Paragraph(arch_code.replace('\n', '<br/>').replace(' ', '&nbsp;'), code))
story.append(P("Dependency direction is one-way: `proxy` depends on `router`, `providers`, `cache`, "
               "`config`; none of those depend back on `proxy` or on each other except `config` "
               "(which assembles the other three's Config structs)."))

story.append(Paragraph("4. Environment / secrets \u2014 READ THIS FIRST", h1))
items4 = [
    "Real secrets live in <b>.env</b> (gitignored). <b>.env.example must only ever contain "
    "placeholders</b> (`sk-ant-...`, empty `GEMINI_API_KEY=`) &mdash; it's the tracked template. "
    "Earlier this session a real Anthropic key was accidentally written into .env.example and caught "
    "before it was committed; it was moved to .env and .env.example was reverted. Stay vigilant about "
    "this distinction going forward.",
    "<b>ANTHROPIC_API_KEY</b> &mdash; set, but the account has <b>no credit balance</b>. Every real "
    "Anthropic call returns `400: \"Your credit balance is too low\"`. This is a billing issue on "
    "console.anthropic.com, not a bug &mdash; confirmed multiple times this session. Add credits before "
    "expecting any real model output, from either /v1/messages or /v1/route.",
    "<b>GEMINI_API_KEY</b> &mdash; placeholder line added, still empty. User said they have a key ready "
    "but never pasted it in. Needs to be filled in .env before Gemini routing can be tested for real.",
    "<b>Ollama</b> &mdash; not installed/running on this machine as of last check (`router model` "
    "reported \"ollama unreachable at http://localhost:11434\"). Local-tier routing is implemented and "
    "unit tested (via an httptest stub), but never exercised against a real local Ollama install.",
]
story.append(ListFlowable([ListItem(P(x), leftIndent=10) for x in items4], bulletType='bullet', start='\u2022', leftIndent=12))

story.append(Paragraph("5. Known gaps / next steps (prioritized)", h1))
items5 = [
    "<b>Get a real end-to-end model response working.</b> Blocked purely on Anthropic billing &mdash; "
    "add credits, then re-run `./router serve` and hit /v1/route or the web UI to see an actual "
    "generated reply instead of the billing error. This has been the single blocker all session.",
    "<b>Add the Gemini key to .env and test the Gemini path for real</b> &mdash; currently only "
    "unit-tested with a fake HTTP server, never hit the real generativelanguage.googleapis.com endpoint.",
    "<b>Install Ollama and pull a small model</b> (e.g. `ollama pull llama3.2`) to test local-tier "
    "routing against a real local server &mdash; currently only unit-tested with a stub.",
    "<b>Load the browser extension in a real Chrome/Edge window and click through it</b> "
    "(chrome://extensions \u2192 Developer mode \u2192 Load unpacked \u2192 browser-extension/) &mdash; it "
    "was written and reviewed but never actually loaded/clicked in a live browser this session. Check: "
    "does the pill button render on a real page, does /v1/decide get called correctly, does CORS "
    "actually work from a real extension background context.",
    "<b>Decide whether the semantic cache needs a real database.</b> Current implementation is a local "
    "JSONL file &mdash; intentional (zero-dependency, single-instance). If multi-instance/shared caching "
    "becomes a real requirement, that's new scope (Postgres/SQLite/Redis), not a small change &mdash; was "
    "explicitly flagged to the user as a call to make.",
    "<b>Unresolved from a garbled voice-to-text request last session:</b> the user mentioned \"clear the "
    "version... for the browser extension\" &mdash; never got a clear answer on what this meant. Possibly "
    "about the README's old roadmap line describing the extension as a future/V4 item (now partially "
    "built) &mdash; worth asking directly rather than guessing again.",
]
story.append(ListFlowable([ListItem(P(x), leftIndent=10) for x in items5], bulletType='1', start=1, leftIndent=12))

story.append(Paragraph("6. Design decisions worth knowing", h1))
story.append(P("(so they don't get re-litigated in a fresh session)"))
items6 = [
    "<b>/v1/messages (V1 Anthropic passthrough) is untouched and must stay untouched.</b> It's the "
    "original, well-tested streaming SSE contract. Multi-provider routing lives entirely on the separate "
    "/v1/route / /v1/decide endpoints, which are non-streaming JSON by design &mdash; normalizing three "
    "providers' SSE shapes into one Anthropic-compatible stream was explicitly scoped out as not worth "
    "the complexity for this project's size.",
    "<b>Cheap tier prefers local, expensive tier never goes local.</b> A local model is assumed weaker; "
    "the expensive tier's whole point is \"this needs the strongest available model,\" so it always "
    "resolves to a cloud provider (ROUTER_EXPENSIVE_PROVIDER, default anthropic).",
    "<b>Browser extension is advisory-only, not auto-switching.</b> Deliberately chosen over "
    "hand-maintaining per-site DOM selectors to click a target site's own model picker &mdash; fragile "
    "across redesigns and acts on a third-party page without that site's consent. It shows a "
    "recommendation and lets the person act on it. If the user pushes back and wants real auto-switching "
    "for a specific named site, that's a real scope discussion to have, not an autonomous decision.",
    "<b>Semantic cache uses cosine similarity over bag-of-words term frequency, not real embeddings.</b> "
    "No external embedding API, no new dependency, works offline. Explicitly documented as a baseline "
    "that a real embedding model could later replace behind the same Lookup/Store signature &mdash; same "
    "pattern as the router's own heuristic being a swappable seam for a future learned classifier.",
    "<b>No new Go dependencies were added anywhere.</b> Every provider client, the cache, and the "
    "frontend are stdlib/vanilla-JS only. If a future request seems to require a third-party package, "
    "flag it rather than silently adding one &mdash; this was an implicit project value the whole "
    "session, not stated as a hard rule but consistently upheld.",
]
story.append(ListFlowable([ListItem(P(x), leftIndent=10) for x in items6], bulletType='bullet', start='\u2022', leftIndent=12))

story.append(Paragraph("7. How to pick this up tomorrow", h1))
story.append(P("Paste this into a new chat, or just point Claude at this file:"))
story.append(Paragraph(
    "Read docs/PRD_v2.md in D:\\MODELROUTER for full context on where this project is. "
    "Then [do X].".replace(' ', '&nbsp;'), code))
story.append(P("Sanity-check commands to run first in a new session:"))
sanity_code = """cd D:\\MODELROUTER
go build -o router.exe ./cmd/router && go vet ./... && go test ./...
./router.exe model                       # see what's live right now"""
story.append(Paragraph(sanity_code.replace('\n', '<br/>').replace(' ', '&nbsp;'), code))
story.append(P("If picking up on the Anthropic billing blocker specifically: check console.anthropic.com "
               "billing status before assuming it's still broken &mdash; it may have been resolved "
               "outside this session."))

story.append(Paragraph("8. Testing reference", h1))
test_code = """go test ./...                            # full unit suite
go run ./eval -f eval/golden.jsonl -v    # original tier-heuristic eval
go run ./eval -f eval/holdout.jsonl -v   # fresh held-out prompts, same eval harness
./router.exe route "<prompt>"            # tier decision only, no key needed
./router.exe model                       # live provider/model availability
./router.exe serve                       # full server + demo UI at http://localhost:8080/"""
story.append(Paragraph(test_code.replace('\n', '<br/>').replace(' ', '&nbsp;'), code))

doc = SimpleDocTemplate(OUT, pagesize=letter,
                         leftMargin=0.75*inch, rightMargin=0.75*inch,
                         topMargin=0.7*inch, bottomMargin=0.7*inch,
                         title="LLM Routing Proxy - PRD v2")
doc.build(story)
print("wrote", OUT)
