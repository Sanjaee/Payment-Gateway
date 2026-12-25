'use client';

import React, { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { RefreshCw } from 'lucide-react';
import { apiRequest } from '@/lib/api/client';
import { autoRegisterHyperEVMFromSeed, autoRegisterSolanaFromSeed } from '@/lib/wallet/wallet-manager';
import type { WalletSummary } from '@/lib/api/schemas';
import { deriveAllPhantomAccountsFromSeed, zeroBytes } from '@/lib/bitcoin/derivation';
import {
  generateWalletMnemonic,
  mnemonicToMasterSeed,
  validateWalletMnemonic,
  type MnemonicWordCount
} from '@/lib/bitcoin/mnemonic';
import type { BitcoinNetwork } from '@/lib/bitcoin/networks';
import { createAndStoreVault, listVaultMetadata, unlockVault } from '@/lib/bitcoin/vault';
import { useVaultStore } from '@/lib/stores/vaultStore';
import {
  Alert,
  Button,
  CopyButton,
  Input,
  Label,
  Modal,
  SlideTransition,
  type SlideDirection
} from '@/components/ui/primitives';
import { Checkbox } from '@/components/ui/checkbox';

type Step = 'phrase' | 'password';

export function AddWalletModal({
  open,
  onClose,
  network,
  mode = 'import',
  onWalletCreated
}: {
  open: boolean;
  onClose: () => void;
  network: BitcoinNetwork;
  mode?: 'create' | 'import';
  onWalletCreated?: (wallet: WalletSummary) => void;
}) {
  const queryClient = useQueryClient();

  const [step, setStep] = useState<Step>('phrase');
  const [slideDir, setSlideDir] = useState<SlideDirection>('forward');
  const [label, setLabel] = useState(mode === 'create' ? 'New Wallet' : 'Secondary Wallet');
  const [wordCount, setWordCount] = useState<MnemonicWordCount>(12);
  const [words, setWords] = useState<string[]>(() => Array<string>(24).fill(''));
  const [generatedMnemonic, setGeneratedMnemonic] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [ackRisk, setAckRisk] = useState(false);

  const [vaultPassword, setVaultPassword] = useState('');
  const [vaultPasswordConfirm, setVaultPasswordConfirm] = useState('');
  const [hasExistingLocalVaults, setHasExistingLocalVaults] = useState(false);
  const [existingFirstVaultId, setExistingFirstVaultId] = useState<string | null>(null);
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const wordInputRefs = useRef<Array<HTMLInputElement | null>>([]);

  useEffect(() => {
    if (open) {
      setStep('phrase');
      setSlideDir('forward');
      setLabel(mode === 'create' ? 'New Wallet' : 'Secondary Wallet');
      setWordCount(12);
      setPassphrase('');
      setAckRisk(false);
      setVaultPassword('');
      setVaultPasswordConfirm('');
      setError('');
      setSubmitting(false);
      if (mode === 'create') {
        setGeneratedMnemonic(generateWalletMnemonic(12));
        setWords(Array<string>(24).fill(''));
      } else {
        setGeneratedMnemonic('');
        setWords(Array<string>(24).fill(''));
      }
      void listVaultMetadata()
        .then((metas) => {
          setHasExistingLocalVaults(metas.length > 0);
          setExistingFirstVaultId(metas[0]?.walletId ?? null);
        })
        .catch(() => {
          setHasExistingLocalVaults(false);
          setExistingFirstVaultId(null);
        });
      return;
    }

    const timer = window.setTimeout(() => {
      setStep('phrase');
      setSlideDir('forward');
      setWords(Array<string>(24).fill(''));
      setGeneratedMnemonic('');
      setPassphrase('');
      setAckRisk(false);
      setVaultPassword('');
      setVaultPasswordConfirm('');
      setError('');
      setSubmitting(false);
    }, 180);
    return () => window.clearTimeout(timer);
  }, [open, mode]);

  const handleSelectWordCountCreate = (wc: MnemonicWordCount) => {
    setError('');
    setWordCount(wc);
    setGeneratedMnemonic(generateWalletMnemonic(wc));
  };

  const handleRegenerateCreate = () => {
    setError('');
    setGeneratedMnemonic(generateWalletMnemonic(wordCount));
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

  const handleWordChange = (idx: number, raw: string) => {
    setError('');
    if (/\s/.test(raw)) {
      const tokens = raw.trim().toLowerCase().split(/\s+/).filter(Boolean);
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

  const handleWordPaste = (idx: number, e: React.ClipboardEvent<HTMLInputElement>) => {
    const pasted = e.clipboardData.getData('text');
    if (!pasted) return;
    const tokens = pasted.trim().toLowerCase().split(/\s+/).filter(Boolean);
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

  const getCurrentMnemonicPhrase = (): string => {
    if (mode === 'create') {
      return generatedMnemonic;
    }
    return words.slice(0, wordCount).map((w) => w.trim().toLowerCase()).join(' ');
  };

  const persistWalletWithPassword = async (passwordToUse: string) => {
    const check = validateWalletMnemonic(getCurrentMnemonicPhrase());
    if (!check.valid) {
      setError(check.error ?? 'Invalid BIP39 recovery phrase.');
      setSlideDir('backward');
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

      const defaultName = mode === 'create' ? 'New Wallet' : 'Secondary Wallet';
      const walletLabel = label.trim() || defaultName;
      const solSeedForAuto = await mnemonicToMasterSeed(check.normalized, passphrase);
      await createAndStoreVault({
        label: walletLabel,
        mnemonic: check.normalized,
        password: passwordToUse,
        passphrase,
        defaultNetwork: network
      });

      const res = await apiRequest<{ wallet: WalletSummary; wallets: WalletSummary[] }>(
        '/api/v1/wallets',
        {
          method: 'POST',
          body: JSON.stringify({
            label: walletLabel,
            master_fingerprint: fingerprint,
            mnemonic_word_count: wordCount,
            has_bip39_passphrase: Boolean(passphrase),
            activate: false,
            accounts: accountsPayload
          })
        }
      );

      try {
        await autoRegisterSolanaFromSeed(solSeedForAuto, walletLabel, network, {
          walletId: res.wallet.id,
          masterFingerprint: fingerprint
        });
        await autoRegisterHyperEVMFromSeed(solSeedForAuto, walletLabel, network, {
          walletId: res.wallet.id,
          masterFingerprint: fingerprint
        });
      } finally {
        zeroBytes(solSeedForAuto);
      }

      setWords(Array<string>(24).fill(''));
      setGeneratedMnemonic('');
      setPassphrase('');
      setVaultPassword('');
      setVaultPasswordConfirm('');

      await queryClient.invalidateQueries({ queryKey: ['auth-me'] });
      await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      await queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
      await queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
      await queryClient.invalidateQueries({ queryKey: ['hyperevm-wallets'] });

      onClose();
      onWalletCreated?.(res.wallet);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add wallet.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleContinue = () => {
    setError('');
    if (mode === 'import') {
      const activeWords = words.slice(0, wordCount).map((w) => w.trim().toLowerCase());
      if (activeWords.some((w) => w.length === 0)) {
        setError(`Please fill in all ${wordCount} BIP39 recovery words.`);
        return;
      }
    }
    const check = validateWalletMnemonic(getCurrentMnemonicPhrase());
    if (!check.valid) {
      setError(check.error ?? 'Invalid BIP39 recovery phrase.');
      return;
    }
    if (!ackRisk) {
      setError('Please acknowledge that losing your recovery phrase means losing wallet access.');
      return;
    }

    if (mode === 'import') {
      const normalized = check.normalized.split(' ');
      setWords((prev) => {
        const next = [...prev];
        for (let i = 0; i < normalized.length; i++) {
          next[i] = normalized[i] ?? '';
        }
        return next;
      });
    } else {
      setGeneratedMnemonic(check.normalized);
    }

    // If Master Vault Password is already unlocked in memory, skip password step completely (Phantom UX).
    const activeMasterPw = useVaultStore.getState().masterPassword;
    if (activeMasterPw) {
      void persistWalletWithPassword(activeMasterPw);
      return;
    }

    setSlideDir('forward');
    setStep('password');
  };

  const handleSubmitWallet = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (vaultPassword.length < 8) {
      setError('Master vault password must be at least 8 characters.');
      return;
    }
    if (!hasExistingLocalVaults && vaultPassword !== vaultPasswordConfirm) {
      setError('Passwords do not match.');
      return;
    }

    if (hasExistingLocalVaults && existingFirstVaultId) {
      setSubmitting(true);
      try {
        await unlockVault(existingFirstVaultId, vaultPassword);
        await useVaultStore.getState().unlockWithPassword(existingFirstVaultId, vaultPassword);
      } catch (err) {
        setSubmitting(false);
        setError(err instanceof Error ? err.message : 'Incorrect Master Vault Password.');
        return;
      }
      setSubmitting(false);
    }

    await persistWalletWithPassword(vaultPassword);
  };

  const generatedWords = generatedMnemonic ? generatedMnemonic.split(' ') : [];

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={
        step === 'phrase'
          ? mode === 'create'
            ? 'Create New Wallet'
            : 'Import Additional Wallet'
          : 'Encrypt Local Signing Vault'
      }
      maxWidthClass="max-w-2xl"
    >
      <SlideTransition stepKey={step} direction={slideDir}>
        <div className="space-y-4">
          {error && <Alert tone="danger">{error}</Alert>}

          {step === 'phrase' ? (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-xs text-[var(--fg-muted)]">
                  {mode === 'create'
                    ? 'Generated locally in your browser via CSPRNG. Write these words down offline.'
                    : 'Your recovery phrase stays encrypted in this browser. Only watch-only xpubs are shared.'}
                </p>
                <div className="flex items-center gap-2">
                  {mode === 'create' && (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      onClick={handleRegenerateCreate}
                      title="Generate a new recovery phrase"
                    >
                      <RefreshCw className="h-3.5 w-3.5" /> Regenerate
                    </Button>
                  )}
                  <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-1">
                    <button
                      type="button"
                      onClick={() =>
                        mode === 'create'
                          ? handleSelectWordCountCreate(12)
                          : (setError(''), setWordCount(12))
                      }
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
                      onClick={() =>
                        mode === 'create'
                          ? handleSelectWordCountCreate(24)
                          : (setError(''), setWordCount(24))
                      }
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
              </div>

              <div>
                <Label htmlFor="add-wallet-label">Wallet Name</Label>
                <Input
                  id="add-wallet-label"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder={mode === 'create' ? 'New Wallet' : 'Secondary Store Wallet'}
                />
              </div>

              {mode === 'create' ? (
                <div className="space-y-2.5">
                  <Alert tone="warning" title="Critical Security Notice">
                    Losing this recovery phrase means permanently losing access to funds in this wallet. Save it offline in exact order.
                  </Alert>
                  <div
                    data-testid="create-mnemonic-grid"
                    className="grid grid-cols-2 sm:grid-cols-3 gap-2 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3"
                  >
                    {generatedWords.map((word, idx) => (
                      <div
                        key={idx}
                        className="flex items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-2.5 py-1.5 text-xs font-mono"
                      >
                        <span className="text-[11px] text-[var(--fg-muted)] w-5">{idx + 1}.</span>
                        <span className="font-medium text-[var(--fg)]">{word}</span>
                      </div>
                    ))}
                  </div>
                  <div className="flex justify-end">
                    <CopyButton value={generatedMnemonic} label="Copy Phrase (Caution)" />
                  </div>
                </div>
              ) : (
                <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3">
                  {Array.from({ length: wordCount }).map((_, idx) => (
                    <label
                      key={idx}
                      className="flex items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-2.5 py-1.5 text-xs font-mono focus-within:border-[#F7931A]/70 focus-within:ring-1 focus-within:ring-[#F7931A]/40 transition-colors"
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
                        className="w-full min-w-0 bg-transparent text-xs font-medium text-[var(--fg)] outline-none placeholder:text-[var(--fg-muted)]/35"
                      />
                    </label>
                  ))}
                </div>
              )}

              <div>
                <Label htmlFor="add-wallet-passphrase">
                  Optional BIP39 Passphrase (Leave blank if none)
                </Label>
                <Input
                  id="add-wallet-passphrase"
                  type="password"
                  autoComplete="new-password"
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
                  I understand this recovery phrase controls my funds, is encrypted locally, and cannot be recovered if lost.
                </span>
              </label>

              <div className="flex justify-end gap-2 pt-2">
                <Button type="button" variant="ghost" onClick={onClose}>
                  Cancel
                </Button>
                <Button type="button" onClick={handleContinue}>
                  Continue
                </Button>
              </div>
            </>
          ) : (
            <form onSubmit={handleSubmitWallet} autoComplete="off" className="space-y-4">
              <p className="text-xs text-[var(--fg-muted)]">
                {hasExistingLocalVaults
                  ? 'Enter your existing Master Vault Password to encrypt this wallet with the same password (BTC & SOL derived automatically).'
                  : 'Set one Master Vault Password to encrypt all wallets locally with PBKDF2-SHA256 (600,000 rounds) + AES-256-GCM inside IndexedDB.'}
              </p>
              <div>
                <Label htmlFor="add-vault-pass">
                  {hasExistingLocalVaults
                    ? 'Enter Your Master Vault Password'
                    : 'Set Master Vault Password (min 8 characters)'}
                </Label>
                <Input
                  id="add-vault-pass"
                  type="password"
                  autoComplete="new-password"
                  value={vaultPassword}
                  onChange={(e) => setVaultPassword(e.target.value)}
                  minLength={8}
                  required
                />
              </div>
              {!hasExistingLocalVaults && (
                <div>
                  <Label htmlFor="add-vault-pass-confirm">Confirm Master Vault Password</Label>
                  <Input
                    id="add-vault-pass-confirm"
                    type="password"
                    autoComplete="new-password"
                    value={vaultPasswordConfirm}
                    onChange={(e) => setVaultPasswordConfirm(e.target.value)}
                    minLength={8}
                    required
                  />
                </div>
              )}
              <div className="flex justify-between pt-2">
                <Button
                  type="button"
                  variant="ghost"
                  disabled={submitting}
                  onClick={() => {
                    setError('');
                    setSlideDir('backward');
                    setStep('phrase');
                  }}
                >
                  Back
                </Button>
                <Button type="submit" disabled={submitting}>
                  {submitting
                    ? mode === 'create'
                      ? 'Creating Wallet...'
                      : 'Importing Wallet...'
                    : mode === 'create'
                      ? 'Create Wallet'
                      : 'Import Wallet'}
                </Button>
              </div>
            </form>
          )}
        </div>
      </SlideTransition>
    </Modal>
  );
}
