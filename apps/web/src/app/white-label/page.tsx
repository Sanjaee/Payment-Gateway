'use client';

import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Save } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
  QrCodeBox
} from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';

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

export default function WhiteLabelPage() {
  const queryClient = useQueryClient();
  const { data } = useQuery({
    queryKey: ['merchant-branding'],
    queryFn: () => apiRequest<BrandingResp>('/api/v1/merchant/branding')
  });

  const [form, setForm] = useState({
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
  const [saved, setSaved] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  useEffect(() => {
    if (data?.branding) {
      setForm({
        name: data.branding.name,
        display_name: data.branding.display_name,
        logo_url: data.branding.logo_url,
        primary_color: data.branding.primary_color,
        accent_color: data.branding.accent_color,
        support_email: data.branding.support_email,
        default_currency: 'BTC',
        required_confirmations: data.branding.required_confirmations,
        quote_validity_minutes: data.branding.quote_validity_minutes
      });
    }
  }, [data]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaved(false);
    setErrMsg('');
    try {
      await apiRequest('/api/v1/merchant/branding', {
        method: 'PUT',
        body: JSON.stringify(form)
      });
      setSaved(true);
      await queryClient.invalidateQueries({ queryKey: ['merchant-branding'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to update branding');
    }
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">White-Label Settings</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Customize hosted checkout branding, quote expiry, and required Bitcoin block confirmations.
          </p>
        </div>

        <div className="grid lg:grid-cols-2 gap-6">
          <Card>
            <CardHeader>
              <CardTitle>Checkout & Settlement Settings</CardTitle>
              <CardDescription>Applied immediately to all hosted `/checkout/{'{invoice_id}'}` pages.</CardDescription>
            </CardHeader>
            <CardContent>
              {saved && <Alert tone="success" className="mb-4">White-label settings saved.</Alert>}
              {errMsg && <Alert tone="danger" className="mb-4">{errMsg}</Alert>}
              <form onSubmit={handleSave} className="space-y-4">
                <div className="grid sm:grid-cols-2 gap-3">
                  <div>
                    <Label>Internal Merchant Name</Label>
                    <Input
                      value={form.name}
                      onChange={(e) => setForm({ ...form, name: e.target.value })}
                      required
                    />
                  </div>
                  <div>
                    <Label>Checkout Display Name</Label>
                    <Input
                      value={form.display_name}
                      onChange={(e) => setForm({ ...form, display_name: e.target.value })}
                      required
                    />
                  </div>
                </div>

                <div>
                  <Label>Logo URL (Optional)</Label>
                  <Input
                    value={form.logo_url}
                    onChange={(e) => setForm({ ...form, logo_url: e.target.value })}
                    placeholder="https://example.com/logo.png"
                  />
                </div>

                <div className="grid sm:grid-cols-2 gap-3">
                  <div>
                    <Label>Accent Color</Label>
                    <Input
                      type="color"
                      value={form.accent_color}
                      onChange={(e) => setForm({ ...form, accent_color: e.target.value })}
                    />
                  </div>
                  <div>
                    <Label>Support Email</Label>
                    <Input
                      type="email"
                      value={form.support_email}
                      onChange={(e) => setForm({ ...form, support_email: e.target.value })}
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
                      value={form.required_confirmations}
                      onChange={(e) =>
                        setForm({ ...form, required_confirmations: Number(e.target.value) })
                      }
                    />
                  </div>
                  <div>
                    <Label>Quote Validity (Min)</Label>
                    <Input
                      type="number"
                      min={5}
                      max={120}
                      value={form.quote_validity_minutes}
                      onChange={(e) =>
                        setForm({ ...form, quote_validity_minutes: Number(e.target.value) })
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
              <CardTitle>Live Checkout Preview</CardTitle>
              <CardDescription>Preview how customers see your hosted BTC checkout</CardDescription>
            </CardHeader>
            <CardContent>
              <div
                className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-5 space-y-4"
                style={{ borderTop: `4px solid ${form.accent_color}` }}
              >
                <div className="flex items-center gap-3">
                  {form.logo_url ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img src={form.logo_url} alt="Logo" className="h-9 w-9 rounded-lg object-cover" />
                  ) : (
                    <div
                      className="h-9 w-9 rounded-lg flex items-center justify-center font-bold text-slate-950"
                      style={{ backgroundColor: form.accent_color }}
                    >
                      ₿
                    </div>
                  )}
                  <div>
                    <div className="font-semibold text-sm">{form.display_name || 'Your Store'}</div>
                    <div className="text-xs text-[var(--fg-muted)]">Order Payment</div>
                  </div>
                </div>
                <div className="text-center space-y-2 py-2">
                  <div className="text-2xl font-semibold tracking-tight tabular-nums">0.00050000 BTC</div>
                  <div className="text-xs text-[var(--fg-muted)]">
                    50,000 sats • {form.required_confirmations} confirmation(s)
                  </div>
                  <div className="pt-2">
                    <QrCodeBox value="bitcoin:bcrt1qexampleaddress?amount=0.00006452" size={120} />
                  </div>
                </div>
              </div>
            </CardContent>
          </Card>
        </div>
      </div>
    </DashboardShell>
  );
}
