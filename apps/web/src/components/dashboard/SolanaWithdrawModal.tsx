'use client';

import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, Check, ExternalLink } from 'lucide-react';
import {
  Alert,
  Badge,
  Button,
  CopyButton,
  Input,
  Label,
  Modal
} from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';
import { formatAssetUsd, useLiveMarketRates } from '@/lib/api/market';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { isValidSolanaAddress, shortenSolanaAddress } from '@/lib/solana/address';
import { getSolanaNetworkConfig, solanaTxExplorerUrl } from '@/lib/solana/networks';
import { signSOLTransferLocally } from '@/lib/solana/signer';
import { decimalToBaseUnits, formatSOL } from '@/lib/solana/token';
import { markTxNotified, toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { sanitizeDecimalInput } from '@/lib/utils';
import type { SolanaWalletItem } from './SolanaDepositModal';

const ESTIMATED_FEE_LAMPORTS = BigInt(5000);

export function SolanaWithdrawModal({
  open,
  onClose,
  network,
  wallet,
  masterFingerprint
}: {
  open: boolean;
  onClose: () => void;
  network: string;
  wallet: SolanaWalletItem | null;
  masterFingerprint?: string;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();
  const { market } = useLiveMarketRates();
  const netCfg = getSolanaNetworkConfig(network);
  const solFiat = (lamports: bigint) =>
    formatAssetUsd('SOL', Number(lamports) / 1_000_000_000, market);
  const solFiatStr = (solStr?: string) =>
    formatAssetUsd('SOL', Number(solStr ?? '0'), market);

  const [destAddress, setDestAddress] = useState('');
  const [amountSol, setAmountSol] = useState('');
  const [vaultPass, setVaultPass] = useState('');
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [completed, setCompleted] = useState<{
    signature: string;
    amount: string;
    platformFee?: string;
    treasury?: string;
  } | null>(null);

  const { data: feeInfo } = useQuery({
    queryKey: ['solana-blockhash-fee-info', network],
    queryFn: () =>
      apiRequest<{
        blockhash: string;
        estimated_fee_lamports: number;
        platform_fee_enabled?: boolean;
        platform_fee_bps?: number;
        platform_fee_min_lamports?: number;
        min_withdrawal_lamports?: number;
        platform_treasury_address?: string;
      }>('/api/v1/solana/blockhash'),
    enabled: open,
    staleTime: 30_000
  });

  const platformFeeEnabled = Boolean(feeInfo?.platform_fee_enabled && feeInfo?.platform_treasury_address);
  const platformFeeBps = platformFeeEnabled ? (feeInfo?.platform_fee_bps ?? 0) : 0;
  const platformFeeMinLamports = BigInt(feeInfo?.platform_fee_min_lamports ?? 1000);
  const minWithdrawalLamports = BigInt(feeInfo?.min_withdrawal_lamports ?? 1000);
  const platformTreasuryAddress = feeInfo?.platform_treasury_address ?? '';

  const seedMatchesActive =
    isUnlocked &&
    Boolean(seed) &&
    (!masterFingerprint ||
      !unlockedFingerprint ||
      unlockedFingerprint.toLowerCase() === masterFingerprint.toLowerCase());

  const reset = () => {
    setDestAddress('');
    setAmountSol('');
    setVaultPass('');
    setPassphrase('');
    setErrMsg('');
    setCompleted(null);
  };

  useEffect(() => {
    if (open) {
      void queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
    }
  }, [open, queryClient]);

  const handleClose = () => {
    reset();
    onClose();
  };

  const availLamports = BigInt(wallet?.sol_balance_lamports ?? 0);
  const availAfterNet = availLamports > ESTIMATED_FEE_LAMPORTS ? availLamports - ESTIMATED_FEE_LAMPORTS : BigInt(0);
  const maxSendLamports =
    platformFeeEnabled && platformFeeBps > 0
      ? (availAfterNet * BigInt(10000)) / BigInt(10000 + platformFeeBps)
      : availAfterNet;

  let parsedLamports = BigInt(0);
  try {
    if (amountSol.trim()) {
      parsedLamports = decimalToBaseUnits(amountSol, 9);
    }
  } catch {
    parsedLamports = BigInt(0);
  }
  const platformFeeLamports =
    platformFeeEnabled && platformFeeBps > 0 && parsedLamports > BigInt(0)
      ? (() => {
          const f = (parsedLamports * BigInt(platformFeeBps)) / BigInt(10000);
          return f >= platformFeeMinLamports ? f : BigInt(0);
        })()
      : BigInt(0);
  const totalSpendLamports = parsedLamports + ESTIMATED_FEE_LAMPORTS + platformFeeLamports;
  const remainingAfter =
    parsedLamports > BigInt(0) && availLamports >= totalSpendLamports
      ? availLamports - totalSpendLamports
      : null;

  const handleUseMax = () => {
    if (maxSendLamports <= BigInt(0)) return;
    setAmountSol(formatSOL(maxSendLamports));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    if (!wallet) {
      setErrMsg('Activate your Solana wallet in Deposit first.');
      return;
    }
    const dest = destAddress.trim();
    if (!isValidSolanaAddress(dest)) {
      setErrMsg('Invalid Solana destination address.');
      return;
    }
    let lamports: bigint;
    try {
      lamports = decimalToBaseUnits(amountSol, 9);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Invalid SOL amount.');
      return;
    }
    if (lamports < minWithdrawalLamports) {
      setErrMsg(`Minimum SOL withdrawal is ${formatSOL(minWithdrawalLamports)} SOL.`);
      return;
    }
    const txFeeLamports =
      platformFeeEnabled && platformFeeBps > 0
        ? (() => {
            const f = (lamports * BigInt(platformFeeBps)) / BigInt(10000);
            return f >= platformFeeMinLamports ? f : BigInt(0);
          })()
        : BigInt(0);
    if (lamports + ESTIMATED_FEE_LAMPORTS + txFeeLamports > availLamports) {
      setErrMsg('Insufficient SOL balance to cover amount, platform fee, and network fee.');
      return;
    }

    setBusy(true);
    try {
      let activeSeed = seedMatchesActive ? seed : null;
      if (!activeSeed) {
        const vaults = await listVaultMetadata();
        const target =
          (masterFingerprint
            ? vaults.find((v) => v.fingerprint.toLowerCase() === masterFingerprint.toLowerCase())
            : undefined) ?? vaults[0];
        if (!target) {
          throw new Error('Local encrypted vault not found in this browser.');
        }
        await unlockWithPassword(target.walletId, vaultPass, showPassphrase ? passphrase : '');
        activeSeed = useVaultStore.getState().seed;
      }
      if (!activeSeed) {
        throw new Error('Failed to unlock local vault.');
      }

      const bh = await apiRequest<{
        blockhash: string;
        estimated_fee_lamports: number;
        platform_fee_enabled?: boolean;
        platform_fee_bps?: number;
        platform_fee_min_lamports?: number;
        platform_treasury_address?: string;
      }>('/api/v1/solana/blockhash');

      const liveFeeEnabled = Boolean(bh.platform_fee_enabled && bh.platform_treasury_address);
      const liveFeeBps = liveFeeEnabled ? (bh.platform_fee_bps ?? 0) : 0;
      const liveMinFee = BigInt(bh.platform_fee_min_lamports ?? 1000);
      const liveFeeLamports =
        liveFeeEnabled && liveFeeBps > 0
          ? (() => {
              const f = (lamports * BigInt(liveFeeBps)) / BigInt(10000);
              return f >= liveMinFee ? f : BigInt(0);
            })()
          : BigInt(0);
      const feeObj =
        liveFeeLamports > BigInt(0) && bh.platform_treasury_address
          ? { address: bh.platform_treasury_address, lamports: liveFeeLamports }
          : null;

      const feeLamports = BigInt(bh.estimated_fee_lamports || 5000);
      const signed = signSOLTransferLocally(
        activeSeed,
        {
          network: netCfg.id,
          fromAddress: wallet.public_address,
          toAddress: dest,
          lamports,
          recentBlockhash: bh.blockhash,
          estimatedFeeLamports: feeLamports,
          platformFee: feeObj
        },
        {
          toAddress: dest,
          lamports,
          network: netCfg.id,
          platformFee: feeObj
        },
        wallet.derivation_path
      );

      const res = await apiRequest<{ signature: string; network: string }>('/api/v1/solana/broadcast', {
        method: 'POST',
        body: JSON.stringify({
          tx_base64: signed.txBase64,
          to_address: dest,
          lamports: Number(lamports),
          platform_fee_lamports: Number(liveFeeLamports)
        })
      });

      const sentDisplay = formatSOL(lamports);
      setCompleted({
        signature: res.signature,
        amount: sentDisplay,
        platformFee: liveFeeLamports > BigInt(0) ? formatSOL(liveFeeLamports) : undefined,
        treasury: bh.platform_treasury_address
      });
      setVaultPass('');
      setPassphrase('');
      markTxNotified('sol:out:recent', 15_000);
      if (markTxNotified(`sol:out:${res.signature}`)) {
        const sentFiat = solFiat(lamports);
        toast({
          title: 'SOL Sent',
          description: `-${sentDisplay} SOL${sentFiat ? ` (≈ ${sentFiat})` : ''}`
        });
      }
      await queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
      await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      await queryClient.invalidateQueries({ queryKey: ['transactions'] });
      window.setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
        void queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      }, 2500);
      window.setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
        void queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      }, 6000);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to sign or broadcast SOL withdrawal.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={handleClose}
      title={completed ? 'Withdrawal complete' : 'Withdraw SOL'}
      maxWidthClass="max-w-lg"
    >
      {completed ? (
        <div className="space-y-5 py-2">
          <div className="flex flex-col items-center text-center gap-2">
            <div className="flex h-12 w-12 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400">
              <Check className="h-6 w-6" />
            </div>
            <div className="text-lg font-semibold">Withdrawal sent</div>
            <p className="text-xs text-[var(--fg-muted)]">Your Solana transfer has been broadcast.</p>
          </div>
          <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2.5 text-xs tabular-nums">
            <div className="flex items-center justify-between">
              <span className="text-[var(--fg-muted)]">Amount</span>
              <span className="font-semibold">
                {completed.amount} SOL
                {solFiatStr(completed.amount) && (
                  <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                    ≈ {solFiatStr(completed.amount)}
                  </span>
                )}
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-[var(--fg-muted)]">Network fee</span>
              <span>
                0.000005 SOL
                {solFiat(ESTIMATED_FEE_LAMPORTS) && (
                  <span className="ml-1.5 text-[var(--fg-muted)]">
                    ≈ {solFiat(ESTIMATED_FEE_LAMPORTS)}
                  </span>
                )}
              </span>
            </div>
            {completed.platformFee && (
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Platform fee</span>
                <span>
                  {completed.platformFee} SOL
                  {solFiatStr(completed.platformFee) && (
                    <span className="ml-1.5 text-[var(--fg-muted)]">
                      ≈ {solFiatStr(completed.platformFee)}
                    </span>
                  )}
                  {completed.treasury && (
                    <span className="ml-1 text-[10px] text-[var(--fg-muted)] font-mono">
                      ({shortenSolanaAddress(completed.treasury, 5)})
                    </span>
                  )}
                </span>
              </div>
            )}
            <div className="flex items-center justify-between gap-2 pt-2 border-t border-[var(--border)]">
              <span className="text-[var(--fg-muted)]">Signature</span>
              <div className="flex items-center gap-2">
                <span>{shortenSolanaAddress(completed.signature, 8)}</span>
                <CopyButton value={completed.signature} label="Copy" />
              </div>
            </div>
          </div>
          <a
            href={solanaTxExplorerUrl(completed.signature, netCfg.id)}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--surface-muted)] py-2 text-xs font-medium hover:bg-[var(--surface)]"
          >
            View on Solscan <ExternalLink className="h-3.5 w-3.5" />
          </a>
          <div className="grid gap-2">
            <Button type="button" variant="primary" onClick={handleClose}>
              Done
            </Button>
            <Button type="button" variant="secondary" onClick={reset}>
              New withdrawal
            </Button>
          </div>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="flex items-center justify-between rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3 text-xs tabular-nums">
            <div>
              <div className="text-[var(--fg-muted)]">
                {remainingAfter !== null ? 'Remaining balance' : 'Available balance'}
              </div>
              <div className="text-sm font-semibold text-emerald-400">
                {remainingAfter !== null ? `${formatSOL(remainingAfter)} SOL` : `${formatSOL(availLamports)} SOL`}
              </div>
              {solFiat(remainingAfter !== null ? remainingAfter : availLamports) && (
                <div className="text-[11px] text-[var(--fg-muted)]">
                  ≈ {solFiat(remainingAfter !== null ? remainingAfter : availLamports)}
                </div>
              )}
            </div>
            <Badge tone={netCfg.isTestnet ? 'info' : 'bitcoin'}>{netCfg.id.toUpperCase()}</Badge>
          </div>

          {!wallet && (
            <Alert tone="warning">
              No Solana address activated yet. Click Deposit while on SOL to derive your local Solana address first.
            </Alert>
          )}
          {errMsg && <Alert tone="danger">{errMsg}</Alert>}

          <div className="space-y-1.5">
            <Label htmlFor="sol-wd-dest">Destination Address</Label>
            <Input
              id="sol-wd-dest"
              required
              placeholder="Solana Base58 address"
              value={destAddress}
              onChange={(e) => setDestAddress(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <Label htmlFor="sol-wd-amt">Amount (SOL)</Label>
              <button
                type="button"
                onClick={handleUseMax}
                disabled={maxSendLamports <= BigInt(0)}
                className="text-[11px] font-medium text-violet-400 hover:underline disabled:opacity-40 cursor-pointer"
              >
                Use Max
              </button>
            </div>
            <Input
              id="sol-wd-amt"
              inputMode="decimal"
              required
              placeholder="0.01"
              value={amountSol}
              onChange={(e) => setAmountSol(sanitizeDecimalInput(e.target.value, 9))}
            />
            {parsedLamports > BigInt(0) && solFiat(parsedLamports) && (
              <div className="text-[11px] text-violet-300/90 tabular-nums">
                ≈ {solFiat(parsedLamports)}
              </div>
            )}
            <div className="text-[11px] text-[var(--fg-muted)] tabular-nums space-y-0.5">
              <div>Estimated network fee: 0.000005 SOL (5,000 lamports)</div>
              {platformFeeEnabled && (
                <div>
                  Min withdrawal: {formatSOL(minWithdrawalLamports)} SOL • Platform fee:{' '}
                  {(platformFeeBps / 100).toFixed(2)}%
                </div>
              )}
            </div>
          </div>

          {parsedLamports > BigInt(0) && (
            <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-1.5 text-xs tabular-nums">
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Send Amount</span>
                <span className="font-medium">
                  {formatSOL(parsedLamports)} SOL
                  {solFiat(parsedLamports) && (
                    <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                      ≈ {solFiat(parsedLamports)}
                    </span>
                  )}
                </span>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Network Fee</span>
                <span>
                  0.000005 SOL
                  {solFiat(ESTIMATED_FEE_LAMPORTS) && (
                    <span className="ml-1.5 text-[var(--fg-muted)]">
                      ≈ {solFiat(ESTIMATED_FEE_LAMPORTS)}
                    </span>
                  )}
                </span>
              </div>
              {platformFeeEnabled && (
                <div className="flex justify-between">
                  <span className="text-[var(--fg-muted)]">
                    Platform Fee ({(platformFeeBps / 100).toFixed(2)}%)
                  </span>
                  <div className="text-right">
                    <div>
                      {formatSOL(platformFeeLamports)} SOL
                      {platformFeeLamports > BigInt(0) && solFiat(platformFeeLamports) && (
                        <span className="ml-1.5 text-[var(--fg-muted)]">
                          ≈ {solFiat(platformFeeLamports)}
                        </span>
                      )}
                    </div>
                    {platformTreasuryAddress && (
                      <div className="text-[10px] font-mono text-[var(--fg-muted)]">
                        {shortenSolanaAddress(platformTreasuryAddress, 6)}
                      </div>
                    )}
                  </div>
                </div>
              )}
              <div className="flex justify-between border-t border-[var(--border)] pt-1.5 font-semibold">
                <span>Total Spend</span>
                <span className="text-violet-400">
                  {formatSOL(totalSpendLamports)} SOL
                  {solFiat(totalSpendLamports) && (
                    <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                      ≈ {solFiat(totalSpendLamports)}
                    </span>
                  )}
                </span>
              </div>
            </div>
          )}

          {!seedMatchesActive && (
            <>
              <div className="space-y-1.5">
                <Label htmlFor="sol-wd-pass">Vault Password (signs locally)</Label>
                <Input
                  id="sol-wd-pass"
                  name="sol_wd_vault_pw"
                  type="password"
                  autoComplete="new-password"
                  required
                  placeholder="Enter local vault password"
                  value={vaultPass}
                  onChange={(e) => setVaultPass(e.target.value)}
                />
              </div>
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
              {showPassphrase && (
                <div className="space-y-1.5">
                  <Label htmlFor="sol-wd-bip39">BIP39 Passphrase</Label>
                  <Input
                    id="sol-wd-bip39"
                    name="sol_wd_bip39"
                    type="password"
                    autoComplete="new-password"
                    placeholder="Only if set on this wallet"
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                  />
                </div>
              )}
            </>
          )}

          <Button type="submit" variant="primary" className="w-full" disabled={busy || !wallet}>
            <ArrowUpRight className="h-4 w-4" />
            {busy ? 'Signing locally & broadcasting...' : 'Sign & Send SOL'}
          </Button>
        </form>
      )}
    </Modal>
  );
}
