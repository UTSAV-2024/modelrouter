# Deployment status &amp; steps

Last updated 2026-08-18. Read this before doing any deploy work — it
records exactly what's live, what's blocked, and why.

## Supabase (auth) — done, live

Project **modelrouter** created in org `UTSAV-2026-27`, free tier ($0/mo),
region `us-east-1`.

- Project ref: `amctvhclnoiumptyomsu`
- URL: `https://amctvhclnoiumptyomsu.supabase.co`
- Publishable key (safe to expose client-side): baked into
  `frontend/.env.local` and `frontend/.env.production` already.

Email/password + magic-link auth work out of the box with Supabase's
defaults — verified live in-browser this session (sign-in form renders,
sign-up link present, magic-link option present). Nothing else to do here
unless you want to add OAuth providers (Google/GitHub) or customize the
email templates — both are Supabase-dashboard settings, not code changes.

## Frontend (Vercel) — BLOCKED on a permission error

Attempted `deploy_to_vercel` twice (with and without an explicit team ID)
against your team **"Utsav Kumar's projects"**
(`team_HZvoeHOhFJ7hGtcBDaKSpHBd`). Both attempts failed with:

```
Vercel API error 403: "You don't have permission to create a project."
```

The team itself is fine — `list_projects` successfully listed 4 existing
projects in it (`utsav-portfolio`, `dropshipdynamics`,
`utsav-portfolio-nnif`, `synapse`). The connected integration/token
specifically lacks **project-creation** permission on that team, even
though it can read existing projects.

**To unblock, pick one:**
1. Check the Vercel MCP integration's permission scope (Vercel dashboard →
   Settings → Integrations, or wherever this Claude session's Vercel
   connection was authorized) and grant it project-creation rights, or
2. Create an empty Vercel project yourself first (Vercel dashboard → Add
   New → Project → name it `llm-router`, any framework preset, doesn't
   need to build anything yet) — a *new* deploy to an *existing* project
   may not hit the same creation-permission check, so tell me once it
   exists and I'll retry, or
3. Deploy it yourself with the Vercel CLI from `frontend/`:
   ```bash
   cd frontend
   npm install -g vercel   # if you don't have it
   vercel login
   vercel --prod
   ```
   It'll prompt for the project name and pick up `.env.production`
   automatically for env vars, or you can set them in the dashboard
   under Project Settings → Environment Variables:
   - `NEXT_PUBLIC_SUPABASE_URL` = `https://amctvhclnoiumptyomsu.supabase.co`
   - `NEXT_PUBLIC_SUPABASE_ANON_KEY` = `sb_publishable_saI5NuHe_uOS9AClL5oLgw_Z-KCKzNB`
   - `NEXT_PUBLIC_API_URL` = your Render backend URL once that's up (see below)

The frontend itself is finished and verified working: built cleanly with
`npm run build` (zero errors), and exercised live against the local Go
backend in-browser this session — auth widget renders, prompt routing
round-trips through CORS, model grid loads, download-CLI section renders
with working copy buttons.

## Backend (Render) — prepared, needs manual click-through

No Render MCP/API access this session, so this can't be automated from
here. What's ready:

- `render.yaml` at the repo root (Blueprint config) — describes a free-tier
  Go web service, build command `go build -o bin/router ./cmd/router`,
  start command `./bin/router serve`, health check at `/healthz`.
- The Go backend now respects Render's `PORT` env var automatically
  (falls back to it when `ROUTER_ADDR` isn't set) — no manual port config
  needed.
- CORS is enabled on `/v1/route`, `/v1/decide`, and `/v1/models` so the
  Vercel-hosted frontend (a different origin) can call it.

**Steps once you're ready:**
1. Push this repo to GitHub (already has a remote:
   `https://github.com/UTSAV-2024/modelrouter`) — commit whatever you
   want included first; nothing has been auto-committed this session.
2. Render dashboard → New + → Blueprint → connect this repo → it reads
   `render.yaml` and provisions the `llm-router` service.
3. Set the two secret env vars in the Render dashboard (never committed):
   `ANTHROPIC_API_KEY`, `GEMINI_API_KEY`.
4. Once it's live, copy the `https://llm-router-xxxx.onrender.com` URL
   Render gives you, and set it as `NEXT_PUBLIC_API_URL` in the Vercel
   project's env vars (then redeploy the frontend — Vercel env var changes
   need a redeploy to take effect since `NEXT_PUBLIC_*` vars are inlined
   at build time, not read at runtime).
5. Also add credits to the Anthropic account — every real call still
   returns the same `"credit balance is too low"` error from earlier in
   this session; that's unrelated to this deploy and still unresolved.

## Summary of what still needs your action

1. Fix the Vercel project-creation permission (or create the project
   manually) so the frontend can actually go live.
2. Push to GitHub, then click through the Render Blueprint import.
3. Set `ANTHROPIC_API_KEY` / `GEMINI_API_KEY` as Render secrets.
4. Set `NEXT_PUBLIC_API_URL` on Vercel once Render's URL exists, redeploy.
5. Add Anthropic billing credits — the one blocker that's been open all
   along.
