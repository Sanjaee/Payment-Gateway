'use client';

import React, { useState } from 'react';
import { Clock, Radio } from 'lucide-react';
import { ChainIcon } from '@/components/ui/ChainIcon';
import {
  Alert,
  Badge,
  CopyButton,
  QrCodeBox,
  StatusBadge
} from '@/components/ui/primitives';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { formatAssetUsd, useLiveMarketRates } from '@/lib/api/market';
import { cn } from '@/lib/utils';

type PreviewAsset = 'BTC' | 'SOL' | 'USDC' | 'USDT' | 'HYPE';
type PreviewState = 'pending' | 'underpaid' | 'confirmed' | 'overpaid';

interface PreviewAssetConfig {
  chain: 'bitcoin' | 'solana' | 'usdc' | 'usdt' | 'hyperevm';
  accent: string;
  activeBtnClass: string;
  networkLabel: string;
  networkTone: 'bitcoin' | 'info' | 'neutral';
  amount: string;
  numeric: number;
  subLabel: string;
  addressLabel: string;
  address: string;
  qrPending: string;
  qrUnderpaid: string;
  underpaidPaid: string;
  underpaidRemaining: string;
  overpaidReceived: string;
  overpaidExcess: string;
  invoiceId: string;
}

const PREVIEW_ASSET_ORDER: PreviewAsset[] = ['BTC', 'SOL', 'USDC', 'USDT', 'HYPE'];

const PREVIEW_ASSETS: Record<PreviewAsset, PreviewAssetConfig> = {
  BTC: {
    chain: 'bitcoin',
    accent: '#F7931A',
    activeBtnClass: 'bg-[#F7931A] text-slate-950 font-semibold',
    networkLabel: 'MAINNET',
    networkTone: 'bitcoin',
    amount: '0.00100000',
    numeric: 0.001,
    subLabel: '100,000 sats · BIP84 Native SegWit',
    addressLabel: 'Unique Deposit Address (BIP84)',
    address: 'bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh',
    qrPending: 'bitcoin:bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh?amount=0.00100000',
    qrUnderpaid: 'bitcoin:bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh?amount=0.00060000',
    underpaidPaid: '0.00040000',
    underpaidRemaining: '0.00060000',
    overpaidReceived: '0.00125000',
    overpaidExcess: '+0.00025000',
    invoiceId: 'inv_9d9d2f3577e7'
  },
  SOL: {
    chain: 'solana',
    accent: '#9945FF',
    activeBtnClass: 'bg-violet-500 text-white font-semibold',
    networkLabel: 'SOLANA',
    networkTone: 'info',
    amount: '0.500000000',
    numeric: 0.5,
    subLabel: 'Native SOL on Solana',
    addressLabel: 'Solana Receiving Address (SOL)',
    address: 'DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71',
    qrPending: 'solana:DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71?amount=0.500000000',
    qrUnderpaid: 'solana:DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71?amount=0.300000000',
    underpaidPaid: '0.200000000',
    underpaidRemaining: '0.300000000',
    overpaidReceived: '0.625000000',
    overpaidExcess: '+0.125000000',
    invoiceId: 'inv_sol_7618ca57d75a'
  },
  USDC: {
    chain: 'usdc',
    accent: '#2775CA',
    activeBtnClass: 'bg-[#2775CA] text-white font-semibold',
    networkLabel: 'SOLANA SPL',
    networkTone: 'info',
    amount: '25.00',
    numeric: 25,
    subLabel: 'USDC (SPL Token on Solana)',
    addressLabel: 'Solana Receiving Address (USDC)',
    address: 'DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71',
    qrPending:
      'solana:DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71?amount=25.00&spl-token=EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v',
    qrUnderpaid:
      'solana:DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71?amount=15.00&spl-token=EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v',
    underpaidPaid: '10.00',
    underpaidRemaining: '15.00',
    overpaidReceived: '30.00',
    overpaidExcess: '+5.00',
    invoiceId: 'inv_usdc_3f91b8e2c140'
  },
  USDT: {
    chain: 'usdt',
    accent: '#26A17B',
    activeBtnClass: 'bg-[#26A17B] text-white font-semibold',
    networkLabel: 'SOLANA SPL',
    networkTone: 'info',
    amount: '25.00',
    numeric: 25,
    subLabel: 'USDT (SPL Token on Solana)',
    addressLabel: 'Solana Receiving Address (USDT)',
    address: 'DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71',
    qrPending:
      'solana:DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71?amount=25.00&spl-token=Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB',
    qrUnderpaid:
      'solana:DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71?amount=15.00&spl-token=Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB',
    underpaidPaid: '10.00',
    underpaidRemaining: '15.00',
    overpaidReceived: '30.00',
    overpaidExcess: '+5.00',
    invoiceId: 'inv_usdt_8a24e1c9d052'
  },
  HYPE: {
    chain: 'hyperevm',
    accent: '#97FCE4',
    activeBtnClass: 'bg-[#97FCE4] text-slate-950 font-semibold',
    networkLabel: 'HYPEREVM',
    networkTone: 'neutral',
    amount: '0.360000',
    numeric: 0.36,
    subLabel: 'Native HYPE on HyperEVM',
    addressLabel: 'HyperEVM Receiving Address (HYPE)',
    address: '0x67f5de022A50B9677E9EeC21cfC54505ab89A9D9',
    qrPending: 'ethereum:0x67f5de022A50B9677E9EeC21cfC54505ab89A9D9@999',
    qrUnderpaid: 'ethereum:0x67f5de022A50B9677E9EeC21cfC54505ab89A9D9@999',
    underpaidPaid: '0.144000',
    underpaidRemaining: '0.216000',
    overpaidReceived: '0.450000',
    overpaidExcess: '+0.090000',
    invoiceId: 'inv_hype_5c17a0e4b918'
  }
};

export function InvoicePreviewCard() {
  const [asset, setAsset] = useState<PreviewAsset>('BTC');
  const [previewState, setPreviewState] = useState<PreviewState>('pending');
  const { market } = useLiveMarketRates();

  const cfg = PREVIEW_ASSETS[asset];
  const usdLabel = formatAssetUsd(asset, cfg.numeric, market);
  const progressPct = previewState === 'underpaid' ? 40 : 100;
  const zeroAmount = asset === 'BTC' ? '0.00000000' : asset === 'SOL' ? '0.000000000' : asset === 'HYPE' ? '0.000000' : '0.00';

  const receivedDisplay =
    previewState === 'underpaid'
      ? cfg.underpaidPaid
      : previewState === 'overpaid'
        ? cfg.overpaidReceived
        : cfg.amount;

  return (
    <div className="space-y-3">
      {/* Control toolbar */}
      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex items-center gap-2 rounded-full border border-[var(--border)] bg-[var(--surface)]/80 px-3 py-1 text-xs font-semibold text-[var(--fg)]">
            <Radio className="h-3.5 w-3.5 animate-pulse text-[#F7931A]" />
            Invoice Layout &amp; Preview
          </div>
          <div className="w-36">
            <Select
              value={previewState}
              onValueChange={(v) => setPreviewState(v as PreviewState)}
            >
              <SelectTrigger
                aria-label="Preview invoice state"
                className="h-8 w-full rounded-lg border-[var(--border)] bg-[var(--surface)] text-xs"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent position="popper">
                <SelectItem value="pending">Pending</SelectItem>
                <SelectItem value="underpaid">Underpaid</SelectItem>
                <SelectItem value="confirmed">Confirmed</SelectItem>
                <SelectItem value="overpaid">Overpaid</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1 rounded-xl border border-[var(--border)] bg-[var(--surface)]/70 p-1">
          {PREVIEW_ASSET_ORDER.map((a) => {
            const item = PREVIEW_ASSETS[a];
            const active = asset === a;
            return (
              <button
                key={a}
                type="button"
                onClick={() => setAsset(a)}
                className={cn(
                  'inline-flex flex-1 min-w-[72px] items-center justify-center gap-1.5 rounded-lg px-2 py-1.5 text-xs transition-colors cursor-pointer',
                  active
                    ? item.activeBtnClass
                    : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)]/60 hover:text-[var(--fg)]'
                )}
              >
                <ChainIcon chain={item.chain} size="sm" />
                <span>{a}</span>
              </button>
            );
          })}
        </div>
      </div>

      {/* Hosted Invoice Card Preview */}
      <div className="overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--surface)] shadow-2xl">
        <div
          className="px-5 py-4 border-b border-[var(--border)] flex items-center justify-between gap-2"
          style={{ borderTop: `4px solid ${cfg.accent}` }}
        >
          <div className="flex items-center gap-3 min-w-0">
            <ChainIcon chain={cfg.chain} size="lg" />
            <div className="min-w-0">
              <div className="font-semibold text-sm text-[var(--fg)] truncate">
                Acme Crypto Store
              </div>
              <div className="text-xs text-[var(--fg-muted)] truncate">
                Order Payment
              </div>
            </div>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            <Badge tone={cfg.networkTone}>{cfg.networkLabel}</Badge>
            <StatusBadge status={previewState} />
          </div>
        </div>

        <div className="p-5 space-y-4">
          <div className="text-center space-y-1">
            <div className="text-2xl sm:text-3xl font-semibold tracking-tight tabular-nums text-[var(--fg)]">
              {cfg.amount} {asset}
            </div>
            <div className="flex flex-wrap items-center justify-center gap-2 text-xs text-[var(--fg-muted)]">
              <span>{cfg.subLabel}</span>
              {usdLabel && (
                <span className="rounded-full border border-[var(--border)] bg-[var(--bg)] px-2 py-0.5 tabular-nums text-[var(--fg)]">
                  ≈ {usdLabel}
                </span>
              )}
            </div>
          </div>

          {previewState !== 'pending' && (
            <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3 space-y-2 text-xs">
              <div className="flex items-center justify-between">
                <span className="font-medium text-[var(--fg-muted)]">
                  Realtime Payment Progress
                </span>
                <span className="font-semibold tabular-nums text-[var(--fg)]">
                  {progressPct}%
                </span>
              </div>
              <div className="h-2 w-full rounded-full bg-[var(--surface-muted)] overflow-hidden">
                <div
                  className={cn(
                    'h-full transition-all duration-300',
                    previewState === 'overpaid'
                      ? 'bg-amber-400'
                      : previewState === 'confirmed'
                        ? 'bg-emerald-500'
                        : 'bg-[#F7931A]'
                  )}
                  style={{ width: `${progressPct}%` }}
                />
              </div>
              <div className="grid grid-cols-3 gap-1.5 pt-0.5 text-[11px]">
                <div className="rounded-lg border border-[var(--border)] px-2 py-1.5">
                  <div className="text-[var(--fg-muted)]">Required</div>
                  <div className="font-semibold tabular-nums text-[var(--fg)] truncate">
                    {cfg.amount} {asset}
                  </div>
                </div>
                <div className="rounded-lg border border-[var(--border)] px-2 py-1.5">
                  <div className="text-[var(--fg-muted)]">Received</div>
                  <div className="font-semibold tabular-nums text-emerald-400 truncate">
                    {receivedDisplay} {asset}
                  </div>
                </div>
                <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2 py-1.5">
                  <div className="text-amber-300">
                    {previewState === 'overpaid' ? 'Overpaid' : 'Remaining'}
                  </div>
                  <div className="font-semibold tabular-nums text-amber-300 truncate">
                    {previewState === 'overpaid'
                      ? `${cfg.overpaidExcess} ${asset}`
                      : previewState === 'underpaid'
                        ? `${cfg.underpaidRemaining} ${asset}`
                        : `${zeroAmount} ${asset}`}
                  </div>
                </div>
              </div>
            </div>
          )}

          {(previewState === 'pending' || previewState === 'underpaid') && (
            <div className="flex flex-col items-center gap-2.5">
              <QrCodeBox
                value={previewState === 'underpaid' ? cfg.qrUnderpaid : cfg.qrPending}
                size={136}
              />
              <div className="flex items-center gap-1.5 text-xs text-[var(--fg-muted)] tabular-nums">
                <Clock className="h-3.5 w-3.5" />
                <span>
                  {previewState === 'underpaid'
                    ? `Scan QR for remaining ${cfg.underpaidRemaining} ${asset} · 14:39`
                    : 'Quote expires in 14:39'}
                </span>
              </div>
            </div>
          )}

          {previewState === 'confirmed' && (
            <Alert tone="success" title="Payment Confirmed on Blockchain">
              Full {asset} payment ({cfg.amount} {asset}) received and confirmed on-chain.
              Redirecting to merchant success URL if configured.
            </Alert>
          )}

          {previewState === 'overpaid' && (
            <Alert tone="warning" title="Overpayment Detected">
              Received {cfg.overpaidReceived} {asset} for a {cfg.amount} {asset} invoice (
              {cfg.overpaidExcess} {asset} excess).
            </Alert>
          )}

          <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3 space-y-1.5">
            <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--fg-muted)]">
              <span className="truncate">{cfg.addressLabel}</span>
              <CopyButton value={cfg.address} label="Copy" />
            </div>
            <div className="font-mono text-xs break-all text-[var(--fg)]">
              {cfg.address}
            </div>
          </div>

          <div className="flex items-center justify-between gap-2 border-t border-[var(--border)] pt-2.5 text-[11px] text-[var(--fg-muted)]">
            <span className="font-mono truncate">Invoice ID: {cfg.invoiceId}</span>
            <span className="shrink-0">Non-Custodial · Live SSE</span>
          </div>
        </div>
      </div>
    </div>
  );
}
