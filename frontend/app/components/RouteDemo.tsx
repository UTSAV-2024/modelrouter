'use client';

import { useEffect, useState } from 'react';
import { API_URL } from '@/lib/supabaseClient';

type ModelInfo = {
  id: string;
  provider: string;
  tier: string;
  available: boolean;
  reason: string;
};

type RouteResponse = {
  tier: string;
  provider: string;
  model: string;
  reason: string;
  text: string;
  latency_ms: number;
  cache_hit: boolean;
  similarity?: number;
  error?: { message: string };
};

const tierClass: Record<string, string> = {
  expensive: 'text-expensive border-[#5a4530]',
  local: 'text-local border-[#4a3a66]',
  cheap: 'text-cheap border-[#2a5449]',
};

export default function RouteDemo({ models }: { models: ModelInfo[] }) {
  const [prompt, setPrompt] = useState('what is 15% of 340');
  const [forceTier, setForceTier] = useState('');
  const [forceProvider, setForceProvider] = useState('');
  const [forceModel, setForceModel] = useState('');
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<RouteResponse | null>(null);
  const [error, setError] = useState('');
  const [elapsed, setElapsed] = useState<number | null>(null);

  const modelChoices = models.filter((m) => m.provider === forceProvider && m.available);

  async function send() {
    if (!prompt.trim()) return;
    setLoading(true);
    setError('');
    setResult(null);
    const started = performance.now();
    try {
      const res = await fetch(`${API_URL}/v1/route`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          messages: [{ role: 'user', content: prompt }],
          force_tier: forceTier,
          force_provider: forceProvider,
          force_model: forceModel,
        }),
      });
      const data = await res.json();
      setElapsed(Math.round(performance.now() - started));
      if (!res.ok) {
        setError(data?.error?.message || `HTTP ${res.status}`);
      } else {
        setResult(data);
      }
    } catch (e: any) {
      setError(`Could not reach ${API_URL} — ${e.message}`);
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="grid gap-5 md:grid-cols-2">
      <div className="rounded-2xl border border-border bg-gradient-to-b from-panel2 to-panel p-5">
        <h2 className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted">Prompt</h2>
        <textarea
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          className="min-h-[120px] w-full rounded-lg border border-border bg-[#0d1017] p-3 text-sm leading-relaxed focus:outline-none focus:ring-2 focus:ring-accent"
          placeholder="Ask anything…"
        />
        <div className="mt-3 flex flex-wrap gap-2.5">
          <label className="flex-1 min-w-[130px] text-[11px] text-muted">
            Force tier
            <select
              value={forceTier}
              onChange={(e) => setForceTier(e.target.value)}
              className="mt-1 w-full rounded-lg border border-border bg-[#0d1017] p-2 text-xs text-text"
            >
              <option value="">auto</option>
              <option value="cheap">cheap</option>
              <option value="expensive">expensive</option>
            </select>
          </label>
          <label className="flex-1 min-w-[130px] text-[11px] text-muted">
            Force provider
            <select
              value={forceProvider}
              onChange={(e) => {
                setForceProvider(e.target.value);
                setForceModel('');
              }}
              className="mt-1 w-full rounded-lg border border-border bg-[#0d1017] p-2 text-xs text-text"
            >
              <option value="">auto</option>
              <option value="anthropic">anthropic</option>
              <option value="gemini">gemini</option>
              <option value="ollama">ollama</option>
            </select>
          </label>
          <label className="flex-1 min-w-[130px] text-[11px] text-muted">
            Force model
            <select
              value={forceModel}
              onChange={(e) => setForceModel(e.target.value)}
              className="mt-1 w-full rounded-lg border border-border bg-[#0d1017] p-2 text-xs text-text"
            >
              <option value="">auto</option>
              {modelChoices.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.id}
                </option>
              ))}
            </select>
          </label>
        </div>
        <div className="mt-4 flex items-center gap-3">
          <button
            onClick={send}
            disabled={loading}
            className="rounded-lg bg-gradient-to-br from-accent to-[#5b7cff] px-5 py-2.5 text-sm font-semibold text-bg disabled:opacity-50"
          >
            {loading ? 'Routing…' : 'Route & Send'}
          </button>
        </div>
      </div>

      <div className="rounded-2xl border border-border bg-gradient-to-b from-panel2 to-panel p-5">
        <h2 className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted">Decision</h2>
        <div className="mb-3 flex flex-wrap gap-2">
          <span
            className={`rounded-full border px-2.5 py-1 font-mono text-xs ${
              result ? tierClass[result.tier] || '' : 'border-border text-muted'
            }`}
          >
            tier: {result?.tier || '—'}
          </span>
          <span className="rounded-full border border-border px-2.5 py-1 font-mono text-xs text-accent">
            provider: {result?.provider || '—'}
          </span>
          {result?.cache_hit && (
            <span className="rounded-full border border-[#2a5449] px-2.5 py-1 font-mono text-xs text-accent2">
              ⚡ cache hit
            </span>
          )}
        </div>
        <div className="mb-3 font-mono text-xs leading-relaxed text-muted">
          {error || result?.reason || 'Send a prompt to see the routing decision.'}
        </div>
        <div
          className={`min-h-[140px] rounded-lg border border-border bg-[#0d1017] p-3.5 text-sm leading-relaxed whitespace-pre-wrap ${
            error ? 'text-[#ff8f8f]' : !result ? 'italic text-muted' : ''
          }`}
        >
          {error ? 'Request failed — see reason above.' : result?.text || '(no response yet)'}
        </div>
        <div className="mt-2.5 flex justify-between text-xs text-muted">
          <span>{elapsed !== null ? `round-trip: ${elapsed}ms (upstream: ${result?.latency_ms ?? '—'}ms)` : ''}</span>
          <span>{result ? `model: ${result.model}` : ''}</span>
        </div>
      </div>
    </div>
  );
}
