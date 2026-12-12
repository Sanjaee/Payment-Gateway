'use client';

import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Download, ExternalLink, RefreshCw, ShieldAlert } from 'lucide-react';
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
import { formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';

interface PlatformFeeResp {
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

export default function PlatformFeesPage() {
  const [statusFilter, setStatusFilter] = useState('');
  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['admin-platform-fees', statusFilter],
    queryFn: () =>
      apiRequest<PlatformFeeResp>(
        `/api/v1/admin/platform-fees${statusFilter ? `?status=${encodeURIComponent(statusFilter)}` : ''}`
      ),
    enabled: Boolean(me?.is_admin),
    retry: false
  });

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

  const cfg = data?.config;
  const sum = data?.summary;
  const activeNet = cfg?.network ?? me?.network ?? 'regtest';

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Platform Fee Monitoring</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Non-custodial operator revenue from withdrawal PSBT fee outputs directed to your watch-only treasury xpub.
            </p>
          </div>
          <div className="flex items-center gap-2">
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
                  <SelectItem value="broadcast">Broadcast</SelectItem>
                  <SelectItem value="confirming">Confirming</SelectItem>
                  <SelectItem value="pending_signature">Pending Signature</SelectItem>
                  <SelectItem value="cancelled">Cancelled</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Button type="button" variant="secondary" size="sm" onClick={() => refetch()}>
              <RefreshCw className="h-3.5 w-3.5" /> Refresh
            </Button>
            <a href="/api/v1/admin/platform-fees?format=csv">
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

        {isLoading || !data ? (
          <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
            {[1, 2, 3, 4].map((i) => (
              <Card key={i} className="h-28 animate-pulse">
                <div />
              </Card>
            ))}
          </div>
        ) : (
          <>
            <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Confirmed Fees</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-emerald-400">
                    {formatBtcFromSats(sum?.confirmed_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(sum?.confirmed_sats)} sats ({sum?.confirmed_count ?? 0} withdrawals)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Broadcast / Mempool</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-amber-400">
                    {formatBtcFromSats(sum?.broadcast_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(sum?.broadcast_sats)} sats ({sum?.broadcast_count ?? 0} confirming)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Pending Merchant Signature</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums">
                    {formatBtcFromSats(sum?.pending_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(sum?.pending_sats)} sats ({sum?.pending_count ?? 0} unsigned PSBTs)
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Active Fee Rate</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-[#F7931A]">
                    {((cfg?.fee_bps ?? 0) / 100).toFixed(2)}%
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  Min dust floor: {formatSats(cfg?.min_sats ?? 546)} sats • Next HD #{sum?.next_derivation_index ?? 0}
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
                  <Badge tone={cfg?.enabled ? 'success' : 'warning'}>
                    {cfg?.enabled ? 'FEE ACTIVE' : 'FEE DISABLED'}
                  </Badge>
                </div>
              </CardHeader>
              <CardContent className="grid lg:grid-cols-2 gap-4 text-xs">
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2">
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">Treasury Xpub (Watch-Only)</span>
                    <span className="font-mono">{cfg?.treasury_xpub_preview || 'Not configured'}</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">BIP84 Derivation Path</span>
                    <span className="font-mono">{cfg?.derivation_path_template}</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">Next Unused Index</span>
                    <span className="font-semibold tabular-nums">#{sum?.next_derivation_index ?? 0}</span>
                  </div>
                </div>
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5 text-[var(--fg-muted)]">
                  <div className="font-semibold text-[var(--fg)]">Cara Withdraw Semua Fee yang Masuk:</div>
                  <div>1. Buka Sparrow Wallet, Electrum, atau Hardware Wallet (Coldcard/Ledger/Trezor) dengan seed 12/24 kata Treasury kamu.</div>
                  <div>2. Pastikan script type BIP84 Native SegWit (<code className="font-mono">{cfg?.derivation_path_template}</code>).</div>
                  <div>3. Semua UTXO fee dari seluruh merchant otomatis tampil dan dapat langsung dikirim/dikonsolidasi ke exchange atau cold storage.</div>
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Platform Fee Ledger</CardTitle>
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
                      {data.records.map((rec) => {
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
                  {data.records.length === 0 && (
                    <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                      No platform fee records found yet.
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>
          </>
        )}
      </div>
    </DashboardShell>
  );
}
