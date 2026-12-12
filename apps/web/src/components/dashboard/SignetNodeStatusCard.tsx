'use client';

import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiRequest } from '@/lib/api/client';

interface NetworkStatusResp {
  network: 'regtest' | 'signet' | 'mainnet';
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
    queryKey: ['network-status-signet'],
    queryFn: () => apiRequest<NetworkStatusResp>('/api/v1/network/status'),
    refetchInterval: 5000
  });

  if (!data || data.network !== 'signet') {
    return null;
  }

  const blocks = Math.max(0, data.node_blocks ?? 0);
  const headers = Math.max(0, data.node_headers ?? 0);
  const remaining = headers > blocks ? headers - blocks : 0;
  const rawPct = headers > 0 ? Math.min(100, (blocks / headers) * 100) : 0;
  const pctLabel = rawPct >= 100 ? '100%' : `${rawPct.toFixed(1)}%`;
  const isSynced =
    data.bitcoin_rpc_connected && !data.initial_block_download && headers > 0 && remaining === 0;

  const dotClass = !data.bitcoin_rpc_connected
    ? 'bg-red-400'
    : isSynced
      ? 'bg-emerald-400'
      : 'bg-sky-400 animate-pulse';

  const toneClass = !data.bitcoin_rpc_connected
    ? 'border-red-500/30 bg-red-500/10 text-red-300'
    : isSynced
      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
      : 'border-sky-500/30 bg-sky-500/10 text-sky-300';

  const tooltip = `Signet Node: ${blocks.toLocaleString('en-US')} / ${headers.toLocaleString('en-US')} blocks (${pctLabel}) • Indexed: ${data.indexed_height >= 0 ? `#${data.indexed_height.toLocaleString('en-US')}` : 'Waiting'}`;

  return (
    <a
      href="https://mempool.space/signet"
      target="_blank"
      rel="noopener noreferrer"
      title={tooltip}
      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] font-medium tabular-nums transition-opacity hover:opacity-85 ${toneClass}`}
    >
      <span className={`h-1.5 w-1.5 rounded-full shrink-0 ${dotClass}`} />
      {!data.bitcoin_rpc_connected ? (
        <span>Node Offline</span>
      ) : isSynced ? (
        <span>Node {pctLabel} · #{blocks.toLocaleString('en-US')}</span>
      ) : (
        <span>Node {pctLabel} · {blocks.toLocaleString('en-US')}/{headers.toLocaleString('en-US')}</span>
      )}
    </a>
  );
}
