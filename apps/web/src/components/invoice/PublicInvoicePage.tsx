'use client';

import React, { use, useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Clock, AlertTriangle, ExternalLink, Zap } from 'lucide-react';
import { apiRequest } from '@/lib/api/client';
import { formatAssetUsd, useLiveMarketRates } from '@/lib/api/market';
import { ChainIcon } from '@/components/ui/ChainIcon';
import { formatBtcFromSats, formatSats, shortHash } from '@/lib/utils';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CopyButton,
  QrCodeBox,
  StatusBadge
} from '@/components/ui/primitives';

interface CheckoutPayload {
  invoice: {
    id: string;
    external_id: string;
    description: string;
    chain?: 'bitcoin' | 'solana' | 'hyperevm';
    asset?: string;
    network: string;
    // Bitcoin fields
    required_sats?: number;
    btc_amount?: string;
    received_sats?: number;
    received_btc?: string;
    confirmed_sats?: number;
    confirmed_btc?: string;
    remaining_sats?: number;
    remaining_btc?: string;
    overpaid_sats?: number;
    overpaid_btc?: string;
    required_confirmations?: number;
    script_type?: string;
    payments?: Array<{
      id: string;
      txid: string;
      amount_sats: number;
      confirmations: number;
      status: string;
    }>;
    // Solana fields
    token_mint?: string;
    decimals?: number;
    amount_display?: string;
    expected_units?: number;
    received_units?: number;
    received_display?: string;
    remaining_units?: number;
    remaining_display?: string;
    overpaid_units?: number;
    overpaid_display?: string;
    tx_id?: string;
    settlement_policy?: string;
    confirmed_at?: string | null;
    settled_at?: string | null;
    // Common
    deposit_address: string;
    qr?: string;
    invoice_url?: string;
    status: string;
    success_url: string;
    cancel_url: string;
    expires_at: string;
  };
  branding: {
    display_name: string;
    logo_url: string;
    primary_color: string;
    accent_color: string;
    support_email: string;
  };
}

function sanitizeHttpUrl(raw?: string | null): string | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  if (!trimmed || trimmed.startsWith('//')) return null;
  try {
    const u = new URL(trimmed);
    if (u.protocol === 'https:' || u.protocol === 'http:') {
      return u.toString();
    }
  } catch {
    return null;
  }
  return null;
}

function getSafeParentOrigin(): string {
  if (typeof window === 'undefined') return '';
  try {
    if (document.referrer) {
      const refOrigin = new URL(document.referrer).origin;
      if (refOrigin === window.location.origin || refOrigin.startsWith('http://localhost:') || refOrigin.startsWith('http://127.0.0.1:')) {
        return refOrigin;
      }
    }
  } catch {
    // Fallback to same origin
  }
  return window.location.origin;
}

export function PublicInvoicePage({
  params
}: {
  params: Promise<{ invoiceId: string }>;
}) {
  const { invoiceId } = use(params);
  const queryClient = useQueryClient();
  const [secondsLeft, setSecondsLeft] = useState<number>(0);
  const [regtestBusy, setRegtestBusy] = useState(false);
  const [isSnapEmbed, setIsSnapEmbed] = useState(false);
  const { market } = useLiveMarketRates();

  useEffect(() => {
    if (typeof window !== 'undefined') {
      const searchParams = new URLSearchParams(window.location.search);
      setIsSnapEmbed(searchParams.get('embed') === 'snap');
    }
  }, []);

  const { data, isLoading, isError } = useQuery({
    queryKey: ['public-checkout', invoiceId],
    queryFn: () => apiRequest<CheckoutPayload>(`/api/v1/checkout/${invoiceId}`),
    refetchInterval: 4000
  });

  useEffect(() => {
    if (!data?.invoice?.id) return;
    const es = new EventSource(`/api/v1/checkout/${data.invoice.id}/events`);
    es.addEventListener('invoice.updated', () => {
      void queryClient.invalidateQueries({ queryKey: ['public-checkout', invoiceId] });
      void queryClient.refetchQueries({ queryKey: ['public-checkout', invoiceId] });
    });
    return () => es.close();
  }, [data?.invoice?.id, invoiceId, queryClient]);

  useEffect(() => {
    if (!data?.invoice?.expires_at) return;
    const update = () => {
      const diff = Math.max(
        0,
        Math.floor((new Date(data.invoice.expires_at).getTime() - Date.now()) / 1000)
      );
      setSecondsLeft(diff);
    };
    update();
    const t = setInterval(update, 1000);
    return () => clearInterval(t);
  }, [data?.invoice?.expires_at]);

  useEffect(() => {
    if (!isSnapEmbed || typeof window === 'undefined' || window.parent === window) return;
    if (!data?.invoice?.id) return;
    const inv = data.invoice;
    const reqSats = inv.required_sats ?? 0;
    const recSats = inv.received_sats ?? 0;
    const remSats = inv.remaining_sats ?? Math.max(0, reqSats - recSats);
    const overSats = inv.overpaid_sats ?? Math.max(0, recSats - reqSats);
    window.parent.postMessage(
      {
        source: 'btc-gateway-snap',
        event: 'invoice_status',
        invoice_id: inv.id,
        chain: inv.chain ?? 'bitcoin',
        asset: inv.asset ?? 'BTC',
        status: inv.status,
        required_sats: reqSats,
        received_sats: recSats,
        received_btc: inv.received_btc ?? formatBtcFromSats(recSats),
        confirmed_sats: inv.confirmed_sats ?? 0,
        remaining_sats: remSats,
        remaining_btc: inv.remaining_btc ?? formatBtcFromSats(remSats),
        overpaid_sats: overSats,
        overpaid_btc: inv.overpaid_btc ?? formatBtcFromSats(overSats)
      },
      getSafeParentOrigin()
    );
  }, [
    isSnapEmbed,
    data?.invoice?.id,
    data?.invoice?.chain,
    data?.invoice?.asset,
    data?.invoice?.status,
    data?.invoice?.required_sats,
    data?.invoice?.received_sats,
    data?.invoice?.received_btc,
    data?.invoice?.confirmed_sats,
    data?.invoice?.remaining_sats,
    data?.invoice?.remaining_btc,
    data?.invoice?.overpaid_sats,
    data?.invoice?.overpaid_btc
  ]);

  const handleRegtestPay = async (mineBlocks: number, customAmountBtc?: string) => {
    if (!data) return;
    setRegtestBusy(true);
    try {
      const reqSats = data.invoice.required_sats ?? 0;
      const recSats = data.invoice.received_sats ?? 0;
      const rem = data.invoice.remaining_sats ?? Math.max(0, reqSats - recSats);
      const defaultAmt = rem > 0 ? (data.invoice.remaining_btc ?? formatBtcFromSats(rem)) : (data.invoice.btc_amount ?? '0');
      await apiRequest('/api/v1/regtest/faucet', {
        method: 'POST',
        body: JSON.stringify({
          address: data.invoice.deposit_address,
          amount_btc: customAmountBtc || defaultAmt,
          mine_blocks: mineBlocks
        })
      });
      await queryClient.invalidateQueries({ queryKey: ['public-checkout', invoiceId] });
      await queryClient.refetchQueries({ queryKey: ['public-checkout', invoiceId] });
    } finally {
      setRegtestBusy(false);
    }
  };

  if (isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] text-sm text-[var(--fg-muted)]">
        Loading invoice...
      </div>
    );
  }

  if (isError || !data) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] p-4">
        <Card className="max-w-md w-full p-6 text-center space-y-3">
          <AlertTriangle className="h-8 w-8 text-amber-400 mx-auto" />
          <h1 className="text-lg font-semibold">Invoice Not Found</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            This payment invoice link does not exist or is invalid.
          </p>
        </Card>
      </div>
    );
  }

  const { invoice, branding } = data;
  const isSolana = invoice.chain === 'solana';
  const isHyperEVM = invoice.chain === 'hyperevm';
  const accent = branding.accent_color || '#F7931A';
  const mins = Math.floor(secondsLeft / 60);
  const secs = secondsLeft % 60;
  const safeLogoUrl = sanitizeHttpUrl(branding.logo_url);
  const safeSuccessUrl = sanitizeHttpUrl(invoice.success_url);
  const safeCancelUrl = sanitizeHttpUrl(invoice.cancel_url);

  if (isSolana || isHyperEVM) {
    const asset = invoice.asset || (isHyperEVM ? 'HYPE' : 'SOL');
    const expectedUnits = invoice.expected_units ?? 0;
    const receivedUnits = invoice.received_units ?? 0;
    const amountDisplay = invoice.amount_display ?? '0';
    const receivedDisplay = invoice.received_display ?? '0';
    const remainingDisplay = invoice.remaining_display ?? '0';
    const overpaidUnits = invoice.overpaid_units ?? Math.max(0, receivedUnits - expectedUnits);
    const overpaidDisplay = invoice.overpaid_display ?? '0';
    const solProgress = expectedUnits > 0 ? Math.min(100, Math.round((receivedUnits / expectedUnits) * 100)) : 0;
    const solQrUri =
      invoice.qr ||
      (isHyperEVM
        ? `ethereum:${invoice.deposit_address}@${invoice.network === 'mainnet' ? 999 : 998}`
        : asset !== 'SOL' && invoice.token_mint
          ? `solana:${invoice.deposit_address}?amount=${amountDisplay}&spl-token=${invoice.token_mint}`
          : `solana:${invoice.deposit_address}?amount=${amountDisplay}`);
    const solscanUrl = invoice.tx_id
      ? isHyperEVM
        ? `https://${invoice.network === 'mainnet' ? '' : 'testnet.'}purrsec.com/tx/${encodeURIComponent(invoice.tx_id)}`
        : `https://solscan.io/tx/${encodeURIComponent(invoice.tx_id)}${invoice.network === 'devnet' ? '?cluster=devnet' : ''}`
      : null;

    return (
      <div
        className={
          isSnapEmbed
            ? 'min-h-0 bg-[var(--bg)] p-3 flex items-start justify-center'
            : 'min-h-screen bg-[var(--bg)] px-4 py-10 flex items-center justify-center'
        }
      >
        <div className="w-full max-w-lg space-y-5">
          <Card className="overflow-hidden">
            <div
              className="px-6 py-5 border-b border-[var(--border)] flex items-center justify-between gap-2"
              style={{ borderTop: `4px solid ${accent}` }}
            >
              <div className="flex items-center gap-3 min-w-0">
                {safeLogoUrl ? (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={safeLogoUrl}
                    alt={branding.display_name}
                    className="h-9 w-9 rounded-lg object-cover border border-[var(--border)]"
                  />
                ) : (
                  <ChainIcon chain={isHyperEVM ? 'hyperevm' : asset === 'USDC' ? 'usdc' : asset === 'USDT' ? 'usdt' : 'solana'} size="lg" />
                )}
                <div className="min-w-0">
                  <div className="font-semibold text-sm truncate">{branding.display_name}</div>
                  <div className="text-xs text-[var(--fg-muted)] truncate">
                    {invoice.description || invoice.external_id || invoice.id}
                  </div>
                </div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <Badge tone="info">{isHyperEVM ? `HYPEREVM ${invoice.network.toUpperCase()}` : `SOLANA ${invoice.network.toUpperCase()}`}</Badge>
                <StatusBadge status={invoice.status} />
              </div>
            </div>

            <CardContent className="pt-6 space-y-6">
              <div className="text-center space-y-1">
                <div className="text-3xl font-semibold tracking-tight tabular-nums">
                  {amountDisplay} {asset}
                </div>
                <div className="text-xs text-[var(--fg-muted)] flex items-center justify-center gap-2">
                  <span>{isHyperEVM ? 'Native HYPE on HyperEVM' : asset !== 'SOL' ? `${asset} (SPL Token on Solana)` : 'Native SOL on Solana'}</span>
                  {formatAssetUsd(asset, Number(amountDisplay), market) && (
                    <span className="rounded-full border border-[var(--border)] px-2 py-0.5 tabular-nums text-[var(--fg)]">
                      ≈ {formatAssetUsd(asset, Number(amountDisplay), market)}
                    </span>
                  )}
                </div>
              </div>

              {receivedUnits > 0 && (
                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2.5 text-xs">
                  <div className="flex items-center justify-between">
                    <span className="font-medium text-[var(--fg-muted)]">Realtime Payment Progress</span>
                    <span className="font-semibold tabular-nums">{solProgress}%</span>
                  </div>
                  <div className="h-2 w-full rounded-full bg-[var(--surface-muted)] overflow-hidden">
                    <div
                      className={
                        overpaidUnits > 0
                          ? 'h-full bg-amber-400 transition-all duration-300'
                          : receivedUnits >= expectedUnits
                            ? 'h-full bg-emerald-500 transition-all duration-300'
                            : 'h-full bg-violet-500 transition-all duration-300'
                      }
                      style={{ width: `${solProgress}%` }}
                    />
                  </div>
                  <div className="grid grid-cols-3 gap-2 pt-1">
                    <div className="rounded-lg border border-[var(--border)] px-2.5 py-2">
                      <div className="text-[11px] text-[var(--fg-muted)]">Required</div>
                      <div className="font-semibold tabular-nums">{amountDisplay} {asset}</div>
                    </div>
                    <div className="rounded-lg border border-[var(--border)] px-2.5 py-2">
                      <div className="text-[11px] text-[var(--fg-muted)]">Received</div>
                      <div className="font-semibold text-emerald-400 tabular-nums">{receivedDisplay} {asset}</div>
                    </div>
                    <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-2">
                      <div className="text-[11px] text-amber-300">{overpaidUnits > 0 ? 'Overpaid' : 'Remaining'}</div>
                      <div className="font-semibold text-amber-300 tabular-nums">
                        {overpaidUnits > 0 ? `+${overpaidDisplay}` : remainingDisplay} {asset}
                      </div>
                    </div>
                  </div>
                </div>
              )}

              {invoice.status === 'settled' || invoice.status === 'confirmed' ? (
                <Alert tone="success" title="Payment Confirmed on Solana">
                  <div className="flex items-center gap-2">
                    <CheckCircle2 className="h-4 w-4 shrink-0" />
                    <span>
                      Received {receivedDisplay} {asset} on Solana ({invoice.settlement_policy || 'confirmed'}).
                    </span>
                  </div>
                  {safeSuccessUrl && (
                    <div className="mt-3">
                      <a href={safeSuccessUrl} rel="noopener noreferrer" className="inline-flex items-center gap-1 underline font-medium">
                        Return to Merchant <ExternalLink className="h-3.5 w-3.5" />
                      </a>
                    </div>
                  )}
                </Alert>
              ) : invoice.status === 'overpaid' ? (
                <Alert tone="warning" title="Payment Confirmed — Overpaid">
                  Received {receivedDisplay} {asset} (excess +{overpaidDisplay} {asset}).
                  {safeSuccessUrl && (
                    <div className="mt-3">
                      <a href={safeSuccessUrl} rel="noopener noreferrer" className="inline-flex items-center gap-1 underline font-medium">
                        Return to Merchant <ExternalLink className="h-3.5 w-3.5" />
                      </a>
                    </div>
                  )}
                </Alert>
              ) : invoice.status === 'expired' ? (
                <Alert tone="danger" title="Invoice Expired">
                  The quote window expired before payment was detected. Request a new invoice from {branding.display_name}.
                </Alert>
              ) : (
                <>
                  {invoice.status === 'underpaid' && (
                    <Alert tone="warning" title="Underpaid">
                      Received {receivedDisplay} {asset}. Please send the remaining {remainingDisplay} {asset} to complete payment.
                    </Alert>
                  )}

                  <div className="flex flex-col items-center gap-4">
                    <QrCodeBox value={solQrUri} />
                    <div className="flex items-center gap-1.5 text-xs text-[var(--fg-muted)]">
                      <Clock className="h-3.5 w-3.5" />
                      <span>
                        Quote expires in{' '}
                        <span className="font-semibold tabular-nums text-[var(--fg)]">
                          {String(mins).padStart(2, '0')}:{String(secs).padStart(2, '0')}
                        </span>
                      </span>
                    </div>
                  </div>

                  <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2">
                    <div className="flex items-center justify-between text-xs text-[var(--fg-muted)]">
                      <span>Solana Receiving Address ({asset})</span>
                      <CopyButton value={invoice.deposit_address} label="Copy Address" />
                    </div>
                    <div className="font-mono text-xs break-all text-[var(--fg)]" data-testid="checkout-deposit-address">
                      {invoice.deposit_address}
                    </div>
                  </div>

                  {invoice.status === 'pending_confirmation' && (
                    <Alert tone="info" title="Incoming Solana Payment Detected">
                      Waiting for on-chain confirmation ({invoice.settlement_policy || 'confirmed'}).
                    </Alert>
                  )}
                </>
              )}

              {invoice.tx_id && (
                <div className="border-t border-[var(--border)] pt-4 flex items-center justify-between text-xs">
                  <span className="text-[var(--fg-muted)]">Transaction Signature</span>
                  <span className="inline-flex items-center gap-1.5 font-mono">
                    {shortHash(invoice.tx_id, 8, 6)}
                    {solscanUrl && (
                      <a href={solscanUrl} target="_blank" rel="noreferrer" className="text-violet-400 hover:underline inline-flex items-center gap-1">
                        Solscan <ExternalLink className="h-3 w-3" />
                      </a>
                    )}
                  </span>
                </div>
              )}

              <div className="flex items-center justify-between text-[11px] text-[var(--fg-muted)] pt-2 border-t border-[var(--border)]">
                <span>Invoice ID: {invoice.id}</span>
                {safeCancelUrl && (
                  <a href={safeCancelUrl} rel="noopener noreferrer" className="hover:underline">
                    Cancel &amp; Return
                  </a>
                )}
              </div>
            </CardContent>
          </Card>
        </div>
      </div>
    );
  }

  const reqSats = invoice.required_sats ?? 0;
  const recSats = invoice.received_sats ?? 0;
  const confSats = invoice.confirmed_sats ?? 0;
  const btcAmountStr = invoice.btc_amount ?? formatBtcFromSats(reqSats);
  const reqConfs = invoice.required_confirmations ?? 1;
  const scriptType = invoice.script_type ?? 'bip84';
  const remainingSats = invoice.remaining_sats ?? Math.max(0, reqSats - recSats);
  const overpaidSats = invoice.overpaid_sats ?? Math.max(0, recSats - reqSats);
  const receivedBtc = invoice.received_btc ?? formatBtcFromSats(recSats);
  const remainingBtc = invoice.remaining_btc ?? formatBtcFromSats(remainingSats);
  const overpaidBtc = invoice.overpaid_btc ?? formatBtcFromSats(overpaidSats);
  const progressPct = reqSats > 0 ? Math.min(100, Math.round((recSats / reqSats) * 100)) : 0;
  const isPartialPaid = recSats > 0 && remainingSats > 0;
  const qrAmountBtc = isPartialPaid ? remainingBtc : btcAmountStr;
  const qrUri = invoice.qr || `bitcoin:${invoice.deposit_address}?amount=${qrAmountBtc}`;
  const partialTargetSats = Math.max(1000, Math.floor((remainingSats > 0 ? remainingSats : reqSats) * 0.4));
  const overpayTargetSats =
    (remainingSats > 0 ? remainingSats : reqSats) + Math.max(1000, Math.round(reqSats * 0.25));
  const payments = invoice.payments ?? [];
  const maxConfs = payments.reduce((m, p) => Math.max(m, p.confirmations), 0);

  return (
    <div
      className={
        isSnapEmbed
          ? 'min-h-0 bg-[var(--bg)] p-3 flex items-start justify-center'
          : 'min-h-screen bg-[var(--bg)] px-4 py-10 flex items-center justify-center'
      }
    >
      <div className="w-full max-w-lg space-y-5">
        <Card className="overflow-hidden">
          <div
            className="px-6 py-5 border-b border-[var(--border)] flex items-center justify-between"
            style={{ borderTop: `4px solid ${accent}` }}
          >
            <div className="flex items-center gap-3">
              {safeLogoUrl ? (
                // eslint-disable-next-line @next/next/no-img-element
                <img
                  src={safeLogoUrl}
                  alt={branding.display_name}
                  className="h-9 w-9 rounded-lg object-cover border border-[var(--border)]"
                />
              ) : (
                <div
                  className="h-9 w-9 rounded-lg flex items-center justify-center font-bold text-slate-950"
                  style={{ backgroundColor: accent }}
                >
                  ₿
                </div>
              )}
              <div>
                <div className="font-semibold text-sm">{branding.display_name}</div>
                <div className="text-xs text-[var(--fg-muted)]">
                  {invoice.description || invoice.external_id || invoice.id}
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Badge tone="neutral">{invoice.network.toUpperCase()}</Badge>
              <StatusBadge status={invoice.status} />
            </div>
          </div>

          <CardContent className="pt-6 space-y-6">
            <div className="text-center space-y-1">
              <div className="text-3xl font-semibold tracking-tight tabular-nums">
                {btcAmountStr} BTC
              </div>
              <div className="text-xs text-[var(--fg-muted)] flex items-center justify-center gap-2">
                <span>{formatSats(reqSats)} sats</span>
                {formatAssetUsd('BTC', reqSats / 100_000_000, market) && (
                  <span className="rounded-full border border-[var(--border)] px-2 py-0.5 tabular-nums text-[var(--fg)]">
                    ≈ {formatAssetUsd('BTC', reqSats / 100_000_000, market)}
                  </span>
                )}
              </div>
            </div>

            {recSats > 0 && (
              <div
                className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2.5 text-xs"
                data-testid="payment-progress-panel"
              >
                <div className="flex items-center justify-between">
                  <span className="font-medium text-[var(--fg-muted)]">Realtime Payment Progress</span>
                  <span className="font-semibold tabular-nums">{progressPct}%</span>
                </div>
                <div className="h-2 w-full rounded-full bg-[var(--surface-muted)] overflow-hidden">
                  <div
                    className={
                      overpaidSats > 0
                        ? 'h-full bg-amber-400 transition-all duration-300'
                        : remainingSats === 0
                          ? 'h-full bg-emerald-500 transition-all duration-300'
                          : 'h-full bg-[#F7931A] transition-all duration-300'
                    }
                    style={{ width: `${progressPct}%` }}
                  />
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 pt-1">
                  <div className="rounded-lg border border-[var(--border)] px-2.5 py-2">
                    <div className="text-[11px] text-[var(--fg-muted)]">Total Tagihan</div>
                    <div className="font-semibold tracking-tight tabular-nums">{btcAmountStr} BTC</div>
                    <div className="text-[11px] text-[var(--fg-muted)] tabular-nums">
                      {formatSats(reqSats)} sats
                    </div>
                  </div>
                  <div className="rounded-lg border border-[var(--border)] px-2.5 py-2">
                    <div className="text-[11px] text-[var(--fg-muted)]">Sudah Terbayar</div>
                    <div className="font-semibold tracking-tight text-emerald-400 tabular-nums">{receivedBtc} BTC</div>
                    <div className="text-[11px] text-[var(--fg-muted)] tabular-nums">
                      {formatSats(recSats)} sats ({formatSats(confSats)} conf)
                    </div>
                  </div>
                  {overpaidSats > 0 ? (
                    <div
                      className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-2"
                      data-testid="checkout-overpaid-box"
                    >
                      <div className="text-[11px] text-amber-300">Kelebihan Bayar (Overpaid)</div>
                      <div className="font-semibold tracking-tight text-amber-300 tabular-nums">
                        +{overpaidBtc} BTC
                      </div>
                      <div className="text-[11px] text-amber-200/80 tabular-nums">
                        +{formatSats(overpaidSats)} sats
                      </div>
                    </div>
                  ) : (
                    <div
                      className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-2"
                      data-testid="checkout-remaining-box"
                    >
                      <div className="text-[11px] text-amber-300">Sisa Harus Dibayar</div>
                      <div className="font-semibold tracking-tight text-amber-300 tabular-nums">
                        {remainingBtc} BTC
                      </div>
                      <div className="text-[11px] text-amber-200/80 tabular-nums">
                        {formatSats(remainingSats)} sats
                      </div>
                    </div>
                  )}
                </div>
              </div>
            )}

            {invoice.status === 'overpaid' ? (
              <Alert tone="warning" title="Payment Confirmed — Overpaid">
                <div className="flex items-center gap-2">
                  <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
                  <span>
                    Received {receivedBtc} BTC ({formatSats(recSats)} sats) of {btcAmountStr} BTC required ({maxConfs}/
                    {reqConfs} confirmations). Excess overpaid: +{overpaidBtc} BTC (+{formatSats(overpaidSats)} sats).
                  </span>
                </div>
                {safeSuccessUrl && (
                  <div className="mt-3">
                    <a
                      href={safeSuccessUrl}
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 underline font-medium"
                    >
                      Return to Merchant <ExternalLink className="h-3.5 w-3.5" />
                    </a>
                  </div>
                )}
              </Alert>
            ) : invoice.status === 'confirmed' ? (
              <Alert tone="success" title="Payment Confirmed">
                <div className="flex items-center gap-2">
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span>
                    Received {formatSats(confSats)} sats on-chain ({maxConfs}/
                    {reqConfs} confirmations).
                  </span>
                </div>
                {safeSuccessUrl && (
                  <div className="mt-3">
                    <a
                      href={safeSuccessUrl}
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 underline font-medium"
                    >
                      Return to Merchant <ExternalLink className="h-3.5 w-3.5" />
                    </a>
                  </div>
                )}
              </Alert>
            ) : invoice.status === 'expired' ? (
              <Alert tone="danger" title="Invoice Expired">
                The quote window expired before payment was detected. Do not send funds to this address; request a fresh invoice link from {branding.display_name}.
              </Alert>
            ) : invoice.status === 'late_payment' ? (
              <Alert tone="warning" title="Late Payment Detected">
                A payment arrived after the quote expired. Contact {branding.support_email || branding.display_name} with invoice reference {invoice.id}.
              </Alert>
            ) : (
              <>
                {invoice.status === 'underpaid' && (
                  <Alert tone="warning" title="Pembayaran Sebagian (Underpaid)">
                    Sudah terbayar {receivedBtc} BTC ({formatSats(recSats)} sats) dari {btcAmountStr} BTC ({formatSats(reqSats)} sats). Silakan kirim sisa kekurangan sebesar{' '}
                    <span className="font-semibold tabular-nums">
                      {remainingBtc} BTC ({formatSats(remainingSats)} sats)
                    </span>{' '}
                    ke alamat di bawah ini.
                  </Alert>
                )}

                <div className="flex flex-col items-center gap-4">
                  <QrCodeBox value={qrUri} />
                  {isPartialPaid && (
                    <div className="text-xs font-medium text-amber-300">
                      QR Code untuk Sisa Pembayaran: {remainingBtc} BTC ({formatSats(remainingSats)} sats)
                    </div>
                  )}
                  <div className="flex items-center gap-1.5 text-xs text-[var(--fg-muted)]">
                    <Clock className="h-3.5 w-3.5" />
                    <span>
                      Quote expires in{' '}
                      <span className="font-semibold tabular-nums text-[var(--fg)]">
                        {String(mins).padStart(2, '0')}:{String(secs).padStart(2, '0')}
                      </span>
                    </span>
                  </div>
                </div>

                <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2">
                  <div className="flex items-center justify-between text-xs text-[var(--fg-muted)]">
                    <span>Unique Deposit Address ({scriptType.toUpperCase()})</span>
                    <CopyButton value={invoice.deposit_address} label="Copy Address" />
                  </div>
                  <div
                    className="font-mono text-xs break-all text-[var(--fg)]"
                    data-testid="checkout-deposit-address"
                  >
                    {invoice.deposit_address}
                  </div>
                </div>

                {(invoice.status === 'detected' || invoice.status === 'confirming') && (
                  <Alert tone={overpaidSats > 0 ? 'warning' : 'info'} title={overpaidSats > 0 ? 'Incoming Overpayment Detected' : 'Incoming Bitcoin Detected'}>
                    {overpaidSats > 0 ? (
                      <>
                        Terdeteksi {receivedBtc} BTC ({formatSats(recSats)} sats) — melebihi tagihan sebesar +{overpaidBtc} BTC (+{formatSats(overpaidSats)} sats). Confirmations: {maxConfs}/
                        {reqConfs}.
                      </>
                    ) : isPartialPaid ? (
                      <>
                        Pembayaran sebagian terdeteksi: {receivedBtc} BTC ({formatSats(recSats)} sats). Sisa kekurangan: {remainingBtc} BTC ({formatSats(remainingSats)} sats). Confirmations: {maxConfs}/
                        {reqConfs}.
                      </>
                    ) : (
                      <>
                        Detected {formatSats(recSats)} sats • Confirmations: {maxConfs}/
                        {reqConfs}. Waiting for block confirmation...
                      </>
                    )}
                  </Alert>
                )}
              </>
            )}

            {payments.length > 0 && (
              <div className="border-t border-[var(--border)] pt-4 space-y-2">
                <div className="text-xs font-medium text-[var(--fg-muted)]">Detected Transactions</div>
                {payments.map((p) => (
                  <div
                    key={p.id}
                    className="flex items-center justify-between text-xs rounded-lg bg-[var(--surface-muted)] px-3 py-2"
                  >
                    <span className="font-mono truncate max-w-[200px]">{p.txid}</span>
                    <span className="tabular-nums">
                      {formatSats(p.amount_sats)} sats ({p.confirmations} conf)
                    </span>
                  </div>
                ))}
              </div>
            )}

            {invoice.network === 'regtest' &&
              invoice.status !== 'confirmed' &&
              invoice.status !== 'overpaid' &&
              invoice.status !== 'expired' && (
                <div className="rounded-xl border border-dashed border-[#F7931A]/50 bg-[#F7931A]/5 p-3.5 space-y-2">
                  <div className="flex items-center gap-1.5 text-xs font-medium text-[#F7931A]">
                    <Zap className="h-3.5 w-3.5" /> Regtest Live Payment Helper
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={regtestBusy}
                      onClick={() => handleRegtestPay(1, formatBtcFromSats(partialTargetSats))}
                    >
                      Pay Partial 40% (Underpaid)
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={regtestBusy}
                      onClick={() => handleRegtestPay(0)}
                    >
                      Send Mempool Tx (0-conf)
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      disabled={regtestBusy}
                      onClick={() => handleRegtestPay(1)}
                    >
                      Pay & Mine 1 Block (Real Regtest Tx)
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={regtestBusy}
                      onClick={() => handleRegtestPay(1, formatBtcFromSats(overpayTargetSats))}
                    >
                      Pay Overpaid (+25%)
                    </Button>
                  </div>
                </div>
              )}

            <div className="flex items-center justify-between text-[11px] text-[var(--fg-muted)] pt-2 border-t border-[var(--border)]">
              <span>Invoice ID: {invoice.id}</span>
              {safeCancelUrl && (
                <a href={safeCancelUrl} rel="noopener noreferrer" className="hover:underline">
                  Cancel & Return
                </a>
              )}
            </div>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
