// Background service worker: the only part of this extension that talks
// to the network. Runs with host_permissions for localhost:8080, so this
// fetch is not subject to page-context CORS the way a content-script
// fetch against a third-party site would be — a content script calling
// http://localhost:8080 directly from https://claude.ai's page context
// would need the *router* to grant CORS, whereas an extension background
// context with host_permissions talks to permitted hosts directly.
const DEFAULT_ROUTER_URL = 'http://localhost:8080';

async function getRouterUrl() {
  const { routerUrl } = await chrome.storage.sync.get('routerUrl');
  return routerUrl || DEFAULT_ROUTER_URL;
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg?.type !== 'decide') return false;

  (async () => {
    try {
      const base = await getRouterUrl();
      const res = await fetch(base.replace(/\/$/, '') + '/v1/decide', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ messages: [{ role: 'user', content: msg.prompt }] }),
      });
      const data = await res.json();
      if (!res.ok) {
        sendResponse({ ok: false, error: data?.error?.message || ('HTTP ' + res.status) });
        return;
      }
      sendResponse({ ok: true, data });
    } catch (e) {
      sendResponse({ ok: false, error: 'Could not reach router at ' + (await getRouterUrl()) + ' — is `router serve` running? (' + e.message + ')' });
    }
  })();

  return true; // keep the message channel open for the async sendResponse
});
