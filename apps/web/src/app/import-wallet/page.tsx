'use client';

import React, { useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useQueryClient } from '@tanstack/react-query';
import {
  apiRequest,
  fetchAuthMe,
  setCSRFToken
} from '@/lib/api/client';
import {
  deriveAllPhantomAccountsFromSeed,
  signWalletAuthChallenge,
  zeroBytes
} from '@/lib/bitcoin/derivation';
import {
  mnemonicToMasterSeed,
  validateWalletMnemonic,
  type MnemonicWordCount
} from '@/lib/bitcoin/mnemonic';
import type { BitcoinNetwork } from '@/lib/bitcoin/networks';
import { createAndStoreVault } from '@/lib/bitcoin/vault';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { autoRegisterSolanaFromSeed } from '@/lib/wallet/wallet-manager';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label
} from '@/components/ui/primitives';
import { Checkbox } from '@/components/ui/checkbox';

type Step = 'phrase' | 'password';

interface AuthConfigResp {
  network: BitcoinNetwork;
  google_oauth_ready: boolean;
  regtest_oauth_stub: boolean;
}

interface WalletChallengeResp {
  challenge_token: string;
  message: string;
  expires_at: string;
  network: BitcoinNetwork;
}

interface WalletLoginResp {
  user: {
    id: string;
    merchant_id: string;
    email: string;
    full_name: string;
    avatar_url?: string;
  };
  csrf_token: string;
  has_wallet: boolean;
  network: BitcoinNetwork;
}

export default function ImportWalletPage() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const unlockWithPassword = useVaultStore((s) => s.unlockWithPassword);

  const [checkingAuth, setCheckingAuth] = useState(true);
  const [network, setNetwork] = useState<BitcoinNetwork>('signet');
  const [step, setStep] = useState<Step>('phrase');

  const [label, setLabel] = useState('Primary Merchant Wallet');
  const [wordCount, setWordCount] = useState<MnemonicWordCount>(12);
  const [words, setWords] = useState<string[]>(() => Array<string>(24).fill(''));
  const [passphrase, setPassphrase] = useState('');
  const [ackRisk, setAckRisk] = useState(false);

  const [vaultPassword, setVaultPassword] = useState('');
  const [vaultPasswordConfirm, setVaultPasswordConfirm] = useState('');
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const wordInputRefs = useRef<Array<HTMLInputElement | null>>([]);

  useEffect(() => {
    let active = true;
    apiRequest<AuthConfigResp>('/api/v1/auth/config')
      .then((cfg) => {
        if (active && cfg?.network) {
          setNetwork(cfg.network);
        }
      })
      .catch(() => {});

    fetchAuthMe()
      .then((me) => {
        if (!active) return;
        router.replace(me.has_wallet ? '/dashboard' : '/onboarding');
      })
      .catch(() => {
        if (active) setCheckingAuth(false);
      });

    return () => {
      active = false;
    };
  }, [router]);

  const handleWordChange = (idx: number, raw: string) => {
    setError('');
    // Handle multi-word typing/autofill or space trigger cleanly
    if (/\s/.test(raw)) {
      const tokens = raw
        .trim()
        .toLowerCase()
        .split(/\s+/)
        .filter(Boolean);
      if (tokens.length > 1) {
        applyWordListAt(idx, tokens);
        return;
      }
      const single = tokens[0] ?? '';
      setWords((prev) => {
        const next = [...prev];
        next[idx] = single;
        return next;
      });
      if (single && idx + 1 < wordCount) {
        wordInputRefs.current[idx + 1]?.focus();
      }
      return;
    }

    setWords((prev) => {
      const next = [...prev];
      next[idx] = raw.toLowerCase();
      return next;
    });
  };

  const applyWordListAt = (startIdx: number, tokens: string[]) => {
    let nextCount: MnemonicWordCount = wordCount;
    if (startIdx === 0 && tokens.length > 12) {
      nextCount = 24;
      setWordCount(24);
    } else if (startIdx === 0 && tokens.length === 12) {
      nextCount = 12;
      setWordCount(12);
    } else if (startIdx + tokens.length > 12) {
      nextCount = 24;
      setWordCount(24);
    }

    setWords((prev) => {
      const next = [...prev];
      for (let i = 0; i < tokens.length && startIdx + i < 24; i++) {
        next[startIdx + i] = tokens[i] ?? '';
      }
      return next;
    });

    const focusTarget = Math.min(startIdx + tokens.length, nextCount - 1);
    window.requestAnimationFrame(() => {
      wordInputRefs.current[focusTarget]?.focus();
    });
  };

  const handleWordPaste = (idx: number, e: React.ClipboardEvent<HTMLInputElement>) => {
    const pasted = e.clipboardData.getData('text');
    if (!pasted) return;
    const tokens = pasted
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter(Boolean);
    if (tokens.length <= 1) return;
    e.preventDefault();
    setError('');
    applyWordListAt(idx, tokens);
  };

  const handleWordKeyDown = (idx: number, e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault();
      if (idx + 1 < wordCount) {
        wordInputRefs.current[idx + 1]?.focus();
      }
    } else if (e.key === 'Backspace' && !words[idx] && idx > 0) {
      e.preventDefault();
      wordInputRefs.current[idx - 1]?.focus();
    }
  };

  const handleSwitchWordCount = (nextCount: MnemonicWordCount) => {
    setError('');
    setWordCount(nextCount);
  };

  const handleProceedToPassword = () => {
    setError('');
    const activeWords = words.slice(0, wordCount).map((w) => w.trim().toLowerCase());
    if (activeWords.some((w) => w.length === 0)) {
      setError(`Please fill in all ${wordCount} BIP39 recovery words.`);
      return;
    }

    const phrase = activeWords.join(' ');
    const check = validateWalletMnemonic(phrase);
    if (!check.valid) {
      setError(check.error ?? 'Invalid BIP39 recovery phrase.');
      return;
    }
    if (!ackRisk) {
      setError(
        'Please acknowledge that losing your recovery phrase means losing wallet access.'
      );
      return;
    }

    const normalizedWords = check.normalized.split(' ');
    setWords((prev) => {
      const next = [...prev];
      for (let i = 0; i < normalizedWords.length; i++) {
        next[i] = normalizedWords[i] ?? '';
      }
      return next;
    });
    setStep('password');
  };

  const handleCompleteImportLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');

    if (vaultPassword.length < 8) {
      setError('Local vault password must be at least 8 characters.');
      return;
    }
    if (vaultPassword !== vaultPasswordConfirm) {
      setError('Passwords do not match.');
      return;
    }

    const phrase = words
      .slice(0, wordCount)
      .map((w) => w.trim().toLowerCase())
      .join(' ');
    const check = validateWalletMnemonic(phrase);
    if (!check.valid) {
      setError(check.error ?? 'Invalid BIP39 recovery phrase.');
      setStep('phrase');
      return;
    }

    setSubmitting(true);
    try {
      const seed = await mnemonicToMasterSeed(check.normalized, passphrase);
      let accountsPayload: Array<{
        purpose: 'bip84' | 'bip86';
        account_index: number;
        derivation_path: string;
        account_xpub: string;
        external_descriptor: string;
        internal_descriptor: string;
      }> = [];
      let fingerprint = '';
      let challengeToken = '';
      let signatureHex = '';

      try {
        const accounts = deriveAllPhantomAccountsFromSeed(seed, network, 0);
        fingerprint = accounts[0]?.fingerprint ?? '';
        accountsPayload = accounts.map((a) => ({
          purpose: a.purpose,
          account_index: a.accountIndex,
          derivation_path: a.derivationPath,
          account_xpub: a.accountXpub,
          external_descriptor: a.externalDescriptor,
          internal_descriptor: a.internalDescriptor
        }));

        const challenge = await apiRequest<WalletChallengeResp>(
          '/api/v1/auth/wallet/challenge',
          { method: 'POST' }
        );
        challengeToken = challenge.challenge_token;
        signatureHex = signWalletAuthChallenge(seed, network, challenge.message);
      } finally {
        zeroBytes(seed);
      }

      // Encrypt & store mnemonic strictly inside IndexedDB on this device
      const vaultMeta = await createAndStoreVault({
        label: label.trim() || 'Primary Merchant Wallet',
        mnemonic: check.normalized,
        password: vaultPassword,
        passphrase,
        defaultNetwork: network
      });

      // Exchange signed cryptographic challenge + watch-only xpubs for session cookie
      const loginRes = await apiRequest<WalletLoginResp>('/api/v1/auth/wallet/login', {
        method: 'POST',
        body: JSON.stringify({
          challenge_token: challengeToken,
          signature_hex: signatureHex,
          label: label.trim() || 'Primary Merchant Wallet',
          master_fingerprint: fingerprint,
          mnemonic_word_count: wordCount,
          has_bip39_passphrase: Boolean(passphrase),
          accounts: accountsPayload
        })
      });

      setCSRFToken(loginRes.csrf_token);
      await unlockWithPassword(vaultMeta.walletId, vaultPassword, passphrase);
      const activeSeed = useVaultStore.getState().seed;
      if (activeSeed) {
        await autoRegisterSolanaFromSeed(activeSeed, label.trim() || 'Primary Merchant Wallet', network, {
          masterFingerprint: fingerprint
        });
      }

      // Clear sensitive inputs from React state immediately
      setWords(Array<string>(24).fill(''));
      setPassphrase('');
      setVaultPassword('');
      setVaultPasswordConfirm('');

      await queryClient.invalidateQueries({ queryKey: ['auth-me'] });
      router.replace('/dashboard');
    } catch (err) {
      setError(
        err instanceof Error ? err.message : 'Failed to import wallet and sign in'
      );
    } finally {
      setSubmitting(false);
    }
  };

  if (checkingAuth) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] text-sm text-[var(--fg-muted)]">
        Checking workspace session...
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-[var(--bg)] px-4 py-10">
      <div className="mx-auto max-w-2xl space-y-6">
        <div className="flex items-center justify-between">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">
              Non-Custodial Wallet Setup
            </h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Wallet-only access (no Google login required) • Network:{' '}
              {network.toUpperCase()}
            </p>
          </div>
          <Badge tone="bitcoin">BIP39 + BIP84 + BIP86</Badge>
        </div>

        {error && <Alert tone="danger">{error}</Alert>}

        {step === 'phrase' && (
          <Card>
            <CardHeader>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <CardTitle>Import Your {wordCount}-Word Recovery Phrase</CardTitle>
                  <CardDescription>
                    Enter or paste your existing BIP39 phrase locally. Your seed never
                    leaves this browser.
                  </CardDescription>
                </div>
                <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-1">
                  <button
                    type="button"
                    onClick={() => handleSwitchWordCount(12)}
                    className={`rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer ${
                      wordCount === 12
                        ? 'bg-[#F7931A] text-slate-950'
                        : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                    }`}
                  >
                    12 Words
                  </button>
                  <button
                    type="button"
                    onClick={() => handleSwitchWordCount(24)}
                    className={`rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer ${
                      wordCount === 24
                        ? 'bg-[#F7931A] text-slate-950'
                        : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                    }`}
                  >
                    24 Words
                  </button>
                </div>
              </div>
            </CardHeader>

            <CardContent className="space-y-4">
              <div>
                <Label htmlFor="import-wallet-label">Wallet Name</Label>
                <Input
                  id="import-wallet-label"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder="Primary Merchant Wallet"
                />
              </div>

              <Alert tone="warning" title="Critical Security Notice">
                Your recovery phrase gives full control over your funds. Verify you are
                not screen-sharing, and never share these words with anyone or any
                external website.
              </Alert>

              <div
                data-testid="import-mnemonic-grid"
                className="grid grid-cols-2 sm:grid-cols-3 gap-2.5 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4"
              >
                {Array.from({ length: wordCount }).map((_, idx) => (
                  <label
                    key={idx}
                    className="flex items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-sm font-mono focus-within:border-[#F7931A]/70 focus-within:ring-1 focus-within:ring-[#F7931A]/40 transition-colors"
                  >
                    <span className="text-[11px] text-[var(--fg-muted)] w-5 shrink-0 select-none">
                      {idx + 1}.
                    </span>
                    <input
                      ref={(el) => {
                        wordInputRefs.current[idx] = el;
                      }}
                      type="text"
                      value={words[idx] ?? ''}
                      onChange={(e) => handleWordChange(idx, e.target.value)}
                      onPaste={(e) => handleWordPaste(idx, e)}
                      onKeyDown={(e) => handleWordKeyDown(idx, e)}
                      placeholder="word"
                      autoComplete="off"
                      autoCorrect="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      aria-label={`Recovery word ${idx + 1}`}
                      className="w-full min-w-0 bg-transparent text-sm font-medium text-[var(--fg)] outline-none placeholder:text-[var(--fg-muted)]/35"
                    />
                  </label>
                ))}
              </div>

              <p className="text-[11px] text-[var(--fg-muted)]">
                Tip: Paste your full 12 or 24 words into word #1 to fill all boxes
                automatically.
              </p>

              <div>
                <Label htmlFor="import-bip39-passphrase">
                  Optional BIP39 Passphrase (Leave blank if none)
                </Label>
                <Input
                  id="import-bip39-passphrase"
                  type="password"
                  value={passphrase}
                  onChange={(e) => setPassphrase(e.target.value)}
                  placeholder="Optional advanced 25th-word passphrase"
                />
              </div>

              <label className="flex items-start gap-2.5 text-xs text-[var(--fg-muted)] cursor-pointer">
                <Checkbox
                  checked={ackRisk}
                  onCheckedChange={(v) => setAckRisk(v === true)}
                  className="mt-0.5"
                />
                <span>
                  I understand this recovery phrase controls my Bitcoin funds, is
                  encrypted only on this device, and cannot be recovered by Zacrypt
                  if lost.
                </span>
              </label>

              <div className="flex justify-between pt-2">
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => router.push('/login')}
                >
                  Back
                </Button>
                <Button type="button" onClick={handleProceedToPassword}>
                  Continue
                </Button>
              </div>
            </CardContent>
          </Card>
        )}

        {step === 'password' && (
          <Card>
            <CardHeader>
              <CardTitle>Encrypt Local Signing Vault</CardTitle>
              <CardDescription>
                Your mnemonic is encrypted locally with PBKDF2-SHA256 (600,000 rounds) +
                AES-256-GCM inside IndexedDB.
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form onSubmit={handleCompleteImportLogin} className="space-y-4">
                <div>
                  <Label htmlFor="import-vault-pass">
                    Vault Password (min 8 characters)
                  </Label>
                  <Input
                    id="import-vault-pass"
                    type="password"
                    value={vaultPassword}
                    onChange={(e) => setVaultPassword(e.target.value)}
                    minLength={8}
                    required
                  />
                </div>
                <div>
                  <Label htmlFor="import-vault-pass-confirm">
                    Confirm Vault Password
                  </Label>
                  <Input
                    id="import-vault-pass-confirm"
                    type="password"
                    value={vaultPasswordConfirm}
                    onChange={(e) => setVaultPasswordConfirm(e.target.value)}
                    minLength={8}
                    required
                  />
                </div>
                <div className="flex justify-between pt-2">
                  <Button
                    type="button"
                    variant="ghost"
                    disabled={submitting}
                    onClick={() => {
                      setError('');
                      setStep('phrase');
                    }}
                  >
                    Back
                  </Button>
                  <Button type="submit" disabled={submitting}>
                    {submitting
                      ? 'Encrypting & Signing In...'
                      : 'Import & Sign In'}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>
        )}
      </div>
    </div>
  );
}
