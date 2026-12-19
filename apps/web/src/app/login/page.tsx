'use client';

import React, { useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ShieldCheck, Terminal, LockKeyhole, KeyRound } from 'lucide-react';
import { PublicNavbar } from '@/components/layout/PublicNavbar';
import { listVaultMetadata, type VaultPublicMetadata } from '@/lib/bitcoin/vault';
import { getLastLogin, type LastLoginInfo } from '@/lib/auth/lastLogin';
import { apiRequest, fetchAuthMe, setCSRFToken } from '@/lib/api/client';
import { Alert, Badge, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, Input, Label } from '@/components/ui/primitives';

function GoogleLogo({ className = 'h-4 w-4 shrink-0' }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" className={className}>
      <path
        fill="#4285F4"
        d="M23.745 12.27c0-.7-.06-1.4-.19-2.07H12v4.51h6.6c-.29 1.52-1.14 2.82-2.4 3.68v3.05h3.88c2.27-2.09 3.665-5.17 3.665-9.17Z"
      />
      <path
        fill="#34A853"
        d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.88-3.05c-1.08.72-2.45 1.16-4.05 1.16-3.12 0-5.77-2.11-6.72-4.96H1.29v3.14C3.26 21.3 7.31 24 12 24Z"
      />
      <path
        fill="#FBBC05"
        d="M5.28 14.24c-.24-.72-.38-1.49-.38-2.24s.14-1.52.38-2.24V6.62H1.29C.47 8.24 0 10.06 0 12s.47 3.76 1.29 5.38l3.99-3.14Z"
      />
      <path
        fill="#EA4335"
        d="M12 4.75c1.77 0 3.35.61 4.6 1.8l3.42-3.42C17.95 1.19 15.24 0 12 0 7.31 0 3.26 2.7 1.29 6.62l3.99 3.14c.95-2.85 3.6-4.96 6.72-4.96Z"
      />
    </svg>
  );
}

interface AuthConfigResp {
  network: 'regtest' | 'signet' | 'mainnet';
  google_oauth_ready: boolean;
  regtest_oauth_stub: boolean;
}

export default function LoginPage() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const didRedirectRef = useRef(false);
  const [email, setEmail] = useState('merchant@regtest.local');
  const [fullName, setFullName] = useState('Regtest Merchant');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [lastLogin, setLastLogin] = useState<LastLoginInfo | null>(null);
  const [localVaults, setLocalVaults] = useState<VaultPublicMetadata[]>([]);

  useEffect(() => {
    setLastLogin(getLastLogin());
    listVaultMetadata()
      .then(setLocalVaults)
      .catch(() => {});
  }, []);

  const {
    data: me,
    isLoading: checkingAuth,
    isFetching: fetchingAuth,
    isError: authError
  } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false,
    staleTime: 0,
    gcTime: 0,
    refetchOnMount: 'always',
    refetchOnWindowFocus: false
  });

  useEffect(() => {
    if (authError) {
      setCSRFToken('');
      queryClient.setQueryData(['auth-me'], null);
      return;
    }
    if (!checkingAuth && !fetchingAuth && me && !didRedirectRef.current) {
      didRedirectRef.current = true;
      router.replace(me.has_wallet ? '/dashboard' : '/onboarding');
    }
  }, [authError, checkingAuth, fetchingAuth, me, queryClient, router]);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const reason = params.get('reason');
    if (reason === 'session_expired') {
      setError('Your session has expired. Please sign in again.');
      return;
    }
    const code = params.get('error');
    if (!code) return;
    const messages: Record<string, string> = {
      missing_oauth_params: 'Google sign-in did not return required OAuth parameters.',
      oauth_state_expired: 'Google sign-in session expired. Please try again.',
      oauth_state_invalid: 'Google OAuth state cookie was invalid. Please clear cookies and retry.',
      oauth_state_mismatch: 'Google OAuth state verification failed. Please retry sign-in.',
      google_exchange_failed: 'Failed to exchange authorization code with Google.',
      session_create_failed: 'Unable to create your login session. Please try signing in again.',
      account_suspended: 'Your account has been suspended. Please contact the platform administrator.'
    };
    setError(messages[code] ?? `Sign-in failed (${code}).`);
  }, []);

  const { data: authCfg } = useQuery({
    queryKey: ['auth-config'],
    queryFn: () => apiRequest<AuthConfigResp>('/api/v1/auth/config')
  });

  const handleGoogleOAuth = (options?: { loginHint?: string; selectAccount?: boolean }) => {
    const params = new URLSearchParams();
    if (options?.selectAccount) {
      params.set('prompt', 'select_account');
    } else if (options?.loginHint) {
      params.set('login_hint', options.loginHint);
    }
    const qs = params.toString();
    window.location.href = `/api/v1/auth/google/start${qs ? `?${qs}` : ''}`;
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

  const isRedirectingToWorkspace =
    !authError && (checkingAuth || (!fetchingAuth && Boolean(me)));

  if (isRedirectingToWorkspace) {
    return (
      <div className="min-h-screen flex flex-col bg-[var(--bg)]">
        <PublicNavbar />
        <div className="flex-1 flex items-center justify-center text-sm text-[var(--fg-muted)]">
          Redirecting to your workspace...
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen flex flex-col bg-[var(--bg)]">
      <PublicNavbar />
      <div className="flex-1 flex items-center justify-center px-4 py-12">
      <div className="w-full max-w-md space-y-6">
        <div className="text-center space-y-2">
          <img
            src="/logo.png"
            alt="Zacrypt"
            className="mx-auto h-12 w-12 rounded-full object-contain shadow-lg"
          />
          <p className="text-sm text-[var(--fg-muted)]">
            Non-custodial white-label Bitcoin &amp; Solana payment infrastructure
          </p>
        </div>

        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <CardTitle>Sign in with Google</CardTitle>
              {authCfg && <Badge tone="info">{authCfg.network.toUpperCase()}</Badge>}
            </div>
            <CardDescription>
              Google Sign-In is only for platform authentication. Your Bitcoin &amp; Solana keys are encrypted
              separately in your browser vault.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {error && <Alert tone="danger">{error}</Alert>}

            {lastLogin ? (
              <div className="space-y-2.5 pt-1">
                <div className="relative">
                  <span className="absolute -top-2.5 right-3 z-10 rounded-full border border-[#F7931A]/40 bg-[var(--surface)] px-2.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-[#F7931A] shadow-sm">
                    Last used
                  </span>
                  <Button
                    type="button"
                    size="lg"
                    className="w-full"
                    disabled={authCfg ? !authCfg.google_oauth_ready : false}
                    onClick={() => handleGoogleOAuth({ loginHint: lastLogin.email })}
                  >
                    <GoogleLogo />
                    <span className="truncate">Continue as {lastLogin.email}</span>
                  </Button>
                </div>

                <Button
                  type="button"
                  variant="outline"
                  size="lg"
                  className="w-full"
                  disabled={authCfg ? !authCfg.google_oauth_ready : false}
                  onClick={() => handleGoogleOAuth({ selectAccount: true })}
                >
                  <GoogleLogo />
                  Use another Google account
                </Button>
              </div>
            ) : (
              <Button
                type="button"
                size="lg"
                className="w-full"
                disabled={authCfg ? !authCfg.google_oauth_ready : false}
                onClick={() => handleGoogleOAuth()}
              >
                <GoogleLogo />
                Continue with Google OAuth
              </Button>
            )}

            {authCfg && !authCfg.google_oauth_ready && (
              <p className="text-xs text-[var(--fg-muted)]">
                Production Google OAuth client credentials are not configured in this local environment.
              </p>
            )}

            <div className="pt-2 space-y-2.5">
              <div className="relative flex items-center">
                <div className="flex-grow border-t border-[var(--border)]" />
                <span className="mx-3 shrink-0 text-[11px] uppercase tracking-wider text-[var(--fg-muted)]">
                  Or continue without Google
                </span>
                <div className="flex-grow border-t border-[var(--border)]" />
              </div>

              <Button
                type="button"
                variant="secondary"
                size="lg"
                className="w-full"
                onClick={() => router.push('/import-wallet')}
              >
                <KeyRound className="h-4 w-4 text-[#F7931A]" />
                Import Existing Wallet
              </Button>

              {localVaults.length > 0 && (
                <div className="flex items-center justify-between rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-[11px] text-emerald-300">
                  <span>Local vault ready on this browser</span>
                  <span className="font-mono font-semibold">
                    fp: {localVaults[0]?.fingerprint}
                  </span>
                </div>
              )}
            </div>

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
                Your BIP39 recovery phrase is generated and encrypted strictly inside your browser. Only watch-only Bitcoin xpubs and Solana public addresses are shared with the gateway.
              </p>
            </div>
          </CardContent>
        </Card>
      </div>
      </div>
    </div>
  );
}
