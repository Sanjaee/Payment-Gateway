'use client';

import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, Lock, ShieldCheck, Unlock } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
  Select,
  StatusBadge
} from '@/components/ui/primitives';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import type { WithdrawalRecord } from '@/lib/api/schemas';
import { parseBtcStringToSats, validateBitcoinAddress } from '@/lib/bitcoin/address';
import { signAndFinalizePsbt } from '@/lib/bitcoin/signer';
import { listVaultMetadata } from '@/lib/bitcoin/vault';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';

export default function WithdrawalsPage() {
  const queryClient = useQueryClient();
  const { isUnlocked, seed, unlockWithPassword } = useVaultStore();

  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });
  const { data: fees } = useQuery({
    queryKey: ['fee-estimate'],
    queryFn: () =>
      apiRequest<{ slow_sat_vb: number; normal_sat_vb: number; fast_sat_vb: number }>(
        '/api/v1/withdrawals/fee-estimate'
      )
  });
  const { data: listData } = useQuery({
    queryKey: ['withdrawals'],
    queryFn: () => apiRequest<{ withdrawals: WithdrawalRecord[] }>('/api/v1/withdrawals')
  });

  const [destAddress, setDestAddress] = useState('');
  const [amountBtc, setAmountBtc] = useState('0.01');
  const [feeTier, setFeeTier] = useState<'slow' | 'normal' | 'fast'>('normal');
  const [sendMax, setSendMax] = useState(false);

  const [prepared, setPrepared] = useState<WithdrawalRecord | null>(null);
  const [vaultPass, setVaultPass] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [errMsg, setErrMsg] = useState('');
  const [successMsg, setSuccessMsg] = useState('');
  const [busy, setBusy] = useState(false);

  const activeNetwork = me?.network ?? 'regtest';
  const feeRate =
    feeTier === 'fast'
      ? (fees?.fast_sat_vb ?? 5)
      : feeTier === 'slow'
        ? (fees?.slow_sat_vb ?? 1)
        : (fees?.normal_sat_vb ?? 2);

  const handleCalculateMax = async () => {
    setErrMsg('');
    const addrCheck = validateBitcoinAddress(destAddress, activeNetwork);
    if (!addrCheck.valid) {
      setErrMsg(addrCheck.error ?? 'Enter a valid destination address first.');
      return;
    }
    try {
      const res = await apiRequest<{ max_send_sats: number; fee_sats: number }>(
        '/api/v1/withdrawals/max-spend',
        {
          method: 'POST',
          body: JSON.stringify({
            destination_address: destAddress.trim(),
            fee_rate_sat_vb: feeRate
          })
        }
      );
      setAmountBtc(formatBtcFromSats(res.max_send_sats));
      setSendMax(true);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Unable to compute max spend');
    }
  };

  const handlePreparePSBT = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    setSuccessMsg('');

    const addrCheck = validateBitcoinAddress(destAddress, activeNetwork);
    if (!addrCheck.valid) {
      setErrMsg(addrCheck.error ?? 'Invalid destination Bitcoin address.');
      return;
    }

    const parsedSats = sendMax ? 546n : parseBtcStringToSats(amountBtc);
    if (parsedSats === null || (!sendMax && parsedSats < 546n)) {
      setErrMsg('Amount must be a valid decimal >= 0.00000546 BTC (546 sats).');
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
      setPrepared(res.withdrawal);
      await queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to prepare PSBT');
    } finally {
      setBusy(false);
    }
  };

  const handleSignAndBroadcast = async () => {
    if (!prepared) return;
    setErrMsg('');
    setSuccessMsg('');
    setBusy(true);

    try {
      let activeSeed = seed;
      if (!isUnlocked || !activeSeed) {
        if (!vaultPass) {
          throw new Error('Enter your local wallet vault password to sign locally.');
        }
        const metas = await listVaultMetadata();
        const target = metas[0];
        if (!target) {
          throw new Error('Local encrypted vault not found on this device.');
        }
        await unlockWithPassword(target.walletId, vaultPass, passphrase);
        activeSeed = useVaultStore.getState().seed;
        setVaultPass('');
      }
      if (!activeSeed) {
        throw new Error('Failed to unlock local seed for signing.');
      }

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
          address: prepared.destination_address,
          amountSats: BigInt(prepared.amount_sats)
        },
        expectedChange:
          prepared.change_sats > 0 && prepared.change_address && prepared.change_index !== null && prepared.change_index !== undefined
            ? {
                address: prepared.change_address,
                index: prepared.change_index,
                amountSats: BigInt(prepared.change_sats),
                purpose: 'bip84'
              }
            : null,
        maxFeeSats: BigInt(prepared.fee_sats + 50_000)
      });

      const res = await apiRequest<{ withdrawal: WithdrawalRecord }>(
        `/api/v1/withdrawals/${prepared.public_id}/broadcast`,
        {
          method: 'POST',
          body: JSON.stringify({ signed_tx_hex: signed.signedTxHex })
        }
      );

      setPrepared(null);
      setSuccessMsg(`Withdrawal broadcast! TxID: ${res.withdrawal.txid}`);
      await queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
      await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      await queryClient.invalidateQueries({ queryKey: ['transactions'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Local signing or broadcast failed');
    } finally {
      setBusy(false);
    }
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Non-Custodial Withdrawals</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Backend constructs an unsigned BIP174 PSBT; your browser verifies outputs, signs locally, and broadcasts to Bitcoin Core.
          </p>
        </div>

        {errMsg && <Alert tone="danger">{errMsg}</Alert>}
        {successMsg && <Alert tone="success">{successMsg}</Alert>}

        <div className="grid lg:grid-cols-2 gap-6">
          <Card>
            <CardHeader>
              <CardTitle>1. Build Withdrawal PSBT</CardTitle>
              <CardDescription>
                Supports any valid {activeNetwork.toUpperCase()} Bitcoin address (P2WPKH, P2TR, P2SH, P2PKH).
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form onSubmit={handlePreparePSBT} className="space-y-4">
                <div>
                  <Label htmlFor="wd-dest">Destination Bitcoin Address</Label>
                  <Input
                    id="wd-dest"
                    value={destAddress}
                    onChange={(e) => setDestAddress(e.target.value)}
                    placeholder={activeNetwork === 'mainnet' ? 'bc1q...' : 'bcrt1q...'}
                    required
                  />
                </div>

                <div className="grid sm:grid-cols-2 gap-3">
                  <div>
                    <div className="flex items-center justify-between mb-1.5">
                      <Label className="mb-0" htmlFor="wd-amt">Amount (BTC)</Label>
                      <button
                        type="button"
                        onClick={handleCalculateMax}
                        className="text-[11px] text-[#F7931A] hover:underline cursor-pointer"
                      >
                        Use Max Spendable
                      </button>
                    </div>
                    <Input
                      id="wd-amt"
                      value={amountBtc}
                      onChange={(e) => {
                        setSendMax(false);
                        setAmountBtc(e.target.value);
                      }}
                      required
                    />
                  </div>
                  <div>
                    <Label>Fee Priority</Label>
                    <Select
                      value={feeTier}
                      onChange={(e) => setFeeTier(e.target.value as 'slow' | 'normal' | 'fast')}
                    >
                      <option value="slow">Slow ({fees?.slow_sat_vb ?? 1} sat/vB)</option>
                      <option value="normal">Normal ({fees?.normal_sat_vb ?? 2} sat/vB)</option>
                      <option value="fast">Fast ({fees?.fast_sat_vb ?? 5} sat/vB)</option>
                    </Select>
                  </div>
                </div>

                <Button type="submit" className="w-full" disabled={busy}>
                  <ArrowUpRight className="h-4 w-4" /> Prepare Unsigned PSBT
                </Button>
              </form>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>2. Preview, Local Sign & Broadcast</CardTitle>
              <CardDescription>
                Review exact destination, fee, and change address before authorizing with your local vault.
              </CardDescription>
            </CardHeader>
            <CardContent>
              {!prepared ? (
                <div className="py-12 text-center text-xs text-[var(--fg-muted)]">
                  Prepare a withdrawal or select a pending_signature request below to review & sign.
                </div>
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
                      <span className="font-semibold tracking-tight tabular-nums">
                        {formatBtcFromSats(prepared.amount_sats)} BTC ({formatSats(prepared.amount_sats)} sats)
                      </span>
                    </div>
                    <div className="flex justify-between">
                      <span className="text-[var(--fg-muted)]">Network Fee ({prepared.fee_rate_sat_vb} sat/vB)</span>
                      <span className="font-medium tabular-nums">{formatSats(prepared.fee_sats)} sats</span>
                    </div>
                    <div className="flex justify-between border-t border-[var(--border)] pt-2">
                      <span className="text-[var(--fg-muted)]">Total Spend (Send + Fee)</span>
                      <span className="font-semibold tracking-tight tabular-nums text-[#F7931A]">
                        {formatBtcFromSats(prepared.amount_sats + prepared.fee_sats)} BTC
                      </span>
                    </div>
                    {prepared.change_sats > 0 && (
                      <div className="flex justify-between text-[var(--fg-muted)]">
                        <span>Verified Local Change</span>
                        <span className="font-medium tabular-nums">{formatSats(prepared.change_sats)} sats</span>
                      </div>
                    )}
                  </div>

                  {!isUnlocked ? (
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
                      onClick={() => setPrepared(null)}
                    >
                      Dismiss
                    </Button>
                  </div>
                </div>
              )}
            </CardContent>
          </Card>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>Withdrawal History</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                    <th className="py-2.5 pr-4">ID</th>
                    <th className="py-2.5 pr-4">Destination</th>
                    <th className="py-2.5 pr-4">Amount</th>
                    <th className="py-2.5 pr-4">Fee</th>
                    <th className="py-2.5 pr-4">TxID</th>
                    <th className="py-2.5 pr-4">Status</th>
                    <th className="py-2.5">Action / Created</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {(listData?.withdrawals ?? []).map((wd) => (
                    <tr key={wd.id}>
                      <td className="py-2.5 pr-4 font-mono">{wd.public_id}</td>
                      <td className="py-2.5 pr-4 font-mono">{shortHash(wd.destination_address, 10, 8)}</td>
                      <td className="py-2.5 pr-4 font-medium tabular-nums">
                        {formatBtcFromSats(wd.amount_sats)} BTC
                      </td>
                      <td className="py-2.5 pr-4 font-medium tabular-nums">{formatSats(wd.fee_sats)} sats</td>
                      <td className="py-2.5 pr-4 font-mono">{wd.txid ? shortHash(wd.txid) : '—'}</td>
                      <td className="py-2.5 pr-4">
                        <StatusBadge status={wd.status} />
                      </td>
                      <td className="py-2.5">
                        {wd.status === 'pending_signature' ? (
                          <Button type="button" size="sm" variant="outline" onClick={() => setPrepared(wd)}>
                            Sign & Broadcast
                          </Button>
                        ) : (
                          <span className="text-[var(--fg-muted)]">{formatDateTime(wd.created_at)}</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {(listData?.withdrawals ?? []).length === 0 && (
                <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                  No withdrawals initiated yet.
                </div>
              )}
            </div>
          </CardContent>
        </Card>
      </div>
    </DashboardShell>
  );
}
