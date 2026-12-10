'use client';

import React, { useState } from 'react';
import { useRouter } from 'next/navigation';
import { useQuery } from '@tanstack/react-query';
import { ShieldCheck, Terminal, LockKeyhole } from 'lucide-react';
import { apiRequest, setCSRFToken } from '@/lib/api/client';
import { Alert, Badge, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, Input, Label } from '@/components/ui/primitives';

interface AuthConfigResp {
  network: 'regtest' | 'signet' | 'mainnet';
  google_oauth_ready: boolean;
  regtest_oauth_stub: boolean;
}

export default function LoginPage() {
  const router = useRouter();
  const [email, setEmail] = useState('merchant@regtest.local');
  const [fullName, setFullName] = useState('Regtest Merchant');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const { data: authCfg } = useQuery({
    queryKey: ['auth-config'],
    queryFn: () => apiRequest<AuthConfigResp>('/api/v1/auth/config')
  });

  const handleGoogleOAuth = () => {
    window.location.href = '/api/v1/auth/google/start';
  };

  const handleRegtestLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setLoading(true);
    try {
      const res = await apiRequest<{
        csrf_token: string;
        has_wallet: boolean;
      }>('/api/v1/auth/google/regtest-login', {
        method: 'POST',
        body: JSON.stringify({ email, full_name: fullName })
      });
      setCSRFToken(res.csrf_token);
      router.replace(res.has_wallet ? '/dashboard' : '/onboarding');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Login failed');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] px-4 py-12">
      <div className="w-full max-w-md space-y-6">
        <div className="text-center space-y-2">
          <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-[#F7931A] text-slate-950 font-bold text-xl shadow-lg">
            ₿
          </div>
          <h1 className="text-2xl font-bold tracking-tight">BTC Gateway</h1>
          <p className="text-sm text-[var(--fg-muted)]">
            Non-custodial white-label Bitcoin payment infrastructure
          </p>
        </div>

        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <CardTitle>Sign in with Google</CardTitle>
              {authCfg && <Badge tone="info">{authCfg.network.toUpperCase()}</Badge>}
            </div>
            <CardDescription>
              Google-only authentication. No passwords stored. Google identity never controls your Bitcoin private keys.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {error && <Alert tone="danger">{error}</Alert>}

            <Button
              type="button"
              size="lg"
              className="w-full"
              disabled={authCfg ? !authCfg.google_oauth_ready : false}
              onClick={handleGoogleOAuth}
            >
              Continue with Google OAuth
            </Button>

            {authCfg && !authCfg.google_oauth_ready && (
              <p className="text-xs text-[var(--fg-muted)]">
                Production Google OAuth client credentials are not configured in this local environment.
              </p>
            )}

            {authCfg?.regtest_oauth_stub && (
              <div className="pt-4 border-t border-[var(--border)] space-y-3">
                <div className="flex items-center gap-2 text-xs font-medium text-[#F7931A]">
                  <Terminal className="h-3.5 w-3.5" />
                  Regtest Google OAuth Simulator
                </div>
                <form onSubmit={handleRegtestLogin} className="space-y-3">
                  <div>
                    <Label htmlFor="regtest-email">Verified Google Email</Label>
                    <Input
                      id="regtest-email"
                      type="email"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      required
                    />
                  </div>
                  <div>
                    <Label htmlFor="regtest-name">Merchant / User Name</Label>
                    <Input
                      id="regtest-name"
                      type="text"
                      value={fullName}
                      onChange={(e) => setFullName(e.target.value)}
                      required
                    />
                  </div>
                  <Button type="submit" variant="secondary" className="w-full" disabled={loading}>
                    {loading ? 'Signing in...' : 'Sign In (Regtest Google Identity)'}
                  </Button>
                </form>
              </div>
            )}

            <div className="rounded-lg bg-[var(--surface-muted)] p-3 text-xs text-[var(--fg-muted)] space-y-1.5">
              <div className="flex items-center gap-1.5 font-medium text-[var(--fg)]">
                <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" /> Non-Custodial Guarantee
              </div>
              <p className="flex items-start gap-1.5">
                <LockKeyhole className="h-3.5 w-3.5 shrink-0 mt-0.5 text-[#F7931A]" />
                Your BIP39 recovery phrase is generated and encrypted strictly inside your browser. Only watch-only xpubs are shared with the gateway.
              </p>
            </div>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
