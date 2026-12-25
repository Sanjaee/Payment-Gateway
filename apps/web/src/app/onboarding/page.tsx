'use client';

import React, { useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, KeyRound, ShieldAlert, Sparkles } from 'lucide-react';
import { apiRequest, fetchAuthMe, setCSRFToken } from '@/lib/api/client';
import {
  autoRegisterHyperEVMFromSeed,
  autoRegisterSolanaFromSeed,
  deriveHyperEVMPublicIdentityFromMnemonic,
  deriveSolanaPublicIdentityFromMnemonic
} from '@/lib/wallet/wallet-manager';
import { ChainIcon } from '@/components/ui/ChainIcon';
import {
  deriveAllPhantomAccountsFromSeed,
  zeroBytes
} from '@/lib/bitcoin/derivation';
import {
  generateWalletMnemonic,
  mnemonicToMasterSeed,
  pickVerificationIndices,
  validateWalletMnemonic,
  type MnemonicWordCount
} from '@/lib/bitcoin/mnemonic';
import type { BitcoinNetwork } from '@/lib/bitcoin/networks';
import {
  buildPhantomCompatibilityReport,
  type PhantomCompatibilityReport
} from '@/lib/bitcoin/phantom';
import { createAndStoreVault } from '@/lib/bitcoin/vault';
import { useVaultStore } from '@/lib/stores/vaultStore';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CopyButton,
  Input,
  Label,
  Textarea
} from '@/components/ui/primitives';
import { Checkbox } from '@/components/ui/checkbox';

type Step = 'choose' | 'backup' | 'verify' | 'password' | 'phantom';

export default function OnboardingPage() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const unlockWithPassword = useVaultStore((s) => s.unlockWithPassword);

  const [network, setNetwork] = useState<BitcoinNetwork>('regtest');
  const [userEmail, setUserEmail] = useState('');
  const [step, setStep] = useState<Step>('choose');
  const [mode, setMode] = useState<'create' | 'import'>('create');

  const [wordCount, setWordCount] = useState<MnemonicWordCount>(12);
  const [mnemonic, setMnemonic] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [label, setLabel] = useState('Primary Merchant Wallet');
  const [verifyIndices, setVerifyIndices] = useState<number[]>([]);
  const [verifyAnswers, setVerifyAnswers] = useState<Record<number, string>>({});
  const [ackRisk, setAckRisk] = useState(false);

  const [vaultPassword, setVaultPassword] = useState('');
  const [vaultPasswordConfirm, setVaultPasswordConfirm] = useState('');
  const [phantomReport, setPhantomReport] = useState<PhantomCompatibilityReport | null>(null);
  const [solanaPreview, setSolanaPreview] = useState<{ publicAddress: string; derivationPath: string } | null>(null);
  const [hypePreview, setHypePreview] = useState<{ publicAddress: string; derivationPath: string } | null>(null);
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    let cancelled = false;
    fetchAuthMe()
      .then((me) => {
        if (cancelled) return;
        setNetwork(me.network);
        setUserEmail(me.user.email);
        if (me.has_wallet) {
          router.replace('/dashboard');
        }
      })
      .catch(() => {
        if (cancelled) return;
        setCSRFToken('');
        queryClient.setQueryData(['auth-me'], null);
        queryClient.removeQueries({ queryKey: ['auth-me'] });
        router.replace('/login?reason=session_expired');
      });
    return () => {
      cancelled = true;
    };
  }, [queryClient, router]);

  const handleGenerateNew = (wc: MnemonicWordCount) => {
    setError('');
    setMode('create');
    setWordCount(wc);
    const phrase = generateWalletMnemonic(wc);
    setMnemonic(phrase);
    setVerifyIndices(pickVerificationIndices(wc, 3));
    setVerifyAnswers({});
    setAckRisk(false);
    setStep('backup');
  };

  const handleStartImport = () => {
    setError('');
    setMode('import');
    setMnemonic('');
    setStep('backup');
  };

  const handleProceedFromBackup = () => {
    setError('');
    const check = validateWalletMnemonic(mnemonic);
    if (!check.valid) {
      setError(check.error ?? 'Invalid BIP39 mnemonic.');
      return;
    }
    setMnemonic(check.normalized);
    setWordCount(check.wordCount === 24 ? 24 : 12);
    if (!ackRisk) {
      setError('Please acknowledge that losing your recovery phrase means losing wallet access.');
      return;
    }
    if (mode === 'create') {
      setStep('verify');
    } else {
      setStep('password');
    }
  };

  const handleVerifyWords = () => {
    setError('');
    const words = mnemonic.split(' ');
    for (const idx of verifyIndices) {
      const entered = (verifyAnswers[idx] ?? '').trim().toLowerCase();
      if (entered !== words[idx]) {
        setError(`Word #${idx + 1} does not match your recovery phrase.`);
        return;
      }
    }
    setStep('password');
  };

  const handlePreparePhantomPreview = async () => {
    setError('');
    if (vaultPassword.length < 8) {
      setError('Local vault password must be at least 8 characters.');
      return;
    }
    if (vaultPassword !== vaultPasswordConfirm) {
      setError('Passwords do not match.');
      return;
    }
    try {
      const [report, solIdentity, hypeIdentity] = await Promise.all([
        buildPhantomCompatibilityReport(mnemonic, network, passphrase),
        deriveSolanaPublicIdentityFromMnemonic(mnemonic, passphrase),
        deriveHyperEVMPublicIdentityFromMnemonic(mnemonic, passphrase)
      ]);
      setPhantomReport(report);
      setSolanaPreview(solIdentity);
      setHypePreview(hypeIdentity);
      setStep('phantom');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to derive wallet address preview');
    }
  };

  const handleCompleteSetup = async () => {
    setError('');
    setSubmitting(true);
    try {
      const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
      let accountsPayload;
      let fingerprint = '';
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
      } finally {
        zeroBytes(seed);
      }

      // Encrypt & store mnemonic locally in IndexedDB ONLY (never transmitted to backend)
      const vaultMeta = await createAndStoreVault({
        label,
        mnemonic,
        password: vaultPassword,
        passphrase,
        defaultNetwork: network
      });

      // Register public xpubs & descriptors ONLY with backend
      const regRes = await apiRequest<{ wallet?: { id?: string } }>('/api/v1/wallets/register', {
        method: 'POST',
        body: JSON.stringify({
          label,
          master_fingerprint: fingerprint,
          mnemonic_word_count: wordCount,
          has_bip39_passphrase: Boolean(passphrase),
          accounts: accountsPayload
        })
      });

      await unlockWithPassword(vaultMeta.walletId, vaultPassword, passphrase);
      const activeSeed = useVaultStore.getState().seed;
      if (activeSeed) {
        await autoRegisterSolanaFromSeed(activeSeed, label, network, {
          walletId: regRes?.wallet?.id,
          masterFingerprint: fingerprint
        });
        await autoRegisterHyperEVMFromSeed(activeSeed, label, network, {
          walletId: regRes?.wallet?.id,
          masterFingerprint: fingerprint
        });
      }
      // Clear mnemonic from React state immediately
      setMnemonic('');
      setPassphrase('');
      setVaultPassword('');
      setVaultPasswordConfirm('');
      router.replace('/dashboard');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to register wallet');
    } finally {
      setSubmitting(false);
    }
  };

  const words = mnemonic ? mnemonic.split(' ') : [];

  return (
    <div className="min-h-screen bg-[var(--bg)] px-4 py-10">
      <div className="mx-auto max-w-2xl space-y-6">
        <div className="flex items-center justify-between">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Non-Custodial Wallet Setup</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Signed in as {userEmail || '...'} • Network: {network.toUpperCase()}
            </p>
          </div>
          <Badge tone="bitcoin">BIP39 + BIP84 + BIP86</Badge>
        </div>

        {error && <Alert tone="danger">{error}</Alert>}

        {step === 'choose' && (
          <Card>
            <CardHeader>
              <CardTitle>Create or Restore Your Bitcoin Wallet</CardTitle>
              <CardDescription>
                Your recovery phrase is generated locally in your browser via CSPRNG and never leaves this device.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div>
                <Label htmlFor="wallet-label">Wallet Name</Label>
                <Input
                  id="wallet-label"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                />
              </div>

              <div className="grid sm:grid-cols-2 gap-3 pt-2">
                <Button
                  type="button"
                  size="lg"
                  onClick={() => handleGenerateNew(12)}
                >
                  <Sparkles className="h-4 w-4" /> Create 12-Word Wallet
                </Button>
                <Button
                  type="button"
                  size="lg"
                  variant="secondary"
                  onClick={() => handleGenerateNew(24)}
                >
                  <KeyRound className="h-4 w-4" /> Create 24-Word Wallet
                </Button>
              </div>

              <div className="pt-2 border-t border-[var(--border)]">
                <Button
                  type="button"
                  variant="outline"
                  className="w-full"
                  onClick={handleStartImport}
                >
                  Restore Existing BIP39 Recovery Phrase
                </Button>
              </div>
            </CardContent>
          </Card>
        )}

        {step === 'backup' && (
          <Card>
            <CardHeader>
              <CardTitle>
                {mode === 'create'
                  ? `Back Up Your ${wordCount}-Word Recovery Phrase`
                  : 'Enter Existing BIP39 Recovery Phrase'}
              </CardTitle>
              <CardDescription>
                {mode === 'create'
                  ? 'Displayed once during setup. Write these words down offline in exact order.'
                  : 'Imported locally in your browser; never sent to any server.'}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <Alert tone="warning" title="Critical Security Notice">
                Losing this recovery phrase means permanently losing access to your Bitcoin funds. Never share it with anyone, and beware of malicious browser extensions or clipboard hijackers.
              </Alert>

              {mode === 'create' ? (
                <div className="space-y-3">
                  <div
                    data-testid="mnemonic-grid"
                    className="grid grid-cols-2 sm:grid-cols-3 gap-2.5 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4"
                  >
                    {words.map((word, idx) => (
                      <div
                        key={idx}
                        className="flex items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-sm font-mono"
                      >
                        <span className="text-[11px] text-[var(--fg-muted)] w-5">{idx + 1}.</span>
                        <span className="font-medium">{word}</span>
                      </div>
                    ))}
                  </div>
                  <div className="flex justify-end">
                    <CopyButton value={mnemonic} label="Copy Phrase (Caution)" />
                  </div>
                </div>
              ) : (
                <div>
                  <Label htmlFor="import-mnemonic">12 or 24 BIP39 Words</Label>
                  <Textarea
                    id="import-mnemonic"
                    rows={3}
                    placeholder="abandon abandon abandon ..."
                    value={mnemonic}
                    onChange={(e) => setMnemonic(e.target.value)}
                  />
                </div>
              )}

              <div>
                <Label htmlFor="bip39-passphrase">Optional BIP39 Passphrase (Leave blank if none)</Label>
                <Input
                  id="bip39-passphrase"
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
                  I understand this recovery phrase controls my funds, is shown only once, and cannot be recovered by Zacrypt or Google if lost.
                </span>
              </label>

              <div className="flex justify-between pt-2">
                <Button type="button" variant="ghost" onClick={() => setStep('choose')}>
                  Back
                </Button>
                <Button type="button" onClick={handleProceedFromBackup}>
                  {mode === 'create' ? 'Verify Backup Words' : 'Continue'}
                </Button>
              </div>
            </CardContent>
          </Card>
        )}

        {step === 'verify' && (
          <Card>
            <CardHeader>
              <CardTitle>Confirm Recovery Phrase Words</CardTitle>
              <CardDescription>
                Enter the requested words from your backup to confirm you saved them accurately.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="grid sm:grid-cols-3 gap-3">
                {verifyIndices.map((idx) => (
                  <div key={idx}>
                    <Label htmlFor={`verify-${idx}`}>Word #{idx + 1}</Label>
                    <Input
                      id={`verify-${idx}`}
                      data-testid={`verify-word-${idx}`}
                      value={verifyAnswers[idx] ?? ''}
                      onChange={(e) =>
                        setVerifyAnswers((prev) => ({ ...prev, [idx]: e.target.value }))
                      }
                      placeholder={`Word #${idx + 1}`}
                    />
                  </div>
                ))}
              </div>
              <div className="flex justify-between pt-2">
                <Button type="button" variant="ghost" onClick={() => setStep('backup')}>
                  Back
                </Button>
                <Button type="button" onClick={handleVerifyWords}>
                  Confirm Words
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
                Your mnemonic is encrypted locally with PBKDF2-SHA256 (600,000 rounds) + AES-256-GCM inside IndexedDB.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div>
                <Label htmlFor="vault-pass">Vault Password (min 8 characters)</Label>
                <Input
                  id="vault-pass"
                  type="password"
                  value={vaultPassword}
                  onChange={(e) => setVaultPassword(e.target.value)}
                />
              </div>
              <div>
                <Label htmlFor="vault-pass-confirm">Confirm Vault Password</Label>
                <Input
                  id="vault-pass-confirm"
                  type="password"
                  value={vaultPasswordConfirm}
                  onChange={(e) => setVaultPasswordConfirm(e.target.value)}
                />
              </div>
              <div className="flex justify-between pt-2">
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => setStep(mode === 'create' ? 'verify' : 'backup')}
                >
                  Back
                </Button>
                <Button type="button" onClick={handlePreparePhantomPreview}>
                  Review Wallet Addresses
                </Button>
              </div>
            </CardContent>
          </Card>
        )}

        {step === 'phantom' && phantomReport && (
          <Card>
            <CardHeader>
              <div className="flex items-center justify-between">
                <CardTitle>Multi-Chain Address Verification</CardTitle>
                <Badge tone="success">
                  <CheckCircle2 className="h-3 w-3" /> Verified Locally
                </Badge>
              </div>
              <CardDescription>
                Master Fingerprint <span className="font-mono">{phantomReport.fingerprint}</span> — Derived locally from your BIP39 recovery phrase across Bitcoin, Solana &amp; HyperEVM.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] divide-y divide-[var(--border)] text-xs">
                {solanaPreview && (
                  <div className="flex items-start gap-3 p-3.5">
                    <ChainIcon chain="solana" size="lg" className="mt-0.5" />
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
                        <span className="font-medium text-[var(--fg)]">Solana (SOL / USDC / USDT)</span>
                        <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                          {solanaPreview.derivationPath}
                        </span>
                      </div>
                      <div className="font-mono break-all text-[var(--fg)]" data-testid="onboarding-sol-addr">
                        {solanaPreview.publicAddress}
                      </div>
                    </div>
                  </div>
                )}
                {hypePreview && (
                  <div className="flex items-start gap-3 p-3.5">
                    <ChainIcon chain="hyperevm" size="lg" className="mt-0.5" />
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
                        <span className="font-medium text-[var(--fg)]">HyperEVM (HYPE)</span>
                        <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                          {hypePreview.derivationPath}
                        </span>
                      </div>
                      <div className="font-mono break-all text-[var(--fg)]" data-testid="onboarding-hype-addr">
                        {hypePreview.publicAddress}
                      </div>
                    </div>
                  </div>
                )}
                <div className="flex items-start gap-3 p-3.5">
                  <ChainIcon chain="bitcoin" size="lg" className="mt-0.5" />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
                      <span className="font-medium text-[var(--fg)]">Bitcoin Mainnet · Native SegWit</span>
                      <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                        {phantomReport.mainnetNativeSegwit.path}
                      </span>
                    </div>
                    <div className="font-mono break-all text-[var(--fg)]" data-testid="phantom-bip84-addr">
                      {phantomReport.mainnetNativeSegwit.address}
                    </div>
                  </div>
                </div>
                <div className="flex items-start gap-3 p-3.5">
                  <ChainIcon chain="bitcoin" size="lg" className="mt-0.5" />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
                      <span className="font-medium text-[var(--fg)]">Bitcoin Mainnet · Taproot</span>
                      <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                        {phantomReport.mainnetTaproot.path}
                      </span>
                    </div>
                    <div className="font-mono break-all text-[var(--fg)]" data-testid="phantom-bip86-addr">
                      {phantomReport.mainnetTaproot.address}
                    </div>
                  </div>
                </div>
                <div className="flex items-start gap-3 p-3.5">
                  <ChainIcon chain="bitcoin" size="lg" className="mt-0.5" />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
                      <span className="font-medium text-[var(--fg)]">
                        Bitcoin {network.toUpperCase()} Gateway · Native SegWit
                      </span>
                      <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                        {phantomReport.activeNetworkNativeSegwit.path}
                      </span>
                    </div>
                    <div className="font-mono break-all text-[#F7931A]">
                      {phantomReport.activeNetworkNativeSegwit.address}
                    </div>
                  </div>
                </div>
              </div>

              <Alert tone="info" title="What gets sent to the gateway?">
                <span className="inline-flex items-center gap-1">
                  <ShieldAlert className="h-3.5 w-3.5 shrink-0" />
                  Only your watch-only extended public keys (Bitcoin BIP84/BIP86 xpub/tpub and Solana public address) are registered so the backend can monitor incoming payments.
                </span>
              </Alert>

              <div className="flex justify-between pt-2">
                <Button type="button" variant="ghost" onClick={() => setStep('password')}>
                  Back
                </Button>
                <Button type="button" onClick={handleCompleteSetup} disabled={submitting}>
                  {submitting ? 'Registering Public Keys...' : 'Complete Non-Custodial Setup'}
                </Button>
              </div>
            </CardContent>
          </Card>
        )}
      </div>
    </div>
  );
}
