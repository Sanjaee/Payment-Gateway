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
import { ChainIcon } from '@/components/ui/ChainIcon';
import { apiRequest } from '@/lib/api/client';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { deriveAssociatedTokenAddress } from '@/lib/solana/address';
import { SOLANA_DERIVATION_PRESETS, deriveSolanaPublicAddressFromSeed } from '@/lib/solana/derivation';
import { getSolanaNetworkConfig } from '@/lib/solana/networks';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { toast } from '@/lib/stores/toastStore';

export type SolanaDepositAsset = 'SOL' | 'USDC' | 'USDT';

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
  usdc_mint?: string;
  usdc_ata?: string;
  usdt_balance_units?: number;
  usdt_balance?: string;
  usdt_mint?: string;
  usdt_ata?: string;
}

export function SolanaDepositModal({
  open,
  onClose,
  network,
  wallet,
  walletId,
  masterFingerprint,
  initialAsset = 'SOL'
}: {
  open: boolean;
  onClose: () => void;
  network: string;
  wallet: SolanaWalletItem | null;
  walletId?: string;
  masterFingerprint?: string;
  initialAsset?: SolanaDepositAsset;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();
  const netCfg = getSolanaNetworkConfig(network);
  const [selectedAsset, setSelectedAsset] = useState<SolanaDepositAsset>(initialAsset);

  useEffect(() => {
    if (open) {
      setSelectedAsset(initialAsset);
    }
  }, [open, initialAsset]);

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

  const activeMint =
    selectedAsset === 'USDC'
      ? (wallet?.usdc_mint || netCfg.usdcMint)
      : selectedAsset === 'USDT'
        ? (wallet?.usdt_mint || netCfg.usdtMint)
        : '';
  const activeATA =
    selectedAsset === 'SOL' || !wallet?.public_address
      ? ''
      : selectedAsset === 'USDC'
        ? (wallet.usdc_ata || deriveAssociatedTokenAddress(wallet.public_address, activeMint))
        : (wallet.usdt_ata || deriveAssociatedTokenAddress(wallet.public_address, activeMint));
  const qrValue = wallet?.public_address
    ? activeMint
      ? `solana:${wallet.public_address}?spl-token=${activeMint}`
      : `solana:${wallet.public_address}`
    : '';
  const activeBalanceLabel = wallet
    ? selectedAsset === 'SOL'
      ? `${wallet.sol_balance} SOL`
      : selectedAsset === 'USDC'
        ? `${wallet.usdc_balance} USDC`
        : `${wallet.usdt_balance ?? '0.000000'} USDT`
    : '';

  return (
    <Modal open={open} onClose={onClose} title={`Deposit ${selectedAsset} (Solana)`} maxWidthClass="max-w-xl">
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-0.5 gap-0.5">
            {(
              [
                { id: 'SOL', icon: 'solana', activeClass: 'bg-violet-500 text-white' },
                { id: 'USDC', icon: 'usdc', activeClass: 'bg-[#2775CA] text-white' },
                { id: 'USDT', icon: 'usdt', activeClass: 'bg-[#26A17B] text-white' }
              ] as const
            ).map((tab) => (
              <button
                key={tab.id}
                type="button"
                data-testid={`deposit-sol-asset-${tab.id.toLowerCase()}`}
                onClick={() => setSelectedAsset(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-semibold transition-colors cursor-pointer ${
                  selectedAsset === tab.id
                    ? tab.activeClass
                    : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                }`}
              >
                <ChainIcon chain={tab.icon} size="sm" />
                {tab.id}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-2">
            <Badge tone={network === 'mainnet-beta' ? 'bitcoin' : 'info'}>
              {network.toUpperCase()}
            </Badge>
            {wallet && (
              <Badge tone="neutral" className="tabular-nums">
                {activeBalanceLabel}
              </Badge>
            )}
          </div>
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
              <span className="text-[var(--fg-muted)]">
                {selectedAsset === 'SOL'
                  ? 'Native SOL & Gas'
                  : `${selectedAsset} (SPL Token · 6 decimals)`}
              </span>
            </div>

            <div className="flex flex-col sm:flex-row items-center gap-4">
              <QrCodeBox value={qrValue} size={156} />
              <div className="flex-1 min-w-0 space-y-2.5 w-full">
                <div className="text-xs text-[var(--fg-muted)]">
                  Receive Address (Send {selectedAsset} Here)
                </div>
                <div className="text-xs font-mono break-all tabular-nums rounded-lg border border-[var(--border)] bg-[var(--surface)] p-3">
                  {wallet.public_address}
                </div>
                <div className="flex flex-wrap gap-2">
                  <CopyButton value={wallet.public_address} label="Copy Address" />
                </div>
              </div>
            </div>

            {selectedAsset !== 'SOL' && (
              <div className="space-y-3 pt-3 border-t border-[var(--border)] text-xs">
                <div className="space-y-1">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Token Contract (CA / Mint)</span>
                    <CopyButton value={activeMint} label="Copy CA" />
                  </div>
                  <div className="font-mono break-all rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-[11px]">
                    {activeMint}
                  </div>
                </div>
                <div className="space-y-1">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Unique {selectedAsset} Token Account (ATA)</span>
                    <CopyButton value={activeATA} label="Copy ATA" />
                  </div>
                  <div className="font-mono break-all rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-[11px]">
                    {activeATA}
                  </div>
                </div>
              </div>
            )}
          </div>
        )}

        <Alert tone="info">
          {selectedAsset === 'SOL' ? (
            <>
              Non-custodial watch-only Solana address. Only send{' '}
              {network === 'mainnet-beta' ? 'Solana Mainnet' : 'Solana Devnet'} SOL to this address.
            </>
          ) : (
            <>
              External wallets &amp; exchanges (Phantom, Solflare, Binance) send to the{' '}
              <strong>Receive Address</strong> above. Solana automatically routes{' '}
              <strong>{selectedAsset}</strong> to its unique <strong>ATA</strong> while sharing your
              SOL balance for gas fees.
            </>
          )}
        </Alert>
      </div>
    </Modal>
  );
}
