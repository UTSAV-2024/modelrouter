'use client';

import { useState } from 'react';

const GO_INSTALL = 'go install github.com/utsavkumar/llm-router/cmd/router@latest';
const CLONE = 'git clone https://github.com/UTSAV-2024/modelrouter.git\ncd modelrouter\ngo build -o router ./cmd/router';

function CopyBlock({ code, label }: { code: string; label: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="rounded-lg border border-border bg-[#0d1017] p-3.5">
      <div className="mb-1.5 flex items-center justify-between">
        <span className="text-[11px] text-muted">{label}</span>
        <button
          onClick={() => {
            navigator.clipboard.writeText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          }}
          className="rounded-md border border-border px-2.5 py-1 text-[11px] hover:bg-panel2"
        >
          {copied ? 'copied' : 'copy'}
        </button>
      </div>
      <pre className="overflow-x-auto whitespace-pre-wrap font-mono text-[12.5px] leading-relaxed text-accent2">
        {code}
      </pre>
    </div>
  );
}

export default function DownloadSection() {
  return (
    <div className="rounded-2xl border border-border bg-gradient-to-b from-panel2 to-panel p-5">
      <h2 className="mb-1 text-xs font-semibold uppercase tracking-wider text-muted">Get the CLI</h2>
      <p className="mb-4 text-xs leading-relaxed text-muted">
        One static Go binary, no separate runtime. Requires Go 1.21+ installed.
      </p>
      <div className="grid gap-3 md:grid-cols-2">
        <CopyBlock code={GO_INSTALL} label="fastest — go install" />
        <CopyBlock code={CLONE} label="or clone + build from source" />
      </div>
      <p className="mt-3 text-[11px] text-muted">
        Then: <code className="rounded bg-[#0d1017] px-1.5 py-0.5 font-mono text-accent2">router serve</code> to run
        the server, or{' '}
        <code className="rounded bg-[#0d1017] px-1.5 py-0.5 font-mono text-accent2">router route &quot;prompt&quot;</code>{' '}
        to see a routing decision with no API key needed.
      </p>
    </div>
  );
}
