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
import { ChainIcon } from '@/components/ui/ChainIcon';
import { apiRequest } from '@/lib/api/client';
import { formatAssetUsd, useLiveMarketRates } from '@/lib/api/market';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { isValidSolanaAddress, shortenSolanaAddress } from '@/lib/solana/address';
import { getSolanaNetworkConfig, solanaTxExplorerUrl } from '@/lib/solana/networks';
import { signSOLTransferLocally, signSPLTransferLocally } from '@/lib/solana/signer';
import { decimalToBaseUnits, formatBaseUnits, formatSOL } from '@/lib/solana/token';
import { markTxNotified, toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { sanitizeDecimalInput } from '@/lib/utils';
import type { SolanaDepositAsset, SolanaWalletItem } from './SolanaDepositModal';

const ESTIMATED_FEE_LAMPORTS = BigInt(5000);
const MIN_SPL_UNITS = BigInt(10_000); // 0.01 USDC / USDT
const ATA_RENT_WARN_LAMPORTS = BigInt(2_050_000); // ~0.00205 SOL for creating recipient ATA if missing

export function SolanaWithdrawModal({
  open,
  onClose,
  network,
  wallet,
  masterFingerprint,
  initialAsset = 'SOL'
}: {
  open: boolean;
  onClose: () => void;
  network: string;
  wallet: SolanaWalletItem | null;
  masterFingerprint?: string;
  initialAsset?: SolanaDepositAsset;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();
  const { market } = useLiveMarketRates();
  const netCfg = getSolanaNetworkConfig(network);
  const [selectedAsset, setSelectedAsset] = useState<SolanaDepositAsset>(initialAsset);
  const isSPL = selectedAsset === 'USDC' || selectedAsset === 'USDT';
  const activeDecimals = isSPL ? 6 : 9;
  const activeMint =
    selectedAsset === 'USDC'
      ? (wallet?.usdc_mint || netCfg.usdcMint)
      : selectedAsset === 'USDT'
        ? (wallet?.usdt_mint || netCfg.usdtMint)
        : '';

  const solFiat = (lamports: bigint) =>
    formatAssetUsd('SOL', Number(lamports) / 1_000_000_000, market);
  const assetFiatStr = (asset: SolanaDepositAsset, amtStr?: string) =>
    formatAssetUsd(asset, Number(amtStr ?? '0'), market);
  const activeUnitFiat = (units: bigint) => {
    const divisor = isSPL ? 1_000_000 : 1_000_000_000;
    return formatAssetUsd(selectedAsset, Number(units) / divisor, market);
  };

  const [destAddress, setDestAddress] = useState('');
  const [amountInput, setAmountInput] = useState('');
  const [vaultPass, setVaultPass] = useState('');
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [completed, setCompleted] = useState<{
    signature: string;
    asset: SolanaDepositAsset;
    amount: string;
    platformFee?: string;
    treasury?: string;
  } | null>(null);

  useEffect(() => {
    if (open) {
      setSelectedAsset(initialAsset);
    }
  }, [open, initialAsset]);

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
        spl_platform_fee_enabled?: boolean;
        spl_platform_fee_bps?: number;
        spl_platform_fee_min_units?: number;
        spl_min_withdrawal_units?: number;
        platform_treasury_address?: string;
      }>('/api/v1/solana/blockhash'),
    enabled: open,
    staleTime: 30_000
  });

  const platformTreasuryAddress = feeInfo?.platform_treasury_address ?? '';
  const isSelfTreasury =
    Boolean(platformTreasuryAddress) && destAddress.trim() === platformTreasuryAddress;
  const platformFeeEnabled = Boolean(feeInfo?.platform_fee_enabled && platformTreasuryAddress && !isSelfTreasury);
  const platformFeeBps = platformFeeEnabled ? (feeInfo?.platform_fee_bps ?? 0) : 0;
  const platformFeeMinLamports = BigInt(feeInfo?.platform_fee_min_lamports ?? 1000);
  const minWithdrawalLamports = BigInt(feeInfo?.min_withdrawal_lamports ?? 1000);

  const splFeeEnabled = Boolean(feeInfo?.spl_platform_fee_enabled && platformTreasuryAddress && !isSelfTreasury);
  const splFeeBps = splFeeEnabled ? (feeInfo?.spl_platform_fee_bps ?? 0) : 0;
  const splFeeMinUnits = BigInt(feeInfo?.spl_platform_fee_min_units ?? 50000);
  const minSplWithdrawUnits = BigInt(feeInfo?.spl_min_withdrawal_units ?? Number(MIN_SPL_UNITS));

  const seedMatchesActive =
    isUnlocked &&
    Boolean(seed) &&
    (!masterFingerprint ||
      !unlockedFingerprint ||
      unlockedFingerprint.toLowerCase() === masterFingerprint.toLowerCase());

  const reset = () => {
    setDestAddress('');
    setAmountInput('');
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
  const availTokenUnits =
    selectedAsset === 'USDC'
      ? BigInt(wallet?.usdc_balance_units ?? 0)
      : selectedAsset === 'USDT'
        ? BigInt(wallet?.usdt_balance_units ?? 0)
        : availLamports;

  const availAfterNet = availLamports > ESTIMATED_FEE_LAMPORTS ? availLamports - ESTIMATED_FEE_LAMPORTS : BigInt(0);
  const maxSendLamports =
    platformFeeEnabled && platformFeeBps > 0
      ? (availAfterNet * BigInt(10000)) / BigInt(10000 + platformFeeBps)
      : availAfterNet;
  const maxSendSPLUnits =
    splFeeEnabled && splFeeBps > 0
      ? (availTokenUnits * BigInt(10000)) / BigInt(10000 + splFeeBps)
      : availTokenUnits;
  const maxSendUnits = isSPL ? maxSendSPLUnits : maxSendLamports;

  let parsedUnits = BigInt(0);
  try {
    if (amountInput.trim()) {
      parsedUnits = decimalToBaseUnits(amountInput, activeDecimals);
    }
  } catch {
    parsedUnits = BigInt(0);
  }
  const activeFeeEnabled = isSPL ? splFeeEnabled : platformFeeEnabled;
  const activeFeeBps = isSPL ? splFeeBps : platformFeeBps;
  const activeFeeMin = isSPL ? splFeeMinUnits : platformFeeMinLamports;
  const activePlatformFeeUnits =
    activeFeeEnabled && activeFeeBps > 0 && parsedUnits > BigInt(0)
      ? (() => {
          const f = (parsedUnits * BigInt(activeFeeBps)) / BigInt(10000);
          return f >= activeFeeMin ? f : BigInt(0);
        })()
      : BigInt(0);
  const platformFeeLamports = !isSPL ? activePlatformFeeUnits : BigInt(0);
  const totalSpendLamports = !isSPL ? parsedUnits + ESTIMATED_FEE_LAMPORTS + platformFeeLamports : BigInt(0);
  const totalSpendSPLUnits = isSPL ? parsedUnits + activePlatformFeeUnits : BigInt(0);
  const remainingAfter = isSPL
    ? parsedUnits > BigInt(0) && availTokenUnits >= totalSpendSPLUnits
      ? availTokenUnits - totalSpendSPLUnits
      : null
    : parsedUnits > BigInt(0) && availLamports >= totalSpendLamports
      ? availLamports - totalSpendLamports
      : null;

  const handleUseMax = () => {
    if (maxSendUnits <= BigInt(0)) return;
    setAmountInput(formatBaseUnits(maxSendUnits, activeDecimals));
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
    let units: bigint;
    try {
      units = decimalToBaseUnits(amountInput, activeDecimals);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : `Invalid ${selectedAsset} amount.`);
      return;
    }

    if (isSPL) {
      if (units < minSplWithdrawUnits) {
        setErrMsg(`Minimum ${selectedAsset} withdrawal is ${formatBaseUnits(minSplWithdrawUnits, activeDecimals)} ${selectedAsset}.`);
        return;
      }
      const splTxFee =
        splFeeEnabled && splFeeBps > 0
          ? (() => {
              const f = (units * BigInt(splFeeBps)) / BigInt(10000);
              return f >= splFeeMinUnits ? f : BigInt(0);
            })()
          : BigInt(0);
      if (units + splTxFee > availTokenUnits) {
        setErrMsg(`Insufficient ${selectedAsset} balance to cover amount and platform fee.`);
        return;
      }
      if (availLamports < ESTIMATED_FEE_LAMPORTS) {
        setErrMsg('Insufficient SOL balance to pay Solana network gas fee (~0.000005 SOL).');
        return;
      }
    } else {
      if (units < minWithdrawalLamports) {
        setErrMsg(`Minimum SOL withdrawal is ${formatSOL(minWithdrawalLamports)} SOL.`);
        return;
      }
      const txFeeLamports =
        platformFeeEnabled && platformFeeBps > 0
          ? (() => {
              const f = (units * BigInt(platformFeeBps)) / BigInt(10000);
              return f >= platformFeeMinLamports ? f : BigInt(0);
            })()
          : BigInt(0);
      if (units + ESTIMATED_FEE_LAMPORTS + txFeeLamports > availLamports) {
        setErrMsg('Insufficient SOL balance to cover amount, platform fee, and network fee.');
        return;
      }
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
        spl_platform_fee_enabled?: boolean;
        spl_platform_fee_bps?: number;
        spl_platform_fee_min_units?: number;
        platform_treasury_address?: string;
      }>('/api/v1/solana/blockhash');

      const feeLamports = BigInt(bh.estimated_fee_lamports || 5000);
      let res: { signature: string; network: string };
      let sentDisplay: string;
      let platformFeeDisplay: string | undefined;
      let treasuryDisplay: string | undefined;

      if (isSPL) {
        const liveTreasury = bh.platform_treasury_address ?? '';
        const liveSplEnabled = Boolean(bh.spl_platform_fee_enabled && liveTreasury && dest !== liveTreasury);
        const liveSplBps = liveSplEnabled ? (bh.spl_platform_fee_bps ?? 0) : 0;
        const liveSplMin = BigInt(bh.spl_platform_fee_min_units ?? 50000);
        const liveSplFeeUnits =
          liveSplEnabled && liveSplBps > 0
            ? (() => {
                const f = (units * BigInt(liveSplBps)) / BigInt(10000);
                return f >= liveSplMin ? f : BigInt(0);
              })()
            : BigInt(0);
        const splFeeObj =
          liveSplFeeUnits > BigInt(0) && liveTreasury
            ? { treasuryAddress: liveTreasury, amountUnits: liveSplFeeUnits }
            : null;

        const signed = signSPLTransferLocally(
          activeSeed,
          {
            network: netCfg.id,
            fromAddress: wallet.public_address,
            toAddress: dest,
            mintAddress: activeMint,
            decimals: activeDecimals,
            amountUnits: units,
            recentBlockhash: bh.blockhash,
            estimatedFeeLamports: feeLamports,
            createDestATAIfMissing: true,
            platformFee: splFeeObj
          },
          {
            toAddress: dest,
            mintAddress: activeMint,
            decimals: activeDecimals,
            amountUnits: units,
            network: netCfg.id,
            platformFee: splFeeObj
          },
          wallet.derivation_path
        );

        res = await apiRequest<{ signature: string; network: string }>('/api/v1/solana/broadcast', {
          method: 'POST',
          body: JSON.stringify({
            asset: selectedAsset,
            tx_base64: signed.txBase64,
            to_address: dest,
            amount_units: Number(units)
          })
        });
        sentDisplay = formatBaseUnits(units, activeDecimals);
        platformFeeDisplay =
          liveSplFeeUnits > BigInt(0) ? formatBaseUnits(liveSplFeeUnits, activeDecimals) : undefined;
        treasuryDisplay = liveTreasury || undefined;
      } else {
        const liveTreasury = bh.platform_treasury_address ?? '';
        const liveFeeEnabled = Boolean(bh.platform_fee_enabled && liveTreasury && dest !== liveTreasury);
        const liveFeeBps = liveFeeEnabled ? (bh.platform_fee_bps ?? 0) : 0;
        const liveMinFee = BigInt(bh.platform_fee_min_lamports ?? 1000);
        const liveFeeLamports =
          liveFeeEnabled && liveFeeBps > 0
            ? (() => {
                const f = (units * BigInt(liveFeeBps)) / BigInt(10000);
                return f >= liveMinFee ? f : BigInt(0);
              })()
            : BigInt(0);
        const feeObj =
          liveFeeLamports > BigInt(0) && bh.platform_treasury_address
            ? { address: bh.platform_treasury_address, lamports: liveFeeLamports }
            : null;

        const signed = signSOLTransferLocally(
          activeSeed,
          {
            network: netCfg.id,
            fromAddress: wallet.public_address,
            toAddress: dest,
            lamports: units,
            recentBlockhash: bh.blockhash,
            estimatedFeeLamports: feeLamports,
            platformFee: feeObj
          },
          {
            toAddress: dest,
            lamports: units,
            network: netCfg.id,
            platformFee: feeObj
          },
          wallet.derivation_path
        );

        res = await apiRequest<{ signature: string; network: string }>('/api/v1/solana/broadcast', {
          method: 'POST',
          body: JSON.stringify({
            asset: 'SOL',
            tx_base64: signed.txBase64,
            to_address: dest,
            lamports: Number(units),
            platform_fee_lamports: Number(liveFeeLamports)
          })
        });

        sentDisplay = formatSOL(units);
        platformFeeDisplay = liveFeeLamports > BigInt(0) ? formatSOL(liveFeeLamports) : undefined;
        treasuryDisplay = bh.platform_treasury_address;
      }

      setCompleted({
        signature: res.signature,
        asset: selectedAsset,
        amount: sentDisplay,
        platformFee: platformFeeDisplay,
        treasury: treasuryDisplay
      });
      setVaultPass('');
      setPassphrase('');
      markTxNotified('sol:out:recent', 15_000);
      if (markTxNotified(`sol:out:${res.signature}`)) {
        const sentFiat = activeUnitFiat(units);
        toast({
          title: `${selectedAsset} Sent`,
          description: `-${sentDisplay} ${selectedAsset}${sentFiat ? ` (≈ ${sentFiat})` : ''}`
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
      setErrMsg(err instanceof Error ? err.message : `Failed to sign or broadcast ${selectedAsset} withdrawal.`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={handleClose}
      title={completed ? 'Withdrawal complete' : `Withdraw ${selectedAsset}`}
      maxWidthClass="max-w-lg"
    >
      {completed ? (
        <div className="space-y-5 py-2">
          <div className="flex flex-col items-center text-center gap-2">
            <div className="flex h-12 w-12 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400">
              <Check className="h-6 w-6" />
            </div>
            <div className="text-lg font-semibold">Withdrawal sent</div>
            <p className="text-xs text-[var(--fg-muted)]">
              Your {completed.asset} transfer on Solana has been broadcast.
            </p>
          </div>
          <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2.5 text-xs tabular-nums">
            <div className="flex items-center justify-between">
              <span className="text-[var(--fg-muted)]">Amount</span>
              <span className="font-semibold">
                {completed.amount} {completed.asset}
                {assetFiatStr(completed.asset, completed.amount) && (
                  <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                    ≈ {assetFiatStr(completed.asset, completed.amount)}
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
                  {completed.platformFee} {completed.asset}
                  {assetFiatStr(completed.asset, completed.platformFee) && (
                    <span className="ml-1.5 text-[var(--fg-muted)]">
                      ≈ {assetFiatStr(completed.asset, completed.platformFee)}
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
                  data-testid={`withdraw-sol-asset-${tab.id.toLowerCase()}`}
                  onClick={() => {
                    setSelectedAsset(tab.id);
                    setAmountInput('');
                    setErrMsg('');
                  }}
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
            <Badge tone={netCfg.isTestnet ? 'info' : 'bitcoin'}>{netCfg.id.toUpperCase()}</Badge>
          </div>

          <div className="flex items-center justify-between rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3 text-xs tabular-nums">
            <div>
              <div className="text-[var(--fg-muted)]">
                {remainingAfter !== null ? 'Remaining balance' : 'Available balance'}
              </div>
              <div className={`text-sm font-semibold ${selectedAsset === 'USDC' ? 'text-sky-400' : selectedAsset === 'USDT' ? 'text-teal-400' : 'text-emerald-400'}`}>
                {remainingAfter !== null
                  ? `${formatBaseUnits(remainingAfter, activeDecimals)} ${selectedAsset}`
                  : `${formatBaseUnits(availTokenUnits, activeDecimals)} ${selectedAsset}`}
              </div>
              {activeUnitFiat(remainingAfter !== null ? remainingAfter : availTokenUnits) && (
                <div className="text-[11px] text-[var(--fg-muted)]">
                  ≈ {activeUnitFiat(remainingAfter !== null ? remainingAfter : availTokenUnits)}
                </div>
              )}
            </div>
            {isSPL && (
              <div className="text-right">
                <div className="text-[10px] text-[var(--fg-muted)]">SOL Gas</div>
                <div className="font-mono text-xs text-emerald-400">{formatSOL(availLamports)} SOL</div>
              </div>
            )}
          </div>

          {isSPL && (
            <div className="rounded-lg border border-[var(--border)] bg-[var(--surface-muted)]/40 px-3 py-2 text-[11px] flex items-center justify-between gap-2">
              <span className="text-[var(--fg-muted)] shrink-0">Token CA:</span>
              <span className="font-mono truncate" title={activeMint}>
                {shortenSolanaAddress(activeMint, 8)}
              </span>
            </div>
          )}

          {isSPL && availLamports < ATA_RENT_WARN_LAMPORTS && (
            <Alert tone="warning">
              Low SOL gas ({formatSOL(availLamports)} SOL). If the recipient does not already hold {selectedAsset}, Solana requires ~0.00204 SOL rent to create their token account.
            </Alert>
          )}

          {!wallet && (
            <Alert tone="warning">
              No Solana address activated yet. Click Deposit to derive your local Solana address first.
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
              <Label htmlFor="sol-wd-amt">Amount ({selectedAsset})</Label>
              <button
                type="button"
                onClick={handleUseMax}
                disabled={maxSendUnits <= BigInt(0)}
                className="text-[11px] font-medium text-violet-400 hover:underline disabled:opacity-40 cursor-pointer"
              >
                Use Max
              </button>
            </div>
            <Input
              id="sol-wd-amt"
              inputMode="decimal"
              required
              placeholder={isSPL ? '10.00' : '0.01'}
              value={amountInput}
              onChange={(e) => setAmountInput(sanitizeDecimalInput(e.target.value, activeDecimals))}
            />
            {parsedUnits > BigInt(0) && activeUnitFiat(parsedUnits) && (
              <div className="text-[11px] text-violet-300/90 tabular-nums">
                ≈ {activeUnitFiat(parsedUnits)}
              </div>
            )}
            <div className="text-[11px] text-[var(--fg-muted)] tabular-nums space-y-0.5">
              <div>Estimated network fee: 0.000005 SOL (5,000 lamports)</div>
              {isSPL ? (
                <div>
                  Min withdrawal: {formatBaseUnits(minSplWithdrawUnits, activeDecimals)} {selectedAsset}
                  {splFeeEnabled && ` • Platform fee: ${(splFeeBps / 100).toFixed(2)}%`}
                </div>
              ) : (
                platformFeeEnabled && (
                  <div>
                    Min withdrawal: {formatSOL(minWithdrawalLamports)} SOL • Platform fee:{' '}
                    {(platformFeeBps / 100).toFixed(2)}%
                  </div>
                )
              )}
            </div>
          </div>

          {parsedUnits > BigInt(0) && (
            <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-1.5 text-xs tabular-nums">
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Send Amount</span>
                <span className="font-medium">
                  {formatBaseUnits(parsedUnits, activeDecimals)} {selectedAsset}
                  {activeUnitFiat(parsedUnits) && (
                    <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                      ≈ {activeUnitFiat(parsedUnits)}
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
              {activeFeeEnabled && (
                <div className="flex justify-between">
                  <span className="text-[var(--fg-muted)]">
                    Platform Fee ({(activeFeeBps / 100).toFixed(2)}%)
                  </span>
                  <div className="text-right">
                    <div>
                      {formatBaseUnits(activePlatformFeeUnits, activeDecimals)} {selectedAsset}
                      {activePlatformFeeUnits > BigInt(0) && activeUnitFiat(activePlatformFeeUnits) && (
                        <span className="ml-1.5 text-[var(--fg-muted)]">
                          ≈ {activeUnitFiat(activePlatformFeeUnits)}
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
                <span className={selectedAsset === 'USDC' ? 'text-sky-400' : selectedAsset === 'USDT' ? 'text-teal-400' : 'text-violet-400'}>
                  {formatBaseUnits(isSPL ? totalSpendSPLUnits : totalSpendLamports, activeDecimals)} {selectedAsset}
                  {activeUnitFiat(isSPL ? totalSpendSPLUnits : totalSpendLamports) && (
                    <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                      ≈ {activeUnitFiat(isSPL ? totalSpendSPLUnits : totalSpendLamports)}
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
            {busy ? 'Signing locally & broadcasting...' : `Sign & Send ${selectedAsset}`}
          </Button>
        </form>
      )}
    </Modal>
  );
}
