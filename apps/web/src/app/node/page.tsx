'use client';

import React, { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Activity,
  Check,
  Copy,
  Database,
  ExternalLink,
  HardDrive,
  Network,
  RefreshCw,
  Server
} from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle } from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';

interface DetailedNetworkStatusResp {
  network: 'regtest' | 'signet' | 'mainnet';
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
    if (!data?.bitcoin_rpc_connected) return;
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
  }, [data?.bitcoin_rpc_connected, data?.node_blocks]);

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
  const isMainnet = data?.network === 'mainnet';

  const explorerBase = isMainnet
    ? 'https://mempool.space'
    : data?.network === 'signet'
      ? 'https://mempool.space/signet'
      : '';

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

  const handleCopyHash = async () => {
    if (!data?.best_block_hash) return;
    try {
      await navigator.clipboard.writeText(data.best_block_hash);
      setCopiedHash(true);
      setTimeout(() => setCopiedHash(false), 1800);
    } catch {
      // ignore
    }
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight flex items-center gap-2">
              <Server className="h-5 w-5 text-[#F7931A]" />
              Bitcoin Node Status
            </h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Live Bitcoin Core sync progress, pruned storage, ZMQ indexer state, and peer health.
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
                    <code className="truncate font-mono text-[11px] text-[var(--fg)]">
                      {data.best_block_hash || '-'}
                    </code>
                    {data.best_block_hash && (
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
