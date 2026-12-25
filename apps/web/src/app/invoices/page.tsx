'use client';

import React, { useEffect, useMemo, useState } from 'react';
import Link from 'next/link';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Controller, useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { ExternalLink, FileText, Palette, Plus, Save } from 'lucide-react';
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
  Input,
  Label,
  Modal,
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
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from '@/components/ui/alert-dialog';
import { apiRequest } from '@/lib/api/client';
import {
  formatAssetUsd,
  formatMarketSource,
  formatUsd,
  useLiveMarketRates
} from '@/lib/api/market';
import type { InvoiceRecord } from '@/lib/api/schemas';
import { toast } from '@/lib/stores/toastStore';
import { cn, formatBtcFromSats, formatDateTime, formatSats, sanitizeDecimalInput, shortHash } from '@/lib/utils';

type CreateAssetOption = 'BTC' | 'SOL' | 'USDC' | 'USDT' | 'HYPE';

export interface MultiChainInvoiceItem {
  id: string;
  id_public: string;
  merchant_id: string;
  external_id: string;
  chain: 'bitcoin' | 'solana' | 'hyperevm';
  network: string;
  asset: string;
  token_mint?: string;
  decimals: number;
  expected_amount_units: number;
  received_amount_units: number;
  expected_amount: string;
  receiving_address: string;
  tx_id?: string;
  status: string;
  settlement_policy: string;
  description?: string;
  qr?: string;
  invoice_url?: string;
  expires_at: string;
  confirmed_at?: string | null;
  settled_at?: string | null;
  created_at: string;
}

interface SolanaWalletsResp {
  network: string;
  active_wallet?: {
    id: string;
    label: string;
    public_address: string;
    network: string;
  } | null;
  wallets: Array<{
    id: string;
    label: string;
    public_address: string;
    network: string;
  }>;
}

interface UnifiedInvoiceRow {
  key: string;
  public_id: string;
  external_id: string;
  chain: 'bitcoin' | 'solana' | 'hyperevm';
  asset: string;
  network: string;
  amount_label: string;
  sub_label: string;
  address: string;
  status: string;
  expires_at: string;
  created_at: string;
  invoice_url: string;
  qr?: string;
  btc?: InvoiceRecord;
  sol?: MultiChainInvoiceItem;
}

const CreateInvoiceSchema = z.object({
  external_id: z.string().max(120).optional(),
  amount: z.string().min(1, 'Amount is required'),
  description: z.string().max(300).optional(),
  script_type: z.enum(['bip84', 'bip86']),
  success_url: z.string().optional(),
  cancel_url: z.string().optional()
});

type CreateInvoiceForm = z.infer<typeof CreateInvoiceSchema>;

interface BrandingResp {
  branding: {
    merchant_id: string;
    name: string;
    default_currency: 'BTC';
    required_confirmations: number;
    quote_validity_minutes: number;
    display_name: string;
    logo_url: string;
    primary_color: string;
    accent_color: string;
    support_email: string;
  };
}

function formatSolUnits(units: number, decimals: number): string {
  const safeDec = Math.max(0, Math.min(18, decimals || 9));
  const neg = units < 0;
  const abs = BigInt(Math.trunc(Math.abs(units)));
  const scale = 10n ** BigInt(safeDec);
  const whole = abs / scale;
  const frac = (abs % scale).toString().padStart(safeDec, '0');
  return `${neg ? '-' : ''}${whole}.${frac}`;
}

export default function InvoicesPage() {
  const queryClient = useQueryClient();
  const [activeTab, setActiveTab] = useState<'invoices' | 'branding'>('invoices');
  const [selectedAsset, setSelectedAsset] = useState<CreateAssetOption>('BTC');
  const [chainFilter, setChainFilter] = useState<'all' | 'bitcoin' | 'solana'>('all');
  const [statusFilter, setStatusFilter] = useState('');
  const [selectedRow, setSelectedRow] = useState<UnifiedInvoiceRow | null>(null);
  const [createErr, setCreateErr] = useState('');
  const [pendingCreateValues, setPendingCreateValues] = useState<CreateInvoiceForm | null>(null);
  const [creatingInvoice, setCreatingInvoice] = useState(false);
  const { market, streamConnected: ratesStreamConnected } = useLiveMarketRates();

  const { data: btcData } = useQuery({
    queryKey: ['invoices', statusFilter],
    queryFn: () =>
      apiRequest<{ invoices: InvoiceRecord[] }>(
        `/api/v1/invoices${statusFilter ? `?status=${encodeURIComponent(statusFilter)}` : ''}`
      )
  });

  const { data: solInvData } = useQuery({
    queryKey: ['multichain-invoices', 'all'],
    queryFn: () =>
      apiRequest<{ invoices: MultiChainInvoiceItem[] }>(
        '/api/v1/multi-chain/invoices'
      )
  });

  const { data: solWalletData } = useQuery({
    queryKey: ['solana-wallets'],
    queryFn: () => apiRequest<SolanaWalletsResp>('/api/v1/solana/wallets')
  });

  const activeSolWallet =
    solWalletData?.active_wallet !== undefined
      ? solWalletData.active_wallet
      : (solWalletData?.wallets?.[0] ?? null);

  const { data: brandingData } = useQuery({
    queryKey: ['merchant-branding'],
    queryFn: () => apiRequest<BrandingResp>('/api/v1/merchant/branding')
  });

  const [brandingForm, setBrandingForm] = useState({
    name: '',
    display_name: '',
    logo_url: '',
    primary_color: '#0F172A',
    accent_color: '#F7931A',
    support_email: '',
    default_currency: 'BTC' as const,
    required_confirmations: 1,
    quote_validity_minutes: 15
  });
  const [brandingSaved, setBrandingSaved] = useState(false);
  const [brandingErr, setBrandingErr] = useState('');

  useEffect(() => {
    if (brandingData?.branding) {
      setBrandingForm({
        name: brandingData.branding.name,
        display_name: brandingData.branding.display_name,
        logo_url: brandingData.branding.logo_url,
        primary_color: brandingData.branding.primary_color,
        accent_color: brandingData.branding.accent_color,
        support_email: brandingData.branding.support_email,
        default_currency: 'BTC',
        required_confirmations: brandingData.branding.required_confirmations,
        quote_validity_minutes: brandingData.branding.quote_validity_minutes
      });
    }
  }, [brandingData]);

  const {
    control,
    register,
    handleSubmit,
    reset,
    setValue,
    watch,
    formState: { errors, isSubmitting }
  } = useForm<CreateInvoiceForm>({
    resolver: zodResolver(CreateInvoiceSchema),
    defaultValues: {
      amount: '0.001',
      script_type: 'bip84',
      description: 'Order Payment'
    }
  });

  const watchedAmount = watch('amount');
  const watchedAmountNum = Number((watchedAmount ?? '').trim());
  const createFiatPreview =
    Number.isFinite(watchedAmountNum) && watchedAmountNum > 0
      ? formatAssetUsd(selectedAsset, watchedAmountNum, market)
      : '';
  const activeAssetPrice = market?.assets?.[selectedAsset];
  const spotPriceText =
    activeAssetPrice && activeAssetPrice.usd > 0 ? formatUsd(activeAssetPrice.usd) : '';
  const spotChange24h = activeAssetPrice?.change_24h_pct ?? 0;
  const isFeedLive = Boolean(market?.connected && ratesStreamConnected);

  const handleAssetChange = (asset: CreateAssetOption) => {
    setSelectedAsset(asset);
    setCreateErr('');
    if (asset === 'BTC') setValue('amount', '0.001');
    else if (asset === 'SOL') setValue('amount', '0.1');
    else if (asset === 'HYPE') setValue('amount', '0.1');
    else setValue('amount', '10.00');
  };

  const getCheckoutUrl = (publicId: string, provided?: string) => {
    if (provided) return provided;
    const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:3000';
    return `${origin}/checkout/${publicId}`;
  };

  const onSubmit = (values: CreateInvoiceForm) => {
    setCreateErr('');
    const num = Number((values.amount ?? '').trim());
    if (!Number.isFinite(num) || num <= 0) {
      setCreateErr('Amount must be a positive number.');
      return;
    }
    setPendingCreateValues(values);
  };

  const executeCreateInvoice = async (values: CreateInvoiceForm) => {
    setCreateErr('');
    setCreatingInvoice(true);
    try {
      const fiatHint = formatAssetUsd(selectedAsset, Number((values.amount ?? '').trim()), market);
      if (selectedAsset === 'BTC') {
        const res = await apiRequest<{ invoice: InvoiceRecord }>('/api/v1/invoices', {
          method: 'POST',
          body: JSON.stringify(values)
        });
        reset({
          amount: '',
          script_type: values.script_type,
          description: '',
          external_id: ''
        });
        await queryClient.invalidateQueries({ queryKey: ['invoices'] });
        await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
        const inv = res.invoice;
        setPendingCreateValues(null);
        toast({
          title: 'Invoice Created',
          description: `${inv.btc_amount} BTC${fiatHint ? ` (≈ ${fiatHint})` : ''} • ${inv.public_id}`
        });
        setSelectedRow({
          key: `btc-${inv.id}`,
          public_id: inv.public_id,
          external_id: inv.external_id,
          chain: 'bitcoin',
          asset: 'BTC',
          network: inv.network,
          amount_label: `${inv.btc_amount} BTC`,
          sub_label: `${formatSats(inv.required_sats)} sats`,
          address: inv.deposit_address,
          status: inv.status,
          expires_at: inv.expires_at,
          created_at: inv.created_at,
          invoice_url: getCheckoutUrl(inv.public_id, inv.invoice_url),
          qr: inv.qr,
          btc: inv
        });
      } else {
        const targetChain = selectedAsset === 'HYPE' ? 'hyperevm' : 'solana';
        const res = await apiRequest<{ invoice: MultiChainInvoiceItem }>('/api/v1/invoices', {
          method: 'POST',
          body: JSON.stringify({
            chain: targetChain,
            asset: selectedAsset,
            amount: values.amount,
            external_id: values.external_id,
            description: values.description,
            success_url: values.success_url,
            cancel_url: values.cancel_url
          })
        });
        reset({
          amount: '',
          script_type: values.script_type,
          description: '',
          external_id: ''
        });
        await queryClient.invalidateQueries({ queryKey: ['multichain-invoices'] });
        await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
        const inv = res.invoice;
        setPendingCreateValues(null);
        toast({
          title: 'Invoice Created',
          description: `${inv.expected_amount} ${inv.asset}${fiatHint ? ` (≈ ${fiatHint})` : ''} • ${inv.id_public}`
        });
        setSelectedRow({
          key: `${targetChain}-${inv.id}`,
          public_id: inv.id_public,
          external_id: inv.external_id,
          chain: targetChain,
          asset: inv.asset,
          network: inv.network,
          amount_label: `${inv.expected_amount} ${inv.asset}`,
          sub_label: targetChain === 'hyperevm' ? `HyperEVM ${inv.network.toUpperCase()}` : `Solana ${inv.network.toUpperCase()}`,
          address: inv.receiving_address,
          status: inv.status,
          expires_at: inv.expires_at,
          created_at: inv.created_at,
          invoice_url: getCheckoutUrl(inv.id_public, inv.invoice_url),
          qr: inv.qr,
          sol: inv
        });
      }
    } catch (err) {
      setPendingCreateValues(null);
      setCreateErr(err instanceof Error ? err.message : 'Failed to create invoice');
    } finally {
      setCreatingInvoice(false);
    }
  };

  const handleSaveBranding = async (e: React.FormEvent) => {
    e.preventDefault();
    setBrandingSaved(false);
    setBrandingErr('');
    try {
      await apiRequest('/api/v1/merchant/branding', {
        method: 'PUT',
        body: JSON.stringify(brandingForm)
      });
      setBrandingSaved(true);
      await queryClient.invalidateQueries({ queryKey: ['merchant-branding'] });
    } catch (err) {
      setBrandingErr(err instanceof Error ? err.message : 'Failed to update branding');
    }
  };

  const unifiedRows = useMemo<UnifiedInvoiceRow[]>(() => {
    const btcRows: UnifiedInvoiceRow[] = (btcData?.invoices ?? []).map((inv) => ({
      key: `btc-${inv.id}`,
      public_id: inv.public_id,
      external_id: inv.external_id,
      chain: 'bitcoin',
      asset: 'BTC',
      network: inv.network,
      amount_label: `${inv.btc_amount} BTC`,
      sub_label: `${formatSats(inv.required_sats)} sats`,
      address: inv.deposit_address,
      status: inv.status,
      expires_at: inv.expires_at,
      created_at: inv.created_at,
      invoice_url: getCheckoutUrl(inv.public_id, inv.invoice_url),
      qr: inv.qr,
      btc: inv
    }));

    const solRows: UnifiedInvoiceRow[] = (solInvData?.invoices ?? [])
      .filter((inv) => !statusFilter || inv.status.toLowerCase() === statusFilter.toLowerCase())
      .map((inv) => ({
        key: `${inv.chain}-${inv.id}`,
        public_id: inv.id_public,
        external_id: inv.external_id,
        chain: inv.chain,
        asset: inv.asset,
        network: inv.network,
        amount_label: `${inv.expected_amount} ${inv.asset}`,
        sub_label:
          inv.chain === 'hyperevm'
            ? 'HyperEVM Native'
            : inv.asset === 'USDC' || inv.asset === 'USDT'
              ? 'SPL Token'
              : 'Native SOL',
        address: inv.receiving_address,
        status: inv.status,
        expires_at: inv.expires_at,
        created_at: inv.created_at,
        invoice_url: getCheckoutUrl(inv.id_public, inv.invoice_url),
        qr: inv.qr,
        sol: inv
      }));

    return [...btcRows, ...solRows]
      .filter((row) => chainFilter === 'all' || row.chain === chainFilter)
      .sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime());
  }, [btcData?.invoices, solInvData?.invoices, chainFilter, statusFilter]);

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Invoices</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Create Bitcoin (BTC), Solana (SOL / USDC / USDT), and HyperEVM (HYPE) invoices with hosted <span className="font-mono">/checkout/{'{id}'}</span> pages and customize invoice branding settings.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--surface)] p-1">
              <button
                type="button"
                onClick={() => setActiveTab('invoices')}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                  activeTab === 'invoices'
                    ? 'bg-[#F7931A] text-slate-950 font-semibold'
                    : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                }`}
              >
                <FileText className="h-3.5 w-3.5" /> Invoices
              </button>
              <button
                type="button"
                onClick={() => setActiveTab('branding')}
                className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                  activeTab === 'branding'
                    ? 'bg-[#F7931A] text-slate-950 font-semibold'
                    : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                }`}
              >
                <Palette className="h-3.5 w-3.5" /> Invoice Branding &amp; Settings
              </button>
            </div>
            {activeTab === 'invoices' && (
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
                    <SelectItem value="pending">Pending</SelectItem>
                    <SelectItem value="waiting_for_payment">Waiting Payment</SelectItem>
                    <SelectItem value="detected">Detected</SelectItem>
                    <SelectItem value="confirming">Confirming</SelectItem>
                    <SelectItem value="confirmed">Confirmed</SelectItem>
                    <SelectItem value="settled">Settled</SelectItem>
                    <SelectItem value="underpaid">Underpaid</SelectItem>
                    <SelectItem value="overpaid">Overpaid</SelectItem>
                    <SelectItem value="expired">Expired</SelectItem>
                    <SelectItem value="late_payment">Late Payment</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            )}
          </div>
        </div>

        {activeTab === 'invoices' ? (
          <>
            <Card>
              <CardHeader>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <div className="flex flex-wrap items-center gap-2">
                      <CardTitle>Create Payment Invoice</CardTitle>
                      {spotPriceText && (
                        <div
                          title={`Live USD price via ${formatMarketSource(activeAssetPrice?.source)}`}
                          className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--bg)] px-2.5 py-0.5 text-[11px] font-medium tabular-nums text-[var(--fg)]"
                        >
                          <span
                            className={`h-1.5 w-1.5 rounded-full ${
                              isFeedLive ? 'bg-emerald-400 animate-pulse' : 'bg-amber-400'
                            }`}
                          />
                          <span className="text-[var(--fg-muted)]">{selectedAsset}</span>
                          <span>{spotPriceText}</span>
                          {spotChange24h !== 0 && (
                            <span className={spotChange24h >= 0 ? 'text-emerald-400' : 'text-red-400'}>
                              {spotChange24h >= 0 ? '+' : ''}
                              {spotChange24h.toFixed(2)}%
                            </span>
                          )}
                        </div>
                      )}
                    </div>
                    <CardDescription>
                      Generates a hosted invoice link (<span className="font-mono">/checkout/{'{id}'}</span>) for BTC, SOL, USDC (SPL), or USDT (SPL).
                    </CardDescription>
                  </div>
                  <div className="inline-flex flex-wrap rounded-lg border border-[var(--border)] bg-[var(--bg)] p-0.5">
                    {(['BTC', 'SOL', 'USDC', 'USDT', 'HYPE'] as CreateAssetOption[]).map((asset) => {
                      const active = selectedAsset === asset;
                      return (
                        <button
                          key={asset}
                          type="button"
                          data-testid={`invoice-asset-${asset.toLowerCase()}`}
                          onClick={() => handleAssetChange(asset)}
                          className={cn(
                            'inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-colors cursor-pointer',
                            active
                              ? asset === 'BTC'
                                ? 'bg-[#F7931A] text-slate-950'
                                : asset === 'USDT'
                                  ? 'bg-emerald-500 text-slate-950'
                                  : asset === 'HYPE'
                                    ? 'bg-[#0B1F1C] text-[#97FCE4] border border-[#97FCE4]/40'
                                    : 'bg-violet-500 text-white'
                              : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                          )}
                        >
                          <ChainIcon chain={asset === 'BTC' ? 'bitcoin' : asset === 'HYPE' ? 'hyperevm' : asset === 'USDC' ? 'usdc' : asset === 'USDT' ? 'usdt' : 'solana'} size="sm" />
                          {asset === 'BTC'
                            ? 'Bitcoin (BTC)'
                            : asset === 'SOL'
                              ? 'Solana (SOL)'
                              : asset === 'USDC'
                                ? 'USDC (SPL)'
                                : asset === 'USDT'
                                  ? 'USDT (SPL)'
                                  : 'HyperEVM (HYPE)'}
                        </button>
                      );
                    })}
                  </div>
                </div>
              </CardHeader>
              <CardContent>
                {createErr && <Alert tone="danger" className="mb-4">{createErr}</Alert>}
                {selectedAsset !== 'BTC' && !activeSolWallet && (
                  <Alert tone="warning" className="mb-4">
                    Solana watch-only address is not paired yet. Unlock your Master Vault in the sidebar or open <strong>Deposit</strong> under the <strong>SOL</strong> tab on Overview first.
                  </Alert>
                )}
                <form onSubmit={handleSubmit(onSubmit)} className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
                  <div>
                    <Label>Amount ({selectedAsset})</Label>
                    <Controller
                      control={control}
                      name="amount"
                      render={({ field }) => (
                        <Input
                          {...field}
                          inputMode="decimal"
                          value={field.value ?? ''}
                          onChange={(e) => {
                            const maxDec = selectedAsset === 'BTC' ? 8 : selectedAsset === 'SOL' ? 9 : 6;
                            field.onChange(sanitizeDecimalInput(e.target.value, maxDec));
                          }}
                          placeholder={selectedAsset === 'BTC' ? '0.00100000' : selectedAsset === 'SOL' ? '0.500000000' : '25.00'}
                        />
                      )}
                    />
                    {createFiatPreview && (
                      <p className="text-[11px] text-[var(--fg-muted)] mt-1 tabular-nums">
                        ≈ {createFiatPreview} USD
                      </p>
                    )}
                    {errors.amount && (
                      <p className="text-[11px] text-red-400 mt-1">{errors.amount.message}</p>
                    )}
                  </div>
                  <div>
                    <Label>External Order ID</Label>
                    <Input {...register('external_id')} placeholder="ORDER-10001" />
                  </div>
                  {selectedAsset === 'BTC' ? (
                    <div>
                      <Label>Address Type</Label>
                      <Controller
                        control={control}
                        name="script_type"
                        render={({ field }) => (
                          <Select value={field.value} onValueChange={field.onChange}>
                            <SelectTrigger className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent position="popper">
                              <SelectItem value="bip84">BIP84 Native SegWit</SelectItem>
                              <SelectItem value="bip86">BIP86 Taproot</SelectItem>
                            </SelectContent>
                          </Select>
                        )}
                      />
                    </div>
                  ) : (
                    <div>
                      <Label>Receiving Solana Address</Label>
                      <Input
                        disabled
                        value={
                          activeSolWallet
                            ? shortHash(activeSolWallet.public_address, 8, 6)
                            : 'Unlock vault to activate'
                        }
                      />
                    </div>
                  )}
                  <div className="hidden lg:block" />
                  <div className="sm:col-span-2">
                    <Label>Description</Label>
                    <Input {...register('description')} placeholder="Order Payment" />
                  </div>
                  <div>
                    <Label>Success URL (Optional)</Label>
                    <Input {...register('success_url')} placeholder="https://merchant.com/success" />
                  </div>
                  <div className="flex items-end">
                    <Button
                      type="submit"
                      className="w-full"
                      disabled={isSubmitting || creatingInvoice || (selectedAsset !== 'BTC' && !activeSolWallet)}
                    >
                      <Plus className="h-4 w-4" />{' '}
                      {creatingInvoice ? 'Creating...' : `Create ${selectedAsset} Invoice`}
                    </Button>
                  </div>
                </form>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="flex flex-wrap flex-row items-center justify-between gap-3">
                <CardTitle>Invoice History</CardTitle>
                <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-0.5 text-xs">
                  {([
                    { id: 'all', label: 'All' },
                    { id: 'bitcoin', label: 'BTC' },
                    { id: 'solana', label: 'SOL / USDC / USDT' }
                  ] as const).map((f) => (
                    <button
                      key={f.id}
                      type="button"
                      onClick={() => setChainFilter(f.id)}
                      className={cn(
                        'rounded-md px-2.5 py-1 font-medium transition-colors cursor-pointer',
                        chainFilter === f.id
                          ? 'bg-[var(--surface-muted)] text-[var(--fg)]'
                          : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                      )}
                    >
                      {f.label}
                    </button>
                  ))}
                </div>
              </CardHeader>
              <CardContent>
                <div className="overflow-x-auto">
                  <table className="w-full text-xs">
                    <thead>
                      <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                        <th className="py-2.5 pr-4">Invoice ID</th>
                        <th className="py-2.5 pr-4">Chain / Asset</th>
                        <th className="py-2.5 pr-4">External ID</th>
                        <th className="py-2.5 pr-4">Amount</th>
                        <th className="py-2.5 pr-4">Deposit Address</th>
                        <th className="py-2.5 pr-4">Status</th>
                        <th className="py-2.5 pr-4">Expires</th>
                        <th className="py-2.5">Invoice Page</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border)]">
                      {unifiedRows.map((row) => (
                        <tr key={row.key} className="hover:bg-[var(--surface-muted)]/40">
                          <td className="py-2.5 pr-4 font-mono">
                            <button
                              type="button"
                              onClick={() => setSelectedRow(row)}
                              className="text-[#F7931A] hover:underline cursor-pointer"
                            >
                              {row.public_id}
                            </button>
                          </td>
                          <td className="py-2.5 pr-4">
                            <span className="inline-flex items-center gap-1.5 font-medium">
                              <ChainIcon chain={row.chain} size="sm" />
                              {row.asset}
                            </span>
                          </td>
                          <td className="py-2.5 pr-4">{row.external_id || '—'}</td>
                          <td className="py-2.5 pr-4 font-medium tabular-nums">
                            <div>{row.amount_label}</div>
                            <div className="text-[10px] text-[var(--fg-muted)]">
                              {row.sub_label}
                              {(() => {
                                const amt = row.btc
                                  ? row.btc.required_sats / 100_000_000
                                  : Number(row.sol?.expected_amount ?? '0');
                                const f = formatAssetUsd(row.asset, amt, market);
                                return f ? ` · ≈ ${f}` : '';
                              })()}
                            </div>
                          </td>
                          <td className="py-2.5 pr-4 font-mono">{shortHash(row.address, 10, 8)}</td>
                          <td className="py-2.5 pr-4">
                            <StatusBadge status={row.status} />
                          </td>
                          <td className="py-2.5 pr-4 text-[var(--fg-muted)]">
                            {formatDateTime(row.expires_at)}
                          </td>
                          <td className="py-2.5">
                            <Link
                              href={`/checkout/${row.public_id}`}
                              target="_blank"
                              className="inline-flex items-center gap-1 text-[#F7931A] hover:underline"
                            >
                              Open <ExternalLink className="h-3 w-3" />
                            </Link>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                  {unifiedRows.length === 0 && (
                    <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                      No invoices match the current filter.
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>
          </>
        ) : (
          <div className="grid lg:grid-cols-2 gap-6">
            <Card>
              <CardHeader>
                <CardTitle>Invoice &amp; Settlement Settings</CardTitle>
                <CardDescription>Applied immediately to all hosted <span className="font-mono">/checkout/{'{invoice_id}'}</span> invoice pages across BTC, SOL, and USDC.</CardDescription>
              </CardHeader>
              <CardContent>
                {brandingSaved && <Alert tone="success" className="mb-4">Invoice branding settings saved.</Alert>}
                {brandingErr && <Alert tone="danger" className="mb-4">{brandingErr}</Alert>}
                <form onSubmit={handleSaveBranding} className="space-y-4">
                  <div className="grid sm:grid-cols-2 gap-3">
                    <div>
                      <Label>Internal Merchant Name</Label>
                      <Input
                        value={brandingForm.name}
                        onChange={(e) => setBrandingForm({ ...brandingForm, name: e.target.value })}
                        required
                      />
                    </div>
                    <div>
                      <Label>Invoice Display Name</Label>
                      <Input
                        value={brandingForm.display_name}
                        onChange={(e) => setBrandingForm({ ...brandingForm, display_name: e.target.value })}
                        required
                      />
                    </div>
                  </div>

                  <div>
                    <Label>Logo URL (Optional)</Label>
                    <Input
                      value={brandingForm.logo_url}
                      onChange={(e) => setBrandingForm({ ...brandingForm, logo_url: e.target.value })}
                      placeholder="https://example.com/logo.png"
                    />
                  </div>

                  <div className="grid sm:grid-cols-2 gap-3">
                    <div>
                      <Label>Accent Color</Label>
                      <Input
                        type="color"
                        value={brandingForm.accent_color}
                        onChange={(e) => setBrandingForm({ ...brandingForm, accent_color: e.target.value })}
                      />
                    </div>
                    <div>
                      <Label>Support Email</Label>
                      <Input
                        type="email"
                        value={brandingForm.support_email}
                        onChange={(e) => setBrandingForm({ ...brandingForm, support_email: e.target.value })}
                      />
                    </div>
                  </div>

                  <div className="grid sm:grid-cols-3 gap-3">
                    <div>
                      <Label>Supported Assets</Label>
                      <Input value="BTC · SOL · USDC · USDT · HYPE" disabled />
                    </div>
                    <div>
                      <Label>BTC Confs (1-12)</Label>
                      <Input
                        type="number"
                        min={1}
                        max={12}
                        value={brandingForm.required_confirmations}
                        onChange={(e) =>
                          setBrandingForm({ ...brandingForm, required_confirmations: Number(e.target.value) })
                        }
                      />
                    </div>
                    <div>
                      <Label>Quote Validity (Min)</Label>
                      <Input
                        type="number"
                        min={5}
                        max={120}
                        value={brandingForm.quote_validity_minutes}
                        onChange={(e) =>
                          setBrandingForm({ ...brandingForm, quote_validity_minutes: Number(e.target.value) })
                        }
                      />
                    </div>
                  </div>

                  <Button type="submit">
                    <Save className="h-4 w-4" /> Save Branding
                  </Button>
                </form>
              </CardContent>
            </Card>

            <Card className="overflow-hidden">
              <CardHeader>
                <CardTitle>Live Invoice Preview</CardTitle>
                <CardDescription>Preview how customers see your hosted multi-chain invoice page</CardDescription>
              </CardHeader>
              <CardContent>
                <div
                  className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-5 space-y-4"
                  style={{ borderTop: `4px solid ${brandingForm.accent_color}` }}
                >
                  <div className="flex items-center gap-3">
                    {brandingForm.logo_url ? (
                      // eslint-disable-next-line @next/next/no-img-element
                      <img src={brandingForm.logo_url} alt="Logo" className="h-9 w-9 rounded-lg object-cover" />
                    ) : (
                      <div
                        className="h-9 w-9 rounded-lg flex items-center justify-center font-bold text-slate-950"
                        style={{ backgroundColor: brandingForm.accent_color }}
                      >
                        ₿
                      </div>
                    )}
                    <div>
                      <div className="font-semibold text-sm">{brandingForm.display_name || 'Your Store'}</div>
                      <div className="text-xs text-[var(--fg-muted)]">BTC · SOL · USDC Checkout</div>
                    </div>
                  </div>
                  <div className="text-center space-y-2 py-2">
                    <div className="text-2xl font-semibold tracking-tight tabular-nums">0.00050000 BTC</div>
                    <div className="text-xs text-[var(--fg-muted)]">
                      50,000 sats • {brandingForm.required_confirmations} confirmation(s)
                    </div>
                    <div className="pt-2">
                      <QrCodeBox value="bitcoin:bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh?amount=0.00050000" size={120} />
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          </div>
        )}

        <Modal
          open={Boolean(selectedRow)}
          onClose={() => setSelectedRow(null)}
          title={selectedRow ? `Invoice ${selectedRow.public_id}` : 'Invoice'}
        >
          {selectedRow && (
            <div className="space-y-3 text-xs">
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Asset &amp; Network</span>
                <Badge tone={selectedRow.chain === 'bitcoin' ? 'bitcoin' : 'info'}>
                  <ChainIcon chain={selectedRow.chain} size="sm" />
                  {selectedRow.asset} · {selectedRow.network.toUpperCase()}
                </Badge>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Status</span>
                <StatusBadge status={selectedRow.status} />
              </div>
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Required</span>
                <span className="font-semibold tracking-tight tabular-nums">
                  {selectedRow.amount_label}
                  {selectedRow.btc ? ` (${formatSats(selectedRow.btc.required_sats)} sats)` : ''}
                  {(() => {
                    const amt = selectedRow.btc
                      ? selectedRow.btc.required_sats / 100_000_000
                      : Number(selectedRow.sol?.expected_amount ?? '0');
                    const f = formatAssetUsd(selectedRow.asset, amt, market);
                    return f ? (
                      <span className="ml-1.5 font-normal text-[var(--fg-muted)]">≈ {f}</span>
                    ) : null;
                  })()}
                </span>
              </div>
              {selectedRow.btc ? (
                <>
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-muted)]">Received</span>
                    <span className="font-semibold tracking-tight tabular-nums text-emerald-400">
                      {selectedRow.btc.received_btc ?? formatBtcFromSats(selectedRow.btc.received_sats)} BTC ({formatSats(selectedRow.btc.received_sats)} sats)
                    </span>
                  </div>
                  {(() => {
                    const b = selectedRow.btc;
                    const rem = b.remaining_sats ?? Math.max(0, b.required_sats - b.received_sats);
                    const over = b.overpaid_sats ?? Math.max(0, b.received_sats - b.required_sats);
                    if (rem > 0 && b.received_sats > 0) {
                      return (
                        <div className="flex items-center justify-between text-amber-300">
                          <span>Remaining (Underpaid)</span>
                          <span className="font-semibold tracking-tight tabular-nums">
                            {b.remaining_btc ?? formatBtcFromSats(rem)} BTC ({formatSats(rem)} sats)
                          </span>
                        </div>
                      );
                    }
                    if (over > 0) {
                      return (
                        <div className="flex items-center justify-between text-amber-300">
                          <span>Overpaid Excess</span>
                          <span className="font-semibold tracking-tight tabular-nums">
                            +{b.overpaid_btc ?? formatBtcFromSats(over)} BTC (+{formatSats(over)} sats)
                          </span>
                        </div>
                      );
                    }
                    return null;
                  })()}
                </>
              ) : selectedRow.sol ? (
                <div className="flex items-center justify-between">
                  <span className="text-[var(--fg-muted)]">Received</span>
                  <span className="font-semibold tracking-tight tabular-nums text-emerald-400">
                    {formatSolUnits(selectedRow.sol.received_amount_units, selectedRow.sol.decimals)} {selectedRow.sol.asset}
                  </span>
                </div>
              ) : null}

              <div className="rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3 space-y-1.5">
                <div className="flex items-center justify-between text-[var(--fg-muted)]">
                  <span>Invoice Link</span>
                  <CopyButton value={selectedRow.invoice_url} label="Copy Link" />
                </div>
                <Link
                  href={`/checkout/${selectedRow.public_id}`}
                  target="_blank"
                  className="block font-mono break-all text-[#F7931A] hover:underline"
                >
                  {selectedRow.invoice_url}
                </Link>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <Link href={`/checkout/${selectedRow.public_id}`} target="_blank">
                  <Button type="button" size="sm">
                    Open Invoice <ExternalLink className="h-3.5 w-3.5" />
                  </Button>
                </Link>
              </div>
            </div>
          )}
        </Modal>

        <AlertDialog
          open={Boolean(pendingCreateValues)}
          onOpenChange={(nextOpen) => {
            if (!nextOpen && !creatingInvoice) {
              setPendingCreateValues(null);
            }
          }}
        >
          <AlertDialogContent className="border-[var(--border)] bg-[var(--surface)] text-[var(--fg)]">
            <AlertDialogHeader>
              <AlertDialogTitle>Confirm Create Invoice</AlertDialogTitle>
              <AlertDialogDescription className="text-[var(--fg-muted)]">
                Please double-check the invoice details before generating the hosted checkout link.
              </AlertDialogDescription>
            </AlertDialogHeader>
            {pendingCreateValues && (
              <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Asset &amp; Chain</span>
                  <span className="inline-flex items-center gap-1.5 font-semibold text-[var(--fg)]">
                    <ChainIcon chain={selectedAsset === 'BTC' ? 'bitcoin' : selectedAsset === 'HYPE' ? 'hyperevm' : selectedAsset === 'USDC' ? 'usdc' : selectedAsset === 'USDT' ? 'usdt' : 'solana'} size="sm" />
                    {selectedAsset === 'BTC'
                      ? 'Bitcoin (BTC)'
                      : selectedAsset === 'SOL'
                        ? 'Solana (SOL)'
                        : selectedAsset === 'USDC'
                          ? 'USDC (SPL)'
                          : selectedAsset === 'USDT'
                            ? 'USDT (SPL)'
                            : 'HyperEVM (HYPE)'}
                  </span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Amount</span>
                  <div className="text-right tabular-nums">
                    <div className="font-semibold text-[var(--fg)]">
                      {pendingCreateValues.amount} {selectedAsset}
                    </div>
                    {formatAssetUsd(
                      selectedAsset,
                      Number((pendingCreateValues.amount ?? '').trim()),
                      market
                    ) && (
                      <div className="text-[11px] text-[var(--fg-muted)]">
                        ≈{' '}
                        {formatAssetUsd(
                          selectedAsset,
                          Number((pendingCreateValues.amount ?? '').trim()),
                          market
                        )}{' '}
                        USD
                      </div>
                    )}
                  </div>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">
                    {selectedAsset === 'BTC' ? 'Address Type' : 'Receiving Address'}
                  </span>
                  <span className="font-mono text-[var(--fg)]">
                    {selectedAsset === 'BTC'
                      ? pendingCreateValues.script_type === 'bip86'
                        ? 'BIP86 Taproot'
                        : 'BIP84 Native SegWit'
                      : activeSolWallet
                        ? shortHash(activeSolWallet.public_address, 8, 6)
                        : '—'}
                  </span>
                </div>
                {pendingCreateValues.external_id?.trim() && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Order ID</span>
                    <span className="font-mono text-[var(--fg)]">
                      {pendingCreateValues.external_id.trim()}
                    </span>
                  </div>
                )}
                {pendingCreateValues.description?.trim() && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Description</span>
                    <span className="text-right text-[var(--fg)] truncate max-w-[220px]">
                      {pendingCreateValues.description.trim()}
                    </span>
                  </div>
                )}
              </div>
            )}
            <AlertDialogFooter>
              <AlertDialogCancel
                disabled={creatingInvoice}
                className="border-[var(--border)] bg-transparent text-[var(--fg)] hover:bg-[var(--surface-muted)]"
              >
                Cancel
              </AlertDialogCancel>
              <AlertDialogAction
                disabled={creatingInvoice}
                data-testid="confirm-create-invoice-btn"
                onClick={(e) => {
                  e.preventDefault();
                  if (pendingCreateValues) {
                    void executeCreateInvoice(pendingCreateValues);
                  }
                }}
                className="bg-[#F7931A] text-slate-950 font-semibold hover:bg-[#e58512]"
              >
                {creatingInvoice ? 'Creating...' : 'Confirm & Create Invoice'}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
    </DashboardShell>
  );
}
