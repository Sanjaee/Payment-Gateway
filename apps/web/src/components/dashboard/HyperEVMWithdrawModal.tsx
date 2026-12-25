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
import { isValidEVMAddress, shortenEVMAddress } from '@/lib/evm/address';
import { getHyperEVMNetworkConfig, hypeTxExplorerUrl } from '@/lib/evm/networks';
import { signEVMTransferLocally } from '@/lib/evm/signer';
import { decimalToWei, formatWeiToHype, MIN_HYPE_WEI } from '@/lib/evm/token';
import { markTxNotified, toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { sanitizeDecimalInput } from '@/lib/utils';
import type { HyperEVMWalletItem } from './HyperEVMDepositModal';

export function HyperEVMWithdrawModal({
  open,
  onClose,
  network,
  wallet,
  masterFingerprint
}: {
  open: boolean;
  onClose: () => void;
  network: string;
  wallet: HyperEVMWalletItem | null;
  masterFingerprint?: string;
}) {
  const queryClient = useQueryClient();
  const { isUnlocked, unlockedFingerprint, seed, unlockWithPassword } = useVaultStore();
  const { market } = useLiveMarketRates();
  const netCfg = getHyperEVMNetworkConfig(network);
  const [destAddress, setDestAddress] = useState('');
  const [amountInput, setAmountInput] = useState('');
  const [vaultPass, setVaultPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [completed, setCompleted] = useState<{ txHash: string; amount: string } | null>(null);

  const { data: feeParams } = useQuery({
    queryKey: ['hyperevm-fee-params', network],
    queryFn: () =>
      apiRequest<{
        chain_id: number;
        nonce: number;
        gas_limit: number;
        max_fee_per_gas_wei: string;
        max_priority_fee_per_gas_wei: string;
        estimated_fee_wei: string;
        estimated_fee_hype: string;
      }>('/api/v1/hyperevm/fee-params'),
    enabled: open,
    staleTime: 10_000
  });

  useEffect(() => {
    if (open) {
      void queryClient.invalidateQueries({ queryKey: ['hyperevm-wallets'] });
    }
  }, [open, queryClient]);

  const seedMatchesActive =
    isUnlocked &&
    Boolean(seed) &&
    (!masterFingerprint ||
      !unlockedFingerprint ||
      unlockedFingerprint.toLowerCase() === masterFingerprint.toLowerCase());

  const availWei = BigInt(wallet?.balance_wei || '0');
  const estFeeWei = BigInt(feeParams?.estimated_fee_wei || '21000000000000'); // 21k * 1 gwei default
  const maxSendWei = availWei > estFeeWei ? availWei - estFeeWei : BigInt(0);

  const hypeFiat = (wei: bigint) =>
    formatAssetUsd('HYPE', Number(formatWeiToHype(wei, 9)), market);

  let parsedWei = BigInt(0);
  try {
    if (amountInput.trim()) parsedWei = decimalToWei(amountInput);
  } catch {
    parsedWei = BigInt(0);
  }

  const reset = () => {
    setDestAddress('');
    setAmountInput('');
    setVaultPass('');
    setErrMsg('');
    setCompleted(null);
  };

  const handleClose = () => {
    reset();
    onClose();
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    if (!wallet) {
      setErrMsg('Activate your HyperEVM wallet in Deposit first.');
      return;
    }
    const dest = destAddress.trim();
    if (!isValidEVMAddress(dest)) {
      setErrMsg('Invalid 0x EVM destination address.');
      return;
    }
    let valWei: bigint;
    try {
      valWei = decimalToWei(amountInput);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Invalid HYPE amount.');
      return;
    }
    if (valWei < MIN_HYPE_WEI) {
      setErrMsg('Minimum HYPE withdrawal is 0.0001 HYPE.');
      return;
    }
    if (valWei + estFeeWei > availWei) {
      setErrMsg('Insufficient HYPE balance to cover transfer amount and gas fee.');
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
        if (!target) throw new Error('Local encrypted vault not found in this browser.');
        await unlockWithPassword(target.walletId, vaultPass, '');
        activeSeed = useVaultStore.getState().seed;
      }
      if (!activeSeed) throw new Error('Failed to unlock local vault.');

      const live = await apiRequest<{
        chain_id: number;
        nonce: number;
        gas_limit: number;
        max_fee_per_gas_wei: string;
        max_priority_fee_per_gas_wei: string;
      }>('/api/v1/hyperevm/fee-params');

      const signed = signEVMTransferLocally(
        activeSeed,
        {
          chainId: live.chain_id,
          fromAddress: wallet.public_address,
          toAddress: dest,
          nonce: BigInt(live.nonce),
          maxPriorityFeePerGasWei: BigInt(live.max_priority_fee_per_gas_wei),
          maxFeePerGasWei: BigInt(live.max_fee_per_gas_wei),
          gasLimit: BigInt(live.gas_limit || 21_000),
          valueWei: valWei
        },
        {
          chainId: live.chain_id,
          toAddress: dest,
          valueWei: valWei
        },
        wallet.derivation_path
      );

      const res = await apiRequest<{ tx_hash: string }>('/api/v1/hyperevm/broadcast', {
        method: 'POST',
        body: JSON.stringify({
          raw_tx_hex: signed.rawTxHex,
          to_address: dest,
          amount_wei: valWei.toString()
        })
      });

      const sentDisplay = formatWeiToHype(valWei, 9);
      setCompleted({ txHash: res.tx_hash, amount: sentDisplay });
      setVaultPass('');
      if (markTxNotified(`hype:out:${res.tx_hash}`)) {
        toast({ title: 'HYPE Sent', description: `-${sentDisplay} HYPE` });
      }
      await queryClient.invalidateQueries({ queryKey: ['hyperevm-wallets'] });
      await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      await queryClient.invalidateQueries({ queryKey: ['transactions'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to sign or broadcast HYPE withdrawal.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={handleClose} title={completed ? 'Withdrawal complete' : 'Withdraw HYPE'} maxWidthClass="max-w-lg">
      {completed ? (
        <div className="space-y-5 py-2">
          <div className="flex flex-col items-center text-center gap-2">
            <div className="flex h-12 w-12 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400">
              <Check className="h-6 w-6" />
            </div>
            <div className="text-lg font-semibold">Withdrawal sent</div>
            <p className="text-xs text-[var(--fg-muted)]">Your HyperEVM HYPE transfer has been broadcast.</p>
          </div>
          <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2.5 text-xs tabular-nums">
            <div className="flex justify-between">
              <span className="text-[var(--fg-muted)]">Amount</span>
              <span className="font-semibold">{completed.amount} HYPE</span>
            </div>
            <div className="flex items-center justify-between gap-2 pt-2 border-t border-[var(--border)]">
              <span className="text-[var(--fg-muted)]">Tx Hash</span>
              <div className="flex items-center gap-2">
                <span className="font-mono">{shortenEVMAddress(completed.txHash, 8, 6)}</span>
                <CopyButton value={completed.txHash} label="Copy" />
              </div>
            </div>
          </div>
          <a
            href={hypeTxExplorerUrl(completed.txHash, netCfg.id)}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--surface-muted)] py-2 text-xs font-medium hover:bg-[var(--surface)]"
          >
            View on Purrsec <ExternalLink className="h-3.5 w-3.5" />
          </a>
          <Button type="button" variant="primary" className="w-full" onClick={handleClose}>
            Done
          </Button>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="flex items-center justify-between rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3 text-xs tabular-nums">
            <div>
              <div className="text-[var(--fg-muted)]">Available balance</div>
              <div className="text-sm font-semibold text-[#97FCE4]">
                {formatWeiToHype(availWei, 9)} HYPE
              </div>
              {hypeFiat(availWei) && (
                <div className="text-[11px] text-[var(--fg-muted)]">≈ {hypeFiat(availWei)}</div>
              )}
            </div>
            <Badge tone={netCfg.isTestnet ? 'info' : 'bitcoin'}>ID {netCfg.chainId}</Badge>
          </div>

          {!wallet && (
            <Alert tone="warning">
              No HyperEVM address activated yet. Click Deposit HYPE first.
            </Alert>
          )}
          {errMsg && <Alert tone="danger">{errMsg}</Alert>}

          <div className="space-y-1.5">
            <Label htmlFor="hype-wd-dest">Destination Address (0x...)</Label>
            <Input
              id="hype-wd-dest"
              required
              placeholder="0x..."
              value={destAddress}
              onChange={(e) => setDestAddress(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <Label htmlFor="hype-wd-amt">Amount (HYPE)</Label>
              <button
                type="button"
                disabled={maxSendWei <= BigInt(0)}
                onClick={() => setAmountInput(formatWeiToHype(maxSendWei, 9))}
                className="text-[11px] font-medium text-[#97FCE4] hover:underline disabled:opacity-40 cursor-pointer"
              >
                Use Max
              </button>
            </div>
            <Input
              id="hype-wd-amt"
              inputMode="decimal"
              required
              placeholder="0.1"
              value={amountInput}
              onChange={(e) => setAmountInput(sanitizeDecimalInput(e.target.value, 18))}
            />
            {parsedWei > BigInt(0) && hypeFiat(parsedWei) && (
              <div className="text-[11px] text-[#97FCE4]/90 tabular-nums">≈ {hypeFiat(parsedWei)}</div>
            )}
            <div className="text-[11px] text-[var(--fg-muted)] tabular-nums">
              Estimated max gas fee: {formatWeiToHype(estFeeWei, 9)} HYPE (21,000 gas · EIP-1559)
            </div>
          </div>

          {!seedMatchesActive && (
            <div className="space-y-1.5">
              <Label htmlFor="hype-wd-pass">Vault Password (signs locally)</Label>
              <Input
                id="hype-wd-pass"
                type="password"
                required
                placeholder="Enter local vault password"
                value={vaultPass}
                onChange={(e) => setVaultPass(e.target.value)}
              />
            </div>
          )}

          <Button type="submit" variant="primary" className="w-full" disabled={busy || !wallet}>
            <ArrowUpRight className="h-4 w-4" />
            {busy ? 'Signing EIP-1559 locally & broadcasting...' : 'Sign & Send HYPE'}
          </Button>
        </form>
      )}
    </Modal>
  );
}
