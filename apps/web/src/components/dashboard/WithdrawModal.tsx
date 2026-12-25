'use client';

import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, Check, Clock, Lock, ShieldCheck, Unlock } from 'lucide-react';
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import { formatAssetUsd, useLiveMarketRates } from '@/lib/api/market';
import type { WalletBalances, WalletSummary, WithdrawalRecord } from '@/lib/api/schemas';
import { parseBtcStringToSats, validateBitcoinAddress } from '@/lib/bitcoin/address';
import { signAndFinalizePsbt } from '@/lib/bitcoin/signer';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { markTxNotified, toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { formatBtcFromSats, formatSats, sanitizeDecimalInput, shortHash } from '@/lib/utils';

interface WalletMeResp {
  wallet: WalletSummary;
  balances: WalletBalances;
}

export function WithdrawModal({
  open,
  onClose
}: {
  open: boolean;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();
  const { market } = useLiveMarketRates();
  const btcFiat = (sats: number) => formatAssetUsd('BTC', sats / 100_000_000, market);

  const { data: me } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    enabled: open
  });
  const { data: walletData } = useQuery({
    queryKey: ['wallet-me'],
    queryFn: () => apiRequest<WalletMeResp>('/api/v1/wallets/me'),
    enabled: open
  });
  const { data: fees } = useQuery({
    queryKey: ['fee-estimate'],
    queryFn: () =>
      apiRequest<{
        slow_sat_vb: number;
        normal_sat_vb: number;
        fast_sat_vb: number;
        min_withdrawal_sats?: number;
        platform_fee_bps?: number;
        platform_fee_min_sats?: number;
        platform_fee_enabled?: boolean;
      }>('/api/v1/withdrawals/fee-estimate'),
    enabled: open
  });

  const [destAddress, setDestAddress] = useState('');
  const [amountBtc, setAmountBtc] = useState('');
  const [feeTier, setFeeTier] = useState<'slow' | 'normal' | 'fast'>('normal');
  const [sendMax, setSendMax] = useState(false);
  const [maxQuote, setMaxQuote] = useState<{ feeSats: number; platformFeeSats: number } | null>(null);

  const [prepared, setPrepared] = useState<WithdrawalRecord | null>(null);
  const [completed, setCompleted] = useState<WithdrawalRecord | null>(null);
  const [slideDir, setSlideDir] = useState<SlideDirection>('forward');
  const [vaultPass, setVaultPass] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [errMsg, setErrMsg] = useState('');
  const [busy, setBusy] = useState(false);

  const resetForm = () => {
    setDestAddress('');
    setAmountBtc('');
    setFeeTier('normal');
    setSendMax(false);
    setMaxQuote(null);
    setPrepared(null);
    setCompleted(null);
    setVaultPass('');
    setPassphrase('');
    setErrMsg('');
  };

  useEffect(() => {
    if (open) {
      void queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
      return;
    }
    const timer = window.setTimeout(resetForm, 180);
    return () => window.clearTimeout(timer);
  }, [open, queryClient]);

  const cancelPreparedDraft = async (wd: WithdrawalRecord | null) => {
    if (!wd) return;
    try {
      await apiRequest(`/api/v1/withdrawals/${encodeURIComponent(wd.public_id)}/cancel`, {
        method: 'POST'
      });
    } catch {
      // ignore if already cancelled or expired
    } finally {
      void queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
      void queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
    }
  };

  const handleClose = () => {
    if (prepared && !completed) {
      void cancelPreparedDraft(prepared);
    }
    onClose();
  };

  const stepKey = completed ? 'success' : prepared ? 'review' : 'form';

  const activeNetwork = me?.network ?? 'regtest';
  const feeRate =
    feeTier === 'fast'
      ? (fees?.fast_sat_vb ?? 5)
      : feeTier === 'slow'
        ? (fees?.slow_sat_vb ?? 1)
        : (fees?.normal_sat_vb ?? 2);

  const spendableSats = walletData?.balances.spendable_sats ?? walletData?.balances.confirmed_sats ?? 0;
  const pendingSats = walletData?.balances.unconfirmed_sats ?? 0;
  const hasOnlyPending = spendableSats <= 0 && pendingSats > 0;
  const hasNoFundsAtAll = spendableSats <= 0 && pendingSats <= 0;

  const parsedSendSats = amountBtc.trim() ? parseBtcStringToSats(amountBtc) : 0n;
  const sendSats = parsedSendSats !== null && parsedSendSats > 0n ? Number(parsedSendSats) : 0;
  const feeBps = fees?.platform_fee_enabled ? (fees.platform_fee_bps ?? 0) : 0;
  const feeMinSats = fees?.platform_fee_min_sats ?? 546;
  const minWithdrawSats =
    fees?.min_withdrawal_sats ??
    (feeBps > 0 ? Math.ceil((feeMinSats * 10000) / feeBps) : 546);
  const rawPlatformFee = feeBps > 0 && sendSats > 0 ? Math.floor((sendSats * feeBps) / 10000) : 0;
  const estPlatformFeeSats =
    sendMax && maxQuote ? maxQuote.platformFeeSats : rawPlatformFee >= feeMinSats ? rawPlatformFee : 0;
  const estMinerFeeSats = sendMax && maxQuote ? maxQuote.feeSats : sendSats > 0 ? feeRate * 180 : 0;
  const estTotalSats = sendSats + estMinerFeeSats + estPlatformFeeSats;
  const remainingAfterSats = spendableSats - estTotalSats;
  const belowMinLive = !sendMax && sendSats > 0 && sendSats < minWithdrawSats;
  const insufficientLive = !sendMax && sendSats > 0 && remainingAfterSats < 0;
  const displayedAvailableSats = sendSats > 0 ? Math.max(0, remainingAfterSats) : spendableSats;

  const handleCalculateMax = async () => {
    setErrMsg('');
    if (spendableSats <= 0) {
      return;
    }
    if (!destAddress.trim()) {
      const afterMiner = Math.max(0, spendableSats - feeRate * 180);
      const estMax =
        feeBps > 0 ? Math.floor((afterMiner * 10000) / (10000 + feeBps)) : afterMiner;
      setAmountBtc(formatBtcFromSats(estMax));
      setMaxQuote(null);
      setSendMax(true);
      return;
    }

    const addrCheck = validateBitcoinAddress(destAddress, activeNetwork);
    if (!addrCheck.valid) {
      setErrMsg(addrCheck.error ?? 'Enter a valid destination address.');
      return;
    }
    try {
      const res = await apiRequest<{
        max_send_sats: number;
        fee_sats: number;
        platform_fee_sats?: number;
      }>('/api/v1/withdrawals/max-spend', {
        method: 'POST',
        body: JSON.stringify({
          destination_address: destAddress.trim(),
          fee_rate_sat_vb: feeRate
        })
      });
      setAmountBtc(formatBtcFromSats(res.max_send_sats));
      setMaxQuote({
        feeSats: res.fee_sats,
        platformFeeSats: res.platform_fee_sats ?? 0
      });
      setSendMax(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Unable to compute max spend';
      if (hasOnlyPending && /insufficient confirmed/i.test(msg)) {
        return;
      }
      setErrMsg(msg);
    }
  };

  const handlePreparePSBT = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    setCompleted(null);

    const addrCheck = validateBitcoinAddress(destAddress, activeNetwork);
    if (!addrCheck.valid) {
      setErrMsg(addrCheck.error ?? 'Invalid destination Bitcoin address.');
      return;
    }

    const parsedSats = sendMax ? BigInt(minWithdrawSats) : parseBtcStringToSats(amountBtc);
    if (parsedSats === null || (!sendMax && parsedSats < BigInt(minWithdrawSats))) {
      setErrMsg(
        `Minimum withdrawal is ${formatBtcFromSats(minWithdrawSats)} BTC (${formatSats(minWithdrawSats)} sats).`
      );
      return;
    }
    const amountSats = Number(parsedSats);

    setBusy(true);
    try {
      const res = await apiRequest<{ withdrawal: WithdrawalRecord }>('/api/v1/withdrawals/prepare', {
        method: 'POST',
        body: JSON.stringify({
          destination_address: destAddress.trim(),
          amount_sats: amountSats,
          fee_rate_sat_vb: feeRate,
          send_max: sendMax
        })
      });
      setSlideDir('forward');
      setPrepared(res.withdrawal);
      await queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to prepare PSBT');
    } finally {
      setBusy(false);
    }
  };

  const activeFp = walletData?.wallet?.master_fingerprint?.trim().toLowerCase() ?? '';
  const vaultMatchesActive =
    isUnlocked && Boolean(seed) && (!activeFp || unlockedFingerprint?.toLowerCase() === activeFp);

  const handleSignAndBroadcast = async () => {
    if (!prepared) return;
    setErrMsg('');
    setBusy(true);

    try {
      const localDest = destAddress.trim();
      if (prepared.destination_address !== localDest) {
        throw new Error('Security check failed: server returned a mismatched destination address.');
      }
      if (!sendMax && (parsedSendSats === null || BigInt(prepared.amount_sats) !== parsedSendSats)) {
        throw new Error('Security check failed: server returned a mismatched withdrawal amount.');
      }
      const prepPfSats = BigInt(prepared.platform_fee_sats ?? 0);
      const prepAmtSats = BigInt(prepared.amount_sats);
      if ((prepared.platform_fee_bps ?? 0) > 1000 || prepPfSats * 10000n > prepAmtSats * 1000n) {
        throw new Error('Security check failed: platform fee exceeds 10% safety cap.');
      }

      let activeSeed = vaultMatchesActive ? seed : null;
      if (!vaultMatchesActive || !activeSeed) {
        if (!vaultPass) {
          throw new Error('Enter your local wallet vault password to sign locally.');
        }
        const metas = await listVaultMetadata();
        const fp = walletData?.wallet?.master_fingerprint?.trim().toLowerCase();
        const target = fp ? metas.find((m) => m.fingerprint.toLowerCase() === fp) : metas[0];
        if (!target) {
          throw new Error(
            fp
              ? `Local vault matching wallet fingerprint (${fp}) was not found on this device.`
              : 'Local encrypted vault not found on this device.'
          );
        }
        await unlockWithPassword(target.walletId, vaultPass, passphrase);
        activeSeed = useVaultStore.getState().seed;
        setVaultPass('');
      }
      if (!activeSeed) {
        throw new Error('Failed to unlock local seed for signing.');
      }

      const estMaxVBytes = BigInt(
        42 + Math.max(1, prepared.selected_utxos.length) * 75 + 3 * 45
      );
      const independentMaxFeeSats = estMaxVBytes * BigInt(Math.max(1, feeRate) * 4) + 2_000n;

      const signed = signAndFinalizePsbt({
        psbtBase64: prepared.unsigned_psbt_base64,
        seed: activeSeed,
        network: activeNetwork,
        inputRefs: prepared.selected_utxos.map((u) => ({
          purpose: u.purpose,
          chain: u.chain,
          derivationIndex: u.derivation_index
        })),
        expectedRecipient: {
          address: localDest,
          amountSats: !sendMax && parsedSendSats ? parsedSendSats : prepAmtSats
        },
        expectedPlatformFee:
          (prepared.platform_fee_sats ?? 0) > 0 && prepared.platform_fee_address
            ? {
                address: prepared.platform_fee_address,
                amountSats: BigInt(prepared.platform_fee_sats)
              }
            : null,
        expectedChange:
          prepared.change_sats > 0 &&
          prepared.change_address &&
          prepared.change_index !== null &&
          prepared.change_index !== undefined
            ? {
                address: prepared.change_address,
                index: prepared.change_index,
                amountSats: BigInt(prepared.change_sats),
                purpose: 'bip84'
              }
            : null,
        maxFeeSats: independentMaxFeeSats
      });

      const res = await apiRequest<{ withdrawal: WithdrawalRecord }>(
        `/api/v1/withdrawals/${prepared.public_id}/broadcast`,
        {
          method: 'POST',
          body: JSON.stringify({ signed_tx_hex: signed.signedTxHex })
        }
      );

      const broadcasted: WithdrawalRecord = {
        ...prepared,
        ...res.withdrawal,
        txid: res.withdrawal.txid ?? prepared.txid
      };
      setSlideDir('forward');
      setPrepared(null);
      setCompleted(broadcasted);
      if (!broadcasted.txid || markTxNotified(`btc:out:${broadcasted.txid}`)) {
        const sentFiat = btcFiat(broadcasted.amount_sats);
        toast({
          title: 'BTC Sent',
          description: `-${formatBtcFromSats(broadcasted.amount_sats)} BTC${sentFiat ? ` (≈ ${sentFiat})` : ''}`
        });
      }
      await queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
      await queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
      await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      await queryClient.invalidateQueries({ queryKey: ['transactions'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Local signing or broadcast failed');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={handleClose}
      title={completed ? 'Withdrawal complete' : 'Withdraw Bitcoin'}
      maxWidthClass={completed ? 'max-w-md' : 'max-w-lg'}
    >
      <SlideTransition stepKey={stepKey} direction={slideDir}>
      {completed ? (
        <div className="flex flex-col items-center text-center py-3 space-y-5">
          <div className="h-14 w-14 rounded-full bg-emerald-500/15 flex items-center justify-center">
            <Check className="h-8 w-8 text-emerald-400 stroke-[2.5]" />
          </div>

          <div className="space-y-1">
            <h4 className="text-xl font-semibold tracking-tight text-[var(--fg)]">
              Withdrawal sent
            </h4>
            <p className="text-xs text-[var(--fg-muted)]">
              Your Bitcoin withdrawal has been broadcast.
            </p>
          </div>

          <div className="w-full rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2.5 text-xs text-left">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[var(--fg-muted)]">Amount</span>
              <span className="font-semibold tracking-tight tabular-nums text-[var(--fg)]">
                {formatBtcFromSats(completed.amount_sats)} BTC
                {btcFiat(completed.amount_sats) && (
                  <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                    ≈ {btcFiat(completed.amount_sats)}
                  </span>
                )}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-[var(--fg-muted)]">Network fee</span>
              <span className="font-medium tabular-nums text-[var(--fg)]">
                {formatSats(completed.fee_sats)} sats
                {btcFiat(completed.fee_sats) && (
                  <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                    ≈ {btcFiat(completed.fee_sats)}
                  </span>
                )}
              </span>
            </div>
            {(completed.platform_fee_sats ?? 0) > 0 && (
              <div className="flex items-center justify-between gap-3">
                <span className="text-[var(--fg-muted)]">Platform fee</span>
                <span className="font-medium tabular-nums text-[var(--fg)]">
                  {formatSats(completed.platform_fee_sats)} sats
                  {btcFiat(completed.platform_fee_sats) && (
                    <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                      ≈ {btcFiat(completed.platform_fee_sats)}
                    </span>
                  )}
                </span>
              </div>
            )}
            <div className="flex items-center justify-between gap-3 border-t border-[var(--border)] pt-2.5">
              <span className="text-[var(--fg-muted)]">TxID</span>
              <div className="flex items-center gap-2">
                <span className="font-mono text-[11px] text-[var(--fg)]">
                  {shortHash(completed.txid ?? '', 10, 8)}
                </span>
                {completed.txid && <CopyButton value={completed.txid} label="Copy" />}
              </div>
            </div>
          </div>

          <div className="w-full space-y-2 pt-1">
            <button
              type="button"
              onClick={handleClose}
              className="w-full h-10 rounded-lg bg-zinc-100 text-zinc-950 font-semibold text-sm hover:bg-zinc-200 transition-colors cursor-pointer"
            >
              Done
            </button>
            <button
              type="button"
              onClick={() => {
                setSlideDir('backward');
                resetForm();
              }}
              className="w-full h-10 rounded-lg bg-zinc-800/80 text-zinc-200 border border-zinc-700/60 font-medium text-sm hover:bg-zinc-800 transition-colors cursor-pointer"
            >
              New withdrawal
            </button>
          </div>
        </div>
      ) : (
        <div className="space-y-4">
          {errMsg && <Alert tone="danger">{errMsg}</Alert>}

          {!prepared ? (
            <form onSubmit={handlePreparePSBT} className="space-y-4">
              {hasOnlyPending && (
                <Alert tone="warning" title="Pending Balance in Mempool (~10 min)">
                  You have{' '}
                  <strong className="tabular-nums text-[var(--fg)]">
                    {formatBtcFromSats(pendingSats)} BTC ({formatSats(pendingSats)} sats)
                  </strong>{' '}
                  still unconfirmed in the mempool. Estimated confirmation time:{' '}
                  <strong className="text-[var(--fg)]">~10 minutes</strong> (waiting for 1 block). You can withdraw this balance as soon as it receives 1 confirmation.
                </Alert>
              )}

              {hasNoFundsAtAll && (
                <Alert tone="info" title="No Spendable Balance Yet">
                  Your wallet currently has 0 BTC. Deposit BTC first to make a withdrawal.
                </Alert>
              )}

              <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3">
                <div>
                  <div className="text-[11px] font-medium text-[var(--fg-muted)]">Available balance</div>
                  <div
                    className={`text-lg font-semibold tracking-tight tabular-nums ${
                      insufficientLive
                        ? 'text-red-400'
                        : sendSats > 0
                          ? 'text-emerald-400'
                          : 'text-[var(--fg)]'
                    }`}
                  >
                    {formatBtcFromSats(displayedAvailableSats)} BTC
                  </div>
                  {btcFiat(displayedAvailableSats) && (
                    <div className="text-[11px] text-[var(--fg-muted)] tabular-nums">
                      ≈ {btcFiat(displayedAvailableSats)}
                    </div>
                  )}
                </div>
                <div className="text-right space-y-1">
                  <div className="text-xs font-medium tabular-nums text-[var(--fg-muted)]">
                    {formatSats(displayedAvailableSats)} sats
                  </div>
                  {sendSats > 0 ? (
                    <div
                      className={`text-[11px] tabular-nums ${
                        insufficientLive ? 'text-red-400' : 'text-[var(--fg-muted)]'
                      }`}
                    >
                      -{formatBtcFromSats(estTotalSats)} BTC
                    </div>
                  ) : (
                    pendingSats > 0 && (
                      <div className="text-[11px] tabular-nums text-amber-400">
                        +{formatBtcFromSats(pendingSats)} BTC in mempool (~10 min)
                      </div>
                    )
                  )}
                </div>
              </div>

              <div>
                <Label htmlFor="wd-dest">Destination Bitcoin Address ({activeNetwork.toUpperCase()})</Label>
                <Input
                  id="wd-dest"
                  value={destAddress}
                  onChange={(e) => {
                    setMaxQuote(null);
                    setDestAddress(e.target.value);
                  }}
                  placeholder={
                    activeNetwork === 'mainnet'
                      ? 'bc1q...'
                      : activeNetwork === 'signet'
                        ? 'tb1q...'
                        : 'bcrt1q...'
                  }
                  required
                />
              </div>

              <div className="grid sm:grid-cols-2 gap-3">
                <div>
                  <div className="flex items-center justify-between mb-1.5">
                    <Label className="mb-0" htmlFor="wd-amt">Amount (BTC)</Label>
                    <button
                      type="button"
                      disabled={spendableSats <= 0}
                      onClick={handleCalculateMax}
                      className="text-[11px] font-medium text-[#F7931A] hover:underline disabled:opacity-40 disabled:no-underline cursor-pointer disabled:cursor-not-allowed"
                    >
                      Use Max
                    </button>
                  </div>
                  <Input
                    id="wd-amt"
                    inputMode="decimal"
                    placeholder="0.00100000"
                    value={amountBtc}
                    onChange={(e) => {
                      setSendMax(false);
                      setMaxQuote(null);
                      setAmountBtc(sanitizeDecimalInput(e.target.value, 8));
                    }}
                    required
                  />
                  {sendSats > 0 && btcFiat(sendSats) && (
                    <div className="mt-1 text-[11px] text-[var(--fg-muted)] tabular-nums">
                      ≈ {btcFiat(sendSats)}
                    </div>
                  )}
                </div>
                <div>
                  <Label>Fee Priority</Label>
                  <Select
                    value={feeTier}
                    onValueChange={(v) => {
                      setMaxQuote(null);
                      setFeeTier(v as 'slow' | 'normal' | 'fast');
                    }}
                  >
                    <SelectTrigger className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent position="popper">
                      <SelectItem value="slow">Slow ({fees?.slow_sat_vb ?? 1} sat/vB)</SelectItem>
                      <SelectItem value="normal">Normal ({fees?.normal_sat_vb ?? 2} sat/vB)</SelectItem>
                      <SelectItem value="fast">Fast ({fees?.fast_sat_vb ?? 5} sat/vB)</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2 text-xs">
                <div className="flex items-center justify-between">
                  <span className="text-[var(--fg-muted)]">Withdraw amount</span>
                  <span className="font-semibold tracking-tight tabular-nums">
                    {formatBtcFromSats(sendSats)} BTC
                    {sendSats > 0 && btcFiat(sendSats) && (
                      <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                        ≈ {btcFiat(sendSats)}
                      </span>
                    )}
                  </span>
                </div>
                <div className="flex items-center justify-between">
                  <span className="text-[var(--fg-muted)]">Est. network fee</span>
                  <span className="font-medium tabular-nums text-[var(--fg-muted)]">
                    ~{formatSats(estMinerFeeSats)} sats
                    {estMinerFeeSats > 0 && btcFiat(estMinerFeeSats) && (
                      <span className="ml-1.5">≈ {btcFiat(estMinerFeeSats)}</span>
                    )}
                  </span>
                </div>
                {feeBps > 0 && (
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-muted)]">
                      Platform fee ({(feeBps / 100).toFixed(2)}%)
                    </span>
                    <span className="font-medium tabular-nums text-[var(--fg-muted)]">
                      {estPlatformFeeSats > 0
                        ? `${formatSats(estPlatformFeeSats)} sats${btcFiat(estPlatformFeeSats) ? ` ≈ ${btcFiat(estPlatformFeeSats)}` : ''}`
                        : '0 sats (below min)'}
                    </span>
                  </div>
                )}
                <div className="flex items-center justify-between border-t border-[var(--border)] pt-2">
                  <span className="text-[var(--fg-muted)]">Balance after withdraw</span>
                  {belowMinLive ? (
                    <span className="font-medium text-amber-400">
                      Min {formatBtcFromSats(minWithdrawSats)} BTC ({formatSats(minWithdrawSats)} sats)
                    </span>
                  ) : insufficientLive ? (
                    <span className="font-medium text-red-400">Insufficient confirmed balance</span>
                  ) : (
                    <span
                      className={`font-semibold tracking-tight tabular-nums ${
                        sendSats > 0 ? 'text-emerald-400' : 'text-[var(--fg-muted)]'
                      }`}
                    >
                      {formatBtcFromSats(Math.max(0, remainingAfterSats))} BTC
                      {remainingAfterSats > 0 && btcFiat(remainingAfterSats) && (
                        <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                          ≈ {btcFiat(remainingAfterSats)}
                        </span>
                      )}
                    </span>
                  )}
                </div>
              </div>

              <Button
                type="submit"
                className="w-full"
                disabled={busy || spendableSats <= 0 || insufficientLive || belowMinLive}
              >
                {hasOnlyPending ? (
                  <>
                    <Clock className="h-4 w-4" /> Waiting for 1 Confirmation (~10 min)
                  </>
                ) : (
                  <>
                    <ArrowUpRight className="h-4 w-4" /> Prepare Unsigned PSBT
                  </>
                )}
              </Button>
            </form>
          ) : (
            <div className="space-y-4 text-xs">
              <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2">
                <div className="flex justify-between">
                  <span className="text-[var(--fg-muted)]">Destination</span>
                  <span className="font-mono break-all text-right max-w-[260px]">
                    {prepared.destination_address}
                  </span>
                </div>
                <div className="flex justify-between">
                  <span className="text-[var(--fg-muted)]">Send Amount</span>
                  <div className="text-right tabular-nums">
                    <div className="font-semibold tracking-tight">
                      {formatBtcFromSats(prepared.amount_sats)} BTC ({formatSats(prepared.amount_sats)} sats)
                    </div>
                    {btcFiat(prepared.amount_sats) && (
                      <div className="text-[10px] text-[var(--fg-muted)]">≈ {btcFiat(prepared.amount_sats)}</div>
                    )}
                  </div>
                </div>
                <div className="flex justify-between">
                  <span className="text-[var(--fg-muted)]">Network Fee ({prepared.fee_rate_sat_vb} sat/vB)</span>
                  <span className="font-medium tabular-nums">
                    {formatSats(prepared.fee_sats)} sats
                    {btcFiat(prepared.fee_sats) && (
                      <span className="ml-1.5 font-normal text-[var(--fg-muted)]">
                        ≈ {btcFiat(prepared.fee_sats)}
                      </span>
                    )}
                  </span>
                </div>
                {(prepared.platform_fee_sats ?? 0) > 0 && (
                  <div className="flex justify-between gap-3">
                    <span className="text-[var(--fg-muted)]">
                      Platform Fee ({((prepared.platform_fee_bps ?? 200) / 100).toFixed(2)}%)
                    </span>
                    <div className="text-right">
                      <div className="font-semibold tracking-tight tabular-nums">
                        {formatBtcFromSats(prepared.platform_fee_sats)} BTC ({formatSats(prepared.platform_fee_sats)} sats)
                      </div>
                      <div className="font-mono text-[10px] text-[var(--fg-muted)]">
                        {btcFiat(prepared.platform_fee_sats) ? `≈ ${btcFiat(prepared.platform_fee_sats)} · ` : ''}
                        {shortHash(prepared.platform_fee_address, 10, 8)}
                      </div>
                    </div>
                  </div>
                )}
                <div className="flex justify-between border-t border-[var(--border)] pt-2">
                  <span className="text-[var(--fg-muted)]">Total Spend (Send + Fees)</span>
                  <div className="text-right tabular-nums">
                    <div className="font-semibold tracking-tight text-[#F7931A]">
                      {formatBtcFromSats(prepared.amount_sats + prepared.fee_sats + (prepared.platform_fee_sats ?? 0))} BTC
                    </div>
                    {btcFiat(prepared.amount_sats + prepared.fee_sats + (prepared.platform_fee_sats ?? 0)) && (
                      <div className="text-[10px] text-[var(--fg-muted)]">
                        ≈ {btcFiat(prepared.amount_sats + prepared.fee_sats + (prepared.platform_fee_sats ?? 0))}
                      </div>
                    )}
                  </div>
                </div>
                {prepared.change_sats > 0 && (
                  <div className="flex justify-between text-[var(--fg-muted)]">
                    <span>Verified Local Change</span>
                    <span className="font-medium tabular-nums">{formatSats(prepared.change_sats)} sats</span>
                  </div>
                )}
              </div>

              {!vaultMatchesActive ? (
                <div className="space-y-2">
                  <Label htmlFor="sign-vault-pass">
                    <span className="inline-flex items-center gap-1">
                      <Lock className="h-3 w-3" /> Unlock Local Vault to Sign
                    </span>
                  </Label>
                  <Input
                    id="sign-vault-pass"
                    type="password"
                    placeholder="Local vault password"
                    value={vaultPass}
                    onChange={(e) => setVaultPass(e.target.value)}
                  />
                  <Input
                    type="password"
                    placeholder="Optional BIP39 passphrase (if set during setup)"
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                  />
                </div>
              ) : (
                <div className="flex items-center gap-2 text-emerald-400">
                  <Unlock className="h-3.5 w-3.5" /> Local signing seed unlocked in browser memory
                </div>
              )}

              <div className="flex gap-2">
                <Button
                  type="button"
                  className="flex-1"
                  disabled={busy}
                  onClick={handleSignAndBroadcast}
                >
                  <ShieldCheck className="h-4 w-4" />
                  {busy ? 'Signing & Broadcasting...' : 'Sign Locally & Broadcast'}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    void cancelPreparedDraft(prepared);
                    setSlideDir('backward');
                    setPrepared(null);
                  }}
                >
                  Back
                </Button>
              </div>
            </div>
          )}
        </div>
      )}
      </SlideTransition>
    </Modal>
  );
}
