'use client';

import { useCallback, useEffect, useState } from 'react';
import AuthWidget from './components/AuthWidget';
import RouteDemo from './components/RouteDemo';
import ModelsGrid, { type ModelInfo } from './components/ModelsGrid';
import DownloadSection from './components/DownloadSection';
import { API_URL } from '@/lib/supabaseClient';

export default function Page() {
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [loadingModels, setLoadingModels] = useState(true);

  const loadModels = useCallback(async () => {
    setLoadingModels(true);
    try {
      const res = await fetch(`${API_URL}/v1/models`);
      const data = await res.json();
      setModels(data.models || []);
    } catch {
      setModels([]);
    } finally {
      setLoadingModels(false);
    }
  }, []);

  useEffect(() => {
    loadModels();
  }, [loadModels]);

  return (
    <main className="mx-auto max-w-5xl px-5 py-8 md:py-10">
      <header className="mb-8 flex items-start justify-between gap-4">
        <div>
          <h1 className="flex items-center gap-2.5 text-2xl font-semibold tracking-tight md:text-3xl">
            <span className="h-2.5 w-2.5 rounded-full bg-accent shadow-[0_0_14px_theme(colors.accent)]" />
            LLM Router
          </h1>
          <p className="mt-2 max-w-xl text-sm leading-relaxed text-muted">
            Every prompt is scored by cheap, deterministic heuristics, then sent to the cheapest model
            tier that can plausibly handle it — across Anthropic, Gemini, and whatever&apos;s installed
            locally via Ollama.
          </p>
        </div>
        <AuthWidget />
      </header>

      <RouteDemo models={models} />

      <div className="mt-5">
        <ModelsGrid models={models} onRefresh={loadModels} loading={loadingModels} />
      </div>

      <div className="mt-5">
        <DownloadSection />
      </div>

      <footer className="mt-10 text-center text-[11px] text-muted">
        rule-based routing, one static binary — Anthropic + Gemini + local Ollama models
      </footer>
    </main>
  );
}
