import { createClient } from '@supabase/supabase-js';

const url = process.env.NEXT_PUBLIC_SUPABASE_URL;
const anonKey = process.env.NEXT_PUBLIC_SUPABASE_ANON_KEY;

// Auth is optional for this app right now — the demo works fully signed
// out, and pricing/usage-gating lands later. So we don't throw if these
// are unset; the auth widget just won't render (see AuthWidget).
export const supabase = url && anonKey ? createClient(url, anonKey) : null;

export const API_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';
