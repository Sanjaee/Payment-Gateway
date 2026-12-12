'use client';

import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowDownLeft, ArrowUpRight, ExternalLink } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  StatusBadge
} from '@/components/ui/primitives';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import type { TransactionListItem } from '@/lib/api/schemas';
import { getExplorerTxUrl } from '@/lib/bitcoin/networks';
import { formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';

export default function TransactionsPage() {
  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });
  const { data, isLoading } = useQuery({
    queryKey: ['transactions'],
    queryFn: () => apiRequest<{ transactions: TransactionListItem[] }>('/api/v1/transactions')
  });

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Transactions</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Real-time on-chain & mempool transactions reconciled against Bitcoin Core.
          </p>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>On-Chain Transaction Ledger</CardTitle>
            <CardDescription>
              Includes TxID, invoice reference, BTC/satoshi amount, sender/receiver addresses, confirmations, and block height.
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
                      <th className="py-2.5 pr-3">Direction</th>
                      <th className="py-2.5 pr-3">TxID</th>
                      <th className="py-2.5 pr-3">Invoice</th>
                      <th className="py-2.5 pr-3">Amount (BTC / Sats)</th>
                      <th className="py-2.5 pr-3">Address</th>
                      <th className="py-2.5 pr-3">Confs / Height</th>
                      <th className="py-2.5 pr-3">Status</th>
                      <th className="py-2.5">Timestamp</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--border)]">
                    {(data?.transactions ?? []).map((tx) => {
                      const expUrl = me ? getExplorerTxUrl(me.network, tx.txid) : null;
                      return (
                        <tr key={tx.id}>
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
                              {expUrl && (
                                <a href={expUrl} target="_blank" rel="noreferrer" className="text-[#F7931A]">
                                  <ExternalLink className="h-3 w-3" />
                                </a>
                              )}
                            </span>
                          </td>
                          <td className="py-2.5 pr-3 font-mono">{tx.invoice_id || '—'}</td>
                          <td className="py-2.5 pr-3 font-medium tabular-nums">
                            {formatBtcFromSats(tx.amount_sats)} BTC ({formatSats(tx.amount_sats)})
                          </td>
                          <td className="py-2.5 pr-3 font-mono">
                            <div>{shortHash(tx.address, 10, 8)}</div>
                            {tx.sender_address && (
                              <div className="text-[10px] text-[var(--fg-muted)]">
                                From: {shortHash(tx.sender_address, 8, 6)}
                              </div>
                            )}
                          </td>
                          <td className="py-2.5 pr-3 tabular-nums">
                            {tx.confirmations} conf {tx.block_height ? `@ #${tx.block_height}` : '(mempool)'}
                          </td>
                          <td className="py-2.5 pr-3">
                            <StatusBadge
                              status={tx.status}
                              label={
                                tx.status === 'mempool' || tx.status === 'confirming'
                                  ? `${tx.status} · ${Math.min(100, Math.round((tx.confirmations / 6) * 100))}%`
                                  : undefined
                              }
                            />
                          </td>
                          <td className="py-2.5 text-[var(--fg-muted)]">{formatDateTime(tx.timestamp)}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
                {(data?.transactions ?? []).length === 0 && (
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
