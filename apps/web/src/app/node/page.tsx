'use client';

import React, { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Activity,
  ArrowLeftRight,
  Check,
  Copy,
  Database,
  ExternalLink,
  HardDrive,
  Network,
  Radio,
  RefreshCw,
  Server,
  ShieldCheck
} from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle } from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';

interface ProviderHealthItem {
  name: string;
  kind: string;
  endpoint_label: string;
  status: 'healthy' | 'degraded' | 'inconsistent' | 'rate_limited' | 'unhealthy';
  score: number;
  priority: number;
  is_active: boolean;
  block_height: number;
  tip_hash: string;
  lag_blocks: number;
  latency_ms: number;
  ws_connected: boolean;
  hash_consistent: boolean;
  circuit_state: 'closed' | 'open' | 'half_open';
  success_rate: number;
  requests_total: number;
  requests_failed: number;
  rate_limit_hits: number;
  last_checked_at?: string;
}

interface FailoverEventItem {
  id: string;
  from_provider: string;
  to_provider: string;
  reason: string;
  from_score: number;
  to_score: number;
  verified_height: number;
  created_at: string;
}

interface ReconciliationJobItem {
  id: string;
  trigger_reason: string;
  provider_name: string;
  status: 'running' | 'completed' | 'failed';
  addresses_checked: number;
  txs_discovered: number;
  confirmations_updated: number;
  error_message?: string;
  started_at: string;
  finished_at?: string;
}

interface SolanaProviderHealthItem {
  name: string;
  kind: string;
  endpoint_label: string;
  status: 'healthy' | 'degraded' | 'inconsistent' | 'rate_limited' | 'unhealthy';
  score: number;
  priority: number;
  is_active: boolean;
  confirmed_slot: number;
  finalized_slot: number;
  lag_slots: number;
  latency_ms: number;
  ws_connected: boolean;
  slot_consistent: boolean;
  circuit_state: 'closed' | 'open' | 'half_open';
  success_rate: number;
}

interface SolanaStatusBlock {
  chain: 'solana';
  network: string;
  mode: string;
  active_provider: string;
  verified_slot: number;
  finalized_slot: number;
  healthy_count: number;
  total_count: number;
  failover_count: number;
  ws_connected: boolean;
  providers: SolanaProviderHealthItem[];
}

interface DetailedNetworkStatusResp {
  network: 'regtest' | 'signet' | 'mainnet';
  solana?: SolanaStatusBlock;
  provider_mode?: 'bitcoind' | 'multi';
  active_provider?: string;
  verified_height?: number;
  verified_block_hash?: string;
  healthy_providers?: number;
  total_providers?: number;
  failover_count?: number;
  ws_connected?: boolean;
  monitored_addresses?: number;
  pending_txs?: number;
  providers?: ProviderHealthItem[];
  recent_failovers?: FailoverEventItem[];
  recent_reconciliations?: ReconciliationJobItem[];
  bitcoin_rpc_connected: boolean;
  node_chain: string;
  node_blocks: number;
  node_headers: number;
  best_block_hash?: string;
  verification_progress?: number;
  initial_block_download: boolean;
  pruned?: boolean;
  prune_height?: number;
  size_on_disk_bytes?: number;
  median_time?: number;
  peers_total?: number;
  peers_in?: number;
  peers_out?: number;
  subversion?: string;
  mempool_txs?: number;
  mempool_bytes?: number;
  mempool_usage_bytes?: number;
  mempool_max_bytes?: number;
  indexed_height: number;
  is_mainnet_enabled: boolean;
  updated_at?: string;
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let value = bytes;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  return `${value.toFixed(idx >= 2 ? 2 : 0)} ${units[idx]}`;
}

function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return 'Calculating...';
  const hrs = Math.floor(seconds / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  const secs = Math.floor(seconds % 60);
  if (hrs > 24) {
    const days = Math.floor(hrs / 24);
    const remHrs = hrs % 24;
    return `~${days}d ${remHrs}h`;
  }
  if (hrs > 0) return `~${hrs}h ${mins}m`;
  if (mins > 0) return `~${mins}m ${secs}s`;
  return `~${secs}s`;
}

function statusTone(status: ProviderHealthItem['status']): 'success' | 'bitcoin' | 'danger' | 'neutral' {
  if (status === 'healthy') return 'success';
  if (status === 'degraded' || status === 'rate_limited') return 'bitcoin';
  return 'danger';
}

export default function NodeStatusPage() {
  const [copiedHash, setCopiedHash] = useState(false);
  const sampleRef = useRef<{ blocks: number; timeMs: number } | null>(null);
  const [blocksPerSec, setBlocksPerSec] = useState<number>(0);

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['network-status'],
    queryFn: () => apiRequest<DetailedNetworkStatusResp>('/api/v1/network/status'),
    refetchInterval: 5000
  });

  useEffect(() => {
    if (!data?.bitcoin_rpc_connected || data.provider_mode === 'multi') return;
    const now = Date.now();
    const currentBlocks = Math.max(0, data.node_blocks ?? 0);
    const prev = sampleRef.current;
    if (!prev) {
      sampleRef.current = { blocks: currentBlocks, timeMs: now };
      return;
    }
    const elapsedSec = (now - prev.timeMs) / 1000;
    const deltaBlocks = currentBlocks - prev.blocks;
    if (elapsedSec >= 4 && deltaBlocks >= 0) {
      const instantSpeed = deltaBlocks / elapsedSec;
      setBlocksPerSec((old) => (old > 0 ? old * 0.6 + instantSpeed * 0.4 : instantSpeed));
      sampleRef.current = { blocks: currentBlocks, timeMs: now };
    }
  }, [data?.bitcoin_rpc_connected, data?.node_blocks, data?.provider_mode]);

  const isMulti = data?.provider_mode === 'multi';
  const isMainnet = data?.network === 'mainnet';
  const displayHash = data?.verified_block_hash || data?.best_block_hash || '';

  const explorerBase = isMainnet
    ? 'https://mempool.space'
    : data?.network === 'signet'
      ? 'https://mempool.space/signet'
      : '';

  const handleCopyHash = async () => {
    if (!displayHash) return;
    try {
      await navigator.clipboard.writeText(displayHash);
      setCopiedHash(true);
      setTimeout(() => setCopiedHash(false), 1800);
    } catch {
      // ignore
    }
  };

  const blocks = Math.max(0, data?.node_blocks ?? 0);
  const headers = Math.max(0, data?.node_headers ?? 0);
  const remainingBlocks = headers > blocks ? headers - blocks : 0;
  const blockPct = headers > 0 ? Math.min(100, (blocks / headers) * 100) : 0;
  const remainingPct = Math.max(0, 100 - blockPct);
  const verifyPct = Math.min(100, Math.max(0, (data?.verification_progress ?? 0) * 100));
  const isSynced =
    Boolean(data?.bitcoin_rpc_connected) &&
    !data?.initial_block_download &&
    headers > 0 &&
    remainingBlocks === 0;
  const etaSeconds =
    !isSynced && blocksPerSec > 0.05 && remainingBlocks > 0
      ? remainingBlocks / blocksPerSec
      : 0;
  const syncedDateText =
    data?.median_time && data.median_time > 0
      ? new Date(data.median_time * 1000).toLocaleDateString('en-US', {
          year: 'numeric',
          month: 'short',
          day: 'numeric'
        })
      : '-';

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight flex items-center gap-2">
              <Server className="h-5 w-5 text-[#F7931A]" />
              Blockchain Infrastructure
            </h1>
            <p className="text-xs text-[var(--fg-muted)]">
              {isMulti
                ? 'Independent Bitcoin & Solana multi-provider health scoring, automatic failover, WebSocket monitoring, and reconciliation.'
                : 'Live Bitcoin Core sync progress, Solana provider status, indexer state, and peer health.'}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {explorerBase && (
              <a
                href={explorerBase}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--surface-muted)] px-3 py-1.5 text-xs font-medium hover:bg-[var(--surface)] transition-colors"
              >
                Mempool Explorer <ExternalLink className="h-3.5 w-3.5" />
              </a>
            )}
            <Button type="button" variant="secondary" size="sm" onClick={() => refetch()} disabled={isFetching}>
              <RefreshCw className={`h-3.5 w-3.5 ${isFetching ? 'animate-spin' : ''}`} /> Refresh
            </Button>
          </div>
        </div>

        {isLoading || !data ? (
          <Card className="h-48 animate-pulse">
            <div />
          </Card>
        ) : isMulti ? (
          <>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" /> Active Provider
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold capitalize">
                    {data.active_provider || 'None'}
                  </div>
                  <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                    {data.healthy_providers ?? 0} / {data.total_providers ?? 0} providers healthy
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <Database className="h-3.5 w-3.5 text-[#F7931A]" /> Verified Chain Tip
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold tabular-nums">
                    #{Math.max(0, data.verified_height || data.node_blocks || 0).toLocaleString('en-US')}
                  </div>
                  <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                    Reconciled: {data.indexed_height >= 0 ? `#${data.indexed_height.toLocaleString('en-US')}` : 'Starting'}
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <Radio className="h-3.5 w-3.5 text-sky-400" /> Shared WebSocket
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold">
                    {data.ws_connected ? 'Connected' : 'Polling'}
                  </div>
                  <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                    {(data.monitored_addresses ?? 0).toLocaleString('en-US')} addresses watched
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <ArrowLeftRight className="h-3.5 w-3.5 text-amber-400" /> Failovers & Queue
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold tabular-nums">
                    {data.failover_count ?? 0} switches
                  </div>
                  <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                    {(data.pending_txs ?? 0).toLocaleString('en-US')} pending txs
                  </div>
                </CardContent>
              </Card>
            </div>

            <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
              {(data.providers ?? []).map((p) => (
                <Card key={p.name} className={`p-5 ${p.is_active ? 'ring-1 ring-emerald-500/40' : ''}`}>
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="text-base font-semibold capitalize">{p.name}</span>
                        {p.is_active && <Badge tone="success">Active</Badge>}
                      </div>
                      <div className="text-[11px] text-[var(--fg-muted)] mt-0.5 truncate">
                        {p.endpoint_label || p.kind}
                      </div>
                    </div>
                    <Badge tone={statusTone(p.status)}>{p.status.replace('_', ' ')}</Badge>
                  </div>

                  <div className="mt-4">
                    <div className="flex items-baseline justify-between text-xs mb-1.5">
                      <span className="text-[var(--fg-muted)]">Health Score</span>
                      <span className="text-lg font-semibold tabular-nums">{p.score}/100</span>
                    </div>
                    <div className="h-2 w-full overflow-hidden rounded-full bg-[var(--surface-muted)]">
                      <div
                        className={`h-full rounded-full transition-all duration-500 ${
                          p.score >= 80 ? 'bg-emerald-500' : p.score >= 45 ? 'bg-[#F7931A]' : 'bg-red-500'
                        }`}
                        style={{ width: `${Math.max(2, Math.min(100, p.score))}%` }}
                      />
                    </div>
                  </div>

                  <div className="mt-4 grid grid-cols-2 gap-y-2 gap-x-3 text-xs tabular-nums">
                    <div>
                      <span className="text-[var(--fg-muted)]">Height</span>
                      <div className="font-medium">#{p.block_height.toLocaleString('en-US')}</div>
                    </div>
                    <div>
                      <span className="text-[var(--fg-muted)]">Lag</span>
                      <div className="font-medium">{p.lag_blocks} blocks</div>
                    </div>
                    <div>
                      <span className="text-[var(--fg-muted)]">Latency</span>
                      <div className="font-medium">{p.latency_ms} ms</div>
                    </div>
                    <div>
                      <span className="text-[var(--fg-muted)]">Success Rate</span>
                      <div className="font-medium">{(p.success_rate * 100).toFixed(0)}%</div>
                    </div>
                    <div>
                      <span className="text-[var(--fg-muted)]">Chain Hash</span>
                      <div className="font-medium">{p.hash_consistent ? 'Consistent' : 'Mismatch'}</div>
                    </div>
                    <div>
                      <span className="text-[var(--fg-muted)]">Circuit</span>
                      <div className="font-medium capitalize">{p.circuit_state.replace('_', ' ')}</div>
                    </div>
                  </div>
                </Card>
              ))}
            </div>

            <Card className="p-5">
              <div className="grid gap-4 sm:grid-cols-2 text-xs">
                <div>
                  <div className="text-[var(--fg-muted)]">Verified Tip Block Hash</div>
                  <div className="mt-1 flex items-center gap-2">
                    <span className="truncate tabular-nums text-[11px] text-[var(--fg)]">
                      {displayHash || '-'}
                    </span>
                    {displayHash && (
                      <button
                        type="button"
                        onClick={handleCopyHash}
                        className="shrink-0 rounded p-1 text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)] cursor-pointer"
                        title="Copy verified block hash"
                      >
                        {copiedHash ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                      </button>
                    )}
                  </div>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-4">
                  <div>
                    <div className="text-[var(--fg-muted)]">Infrastructure Mode</div>
                    <div className="mt-1 font-medium">Multi-Provider (Zero Local Node)</div>
                  </div>
                  <div>
                    <div className="text-[var(--fg-muted)]">Last Updated</div>
                    <div className="mt-1 tabular-nums font-medium">
                      {data.updated_at ? new Date(data.updated_at).toLocaleTimeString() : '-'}
                    </div>
                  </div>
                </div>
              </div>
            </Card>

            <div className="grid gap-4 lg:grid-cols-2">
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-sm font-semibold">Failover History</CardTitle>
                </CardHeader>
                <CardContent>
                  {(data.recent_failovers ?? []).length === 0 ? (
                    <div className="text-xs text-[var(--fg-muted)] py-4">No provider failovers recorded.</div>
                  ) : (
                    <div className="overflow-x-auto">
                      <table className="w-full text-xs">
                        <thead className="text-left text-[var(--fg-muted)] border-b border-[var(--border)]">
                          <tr>
                            <th className="py-2 pr-3 font-medium">Switch</th>
                            <th className="py-2 pr-3 font-medium">Reason</th>
                            <th className="py-2 pr-3 font-medium">Height</th>
                            <th className="py-2 font-medium">Time</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)] tabular-nums">
                          {(data.recent_failovers ?? []).map((evt) => (
                            <tr key={evt.id}>
                              <td className="py-2 pr-3 font-medium">
                                {evt.from_provider || '-'} → {evt.to_provider}
                              </td>
                              <td className="py-2 pr-3 text-[var(--fg-muted)]">{evt.reason}</td>
                              <td className="py-2 pr-3">#{evt.verified_height.toLocaleString('en-US')}</td>
                              <td className="py-2 text-[var(--fg-muted)]">
                                {new Date(evt.created_at).toLocaleTimeString()}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-sm font-semibold">Recent Reconciliations</CardTitle>
                </CardHeader>
                <CardContent>
                  {(data.recent_reconciliations ?? []).length === 0 ? (
                    <div className="text-xs text-[var(--fg-muted)] py-4">No reconciliation jobs recorded yet.</div>
                  ) : (
                    <div className="overflow-x-auto">
                      <table className="w-full text-xs">
                        <thead className="text-left text-[var(--fg-muted)] border-b border-[var(--border)]">
                          <tr>
                            <th className="py-2 pr-3 font-medium">Trigger</th>
                            <th className="py-2 pr-3 font-medium">Status</th>
                            <th className="py-2 pr-3 font-medium">Addrs / Txs</th>
                            <th className="py-2 font-medium">Time</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)] tabular-nums">
                          {(data.recent_reconciliations ?? []).map((job) => (
                            <tr key={job.id}>
                              <td className="py-2 pr-3 font-medium capitalize">{job.trigger_reason.replace('_', ' ')}</td>
                              <td className="py-2 pr-3">
                                <Badge tone={job.status === 'completed' ? 'success' : job.status === 'running' ? 'bitcoin' : 'danger'}>
                                  {job.status}
                                </Badge>
                              </td>
                              <td className="py-2 pr-3">
                                {job.addresses_checked} / {job.txs_discovered}
                              </td>
                              <td className="py-2 text-[var(--fg-muted)]">
                                {new Date(job.started_at).toLocaleTimeString()}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>

            {data.solana && (
              <Card className="p-5 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h2 className="text-sm font-semibold flex items-center gap-2">
                      <span className="h-2 w-2 rounded-full bg-violet-400" />
                      Solana Infrastructure ({data.solana.network})
                    </h2>
                    <p className="text-xs text-[var(--fg-muted)]">
                      Isolated multi-provider RPC/WS monitoring for SOL & USDC SPL payments.
                    </p>
                  </div>
                  <Badge
                    tone={
                      data.solana.mode === 'disabled'
                        ? 'neutral'
                        : data.solana.healthy_count > 0
                          ? 'success'
                          : 'danger'
                    }
                  >
                    {data.solana.mode === 'disabled'
                      ? 'Not Configured'
                      : data.solana.healthy_count > 0
                        ? `${data.solana.healthy_count}/${data.solana.total_count} Healthy`
                        : 'Degraded'}
                  </Badge>
                </div>

                {data.solana.mode === 'disabled' ? (
                  <div className="text-xs text-[var(--fg-muted)] rounded-lg border border-[var(--border)] bg-[var(--surface-muted)] p-3">
                    Configure <span className="font-medium text-[var(--fg)]">SOL_HELIUS_RPC_URL</span> or{' '}
                    <span className="font-medium text-[var(--fg)]">SOL_QUICKNODE_RPC_URL</span> on the backend to activate Solana Mainnet/Devnet monitoring.
                  </div>
                ) : (
                  <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                    {(data.solana.providers ?? []).map((sp) => (
                      <div
                        key={sp.name}
                        className={`rounded-xl border border-[var(--border)] p-4 ${sp.is_active ? 'ring-1 ring-violet-500/40' : ''}`}
                      >
                        <div className="flex items-start justify-between gap-2">
                          <div>
                            <div className="flex items-center gap-2">
                              <span className="text-sm font-semibold capitalize">{sp.name}</span>
                              {sp.is_active && <Badge tone="success">Active</Badge>}
                            </div>
                            <div className="text-[11px] text-[var(--fg-muted)] truncate">{sp.endpoint_label}</div>
                          </div>
                          <Badge tone={statusTone(sp.status)}>{sp.status.replace('_', ' ')}</Badge>
                        </div>
                        <div className="mt-3 grid grid-cols-2 gap-2 text-xs tabular-nums">
                          <div>
                            <span className="text-[var(--fg-muted)]">Score</span>
                            <div className="font-semibold">{sp.score}/100</div>
                          </div>
                          <div>
                            <span className="text-[var(--fg-muted)]">Slot</span>
                            <div className="font-medium">#{sp.confirmed_slot.toLocaleString('en-US')}</div>
                          </div>
                          <div>
                            <span className="text-[var(--fg-muted)]">Lag</span>
                            <div className="font-medium">{sp.lag_slots} slots</div>
                          </div>
                          <div>
                            <span className="text-[var(--fg-muted)]">Latency</span>
                            <div className="font-medium">{sp.latency_ms} ms</div>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </Card>
            )}
          </>
        ) : (
          <>
            <Card className="p-6">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2.5">
                  <Badge tone={!data.bitcoin_rpc_connected ? 'danger' : isSynced ? 'success' : 'bitcoin'}>
                    {!data.bitcoin_rpc_connected
                      ? 'Node Offline'
                      : isSynced
                        ? 'Fully Synced'
                        : `Syncing ${(data.network || '').toUpperCase()}`}
                  </Badge>
                  <span className="text-xs text-[var(--fg-muted)]">
                    Chain: <span className="text-[var(--fg)] font-medium">{data.node_chain || data.network}</span>
                  </span>
                </div>
                <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                  Auto-refresh 5s
                </div>
              </div>

              <div className="mt-5 flex flex-wrap items-baseline justify-between gap-4">
                <div>
                  <div className="text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums">
                    {isSynced ? '100.0%' : `${blockPct.toFixed(2)}%`}
                    <span className="ml-2 text-sm font-normal text-[var(--fg-muted)]">synced</span>
                  </div>
                  {!isSynced && (
                    <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                      Remaining: <span className="text-[var(--fg)] font-medium">{remainingPct.toFixed(2)}%</span>{' '}
                      ({remainingBlocks.toLocaleString('en-US')} blocks left)
                    </div>
                  )}
                </div>
                <div className="text-right tabular-nums">
                  <div className="text-sm font-semibold">
                    {blocks.toLocaleString('en-US')} / {headers.toLocaleString('en-US')}
                  </div>
                  <div className="text-xs text-[var(--fg-muted)]">
                    blocks downloaded
                  </div>
                </div>
              </div>

              <div className="mt-4 h-3 w-full overflow-hidden rounded-full bg-[var(--surface-muted)]">
                <div
                  className={`h-full rounded-full transition-all duration-500 ${
                    !data.bitcoin_rpc_connected
                      ? 'bg-red-500'
                      : isSynced
                        ? 'bg-emerald-500'
                        : 'bg-[#F7931A]'
                  }`}
                  style={{ width: `${isSynced ? 100 : Math.max(1, blockPct)}%` }}
                />
              </div>

              <div className="mt-5 grid grid-cols-2 sm:grid-cols-4 gap-4 border-t border-[var(--border)] pt-4 text-xs">
                <div>
                  <div className="text-[var(--fg-muted)]">Synced Up To</div>
                  <div className="mt-1 text-sm font-semibold tabular-nums">{syncedDateText}</div>
                </div>
                <div>
                  <div className="text-[var(--fg-muted)]">Chainwork Verified</div>
                  <div className="mt-1 text-sm font-semibold tabular-nums">{verifyPct.toFixed(2)}%</div>
                </div>
                <div>
                  <div className="text-[var(--fg-muted)]">Sync Speed</div>
                  <div className="mt-1 text-sm font-semibold tabular-nums">
                    {isSynced
                      ? 'Tip live'
                      : blocksPerSec > 0
                        ? `${blocksPerSec.toFixed(1)} blk/s`
                        : 'Measuring...'}
                  </div>
                </div>
                <div>
                  <div className="text-[var(--fg-muted)]">Estimated Remaining</div>
                  <div className="mt-1 text-sm font-semibold tabular-nums">
                    {isSynced ? 'Synced' : formatDuration(etaSeconds)}
                  </div>
                </div>
              </div>
            </Card>

            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <HardDrive className="h-3.5 w-3.5 text-[#F7931A]" /> Storage Mode
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold tabular-nums">
                    {formatBytes(data.size_on_disk_bytes)}
                  </div>
                  <div className="text-xs text-[var(--fg-muted)]">
                    {data.pruned
                      ? `Pruned from block #${(data.prune_height ?? 0).toLocaleString('en-US')}`
                      : 'Full unpruned node'}
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <Network className="h-3.5 w-3.5 text-sky-400" /> Network Peers
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold tabular-nums">
                    {data.peers_total ?? 0} peers
                  </div>
                  <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                    Out: {data.peers_out ?? 0} · In: {data.peers_in ?? 0}
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <Database className="h-3.5 w-3.5 text-emerald-400" /> Gateway Indexer
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold tabular-nums">
                    {data.indexed_height >= 0 ? `#${data.indexed_height.toLocaleString('en-US')}` : 'Waiting IBD'}
                  </div>
                  <div className="text-xs text-[var(--fg-muted)]">
                    {data.initial_block_download
                      ? 'ZMQ paused until IBD finishes (0% overhead)'
                      : 'ZMQ live tracking active'}
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-medium text-[var(--fg-muted)] flex items-center gap-1.5">
                    <Activity className="h-3.5 w-3.5 text-amber-400" /> Mempool
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-1">
                  <div className="text-xl font-semibold tabular-nums">
                    {(data.mempool_txs ?? 0).toLocaleString('en-US')} txs
                  </div>
                  <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                    RAM: {formatBytes(data.mempool_usage_bytes)} / {formatBytes(data.mempool_max_bytes)}
                  </div>
                </CardContent>
              </Card>
            </div>

            <Card className="p-5">
              <div className="grid gap-4 sm:grid-cols-2 text-xs">
                <div>
                  <div className="text-[var(--fg-muted)]">Best Block Hash</div>
                  <div className="mt-1 flex items-center gap-2">
                    <span className="truncate tabular-nums text-[11px] text-[var(--fg)]">
                      {displayHash || '-'}
                    </span>
                    {displayHash && (
                      <button
                        type="button"
                        onClick={handleCopyHash}
                        className="shrink-0 rounded p-1 text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)] cursor-pointer"
                        title="Copy best block hash"
                      >
                        {copiedHash ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                      </button>
                    )}
                  </div>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-4">
                  <div>
                    <div className="text-[var(--fg-muted)]">Node Client</div>
                    <div className="mt-1 font-medium">{data.subversion || 'Bitcoin Core'}</div>
                  </div>
                  <div>
                    <div className="text-[var(--fg-muted)]">Last Updated</div>
                    <div className="mt-1 tabular-nums font-medium">
                      {data.updated_at ? new Date(data.updated_at).toLocaleTimeString() : '-'}
                    </div>
                  </div>
                </div>
              </div>
            </Card>
          </>
        )}
      </div>
    </DashboardShell>
  );
}
