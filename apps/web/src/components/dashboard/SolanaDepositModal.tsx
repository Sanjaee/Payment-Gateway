'use client';

import React, { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Lock, Plus } from 'lucide-react';
import {
  Alert,
  Badge,
  Button,
  CopyButton,
  Input,
  Label,
  Modal,
  QrCodeBox
} from '@/components/ui/primitives';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { apiRequest } from '@/lib/api/client';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { SOLANA_DERIVATION_PRESETS, deriveSolanaPublicAddressFromSeed } from '@/lib/solana/derivation';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { toast } from '@/lib/stores/toastStore';

export interface SolanaWalletItem {
  id: string;
  label: string;
  public_address: string;
  derivation_path: string;
  network: string;
  sol_balance_lamports: number;
  sol_balance: string;
  usdc_balance_units: number;
  usdc_balance: string;
}

export function SolanaDepositModal({
  open,
  onClose,
  network,
  wallet,
  walletId,
  masterFingerprint
}: {
  open: boolean;
  onClose: () => void;
  network: string;
  wallet: SolanaWalletItem | null;
  walletId?: string;
  masterFingerprint?: string;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();

  // Default to Phantom / Solflare standard path so 1 seed phrase matches Phantom directly.
  const [derivPath, setDerivPath] = useState<string>(SOLANA_DERIVATION_PRESETS[0].path);
  const [vaultPass, setVaultPass] = useState('');
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  const seedMatchesActive =
    isUnlocked &&
    Boolean(seed) &&
    (!masterFingerprint ||
      !unlockedFingerprint ||
      unlockedFingerprint.toLowerCase() === masterFingerprint.toLowerCase());

  const registerFromUnlockedSeed = async (activeSeed: Uint8Array, label: string, path: string) => {
    const derived = deriveSolanaPublicAddressFromSeed(activeSeed, path);
    await apiRequest('/api/v1/solana/wallets/register', {
      method: 'POST',
      body: JSON.stringify({
        label: label ? `${label} (Solana)` : 'Solana Wallet',
        public_address: derived.publicAddress,
        derivation_path: derived.derivationPath,
        network,
        ...(walletId ? { wallet_id: walletId } : {}),
        ...(masterFingerprint ? { master_fingerprint: masterFingerprint } : {})
      })
    });
    await queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
  };

  // Auto-activate Solana address immediately (zero password prompt!) whenever the vault is already unlocked.
  useEffect(() => {
    if (!open || wallet || !seedMatchesActive || !seed || busy) return;
    let cancelled = false;
    setBusy(true);
    setErrMsg('');
    void (async () => {
      try {
        const vaults = await listVaultMetadata();
        const meta =
          (masterFingerprint
            ? vaults.find((v) => v.fingerprint.toLowerCase() === masterFingerprint.toLowerCase())
            : undefined) ?? vaults[0];
        if (!cancelled) {
          await registerFromUnlockedSeed(seed, meta?.label ?? 'Primary Wallet', SOLANA_DERIVATION_PRESETS[0].path);
        }
      } catch (err) {
        if (!cancelled) {
          setErrMsg(err instanceof Error ? err.message : 'Failed to activate Solana address');
        }
      } finally {
        if (!cancelled) setBusy(false);
      }
    })();
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, wallet, seedMatchesActive, seed]);

  const handleUnlockAndActivate = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    setBusy(true);
    try {
      const vaults = await listVaultMetadata();
      const target =
        (masterFingerprint
          ? vaults.find((v) => v.fingerprint.toLowerCase() === masterFingerprint.toLowerCase())
          : undefined) ?? vaults[0];
      if (!target) {
        throw new Error('Local encrypted vault not found in this browser. Import your wallet first.');
      }
      await unlockWithPassword(target.walletId, vaultPass, showPassphrase ? passphrase : '');
      const unlockedSeed = useVaultStore.getState().seed;
      if (!unlockedSeed) {
        throw new Error('Failed to unlock local vault.');
      }
      await registerFromUnlockedSeed(unlockedSeed, target.label, derivPath);
      setVaultPass('');
      setPassphrase('');
      setShowPassphrase(false);
      toast({
        title: 'Solana Wallet Ready',
        description: `Derived ${derivPath} address from your shared seed phrase.`
      });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to derive Solana address');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title="Deposit Solana (SOL / USDC)" maxWidthClass="max-w-xl">
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Badge tone={network === 'mainnet-beta' ? 'bitcoin' : 'info'}>
            SOLANA {network.toUpperCase()}
          </Badge>
          {wallet && (
            <Badge tone="neutral" className="tabular-nums">
              {wallet.sol_balance} SOL · {wallet.usdc_balance} USDC
            </Badge>
          )}
        </div>

        {errMsg && <Alert tone="danger">{errMsg}</Alert>}

        {!wallet ? (
          seedMatchesActive ? (
            <div className="py-10 text-center text-xs text-[var(--fg-muted)]">
              {busy ? 'Generating Solana address from your active seed phrase...' : 'Preparing Solana address...'}
            </div>
          ) : (
            <form
              onSubmit={handleUnlockAndActivate}
              autoComplete="off"
              className="space-y-4 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4"
            >
              <div className="text-sm font-medium flex items-center gap-2">
                <Lock className="h-4 w-4 text-violet-400" />
                Unlock Vault Once to Show Solana Address
              </div>
              <p className="text-xs text-[var(--fg-muted)]">
                Your Solana address uses the exact same seed phrase as Bitcoin (standard path <span className="font-medium text-[var(--fg)]">m/44&apos;/501&apos;/0&apos;/0&apos;</span>). New wallets activate automatically; for this existing wallet, unlock once and it will stay ready like BTC.
              </p>
              <div className="space-y-1.5">
                <Label>Derivation Path</Label>
                <Select value={derivPath} onValueChange={setDerivPath}>
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {SOLANA_DERIVATION_PRESETS.map((p) => (
                      <SelectItem key={p.id} value={p.path}>
                        {p.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="sol-unlock-vault-pw">Vault Password</Label>
                <Input
                  id="sol-unlock-vault-pw"
                  name="sol_unlock_vault_pw"
                  type="password"
                  autoComplete="new-password"
                  required
                  placeholder="Enter your local vault password"
                  value={vaultPass}
                  onChange={(e) => setVaultPass(e.target.value)}
                />
              </div>
              <div className="block">
                <button
                  type="button"
                  onClick={() => {
                    setShowPassphrase((v) => !v);
                    if (showPassphrase) setPassphrase('');
                  }}
                  className="text-[11px] text-[var(--fg-muted)] hover:text-[var(--fg)] underline cursor-pointer"
                >
                  {showPassphrase ? 'Hide BIP39 passphrase' : 'I use an optional BIP39 passphrase'}
                </button>
              </div>
              {showPassphrase && (
                <div className="space-y-1.5">
                  <Label htmlFor="sol-unlock-bip39">BIP39 Passphrase</Label>
                  <Input
                    id="sol-unlock-bip39"
                    name="sol_unlock_bip39"
                    type="password"
                    autoComplete="new-password"
                    placeholder="Only if you set one when creating this wallet"
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                  />
                </div>
              )}
              <div className="pt-1">
                <Button type="submit" variant="primary" size="sm" disabled={busy} className="w-full sm:w-auto">
                  <Plus className="h-3.5 w-3.5" /> {busy ? 'Deriving locally...' : 'Unlock & Show Solana Address'}
                </Button>
              </div>
            </form>
          )
        ) : (
          <div className="space-y-4 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4">
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
              <Badge tone="info">{wallet.derivation_path}</Badge>
              <span className="text-[var(--fg-muted)]">Accepts SOL & USDC (SPL)</span>
            </div>

            <div className="flex flex-col sm:flex-row items-center gap-4">
              <QrCodeBox value={wallet.public_address} size={156} />
              <div className="flex-1 min-w-0 space-y-2.5 w-full">
                <div className="text-xs text-[var(--fg-muted)]">
                  Solana Deposit Address ({network})
                </div>
                <div className="text-xs break-all tabular-nums rounded-lg border border-[var(--border)] bg-[var(--surface)] p-3">
                  {wallet.public_address}
                </div>
                <div className="flex flex-wrap gap-2">
                  <CopyButton value={wallet.public_address} label="Copy Address" />
                </div>
              </div>
            </div>
          </div>
        )}

        <Alert tone="info">
          Non-custodial watch-only Solana address. Only send {network === 'mainnet-beta' ? 'Solana Mainnet' : 'Solana Devnet'} SOL or USDC SPL tokens to this address.
        </Alert>
      </div>
    </Modal>
  );
}
