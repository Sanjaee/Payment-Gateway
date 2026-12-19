'use client';

import React from 'react';
import Link from 'next/link';
import { useQuery } from '@tanstack/react-query';
import { apiRequest } from '@/lib/api/client';

interface NetworkStatusResp {
  network: 'regtest' | 'signet' | 'mainnet';
  provider_mode?: 'bitcoind' | 'multi';
  active_provider?: string;
  verified_height?: number;
  healthy_providers?: number;
  total_providers?: number;
  ws_connected?: boolean;
  bitcoin_rpc_connected: boolean;
  node_chain: string;
  node_blocks: number;
  node_headers: number;
  initial_block_download: boolean;
  indexed_height: number;
  is_mainnet_enabled: boolean;
}

export function SignetNodeStatusCard() {
  const { data } = useQuery({
    queryKey: ['network-status'],
    queryFn: () => apiRequest<NetworkStatusResp>('/api/v1/network/status'),
    refetchInterval: 5000
  });

  if (!data || (data.network !== 'signet' && data.network !== 'mainnet')) {
    return null;
  }

  const isMainnet = data.network === 'mainnet';
  const networkLabel = isMainnet ? 'Mainnet' : 'Signet';

  if (data.provider_mode === 'multi') {
    const healthy = data.healthy_providers ?? 0;
    const total = data.total_providers ?? 0;
    const tip = Math.max(0, data.verified_height || data.node_blocks || 0);
    const active = data.active_provider || 'provider';
    const allHealthy = healthy > 0 && healthy === total;

    const dotClass =
      healthy === 0
        ? 'bg-red-400'
        : allHealthy
          ? 'bg-emerald-400'
          : 'bg-[#F7931A] animate-pulse';

    const toneClass =
      healthy === 0
        ? 'border-red-500/30 bg-red-500/10 text-red-300'
        : allHealthy
          ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
          : 'border-[#F7931A]/30 bg-[#F7931A]/10 text-[#F7931A]';

    const tooltip = `${networkLabel} Multi-Provider: ${active} active (${healthy}/${total} healthy) • Tip: #${tip.toLocaleString('en-US')} • WS: ${data.ws_connected ? 'Live' : 'Polling'} • Click for details`;

    return (
      <Link
        href="/node"
        title={tooltip}
        className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] font-medium tabular-nums transition-opacity hover:opacity-85 ${toneClass}`}
      >
        <span className={`h-1.5 w-1.5 rounded-full shrink-0 ${dotClass}`} />
        {healthy === 0 ? (
          <span>Providers Offline</span>
        ) : (
          <span>
            Live · #{tip.toLocaleString('en-US')} · {active}
          </span>
        )}
      </Link>
    );
  }

  const blocks = Math.max(0, data.node_blocks ?? 0);
  const headers = Math.max(0, data.node_headers ?? 0);
  const remaining = headers > blocks ? headers - blocks : 0;
  const rawPct = headers > 0 ? Math.min(100, (blocks / headers) * 100) : 0;
  const leftPct = Math.max(0, 100 - rawPct);
  const pctLabel = rawPct >= 100 ? '100%' : `${rawPct.toFixed(1)}%`;
  const leftLabel = `${leftPct.toFixed(1)}%`;
  const isSynced =
    data.bitcoin_rpc_connected && !data.initial_block_download && headers > 0 && remaining === 0;

  const dotClass = !data.bitcoin_rpc_connected
    ? 'bg-red-400'
    : isSynced
      ? 'bg-emerald-400'
      : isMainnet
        ? 'bg-[#F7931A] animate-pulse'
        : 'bg-sky-400 animate-pulse';

  const toneClass = !data.bitcoin_rpc_connected
    ? 'border-red-500/30 bg-red-500/10 text-red-300'
    : isSynced
      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
      : isMainnet
        ? 'border-[#F7931A]/30 bg-[#F7931A]/10 text-[#F7931A]'
        : 'border-sky-500/30 bg-sky-500/10 text-sky-300';

  const indexedText =
    data.indexed_height >= 0 ? `#${data.indexed_height.toLocaleString('en-US')}` : 'Waiting';
  const tooltip = `${networkLabel} Node: ${blocks.toLocaleString('en-US')} / ${headers.toLocaleString('en-US')} blocks (${pctLabel} synced, ${leftLabel} / ${remaining.toLocaleString('en-US')} blocks left) • Indexed: ${indexedText} • Click for details`;

  return (
    <Link
      href="/node"
      title={tooltip}
      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] font-medium tabular-nums transition-opacity hover:opacity-85 ${toneClass}`}
    >
      <span className={`h-1.5 w-1.5 rounded-full shrink-0 ${dotClass}`} />
      {!data.bitcoin_rpc_connected ? (
        <span>Node Offline</span>
      ) : isSynced ? (
        <span>Node {pctLabel} · #{blocks.toLocaleString('en-US')}</span>
      ) : headers === 0 ? (
        <span>Node 0.0% · Syncing headers (-100.0%)</span>
      ) : (
        <span>
          Node {pctLabel} · {blocks.toLocaleString('en-US')}/{headers.toLocaleString('en-US')} (-{leftLabel})
        </span>
      )}
    </Link>
  );
}
