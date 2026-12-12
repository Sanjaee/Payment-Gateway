'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Controller, useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { ExternalLink, FileText, Palette, Plus, Save } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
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
import { apiRequest } from '@/lib/api/client';
import type { InvoiceRecord } from '@/lib/api/schemas';
import { formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';

const CreateInvoiceSchema = z.object({
  external_id: z.string().max(120).optional(),
  amount: z.string().min(1, 'Amount (BTC) is required'),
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

export default function InvoicesPage() {
  const queryClient = useQueryClient();
  const [activeTab, setActiveTab] = useState<'invoices' | 'branding'>('invoices');
  const [statusFilter, setStatusFilter] = useState('');
  const [selected, setSelected] = useState<InvoiceRecord | null>(null);
  const [createErr, setCreateErr] = useState('');

  const { data } = useQuery({
    queryKey: ['invoices', statusFilter],
    queryFn: () =>
      apiRequest<{ invoices: InvoiceRecord[] }>(
        `/api/v1/invoices${statusFilter ? `?status=${encodeURIComponent(statusFilter)}` : ''}`
      )
  });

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
    formState: { errors, isSubmitting }
  } = useForm<CreateInvoiceForm>({
    resolver: zodResolver(CreateInvoiceSchema),
    defaultValues: {
      amount: '0.001',
      script_type: 'bip84',
      description: 'Order Payment'
    }
  });

  const onSubmit = async (values: CreateInvoiceForm) => {
    setCreateErr('');
    try {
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
      setSelected(res.invoice);
    } catch (err) {
      setCreateErr(err instanceof Error ? err.message : 'Failed to create invoice');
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

  const getInvoiceUrl = (inv: InvoiceRecord) => {
    if (inv.invoice_url) return inv.invoice_url;
    const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:3000';
    return `${origin}/checkout/${inv.public_id}`;
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Invoices</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Create pure-BTC invoices with hosted <span className="font-mono">/checkout/{'{id}'}</span> pages and customize invoice branding settings.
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
                    <SelectItem value="detected">Detected</SelectItem>
                    <SelectItem value="confirming">Confirming</SelectItem>
                    <SelectItem value="confirmed">Confirmed</SelectItem>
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
                <CardTitle>Create Payment Invoice</CardTitle>
                <CardDescription>
                  Generates a hosted invoice link (<span className="font-mono">/checkout/{'{id}'}</span>) with a unique HD deposit address.
                </CardDescription>
              </CardHeader>
              <CardContent>
                {createErr && <Alert tone="danger" className="mb-4">{createErr}</Alert>}
                <form onSubmit={handleSubmit(onSubmit)} className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
                  <div>
                    <Label>Amount (BTC)</Label>
                    <Input {...register('amount')} placeholder="0.00100000" />
                    {errors.amount && (
                      <p className="text-[11px] text-red-400 mt-1">{errors.amount.message}</p>
                    )}
                  </div>
                  <div>
                    <Label>External Order ID</Label>
                    <Input {...register('external_id')} placeholder="ORDER-10001" />
                  </div>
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
                  <div className="sm:col-span-2">
                    <Label>Description</Label>
                    <Input {...register('description')} placeholder="Order Payment" />
                  </div>
                  <div>
                    <Label>Success URL (Optional)</Label>
                    <Input {...register('success_url')} placeholder="https://merchant.com/success" />
                  </div>
                  <div className="flex items-end">
                    <Button type="submit" className="w-full" disabled={isSubmitting}>
                      <Plus className="h-4 w-4" /> {isSubmitting ? 'Creating...' : 'Create Invoice'}
                    </Button>
                  </div>
                </form>
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Invoice History</CardTitle>
              </CardHeader>
              <CardContent>
                <div className="overflow-x-auto">
                  <table className="w-full text-xs">
                    <thead>
                      <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                        <th className="py-2.5 pr-4">Invoice ID</th>
                        <th className="py-2.5 pr-4">External ID</th>
                        <th className="py-2.5 pr-4">BTC / Sats</th>
                        <th className="py-2.5 pr-4">Deposit Address</th>
                        <th className="py-2.5 pr-4">Status</th>
                        <th className="py-2.5 pr-4">Expires</th>
                        <th className="py-2.5">Invoice Page</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border)]">
                      {(data?.invoices ?? []).map((inv) => (
                        <tr key={inv.id} className="hover:bg-[var(--surface-muted)]/40">
                          <td className="py-2.5 pr-4 font-mono">
                            <button
                              type="button"
                              onClick={() => setSelected(inv)}
                              className="text-[#F7931A] hover:underline cursor-pointer"
                            >
                              {inv.public_id}
                            </button>
                          </td>
                          <td className="py-2.5 pr-4">{inv.external_id || '—'}</td>
                          <td className="py-2.5 pr-4 font-medium tabular-nums">
                            {inv.btc_amount} ({formatSats(inv.required_sats)})
                          </td>
                          <td className="py-2.5 pr-4 font-mono">{shortHash(inv.deposit_address, 10, 8)}</td>
                          <td className="py-2.5 pr-4">
                            <StatusBadge status={inv.status} />
                          </td>
                          <td className="py-2.5 pr-4 text-[var(--fg-muted)]">
                            {formatDateTime(inv.expires_at)}
                          </td>
                          <td className="py-2.5">
                            <Link
                              href={`/checkout/${inv.public_id}`}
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
                  {(data?.invoices ?? []).length === 0 && (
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
                <CardDescription>Applied immediately to all hosted `/checkout/{'{invoice_id}'}` invoice pages.</CardDescription>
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
                      <Label>Settlement Currency</Label>
                      <Input value="BTC (Pure Bitcoin)" disabled />
                    </div>
                    <div>
                      <Label>Required Confs (1-12)</Label>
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
                <CardDescription>Preview how customers see your hosted BTC invoice page</CardDescription>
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
                      <div className="text-xs text-[var(--fg-muted)]">Order Payment</div>
                    </div>
                  </div>
                  <div className="text-center space-y-2 py-2">
                    <div className="text-2xl font-semibold tracking-tight tabular-nums">0.00050000 BTC</div>
                    <div className="text-xs text-[var(--fg-muted)]">
                      50,000 sats • {brandingForm.required_confirmations} confirmation(s)
                    </div>
                    <div className="pt-2">
                      <QrCodeBox value="bitcoin:bcrt1qexampleaddress?amount=0.00050000" size={120} />
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          </div>
        )}

        <Modal
          open={Boolean(selected)}
          onClose={() => setSelected(null)}
          title={selected ? `Invoice ${selected.public_id}` : 'Invoice'}
        >
          {selected && (
            <div className="space-y-3 text-xs">
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Status</span>
                <StatusBadge status={selected.status} />
              </div>
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Required BTC</span>
                <span className="font-semibold tracking-tight tabular-nums">
                  {selected.btc_amount} BTC ({formatSats(selected.required_sats)} sats)
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-[var(--fg-muted)]">Received</span>
                <span className="font-semibold tracking-tight tabular-nums text-emerald-400">
                  {selected.received_btc ?? formatBtcFromSats(selected.received_sats)} BTC ({formatSats(selected.received_sats)} sats)
                </span>
              </div>
              {(() => {
                const rem = selected.remaining_sats ?? Math.max(0, selected.required_sats - selected.received_sats);
                const over = selected.overpaid_sats ?? Math.max(0, selected.received_sats - selected.required_sats);
                if (rem > 0 && selected.received_sats > 0) {
                  return (
                    <div className="flex items-center justify-between text-amber-300">
                      <span>Remaining (Underpaid)</span>
                      <span className="font-semibold tracking-tight tabular-nums">
                        {selected.remaining_btc ?? formatBtcFromSats(rem)} BTC ({formatSats(rem)} sats)
                      </span>
                    </div>
                  );
                }
                if (over > 0) {
                  return (
                    <div className="flex items-center justify-between text-amber-300">
                      <span>Overpaid Excess</span>
                      <span className="font-semibold tracking-tight tabular-nums">
                        +{selected.overpaid_btc ?? formatBtcFromSats(over)} BTC (+{formatSats(over)} sats)
                      </span>
                    </div>
                  );
                }
                return null;
              })()}
              <div className="rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3 space-y-1.5">
                <div className="flex items-center justify-between text-[var(--fg-muted)]">
                  <span>Invoice Link</span>
                  <CopyButton value={getInvoiceUrl(selected)} label="Copy Link" />
                </div>
                <Link
                  href={`/checkout/${selected.public_id}`}
                  target="_blank"
                  className="block font-mono break-all text-[#F7931A] hover:underline"
                >
                  {getInvoiceUrl(selected)}
                </Link>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <Link href={`/checkout/${selected.public_id}`} target="_blank">
                  <Button type="button" size="sm">
                    Open Invoice <ExternalLink className="h-3.5 w-3.5" />
                  </Button>
                </Link>
              </div>
            </div>
          )}
        </Modal>
      </div>
    </DashboardShell>
  );
}
