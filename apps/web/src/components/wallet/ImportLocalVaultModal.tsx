'use client';

import React, { useEffect, useState } from 'react';
import { ArrowRight, Check, KeyRound, ShieldCheck } from 'lucide-react';
import {
  Alert,
  Badge,
  Button,
  Input,
  Label,
  Modal,
  SlideTransition,
  type SlideDirection,
  Textarea
} from '@/components/ui/primitives';
import { deriveAddressFromXpub } from '@/lib/bitcoin/address';
import { deriveAccountFromSeed, zeroBytes } from '@/lib/bitcoin/derivation';
import { mnemonicToMasterSeed, validateWalletMnemonic } from '@/lib/bitcoin/mnemonic';
import type { BitcoinNetwork } from '@/lib/bitcoin/networks';
import { createAndStoreVault, type VaultPublicMetadata } from '@/lib/bitcoin/vault';
import { shortHash } from '@/lib/utils';

export function ImportLocalVaultModal({
  open,
  onClose,
  network,
  expectedFingerprint,
  onImported,
  onContinueWithGoogle
}: {
  open: boolean;
  onClose: () => void;
  network: BitcoinNetwork;
  expectedFingerprint?: string;
  onImported?: (meta: VaultPublicMetadata) => void;
  onContinueWithGoogle?: () => void;
}) {
  const [label, setLabel] = useState('Imported Wallet');
  const [mnemonic, setMnemonic] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [slideDir, setSlideDir] = useState<SlideDirection>('forward');
  const [importedResult, setImportedResult] = useState<{
    meta: VaultPublicMetadata;
    primaryAddress: string;
  } | null>(null);

  const resetSensitiveState = () => {
    setLabel('Imported Wallet');
    setMnemonic('');
    setPassphrase('');
    setPassword('');
    setConfirmPassword('');
    setErrMsg('');
    setImportedResult(null);
    setSlideDir('forward');
  };

  useEffect(() => {
    if (!open) {
      const timer = window.setTimeout(resetSensitiveState, 180);
      return () => window.clearTimeout(timer);
    }
  }, [open]);

  const handleImport = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');

    const check = validateWalletMnemonic(mnemonic);
    if (!check.valid) {
      setErrMsg(check.error ?? 'Invalid 12 or 24-word BIP39 recovery phrase.');
      return;
    }
    if (password.length < 10) {
      setErrMsg('Use a strong vault password of at least 10 characters.');
      return;
    }
    if (password !== confirmPassword) {
      setErrMsg('Vault password confirmation does not match.');
      return;
    }

    setBusy(true);
    try {
      const seed = await mnemonicToMasterSeed(check.normalized, passphrase);
      let derivedFP = '';
      let primaryAddr = '';
      try {
        const acct = deriveAccountFromSeed(seed, network, 'bip84');
        derivedFP = acct.fingerprint;
        primaryAddr = deriveAddressFromXpub(acct.accountXpub, 'bip84', network, 'external', 0).address;
      } finally {
        zeroBytes(seed);
      }

      if (
        expectedFingerprint &&
        derivedFP.toLowerCase() !== expectedFingerprint.trim().toLowerCase()
      ) {
        setErrMsg(
          `Seed fingerprint (${derivedFP}) does not match this account's active wallet (${expectedFingerprint}). Double-check your recovery phrase or BIP39 passphrase.`
        );
        return;
      }

      const meta = await createAndStoreVault({
        label: label.trim() || 'Imported Wallet',
        mnemonic: check.normalized,
        password,
        passphrase,
        defaultNetwork: network
      });

      setMnemonic('');
      setPassphrase('');
      setPassword('');
      setConfirmPassword('');
      setSlideDir('forward');
      setImportedResult({ meta, primaryAddress: primaryAddr });
      onImported?.(meta);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to import wallet into local vault');
    } finally {
      setBusy(false);
    }
  };

  const stepKey = importedResult ? 'done' : 'form';

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={importedResult ? 'Local Wallet Ready' : 'Import Existing Wallet & Set Password'}
      maxWidthClass="max-w-lg"
    >
      <SlideTransition stepKey={stepKey} direction={slideDir}>
        {importedResult ? (
          <div className="flex flex-col items-center text-center py-2 space-y-5">
            <div className="h-14 w-14 rounded-full bg-emerald-500/15 flex items-center justify-center">
              <Check className="h-8 w-8 text-emerald-400 stroke-[2.5]" />
            </div>

            <div className="space-y-1">
              <h4 className="text-xl font-semibold tracking-tight text-[var(--fg)]">
                Wallet encrypted in browser
              </h4>
              <p className="text-xs text-[var(--fg-muted)]">
                Your seed phrase stays strictly in this browser&apos;s IndexedDB vault. Google
                Sign-In is used only for platform access.
              </p>
            </div>

            <div className="w-full rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2.5 text-xs text-left">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--fg-muted)]">Wallet Label</span>
                <span className="font-medium text-[var(--fg)]">{importedResult.meta.label}</span>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--fg-muted)]">Master Fingerprint</span>
                <Badge tone="bitcoin" className="font-mono">
                  {importedResult.meta.fingerprint}
                </Badge>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-[var(--fg-muted)]">Seed Type</span>
                <span className="font-medium tabular-nums text-[var(--fg)]">
                  {importedResult.meta.wordCount} words
                  {importedResult.meta.hasPassphrase ? ' + passphrase' : ''}
                </span>
              </div>
              <div className="flex items-center justify-between gap-2 border-t border-[var(--border)] pt-2.5">
                <span className="text-[var(--fg-muted)]">Primary BIP84 Address</span>
                <span className="font-mono text-[11px] text-[var(--fg)]">
                  {shortHash(importedResult.primaryAddress, 10, 8)}
                </span>
              </div>
            </div>

            <div className="w-full space-y-2 pt-1">
              {onContinueWithGoogle && (
                <Button
                  type="button"
                  size="lg"
                  className="w-full"
                  onClick={onContinueWithGoogle}
                >
                  Continue with Google <ArrowRight className="h-4 w-4" />
                </Button>
              )}
              <Button
                type="button"
                variant={onContinueWithGoogle ? 'secondary' : 'primary'}
                size="md"
                className="w-full"
                onClick={onClose}
              >
                Done
              </Button>
            </div>
          </div>
        ) : (
          <form onSubmit={handleImport} className="space-y-4">
            <Alert tone="info">
              <div className="flex items-start gap-2">
                <ShieldCheck className="h-4 w-4 shrink-0 mt-0.5 text-sky-400" />
                <span>
                  Sign in with Google is only for platform authentication. Your 12 or 24 recovery
                  words are encrypted locally with <strong>PBKDF2-SHA256 + AES-256-GCM</strong> and
                  never transmitted to any server.
                </span>
              </div>
            </Alert>

            {expectedFingerprint && (
              <div className="rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3 py-2 text-xs flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Expected Account Fingerprint</span>
                <Badge tone="bitcoin" className="font-mono">
                  {expectedFingerprint}
                </Badge>
              </div>
            )}

            {errMsg && <Alert tone="danger">{errMsg}</Alert>}

            <div>
              <Label htmlFor="import-wallet-label">Wallet Label</Label>
              <Input
                id="import-wallet-label"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder="Primary Merchant Wallet"
                maxLength={60}
              />
            </div>

            <div>
              <Label htmlFor="import-mnemonic">BIP39 Recovery Phrase (12 or 24 words)</Label>
              <Textarea
                id="import-mnemonic"
                rows={3}
                spellCheck={false}
                autoComplete="off"
                placeholder="abandon abandon abandon ..."
                value={mnemonic}
                onChange={(e) => setMnemonic(e.target.value)}
                className="font-mono text-xs"
                required
              />
            </div>

            <div>
              <Label htmlFor="import-bip39-pass">Optional BIP39 Passphrase (if used)</Label>
              <Input
                id="import-bip39-pass"
                type="password"
                autoComplete="off"
                placeholder="Leave blank if none"
                value={passphrase}
                onChange={(e) => setPassphrase(e.target.value)}
              />
            </div>

            <div className="grid sm:grid-cols-2 gap-3">
              <div>
                <Label htmlFor="import-vault-pass">Set Local Vault Password</Label>
                <Input
                  id="import-vault-pass"
                  type="password"
                  autoComplete="new-password"
                  placeholder="Min. 10 characters"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                />
              </div>
              <div>
                <Label htmlFor="import-vault-confirm">Confirm Vault Password</Label>
                <Input
                  id="import-vault-confirm"
                  type="password"
                  autoComplete="new-password"
                  placeholder="Repeat password"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  required
                />
              </div>
            </div>

            <div className="flex items-center justify-end gap-2 pt-1">
              <Button type="button" variant="outline" onClick={onClose} disabled={busy}>
                Cancel
              </Button>
              <Button type="submit" disabled={busy}>
                <KeyRound className="h-4 w-4" />
                {busy ? 'Encrypting Vault...' : 'Import & Set Password'}
              </Button>
            </div>
          </form>
        )}
      </SlideTransition>
    </Modal>
  );
}
