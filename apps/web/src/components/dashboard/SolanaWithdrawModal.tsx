'use client';

import React, { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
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
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { isValidSolanaAddress, shortenSolanaAddress } from '@/lib/solana/address';
import { getSolanaNetworkConfig, solanaTxExplorerUrl } from '@/lib/solana/networks';
import { signSOLTransferLocally } from '@/lib/solana/signer';
import { decimalToBaseUnits, formatSOL } from '@/lib/solana/token';
import { markTxNotified, toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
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
  const netCfg = getSolanaNetworkConfig(network);

  const [destAddress, setDestAddress] = useState('');
  const [amountSol, setAmountSol] = useState('');
  const [vaultPass, setVaultPass] = useState('');
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [completed, setCompleted] = useState<{ signature: string; amount: string } | null>(null);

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
  const maxSendLamports = availLamports > ESTIMATED_FEE_LAMPORTS ? availLamports - ESTIMATED_FEE_LAMPORTS : BigInt(0);

  let parsedLamports = BigInt(0);
  try {
    if (amountSol.trim()) {
      parsedLamports = decimalToBaseUnits(amountSol, 9);
    }
  } catch {
    parsedLamports = BigInt(0);
  }
  const remainingAfter =
    parsedLamports > BigInt(0) && availLamports >= parsedLamports + ESTIMATED_FEE_LAMPORTS
      ? availLamports - parsedLamports - ESTIMATED_FEE_LAMPORTS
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
    if (lamports + ESTIMATED_FEE_LAMPORTS > availLamports) {
      setErrMsg('Insufficient SOL balance to cover amount and network fee.');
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
      }>('/api/v1/solana/blockhash');

      const feeLamports = BigInt(bh.estimated_fee_lamports || 5000);
      const signed = signSOLTransferLocally(
        activeSeed,
        {
          network: netCfg.id,
          fromAddress: wallet.public_address,
          toAddress: dest,
          lamports,
          recentBlockhash: bh.blockhash,
          estimatedFeeLamports: feeLamports
        },
        {
          toAddress: dest,
          lamports,
          network: netCfg.id
        },
        wallet.derivation_path
      );

      const res = await apiRequest<{ signature: string; network: string }>('/api/v1/solana/broadcast', {
        method: 'POST',
        body: JSON.stringify({
          tx_base64: signed.txBase64,
          to_address: dest,
          lamports: Number(lamports)
        })
      });

      const sentDisplay = formatSOL(lamports);
      setCompleted({ signature: res.signature, amount: sentDisplay });
      setVaultPass('');
      setPassphrase('');
      markTxNotified(`sol:out:${res.signature}`);
      markTxNotified('sol:out:recent', 15_000);
      toast({
        title: 'SOL Sent',
        description: `-${sentDisplay} SOL`
      });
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
              <span className="font-semibold">{completed.amount} SOL</span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-[var(--fg-muted)]">Network fee</span>
              <span>0.000005 SOL</span>
            </div>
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
              <div className="text-[var(--fg-muted)]">Available balance</div>
              <div className="text-sm font-semibold text-emerald-400">
                {remainingAfter !== null ? `${formatSOL(remainingAfter)} SOL` : `${formatSOL(availLamports)} SOL`}
              </div>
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
              required
              placeholder="0.01"
              value={amountSol}
              onChange={(e) => setAmountSol(e.target.value)}
            />
            <div className="text-[11px] text-[var(--fg-muted)] tabular-nums">
              Estimated network fee: 0.000005 SOL (5,000 lamports)
            </div>
          </div>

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
