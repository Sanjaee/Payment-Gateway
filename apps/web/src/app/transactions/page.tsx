'use client';

import React, { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowDownLeft, ArrowUpRight, ExternalLink } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import { ChainIcon } from '@/components/ui/ChainIcon';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  StatusBadge
} from '@/components/ui/primitives';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import { formatAssetUsd, useLiveMarketRates } from '@/lib/api/market';
import type { TransactionListItem } from '@/lib/api/schemas';
import { getExplorerTxUrl } from '@/lib/bitcoin/networks';
import { cn, formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';

interface SolanaTransactionItem {
  id: string;
  chain: string;
  network: string;
  asset: string;
  token_mint?: string;
  decimals: number;
  direction?: 'incoming' | 'outgoing';
  txid: string;
  amount_units: number;
  amount_display: string;
  address: string;
  sender_address?: string;
  invoice_id: string;
  status: string;
  slot_or_height: number;
  confirmations: number;
  provider_name?: string;
  timestamp: string;
}

function solscanTxUrl(network: string, sig: string): string {
  return `https://solscan.io/tx/${encodeURIComponent(sig)}${network === 'devnet' ? '?cluster=devnet' : ''}`;
}

function purrsecTxUrl(network: string, hash: string): string {
  return `https://${network === 'mainnet' ? '' : 'testnet.'}purrsec.com/tx/${encodeURIComponent(hash)}`;
}

interface EVMTransactionItem {
  id: string;
  chain: string;
  network: string;
  asset: string;
  direction?: 'incoming' | 'outgoing';
  txid: string;
  amount_wei: string;
  amount_display: string;
  address: string;
  sender_address?: string;
  invoice_id?: string;
  status: string;
  slot_or_height: number;
  timestamp: string;
}

export default function TransactionsPage() {
  const [chainFilter, setChainFilter] = useState<'all' | 'bitcoin' | 'solana' | 'hyperevm'>('all');
  const { market } = useLiveMarketRates();
  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });
  const { data, isLoading } = useQuery({
    queryKey: ['transactions'],
    queryFn: () =>
      apiRequest<{
        transactions: TransactionListItem[];
        solana_transactions?: SolanaTransactionItem[];
        evm_transactions?: EVMTransactionItem[];
      }>('/api/v1/transactions'),
    refetchInterval: 10_000,
    refetchIntervalInBackground: false
  });

  const rows = useMemo(() => {
    const btcRows = (data?.transactions ?? []).map((tx) => ({
      key: `btc-${tx.id}`,
      chain: 'bitcoin' as const,
      asset: 'BTC',
      direction: tx.direction,
      txid: tx.txid,
      explorerUrl: me ? getExplorerTxUrl(me.network, tx.txid) : null,
      invoice_id: tx.invoice_id,
      amount: `${formatBtcFromSats(tx.amount_sats)} BTC`,
      amountSub: `${formatSats(tx.amount_sats)} sats`,
      fiatAmount: formatAssetUsd('BTC', tx.amount_sats / 100_000_000, market),
      address: tx.address,
      sender_address: tx.sender_address,
      progress: `${tx.confirmations} conf ${tx.block_height ? `@ #${tx.block_height}` : '(mempool)'}`,
      status: tx.status,
      statusLabel:
        tx.status === 'mempool' || tx.status === 'confirming'
          ? `${tx.status} · ${Math.min(100, Math.round((tx.confirmations / 6) * 100))}%`
          : undefined,
      timestamp: tx.timestamp
    }));

    const solRows = (data?.solana_transactions ?? []).map((tx) => ({
      key: `sol-${tx.id}-${tx.txid}`,
      chain: 'solana' as const,
      asset: tx.asset,
      direction: tx.direction === 'outgoing' ? ('outgoing' as const) : ('incoming' as const),
      txid: tx.txid,
      explorerUrl: solscanTxUrl(tx.network, tx.txid),
      invoice_id: tx.invoice_id,
      amount: `${tx.amount_display} ${tx.asset}`,
      amountSub: `Solana ${tx.network}`,
      fiatAmount: formatAssetUsd(tx.asset, Number(tx.amount_display), market),
      address: tx.address,
      sender_address: tx.sender_address ?? '',
      progress: tx.slot_or_height > 0 ? `slot #${tx.slot_or_height}` : tx.status,
      status: tx.status,
      statusLabel: undefined,
      timestamp: tx.timestamp
    }));

    const evmRows = (data?.evm_transactions ?? []).map((tx) => ({
      key: `hype-${tx.id}-${tx.txid}`,
      chain: 'hyperevm' as const,
      asset: tx.asset || 'HYPE',
      direction: tx.direction === 'outgoing' ? ('outgoing' as const) : ('incoming' as const),
      txid: tx.txid,
      explorerUrl: purrsecTxUrl(tx.network, tx.txid),
      invoice_id: tx.invoice_id ?? '',
      amount: `${tx.amount_display} ${tx.asset || 'HYPE'}`,
      amountSub: `HyperEVM ${tx.network}`,
      fiatAmount: formatAssetUsd(tx.asset || 'HYPE', Number(tx.amount_display), market),
      address: tx.address,
      sender_address: tx.sender_address ?? '',
      progress: tx.slot_or_height > 0 ? `block #${tx.slot_or_height}` : tx.status,
      status: tx.status,
      statusLabel: undefined,
      timestamp: tx.timestamp
    }));

    return [...btcRows, ...solRows, ...evmRows]
      .filter((r) => chainFilter === 'all' || r.chain === chainFilter)
      .sort((a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime());
  }, [data?.transactions, data?.solana_transactions, data?.evm_transactions, chainFilter, me, market]);

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Transactions</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Real-time Bitcoin (BTC) and Solana (SOL / USDC / USDT) transactions reconciled across external providers.
            </p>
          </div>
          <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--surface)] p-0.5 text-xs">
              {([
                { id: 'all', label: 'All' },
                { id: 'bitcoin', label: 'BTC' },
                { id: 'solana', label: 'SOL / USDC / USDT' },
                { id: 'hyperevm', label: 'HYPE' }
              ] as const).map((f) => (
                <button
                  key={f.id}
                  type="button"
                  onClick={() => setChainFilter(f.id)}
                  className={cn(
                    'rounded-md px-3 py-1.5 font-medium transition-colors cursor-pointer',
                    chainFilter === f.id
                      ? f.id === 'solana'
                        ? 'bg-violet-500/15 text-violet-300'
                        : 'bg-[#F7931A]/15 text-[#F7931A]'
                      : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                  )}
                >
                  {f.label}
                </button>
              ))}
            </div>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>On-Chain Transaction Ledger</CardTitle>
            <CardDescription>
              Includes Chain/Asset, TxID/Signature, invoice reference, amount, addresses, confirmations/slot, and timestamp.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {isLoading ? (
              <div className="py-8 text-center text-xs text-[var(--fg-muted)]">Loading transactions...</div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-xs">
                  <thead>
                    <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                      <th className="py-2.5 pr-3">Asset</th>
                      <th className="py-2.5 pr-3">Direction</th>
                      <th className="py-2.5 pr-3">TxID / Sig</th>
                      <th className="py-2.5 pr-3">Invoice</th>
                      <th className="py-2.5 pr-3">Amount</th>
                      <th className="py-2.5 pr-3">Address</th>
                      <th className="py-2.5 pr-3">Confs / Slot</th>
                      <th className="py-2.5 pr-3">Status</th>
                      <th className="py-2.5">Timestamp</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--border)]">
                    {rows.map((tx) => (
                      <tr key={tx.key}>
                        <td className="py-2.5 pr-3">
                          <span className="inline-flex items-center gap-1.5 font-medium">
                            <ChainIcon chain={tx.chain} size="sm" />
                            {tx.asset}
                          </span>
                        </td>
                        <td className="py-2.5 pr-3">
                          <span className="inline-flex items-center gap-1 capitalize">
                            {tx.direction === 'incoming' ? (
                              <ArrowDownLeft className="h-3.5 w-3.5 text-emerald-400" />
                            ) : (
                              <ArrowUpRight className="h-3.5 w-3.5 text-amber-400" />
                            )}
                            {tx.direction}
                          </span>
                        </td>
                        <td className="py-2.5 pr-3 font-mono">
                          <span className="inline-flex items-center gap-1">
                            {shortHash(tx.txid)}
                            {tx.explorerUrl && (
                              <a
                                href={tx.explorerUrl}
                                target="_blank"
                                rel="noreferrer"
                                className={tx.chain === 'bitcoin' ? 'text-[#F7931A]' : 'text-violet-400'}
                              >
                                <ExternalLink className="h-3 w-3" />
                              </a>
                            )}
                          </span>
                        </td>
                        <td className="py-2.5 pr-3 font-mono">{tx.invoice_id || '—'}</td>
                        <td className="py-2.5 pr-3 font-medium tabular-nums">
                          <div>{tx.amount}</div>
                          <div className="text-[10px] text-[var(--fg-muted)]">
                            {tx.amountSub}
                            {tx.fiatAmount ? ` · ≈ ${tx.fiatAmount}` : ''}
                          </div>
                        </td>
                        <td className="py-2.5 pr-3 font-mono">
                          <div>{shortHash(tx.address, 10, 8)}</div>
                          {tx.sender_address && (
                            <div className="text-[10px] text-[var(--fg-muted)]">
                              From: {shortHash(tx.sender_address, 8, 6)}
                            </div>
                          )}
                        </td>
                        <td className="py-2.5 pr-3 tabular-nums">{tx.progress}</td>
                        <td className="py-2.5 pr-3">
                          <StatusBadge status={tx.status} label={tx.statusLabel} />
                        </td>
                        <td className="py-2.5 text-[var(--fg-muted)]">{formatDateTime(tx.timestamp)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {rows.length === 0 && (
                  <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                    No transactions recorded yet.
                  </div>
                )}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </DashboardShell>
  );
}
