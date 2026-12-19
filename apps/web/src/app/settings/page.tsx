'use client';

import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Save } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle
} from '@/components/ui/primitives';
import { Checkbox } from '@/components/ui/checkbox';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';

interface PrefsResp {
  preferences: {
    email_payment_confirmed: boolean;
    email_underpaid_alert: boolean;
    email_withdrawal_alert: boolean;
    realtime_sound: boolean;
  };
}

export default function SettingsPage() {
  const queryClient = useQueryClient();
  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });
  const { data: netStatus } = useQuery({
    queryKey: ['network-status'],
    queryFn: () =>
      apiRequest<{
        network: string;
        bitcoin_rpc_connected: boolean;
        active_provider?: string;
        node_blocks: number;
        indexed_height: number;
        solana?: {
          network: string;
          active_provider?: string;
          healthy_count: number;
          verified_slot: number;
        } | null;
      }>('/api/v1/network/status')
  });
  const { data: prefsData } = useQuery({
    queryKey: ['notification-prefs'],
    queryFn: () => apiRequest<PrefsResp>('/api/v1/settings/notifications')
  });

  const [prefs, setPrefs] = useState({
    email_payment_confirmed: true,
    email_underpaid_alert: true,
    email_withdrawal_alert: true,
    realtime_sound: false
  });
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (prefsData?.preferences) {
      setPrefs(prefsData.preferences);
    }
  }, [prefsData]);

  const handleSave = async () => {
    setSaved(false);
    await apiRequest('/api/v1/settings/notifications', {
      method: 'PUT',
      body: JSON.stringify(prefs)
    });
    setSaved(true);
    await queryClient.invalidateQueries({ queryKey: ['notification-prefs'] });
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Settings</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Google account profile, notification preferences, and multi-chain (Bitcoin &amp; Solana) provider status.
          </p>
        </div>

        <div className="grid lg:grid-cols-2 gap-6">
          <Card>
            <CardHeader>
              <CardTitle>Google Account Identity</CardTitle>
              <CardDescription>Verified via Google OAuth (never controls Bitcoin keys)</CardDescription>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Full Name</span>
                <span className="font-medium">{me?.user.full_name}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Verified Email</span>
                <span className="font-mono">{me?.user.email}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Merchant ID</span>
                <span className="font-mono">{me?.user.merchant_id}</span>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Multi-Chain Network Status</CardTitle>
              <CardDescription>Live Bitcoin &amp; Solana multi-provider connectivity</CardDescription>
            </CardHeader>
            <CardContent className="space-y-2.5 text-xs">
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Bitcoin Environment</span>
                <Badge tone="bitcoin">{netStatus?.network.toUpperCase() ?? me?.network.toUpperCase()}</Badge>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Bitcoin Provider</span>
                <Badge tone={netStatus?.bitcoin_rpc_connected ? 'success' : 'danger'}>
                  {netStatus?.bitcoin_rpc_connected
                    ? `Connected (${netStatus.active_provider || 'multi'})`
                    : 'Degraded'}
                </Badge>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Verified Block / Indexed</span>
                <span className="font-medium tabular-nums">
                  {netStatus?.node_blocks ?? 0} / {netStatus?.indexed_height ?? 0}
                </span>
              </div>
              {netStatus?.solana && (
                <>
                  <div className="border-t border-[var(--border)] pt-2.5 flex justify-between">
                    <span className="text-[var(--fg-muted)]">Solana Cluster</span>
                    <Badge tone="info">{netStatus.solana.network.toUpperCase()}</Badge>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">Solana Provider</span>
                    <Badge tone={netStatus.solana.healthy_count > 0 ? 'success' : 'danger'}>
                      {netStatus.solana.healthy_count > 0
                        ? `Connected (${netStatus.solana.active_provider || 'multi'})`
                        : 'Degraded'}
                    </Badge>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-[var(--fg-muted)]">Verified Slot</span>
                    <span className="font-medium tabular-nums">
                      {netStatus.solana.verified_slot ?? 0}
                    </span>
                  </div>
                </>
              )}
            </CardContent>
          </Card>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>Notification Preferences</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3 text-xs">
            {saved && <Alert tone="success">Preferences saved.</Alert>}
            <label className="flex items-center gap-2.5 cursor-pointer">
              <Checkbox
                checked={prefs.email_payment_confirmed}
                onCheckedChange={(v) => setPrefs({ ...prefs, email_payment_confirmed: v === true })}
              />
              <span>Notify when invoice payment is confirmed on-chain</span>
            </label>
            <label className="flex items-center gap-2.5 cursor-pointer">
              <Checkbox
                checked={prefs.email_underpaid_alert}
                onCheckedChange={(v) => setPrefs({ ...prefs, email_underpaid_alert: v === true })}
              />
              <span>Notify on underpaid or late invoice payments</span>
            </label>
            <label className="flex items-center gap-2.5 cursor-pointer">
              <Checkbox
                checked={prefs.email_withdrawal_alert}
                onCheckedChange={(v) => setPrefs({ ...prefs, email_withdrawal_alert: v === true })}
              />
              <span>Notify when withdrawals are broadcast and confirmed</span>
            </label>
            <label className="flex items-center gap-2.5 cursor-pointer">
              <Checkbox
                checked={prefs.realtime_sound}
                onCheckedChange={(v) => setPrefs({ ...prefs, realtime_sound: v === true })}
              />
              <span>Play subtle chime on realtime incoming payments</span>
            </label>
            <div className="pt-2">
              <Button type="button" onClick={handleSave}>
                <Save className="h-4 w-4" /> Save Preferences
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
    </DashboardShell>
  );
}
