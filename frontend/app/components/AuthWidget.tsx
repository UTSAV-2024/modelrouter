'use client';

import { useEffect, useState } from 'react';
import { Auth } from '@supabase/auth-ui-react';
import { ThemeSupa } from '@supabase/auth-ui-shared';
import type { Session } from '@supabase/supabase-js';
import { supabase } from '@/lib/supabaseClient';

export default function AuthWidget() {
  // Captured into a local const so TypeScript can narrow it inside the
  // JSX closures below — narrowing an imported module-level binding does
  // not propagate into nested arrow functions the same way a local const does.
  const client = supabase;

  const [session, setSession] = useState<Session | null>(null);
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    if (!client) {
      setLoaded(true);
      return;
    }
    client.auth.getSession().then(({ data }) => {
      setSession(data.session);
      setLoaded(true);
    });
    const { data: sub } = client.auth.onAuthStateChange((_event, s) => setSession(s));
    return () => sub.subscription.unsubscribe();
  }, [client]);

  if (!client) {
    // No Supabase env vars configured — render nothing rather than a
    // broken auth widget. The rest of the app works fully without auth.
    return null;
  }
  if (!loaded) return <div className="text-xs text-muted">…</div>;

  if (session) {
    return (
      <div className="flex items-center gap-3 text-sm">
        <span className="text-muted">{session.user.email}</span>
        <button
          onClick={() => client.auth.signOut()}
          className="rounded-lg border border-border px-3 py-1.5 text-xs hover:bg-panel2"
        >
          Sign out
        </button>
      </div>
    );
  }

  return (
    <div className="relative">
      <button
        onClick={() => setOpen((v) => !v)}
        className="rounded-lg bg-gradient-to-br from-accent to-[#5b7cff] px-4 py-1.5 text-xs font-semibold text-bg"
      >
        Sign in
      </button>
      {open && (
        <div className="absolute right-0 z-50 mt-2 w-80 rounded-xl border border-border bg-panel p-4 shadow-2xl">
          <Auth
            supabaseClient={client}
            appearance={{
              theme: ThemeSupa,
              variables: {
                default: {
                  colors: {
                    brand: '#7c9eff',
                    brandAccent: '#5b7cff',
                    brandButtonText: '#0b0d12',
                    defaultButtonBackground: '#181c26',
                    defaultButtonBorder: '#232838',
                    inputBackground: '#0d1017',
                    inputBorder: '#232838',
                    inputText: '#e7eaf3',
                    inputLabelText: '#8b93a7',
                    messageText: '#8b93a7',
                    anchorTextColor: '#7c9eff',
                  },
                  radii: { borderRadiusButton: '8px', inputBorderRadius: '8px' },
                },
              },
            }}
            theme="dark"
            providers={[]}
            magicLink
          />
        </div>
      )}
    </div>
  );
}
