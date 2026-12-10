'use client';

import React, { useState } from 'react';
import Link from 'next/link';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { ExternalLink, Plus } from 'lucide-react';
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
  Select,
  StatusBadge
} from '@/components/ui/primitives';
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

export default function InvoicesPage() {
  const queryClient = useQueryClient();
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

  const {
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

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Invoices</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Create pure-BTC invoices with unique HD deposit addresses and hosted white-label checkout.
            </p>
          </div>
          <div className="w-44">
            <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
              <option value="">All Statuses</option>
              <option value="pending">Pending</option>
              <option value="detected">Detected</option>
              <option value="confirming">Confirming</option>
              <option value="confirmed">Confirmed</option>
              <option value="underpaid">Underpaid</option>
              <option value="overpaid">Overpaid</option>
              <option value="expired">Expired</option>
              <option value="late_payment">Late Payment</option>
            </Select>
          </div>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>Create Payment Invoice</CardTitle>
            <CardDescription>
              Converts exact BTC amounts into integer satoshis with zero address reuse and zero fiat rate dependencies.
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
                <Select {...register('script_type')}>
                  <option value="bip84">BIP84 Native SegWit</option>
                  <option value="bip86">BIP86 Taproot</option>
                </Select>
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
                    <th className="py-2.5">Checkout</th>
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
                  <span>Unique Deposit Address (index #{selected.derivation_index})</span>
                  <CopyButton value={selected.deposit_address} />
                </div>
                <div className="font-mono break-all">{selected.deposit_address}</div>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <Link href={`/checkout/${selected.public_id}`} target="_blank">
                  <Button type="button" size="sm">
                    Open Hosted Checkout <ExternalLink className="h-3.5 w-3.5" />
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
