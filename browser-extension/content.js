// Advisory-only: this script never reads page content until the user
// clicks "Analyze", never modifies the host page's own model selector or
// DOM beyond its own floating widget, and only ever talks to the local
// router via background.js. It's a recommendation, not automation.
(function () {
  if (window.__llmRouterAdvisorInjected) return;
  window.__llmRouterAdvisorInjected = true;

  const host = document.createElement('div');
  host.style.cssText = 'position:fixed;bottom:20px;right:20px;z-index:2147483647;';
  document.documentElement.appendChild(host);
  const root = host.attachShadow({ mode: 'closed' });

  root.innerHTML = `
    <style>
      :host { all: initial; }
      .pill {
        font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
        background: linear-gradient(135deg,#7c9eff,#5b7cff); color:#0b0d12;
        border-radius: 24px; padding: 10px 16px; font-size: 13px; font-weight: 600;
        cursor: pointer; box-shadow: 0 4px 16px rgba(0,0,0,.35); user-select:none;
        display:flex; align-items:center; gap:6px; border: none;
      }
      .pill:hover { filter: brightness(1.06); }
      .panel {
        margin-top: 10px; width: 300px; background:#12151c; color:#e7eaf3;
        border:1px solid #232838; border-radius:12px; padding:14px;
        font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
        font-size: 12.5px; line-height:1.5; box-shadow: 0 8px 28px rgba(0,0,0,.45);
        display:none;
      }
      .panel.open { display:block; }
      .row { display:flex; justify-content:space-between; margin-bottom:6px; }
      .badge { font-family: 'SFMono-Regular', Consolas, monospace; padding:2px 8px;
        border-radius:12px; border:1px solid #2a3040; font-size:11px; }
      .tier-cheap { color:#8ff0d0; } .tier-expensive { color:#ffb37c; } .tier-local { color:#c8a8ff; }
      .reason { color:#8b93a7; margin-top:8px; font-size:11.5px; }
      .muted { color:#8b93a7; }
      .close { position:absolute; top:8px; right:10px; cursor:pointer; color:#8b93a7; font-size:14px; }
      .wrap { position:relative; }
    </style>
    <div class="wrap">
      <div class="panel" id="panel"></div>
      <button class="pill" id="pill">🧭 Route this prompt</button>
    </div>
  `;

  const pillBtn = root.getElementById('pill');
  const panel = root.getElementById('panel');

  function findPromptBox() {
    const active = document.activeElement;
    if (active && (active.tagName === 'TEXTAREA' || active.isContentEditable)) {
      return active;
    }
    const candidates = Array.from(document.querySelectorAll('textarea, [contenteditable="true"]'))
      .filter((el) => el.offsetParent !== null);
    candidates.sort((a, b) => (b.offsetWidth * b.offsetHeight) - (a.offsetWidth * a.offsetHeight));
    return candidates[0] || null;
  }

  function textOf(el) {
    if (!el) return '';
    if (el.tagName === 'TEXTAREA' || el.tagName === 'INPUT') return el.value || '';
    return el.innerText || el.textContent || '';
  }

  function render(html) {
    panel.innerHTML = html;
    panel.classList.add('open');
  }

  pillBtn.addEventListener('click', () => {
    const el = findPromptBox();
    const prompt = textOf(el).trim();
    if (!prompt) {
      render('<div class="muted">No prompt text found — click into the chat box, type something, then click this button again.</div>');
      return;
    }
    render('<div class="muted">routing…</div>');

    chrome.runtime.sendMessage({ type: 'decide', prompt }, (resp) => {
      if (!resp || !resp.ok) {
        render(`<div class="muted">${(resp && resp.error) || 'no response from background script'}</div>`);
        return;
      }
      const d = resp.data;
      const tierClass = d.tier === 'expensive' ? 'tier-expensive' : (d.tier === 'local' ? 'tier-local' : 'tier-cheap');
      render(`
        <span class="close" id="close">✕</span>
        <div class="row">
          <span class="badge ${tierClass}">tier: ${escapeHtml(d.tier)}</span>
          <span class="badge">provider: ${escapeHtml(d.provider)}</span>
        </div>
        <div class="row"><span class="muted">model</span><span>${escapeHtml(d.model)}</span></div>
        <div class="reason">${escapeHtml(d.reason)}</div>
      `);
      root.getElementById('close')?.addEventListener('click', () => panel.classList.remove('open'));
    });
  });

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }
})();
