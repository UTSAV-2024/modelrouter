'use client';

const order = ['anthropic', 'gemini', 'ollama'];

export type ModelInfo = {
  id: string;
  provider: string;
  tier: string;
  available: boolean;
  reason: string;
};

export default function ModelsGrid({
  models,
  onRefresh,
  loading,
}: {
  models: ModelInfo[];
  onRefresh: () => void;
  loading: boolean;
}) {
  const groups: Record<string, ModelInfo[]> = {};
  for (const m of models) (groups[m.provider] ||= []).push(m);

  return (
    <div className="rounded-2xl border border-border bg-gradient-to-b from-panel2 to-panel p-5">
      <div className="mb-3.5 flex items-center justify-between">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-muted">Available models</h2>
        <button
          onClick={onRefresh}
          className="rounded-md border border-border px-3 py-1 text-xs hover:bg-panel2"
        >
          {loading ? '…' : 'refresh'}
        </button>
      </div>
      {models.length === 0 ? (
        <div className="text-xs text-muted">{loading ? 'loading…' : 'no providers configured'}</div>
      ) : (
        <div className="grid gap-3.5 md:grid-cols-3">
          {order
            .filter((p) => groups[p])
            .map((provider) => (
              <div key={provider} className="rounded-lg border border-border bg-[#0d1017] p-3.5">
                <h3 className="mb-2 text-xs uppercase tracking-wide text-muted">{provider}</h3>
                {groups[provider].map((m) => (
                  <div key={m.id} className="flex items-center gap-2 py-1 font-mono text-xs">
                    <span
                      className={`h-2 w-2 flex-shrink-0 rounded-full ${
                        m.available ? 'bg-cheap shadow-[0_0_6px_theme(colors.cheap)]' : 'bg-[#3a3f4d]'
                      }`}
                    />
                    <span className="flex-1 truncate">{m.id}</span>
                    <span className="text-[11px] text-muted">{m.tier}</span>
                  </div>
                ))}
              </div>
            ))}
        </div>
      )}
    </div>
  );
}
