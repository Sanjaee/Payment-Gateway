'use client';

import React, { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Lock, Plus } from 'lucide-react';
import { ChainIcon } from '@/components/ui/ChainIcon';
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
import { apiRequest } from '@/lib/api/client';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { deriveEVMAddressFromSeed, EVM_DERIVATION_PATH } from '@/lib/evm/derivation';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { toast } from '@/lib/stores/toastStore';

export interface HyperEVMWalletItem {
  id: string;
  label: string;
  public_address: string;
  derivation_path: string;
  chain: string;
  network: string;
  chain_id: number;
  balance_wei: string;
  hype_balance: string;
}

export function HyperEVMDepositModal({
  open,
  onClose,
  network,
  chainId,
  wallet,
  walletId,
  masterFingerprint
}: {
  open: boolean;
  onClose: () => void;
  network: string;
  chainId: number;
  wallet: HyperEVMWalletItem | null;
  walletId?: string;
  masterFingerprint?: string;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();
  const [vaultPass, setVaultPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  const seedMatchesActive =
    isUnlocked &&
    Boolean(seed) &&
    (!masterFingerprint ||
      !unlockedFingerprint ||
      unlockedFingerprint.toLowerCase() === masterFingerprint.toLowerCase());

  const registerFromUnlockedSeed = async (activeSeed: Uint8Array, label: string) => {
    const derived = deriveEVMAddressFromSeed(activeSeed, EVM_DERIVATION_PATH);
    await apiRequest('/api/v1/hyperevm/wallets/register', {
      method: 'POST',
      body: JSON.stringify({
        label: label ? `${label} (HyperEVM)` : 'HyperEVM Wallet',
        public_address: derived.address,
        derivation_path: derived.derivationPath,
        network,
        ...(walletId ? { wallet_id: walletId } : {}),
        ...(masterFingerprint ? { master_fingerprint: masterFingerprint } : {})
      })
    });
    await queryClient.invalidateQueries({ queryKey: ['hyperevm-wallets'] });
  };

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
          await registerFromUnlockedSeed(seed, meta?.label ?? 'Primary Wallet');
        }
      } catch (err) {
        if (!cancelled) setErrMsg(err instanceof Error ? err.message : 'Failed to activate HyperEVM address');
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
        throw new Error('Local encrypted vault not found in this browser.');
      }
      await unlockWithPassword(target.walletId, vaultPass, '');
      const unlockedSeed = useVaultStore.getState().seed;
      if (!unlockedSeed) throw new Error('Failed to unlock local vault.');
      await registerFromUnlockedSeed(unlockedSeed, target.label);
      setVaultPass('');
      toast({ title: 'HyperEVM Wallet Ready', description: 'Derived m/44\'/60\'/0\'/0/0 address locally.' });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to derive HyperEVM address');
    } finally {
      setBusy(false);
    }
  };

  const qrValue = wallet?.public_address ? `ethereum:${wallet.public_address}@${chainId}` : '';

  return (
    <Modal open={open} onClose={onClose} title="Deposit HYPE (HyperEVM)" maxWidthClass="max-w-xl">
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex items-center gap-2">
            <ChainIcon chain="hyperevm" size="sm" />
            <Badge tone={network === 'mainnet' ? 'bitcoin' : 'info'}>
              HYPEREVM {network.toUpperCase()} · ID {chainId}
            </Badge>
          </div>
          {wallet && (
            <Badge tone="neutral" className="tabular-nums">
              {wallet.hype_balance} HYPE
            </Badge>
          )}
        </div>

        {errMsg && <Alert tone="danger">{errMsg}</Alert>}

        {!wallet ? (
          seedMatchesActive ? (
            <div className="py-10 text-center text-xs text-[var(--fg-muted)]">
              {busy ? 'Generating HyperEVM 0x address from your active seed phrase...' : 'Preparing HyperEVM address...'}
            </div>
          ) : (
            <form onSubmit={handleUnlockAndActivate} autoComplete="off" className="space-y-4 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4">
              <div className="text-sm font-medium flex items-center gap-2">
                <Lock className="h-4 w-4 text-[#97FCE4]" />
                Unlock Vault Once to Show HyperEVM Address
              </div>
              <p className="text-xs text-[var(--fg-muted)]">
                Derived locally from the exact same seed phrase using standard EVM path{' '}
                <span className="font-mono text-[var(--fg)]">m/44&apos;/60&apos;/0&apos;/0/0</span>.
              </p>
              <div className="space-y-1.5">
                <Label htmlFor="hype-unlock-pw">Vault Password</Label>
                <Input
                  id="hype-unlock-pw"
                  type="password"
                  required
                  placeholder="Enter your local vault password"
                  value={vaultPass}
                  onChange={(e) => setVaultPass(e.target.value)}
                />
              </div>
              <Button type="submit" variant="primary" size="sm" disabled={busy}>
                <Plus className="h-3.5 w-3.5" /> {busy ? 'Deriving locally...' : 'Unlock & Show HyperEVM Address'}
              </Button>
            </form>
          )
        ) : (
          <div className="space-y-4 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4">
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
              <Badge tone="info">{wallet.derivation_path}</Badge>
              <span className="text-[var(--fg-muted)]">Native HYPE (18 decimals)</span>
            </div>
            <div className="flex flex-col sm:flex-row items-center gap-4">
              <QrCodeBox value={qrValue} size={156} />
              <div className="flex-1 min-w-0 space-y-2.5 w-full">
                <div className="text-xs text-[var(--fg-muted)]">
                  HyperEVM Receive Address ({network})
                </div>
                <div className="text-xs font-mono break-all tabular-nums rounded-lg border border-[var(--border)] bg-[var(--surface)] p-3">
                  {wallet.public_address}
                </div>
                <CopyButton value={wallet.public_address} label="Copy 0x Address" />
              </div>
            </div>
          </div>
        )}

        <Alert tone="info">
          Non-custodial watch-only HyperEVM address. Only send{' '}
          {network === 'mainnet' ? 'HyperEVM Mainnet (Chain ID 999)' : 'HyperEVM Testnet (Chain ID 998)'}{' '}
          native <strong>HYPE</strong> to this address.
        </Alert>
      </div>
    </Modal>
  );
}
