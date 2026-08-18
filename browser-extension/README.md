# LLM Router Advisor (browser extension)

Advisory-only companion to the router: a floating "🧭 Route this prompt"
button on any page. Click it, and it reads whatever's in the chat box
you're focused in (or the largest visible text box on the page), asks
your local `router serve` instance which tier/provider/model it would
pick, and shows the answer.

It does **not** click anything on the host page, does not change which
model the site itself uses, and never sends your prompt anywhere except
`POST http://localhost:8080/v1/decide` on your own machine — that
endpoint returns a routing decision only, it does not generate a reply or
spend any API credits.

## Install (unpacked, for the demo)

1. `go build -o router ./cmd/router && ANTHROPIC_API_KEY=... ./router serve`
   so `http://localhost:8080` is actually up.
2. Chrome/Edge → `chrome://extensions` → enable **Developer mode** (top
   right) → **Load unpacked** → select this `browser-extension/` folder.
3. Open any page with a chat box (or any page with a big text area —
   it's not hardcoded to one site). Click the pill button bottom-right.
4. If your router runs somewhere other than `localhost:8080`, click the
   extension icon in the toolbar and set the URL there.

## Why advisory-only, not auto-switching

Actually clicking a target site's own model-selector UI would mean
hand-maintaining a different DOM selector per site, breaking silently
every time that site redesigns its UI, and doing it without that site's
consent — a bad trade for a demo feature. Showing the recommendation and
letting the person decide is the honest version of this.
