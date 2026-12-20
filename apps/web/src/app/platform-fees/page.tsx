'use client';

import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Download, ExternalLink, RefreshCw, ShieldAlert } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import { ChainIcon } from '@/components/ui/ChainIcon';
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
  StatusBadge
} from '@/components/ui/primitives';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import { getExplorerTxUrl } from '@/lib/bitcoin/networks';
import { formatSOL } from '@/lib/solana/token';
import { cn, formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';

interface PlatformFeeResp {
  chain: 'bitcoin';
  config: {
    network: 'regtest' | 'signet' | 'mainnet';
    fee_bps: number;
    min_sats: number;
    enabled: boolean;
    treasury_xpub_configured: boolean;
    treasury_xpub_preview: string;
    derivation_path_template: string;
  };
  summary: {
    confirmed_sats: number;
    broadcast_sats: number;
    pending_sats: number;
    total_collected_sats: number;
    confirmed_count: number;
    broadcast_count: number;
    pending_count: number;
    total_records: number;
    next_derivation_index: number;
  };
  records: Array<{
    id: string;
    network: string;
    withdrawal_id: string;
    withdrawal_public_id: string;
    merchant_id: string;
    merchant_name: string;
    merchant_email: string;
    fee_bps: number;
    withdrawal_amount_sats: number;
    fee_sats: number;
    treasury_address: string;
    derivation_index: number;
    txid: string;
    status: string;
    confirmations: number;
    created_at: string;
    broadcast_at?: string | null;
    confirmed_at?: string | null;
  }>;
}

interface SolanaPlatformFeeResp {
  chain: 'solana';
  config: {
    network: 'mainnet-beta' | 'devnet';
    fee_bps: number;
    min_lamports: number;
    min_withdrawal_lamports: number;
    enabled: boolean;
    treasury_address_configured: boolean;
    treasury_address: string;
    treasury_address_preview: string;
  };
  summary: {
    confirmed_lamports: number;
    broadcast_lamports: number;
    total_collected_lamports: number;
    confirmed_count: number;
    broadcast_count: number;
    failed_count: number;
    total_records: number;
  };
  records: Array<{
    id: string;
    network: string;
    withdrawal_public_id: string;
    merchant_id: string;
    merchant_name: string;
    merchant_email: string;
    fee_bps: number;
    withdrawal_amount_lamports: number;
    fee_lamports: number;
    treasury_address: string;
    tx_id: string;
    status: string;
    slot: number;
    created_at: string;
    broadcast_at?: string | null;
    confirmed_at?: string | null;
  }>;
}

function solscanTxUrl(network: string, sig: string): string {
  return `https://solscan.io/tx/${encodeURIComponent(sig)}${network === 'devnet' ? '?cluster=devnet' : ''}`;
}

function solscanAddrUrl(network: string, addr: string): string {
  return `https://solscan.io/account/${encodeURIComponent(addr)}${network === 'devnet' ? '?cluster=devnet' : ''}`;
}

export default function PlatformFeesPage() {
  const [chain, setChain] = useState<'btc' | 'sol'>('btc');
  const [statusFilter, setStatusFilter] = useState('');
  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });

  const btcQuery = useQuery({
    queryKey: ['admin-platform-fees', 'btc', statusFilter],
    queryFn: () =>
      apiRequest<PlatformFeeResp>(
        `/api/v1/admin/platform-fees?chain=bitcoin${statusFilter ? `&status=${encodeURIComponent(statusFilter)}` : ''}`
      ),
    enabled: Boolean(me?.is_admin) && chain === 'btc',
    retry: false
  });

  const solQuery = useQuery({
    queryKey: ['admin-platform-fees', 'sol', statusFilter],
    queryFn: () =>
      apiRequest<SolanaPlatformFeeResp>(
        `/api/v1/admin/platform-fees?chain=solana${statusFilter ? `&status=${encodeURIComponent(statusFilter)}` : ''}`
      ),
    enabled: Boolean(me?.is_admin) && chain === 'sol',
    retry: false
  });

  const handleChainSwitch = (next: 'btc' | 'sol') => {
    setChain(next);
    setStatusFilter('');
  };

  if (me && !me.is_admin) {
    return (
      <DashboardShell>
        <Alert tone="danger" title="Admin Access Required">
          <div className="flex items-center gap-2">
            <ShieldAlert className="h-4 w-4 shrink-0" />
            <span>
              Your account ({me.user.email}) is not listed in <code className="font-mono">ADMIN_EMAILS</code>.
            </span>
          </div>
        </Alert>
      </DashboardShell>
    );
  }

  const activeNet = btcQuery.data?.config.network ?? me?.network ?? 'regtest';
  const solNet = solQuery.data?.config.network ?? (me?.network === 'mainnet' ? 'mainnet-beta' : 'devnet');
  const isError = chain === 'btc' ? btcQuery.isError : solQuery.isError;
  const isLoading = chain === 'btc' ? btcQuery.isLoading || !btcQuery.data : solQuery.isLoading || !solQuery.data;

  const csvHref =
    chain === 'sol'
      ? `/api/v1/admin/platform-fees?chain=solana&format=csv${statusFilter ? `&status=${encodeURIComponent(statusFilter)}` : ''}`
      : `/api/v1/admin/platform-fees?chain=bitcoin&format=csv${statusFilter ? `&status=${encodeURIComponent(statusFilter)}` : ''}`;

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Platform Fee Monitoring</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              {chain === 'btc'
                ? 'Non-custodial operator revenue from Bitcoin withdrawal PSBT fee outputs directed to your watch-only treasury xpub.'
                : 'Non-custodial operator revenue from Solana withdrawal fee instructions directed to your dedicated Solana treasury address.'}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--surface)] p-0.5 text-xs">
              <button
                type="button"
                onClick={() => handleChainSwitch('btc')}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium transition-colors cursor-pointer',
                  chain === 'btc' ? 'bg-[#F7931A]/15 text-[#F7931A]' : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                )}
              >
                <ChainIcon chain="bitcoin" size="sm" /> BTC
              </button>
              <button
                type="button"
                onClick={() => handleChainSwitch('sol')}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium transition-colors cursor-pointer',
                  chain === 'sol' ? 'bg-violet-500/15 text-violet-300' : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                )}
              >
                <ChainIcon chain="solana" size="sm" /> SOL
              </button>
            </div>
            <div className="w-44">
              <Select
                value={statusFilter || 'all'}
                onValueChange={(v) => setStatusFilter(v === 'all' ? '' : v)}
              >
                <SelectTrigger className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]">
                  <SelectValue placeholder="All Statuses" />
                </SelectTrigger>
                <SelectContent position="popper">
                  <SelectItem value="all">All Statuses</SelectItem>
                  <SelectItem value="confirmed">Confirmed</SelectItem>
                  {chain === 'sol' && <SelectItem value="finalized">Finalized</SelectItem>}
                  <SelectItem value="broadcast">Broadcast</SelectItem>
                  {chain === 'btc' && (
                    <>
                      <SelectItem value="confirming">Confirming</SelectItem>
                      <SelectItem value="pending_signature">Pending Signature</SelectItem>
                      <SelectItem value="cancelled">Cancelled</SelectItem>
                    </>
                  )}
                  {chain === 'sol' && <SelectItem value="failed">Failed</SelectItem>}
                </SelectContent>
              </Select>
            </div>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => (chain === 'btc' ? btcQuery.refetch() : solQuery.refetch())}
            >
              <RefreshCw className="h-3.5 w-3.5" /> Refresh
            </Button>
            <a href={csvHref}>
              <Button type="button" variant="outline" size="sm">
                <Download className="h-3.5 w-3.5" /> Export CSV
              </Button>
            </a>
          </div>
        </div>

        {isError && (
          <Alert tone="danger">
            Failed to load platform fee monitoring data. Ensure your email is configured in ADMIN_EMAILS.
          </Alert>
        )}

        {isLoading ? (
          <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
            {[1, 2, 3, 4].map((i) => (
              <Card key={i} className="h-28 animate-pulse">
                <div />
              </Card>
            ))}
          </div>
        ) : chain === 'btc' && btcQuery.data ? (
          <>
            <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Confirmed Fees</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-emerald-400">
                    {formatBtcFromSats(btcQuery.data.summary.confirmed_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(btcQuery.data.summary.confirmed_sats)} sats ({btcQuery.data.summary.confirmed_count} withdrawals)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Broadcast / Mempool</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-amber-400">
                    {formatBtcFromSats(btcQuery.data.summary.broadcast_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(btcQuery.data.summary.broadcast_sats)} sats ({btcQuery.data.summary.broadcast_count} confirming)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Pending Merchant Signature</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums">
                    {formatBtcFromSats(btcQuery.data.summary.pending_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(btcQuery.data.summary.pending_sats)} sats ({btcQuery.data.summary.pending_count} unsigned PSBTs)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Active Fee Rate</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-[#F7931A]">
                    {(btcQuery.data.config.fee_bps / 100).toFixed(2)}%
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  Min dust floor: {formatSats(btcQuery.data.config.min_sats)} sats • Next HD #{btcQuery.data.summary.next_derivation_index}
                </CardContent>
              </Card>
            </div>

            <Card>
              <CardHeader>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <CardTitle>Watch-Only Treasury &amp; Non-Custodial Withdraw Guide</CardTitle>
                    <CardDescription>
                      Private keys for platform fees never touch the server. Spend or consolidate UTXOs directly from your offline/hardware wallet.
                    </CardDescription>
                  </div>
                  <Badge tone={btcQuery.data.config.enabled ? 'success' : 'warning'}>
                    {btcQuery.data.config.enabled ? 'FEE ACTIVE' : 'FEE DISABLED'}
                  </Badge>
                </div>
              </CardHeader>
              <CardContent className="grid lg:grid-cols-2 gap-4 text-xs">
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2">
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">Treasury Xpub (Watch-Only)</span>
                    <span className="font-mono">{btcQuery.data.config.treasury_xpub_preview || 'Not configured'}</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">BIP84 Derivation Path</span>
                    <span className="font-mono">{btcQuery.data.config.derivation_path_template}</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">Next Unused Index</span>
                    <span className="font-semibold tabular-nums">#{btcQuery.data.summary.next_derivation_index}</span>
                  </div>
                </div>
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5 text-[var(--fg-muted)]">
                  <div className="font-semibold text-[var(--fg)]">Cara Withdraw Semua Fee yang Masuk:</div>
                  <div>1. Buka Sparrow Wallet, Electrum, atau Hardware Wallet (Coldcard/Ledger/Trezor) dengan seed 12/24 kata Treasury kamu.</div>
                  <div>2. Pastikan script type BIP84 Native SegWit (<code className="font-mono">{btcQuery.data.config.derivation_path_template}</code>).</div>
                  <div>3. Semua UTXO fee dari seluruh merchant otomatis tampil dan dapat langsung dikirim/dikonsolidasi ke exchange atau cold storage.</div>
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Platform Fee Ledger (Bitcoin)</CardTitle>
              </CardHeader>
              <CardContent>
                <div className="overflow-x-auto">
                  <table className="w-full text-xs">
                    <thead>
                      <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                        <th className="py-2.5 pr-4">Withdrawal</th>
                        <th className="py-2.5 pr-4">Merchant</th>
                        <th className="py-2.5 pr-4">Withdrawal Amt</th>
                        <th className="py-2.5 pr-4">Platform Fee</th>
                        <th className="py-2.5 pr-4">Treasury Address</th>
                        <th className="py-2.5 pr-4">TxID</th>
                        <th className="py-2.5 pr-4">Confs</th>
                        <th className="py-2.5 pr-4">Status</th>
                        <th className="py-2.5">Created</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border)]">
                      {btcQuery.data.records.map((rec) => {
                        const expUrl = rec.txid ? getExplorerTxUrl(activeNet, rec.txid) : null;
                        return (
                          <tr key={rec.id} className="hover:bg-[var(--surface-muted)]/40">
                            <td className="py-2.5 pr-4 font-mono">{rec.withdrawal_public_id}</td>
                            <td className="py-2.5 pr-4">
                              <div className="font-medium">{rec.merchant_name || '—'}</div>
                              <div className="text-[11px] text-[var(--fg-muted)]">{rec.merchant_email}</div>
                            </td>
                            <td className="py-2.5 pr-4 font-medium tabular-nums">
                              {formatBtcFromSats(rec.withdrawal_amount_sats)} BTC
                            </td>
                            <td className="py-2.5 pr-4 font-semibold tracking-tight tabular-nums text-emerald-400">
                              +{formatBtcFromSats(rec.fee_sats)} BTC ({formatSats(rec.fee_sats)} sats)
                            </td>
                            <td className="py-2.5 pr-4 font-mono">
                              <div className="flex items-center gap-1.5">
                                <span>{shortHash(rec.treasury_address, 10, 8)}</span>
                                <span className="text-[10px] text-[var(--fg-muted)]">#{rec.derivation_index}</span>
                                <CopyButton value={rec.treasury_address} label="Copy" />
                              </div>
                            </td>
                            <td className="py-2.5 pr-4 font-mono">
                              {rec.txid ? (
                                <span className="inline-flex items-center gap-1">
                                  {shortHash(rec.txid)}
                                  {expUrl && (
                                    <a href={expUrl} target="_blank" rel="noreferrer" className="text-[#F7931A]">
                                      <ExternalLink className="h-3 w-3" />
                                    </a>
                                  )}
                                </span>
                              ) : (
                                '—'
                              )}
                            </td>
                            <td className="py-2.5 pr-4 tabular-nums">{rec.confirmations}</td>
                            <td className="py-2.5 pr-4">
                              <StatusBadge status={rec.status} />
                            </td>
                            <td className="py-2.5 text-[var(--fg-muted)]">{formatDateTime(rec.created_at)}</td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                  {btcQuery.data.records.length === 0 && (
                    <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                      No Bitcoin platform fee records found yet.
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>
          </>
        ) : solQuery.data ? (
          <>
            <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Confirmed / Finalized Fees</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-emerald-400">
                    {formatSOL(BigInt(solQuery.data.summary.confirmed_lamports))} SOL
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {solQuery.data.summary.confirmed_lamports.toLocaleString()} lamports ({solQuery.data.summary.confirmed_count} withdrawals)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Broadcast / Confirming</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-amber-400">
                    {formatSOL(BigInt(solQuery.data.summary.broadcast_lamports))} SOL
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {solQuery.data.summary.broadcast_lamports.toLocaleString()} lamports ({solQuery.data.summary.broadcast_count} pending)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Total Collected (SOL)</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums">
                    {formatSOL(BigInt(solQuery.data.summary.total_collected_lamports))} SOL
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {solQuery.data.summary.total_records} total records ({solQuery.data.summary.failed_count} failed)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Active Fee Rate (SOL)</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-violet-400">
                    {(solQuery.data.config.fee_bps / 100).toFixed(2)}%
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  Min fee: {solQuery.data.config.min_lamports.toLocaleString()} lamports • Min withdraw:{' '}
                  {formatSOL(BigInt(solQuery.data.config.min_withdrawal_lamports))} SOL
                </CardContent>
              </Card>
            </div>

            <Card>
              <CardHeader>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <CardTitle>Dedicated Solana Treasury (Watch-Only)</CardTitle>
                    <CardDescription>
                      Terpisah penuh dari <code className="font-mono">PLATFORM_TREASURY_XPUB</code> BTC. Private key treasury Solana tidak pernah menyentuh server.
                    </CardDescription>
                  </div>
                  <Badge tone={solQuery.data.config.enabled ? 'success' : 'warning'}>
                    {solQuery.data.config.enabled ? 'SOL FEE ACTIVE' : 'SOL FEE DISABLED'}
                  </Badge>
                </div>
              </CardHeader>
              <CardContent className="grid lg:grid-cols-2 gap-4 text-xs">
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2.5">
                  <div className="text-[var(--fg-muted)]">SOL_PLATFORM_TREASURY_ADDRESS</div>
                  {solQuery.data.config.treasury_address ? (
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono break-all text-[var(--fg)]">
                        {solQuery.data.config.treasury_address}
                      </span>
                      <CopyButton value={solQuery.data.config.treasury_address} label="Copy" />
                      <a
                        href={solscanAddrUrl(solNet, solQuery.data.config.treasury_address)}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 text-violet-400 hover:underline"
                      >
                        Solscan <ExternalLink className="h-3 w-3" />
                      </a>
                    </div>
                  ) : (
                    <div className="text-amber-400">Not configured</div>
                  )}
                  <div className="flex justify-between pt-2 border-t border-[var(--border)]">
                    <span className="text-[var(--fg-muted)]">Cluster</span>
                    <span className="font-mono">{solNet}</span>
                  </div>
                </div>
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5 text-[var(--fg-muted)]">
                  <div className="font-semibold text-[var(--fg)]">Cara Kerja &amp; Withdraw Fee Solana:</div>
                  <div>1. Setiap withdraw SOL dari merchant otomatis memecah 1 transaksi menjadi 2 instruksi atomik (<code className="font-mono">SystemProgram.transfer</code>): penerima + treasury.</div>
                  <div>2. Backend memverifikasi raw bytes transaksi sebelum broadcast sehingga fee tidak bisa dilewati.</div>
                  <div>3. Saldo fee langsung masuk on-chain ke wallet Solana treasury kamu dan bisa langsung di-withdraw kapan saja dari wallet pribadi kamu.</div>
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Platform Fee Ledger (Solana)</CardTitle>
              </CardHeader>
              <CardContent>
                <div className="overflow-x-auto">
                  <table className="w-full text-xs">
                    <thead>
                      <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                        <th className="py-2.5 pr-4">Withdrawal</th>
                        <th className="py-2.5 pr-4">Merchant</th>
                        <th className="py-2.5 pr-4">Withdrawal Amt</th>
                        <th className="py-2.5 pr-4">Platform Fee</th>
                        <th className="py-2.5 pr-4">Treasury Address</th>
                        <th className="py-2.5 pr-4">Signature</th>
                        <th className="py-2.5 pr-4">Slot</th>
                        <th className="py-2.5 pr-4">Status</th>
                        <th className="py-2.5">Created</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border)]">
                      {solQuery.data.records.map((rec) => (
                        <tr key={rec.id} className="hover:bg-[var(--surface-muted)]/40">
                          <td className="py-2.5 pr-4 font-mono">{rec.withdrawal_public_id}</td>
                          <td className="py-2.5 pr-4">
                            <div className="font-medium">{rec.merchant_name || '—'}</div>
                            <div className="text-[11px] text-[var(--fg-muted)]">{rec.merchant_email}</div>
                          </td>
                          <td className="py-2.5 pr-4 font-medium tabular-nums">
                            {formatSOL(BigInt(rec.withdrawal_amount_lamports))} SOL
                          </td>
                          <td className="py-2.5 pr-4 font-semibold tracking-tight tabular-nums text-emerald-400">
                            +{formatSOL(BigInt(rec.fee_lamports))} SOL ({rec.fee_lamports.toLocaleString()} lamports)
                          </td>
                          <td className="py-2.5 pr-4 font-mono">
                            <div className="flex items-center gap-1.5">
                              <span>{shortHash(rec.treasury_address, 8, 6)}</span>
                              <CopyButton value={rec.treasury_address} label="Copy" />
                            </div>
                          </td>
                          <td className="py-2.5 pr-4 font-mono">
                            {rec.tx_id ? (
                              <span className="inline-flex items-center gap-1">
                                {shortHash(rec.tx_id)}
                                <a
                                  href={solscanTxUrl(solNet, rec.tx_id)}
                                  target="_blank"
                                  rel="noreferrer"
                                  className="text-violet-400"
                                >
                                  <ExternalLink className="h-3 w-3" />
                                </a>
                              </span>
                            ) : (
                              '—'
                            )}
                          </td>
                          <td className="py-2.5 pr-4 tabular-nums">{rec.slot > 0 ? `#${rec.slot}` : '—'}</td>
                          <td className="py-2.5 pr-4">
                            <StatusBadge status={rec.status} />
                          </td>
                          <td className="py-2.5 text-[var(--fg-muted)]">{formatDateTime(rec.created_at)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                  {solQuery.data.records.length === 0 && (
                    <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                      No Solana platform fee records found yet.
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>
          </>
        ) : null}
      </div>
    </DashboardShell>
  );
}
