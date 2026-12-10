'use client';

import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Lock, Plus, ShieldCheck, Unlock } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CopyButton,
  Input,
  Label,
  QrCodeBox
} from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';
import type { WalletBalances, WalletSummary } from '@/lib/api/schemas';
import { buildPhantomCompatibilityReport, type PhantomCompatibilityReport } from '@/lib/bitcoin/phantom';
import { validateWalletMnemonic } from '@/lib/bitcoin/mnemonic';
import { unlockVault, listVaultMetadata } from '@/lib/bitcoin/vault';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { formatBtcFromSats, formatSats } from '@/lib/utils';

interface WalletMeResp {
  wallet: WalletSummary;
  balances: WalletBalances;
}

export default function WalletPage() {
  const queryClient = useQueryClient();
  const { isUnlocked, lockVault, unlockWithPassword } = useVaultStore();
  const [vaultPass, setVaultPass] = useState('');
  const [unlockErr, setUnlockErr] = useState('');
  const [deriving, setDeriving] = useState(false);

  const [verifyPhrase, setVerifyPhrase] = useState('');
  const [verifyPassphrase, setVerifyPassphrase] = useState('');
  const [phantomReport, setPhantomReport] = useState<PhantomCompatibilityReport | null>(null);
  const [phantomErr, setPhantomErr] = useState('');

  const { data } = useQuery({
    queryKey: ['wallet-me'],
    queryFn: () => apiRequest<WalletMeResp>('/api/v1/wallets/me')
  });

  const { data: addrList } = useQuery({
    queryKey: ['wallet-addresses'],
    queryFn: () =>
      apiRequest<{
        addresses: Array<{
          id: string;
          purpose: string;
          chain: string;
          derivation_index: number;
          derivation_path: string;
          address: string;
          address_role: string;
          is_used: boolean;
        }>;
      }>('/api/v1/wallets/addresses')
  });

  const segwitAcct = data?.wallet.accounts.find((a) => a.purpose === 'bip84');
  const taprootAcct = data?.wallet.accounts.find((a) => a.purpose === 'bip86');

  const handleUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    setUnlockErr('');
    try {
      const metas = await listVaultMetadata();
      const target = metas[0];
      if (!target) {
        throw new Error('No local encrypted vault found on this browser.');
      }
      await unlockWithPassword(target.walletId, vaultPass);
      setVaultPass('');
    } catch (err) {
      setUnlockErr(err instanceof Error ? err.message : 'Unlock failed');
    }
  };

  const handleNextAddress = async (purpose: 'bip84' | 'bip86') => {
    setDeriving(true);
    try {
      await apiRequest('/api/v1/wallets/addresses/next', {
        method: 'POST',
        body: JSON.stringify({ purpose })
      });
      await queryClient.invalidateQueries({ queryKey: ['wallet-addresses'] });
    } finally {
      setDeriving(false);
    }
  };

  const handleRunPhantomCheck = async (e: React.FormEvent) => {
    e.preventDefault();
    setPhantomErr('');
    const check = validateWalletMnemonic(verifyPhrase);
    if (!check.valid) {
      setPhantomErr(check.error ?? 'Invalid BIP39 mnemonic');
      return;
    }
    try {
      const report = await buildPhantomCompatibilityReport(
        check.normalized,
        data?.wallet.network ?? 'regtest',
        verifyPassphrase
      );
      setPhantomReport(report);
    } catch (err) {
      setPhantomErr(err instanceof Error ? err.message : 'Derivation failed');
    }
  };

  const handleVerifyFromLocalVault = async () => {
    setPhantomErr('');
    try {
      const metas = await listVaultMetadata();
      const target = metas[0];
      if (!target) throw new Error('No local vault stored.');
      if (!vaultPass) throw new Error('Enter your local vault password above to test local derivation.');
      const mnemonic = await unlockVault(target.walletId, vaultPass);
      const report = await buildPhantomCompatibilityReport(
        mnemonic,
        data?.wallet.network ?? 'regtest',
        verifyPassphrase
      );
      setPhantomReport(report);
    } catch (err) {
      setPhantomErr(err instanceof Error ? err.message : 'Verification failed');
    }
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Non-Custodial Bitcoin Wallet</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Phantom-compatible Native SegWit (BIP84) & Taproot (BIP86) accounts • Fingerprint{' '}
              <span className="font-mono">{data?.wallet.master_fingerprint}</span>
            </p>
          </div>
          {data && (
            <Badge tone="bitcoin">
              {formatBtcFromSats(data.balances.total_sats)} BTC ({formatSats(data.balances.total_sats)} sats)
            </Badge>
          )}
        </div>

        <Alert tone="warning" title="Recovery Backup Reminder">
          Your BIP39 recovery phrase is stored only in encrypted local browser storage (AES-256-GCM). Keep your offline paper/steel backup safe—losing it means permanent loss of funds.
        </Alert>

        <div className="grid lg:grid-cols-2 gap-6">
          {segwitAcct && (
            <Card>
              <CardHeader>
                <div className="flex items-center justify-between">
                  <CardTitle>Native SegWit (BIP84)</CardTitle>
                  <Badge tone="info">{segwitAcct.derivation_path}</Badge>
                </div>
                <CardDescription>Primary Phantom-compatible Native SegWit account</CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                <div className="flex flex-col sm:flex-row items-center gap-4">
                  <QrCodeBox value={segwitAcct.primary_address} size={140} />
                  <div className="flex-1 min-w-0 space-y-2 w-full">
                    <div className="text-xs text-[var(--fg-muted)]">Primary Address</div>
                    <div className="font-mono text-xs break-all rounded-lg border border-[var(--border)] bg-[var(--bg)] p-2.5">
                      {segwitAcct.primary_address}
                    </div>
                    <div className="flex flex-wrap gap-2">
                      <CopyButton value={segwitAcct.primary_address} label="Copy Address" />
                      <Button
                        type="button"
                        size="sm"
                        variant="secondary"
                        disabled={deriving}
                        onClick={() => handleNextAddress('bip84')}
                      >
                        <Plus className="h-3.5 w-3.5" /> Derive Next
                      </Button>
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          )}

          {taprootAcct && (
            <Card>
              <CardHeader>
                <div className="flex items-center justify-between">
                  <CardTitle>Taproot (BIP86)</CardTitle>
                  <Badge tone="info">{taprootAcct.derivation_path}</Badge>
                </div>
                <CardDescription>Phantom-compatible Taproot (bc1p / bcrt1p) account</CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                <div className="flex flex-col sm:flex-row items-center gap-4">
                  <QrCodeBox value={taprootAcct.primary_address} size={140} />
                  <div className="flex-1 min-w-0 space-y-2 w-full">
                    <div className="text-xs text-[var(--fg-muted)]">Primary Taproot Address</div>
                    <div className="font-mono text-xs break-all rounded-lg border border-[var(--border)] bg-[var(--bg)] p-2.5">
                      {taprootAcct.primary_address}
                    </div>
                    <div className="flex flex-wrap gap-2">
                      <CopyButton value={taprootAcct.primary_address} label="Copy Address" />
                      <Button
                        type="button"
                        size="sm"
                        variant="secondary"
                        disabled={deriving}
                        onClick={() => handleNextAddress('bip86')}
                      >
                        <Plus className="h-3.5 w-3.5" /> Derive Next
                      </Button>
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          )}
        </div>

        <div className="grid lg:grid-cols-2 gap-6">
          <Card>
            <CardHeader>
              <CardTitle>Local Signing Vault Control</CardTitle>
              <CardDescription>
                Unlock your local encrypted vault in memory to sign PSBT withdrawals.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              {unlockErr && <Alert tone="danger">{unlockErr}</Alert>}
              {isUnlocked ? (
                <div className="flex items-center justify-between rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-4">
                  <div className="flex items-center gap-2 text-sm text-emerald-300">
                    <Unlock className="h-4 w-4" /> Vault unlocked in memory for signing
                  </div>
                  <Button type="button" size="sm" variant="outline" onClick={lockVault}>
                    <Lock className="h-3.5 w-3.5" /> Lock Now
                  </Button>
                </div>
              ) : (
                <form onSubmit={handleUnlock} className="flex gap-2">
                  <Input
                    type="password"
                    placeholder="Enter vault password..."
                    value={vaultPass}
                    onChange={(e) => setVaultPass(e.target.value)}
                    required
                  />
                  <Button type="submit">Unlock</Button>
                </form>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <ShieldCheck className="h-4 w-4 text-[#F7931A]" />
                Phantom Restoration Compatibility Test
              </CardTitle>
              <CardDescription>
                Verify locally in-browser that your phrase produces Phantom&apos;s exact m/84&apos;/0&apos;/0&apos;/0/0 & m/86&apos;/0&apos;/0&apos;/0/0 addresses. Never sent to backend.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              {phantomErr && <Alert tone="danger">{phantomErr}</Alert>}
              <form onSubmit={handleRunPhantomCheck} className="space-y-2.5">
                <div>
                  <Label>Test BIP39 Recovery Phrase (Local Only)</Label>
                  <Input
                    type="password"
                    placeholder="12 or 24 words (processed strictly in browser memory)"
                    value={verifyPhrase}
                    onChange={(e) => setVerifyPhrase(e.target.value)}
                  />
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button type="submit" size="sm">Verify Entered Phrase</Button>
                  <Button type="button" size="sm" variant="secondary" onClick={handleVerifyFromLocalVault}>
                    Verify Local Vault (needs password above)
                  </Button>
                </div>
              </form>
              {phantomReport && (
                <div className="rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3 text-xs font-mono space-y-1.5">
                  <div>FP: {phantomReport.fingerprint}</div>
                  <div className="break-all">Mainnet BIP84: {phantomReport.mainnetNativeSegwit.address}</div>
                  <div className="break-all">Mainnet BIP86: {phantomReport.mainnetTaproot.address}</div>
                </div>
              )}
            </CardContent>
          </Card>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>Derived Address Ledger</CardTitle>
            <CardDescription>
              Unique addresses derived from your public xpubs (external receive, invoice, and change chains)
            </CardDescription>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                    <th className="py-2 pr-4">Path</th>
                    <th className="py-2 pr-4">Type</th>
                    <th className="py-2 pr-4">Role</th>
                    <th className="py-2 pr-4">Address</th>
                    <th className="py-2">Used</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {(addrList?.addresses ?? []).slice(0, 25).map((a) => (
                    <tr key={a.id}>
                      <td className="py-2 pr-4 font-mono">{a.derivation_path}</td>
                      <td className="py-2 pr-4 uppercase">{a.purpose}</td>
                      <td className="py-2 pr-4">{a.address_role}</td>
                      <td className="py-2 pr-4 font-mono break-all">{a.address}</td>
                      <td className="py-2">{a.is_used ? 'Yes' : 'No'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </CardContent>
        </Card>
      </div>
    </DashboardShell>
  );
}
