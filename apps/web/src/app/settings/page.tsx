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
        node_blocks: number;
        indexed_height: number;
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
            Google account profile, notification preferences, and Bitcoin Core node isolation status.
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
              <CardTitle>Bitcoin Network Isolation</CardTitle>
              <CardDescription>Dedicated Regtest / Signet / Mainnet runtime isolation</CardDescription>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Active Environment</span>
                <Badge tone="bitcoin">{netStatus?.network.toUpperCase() ?? me?.network.toUpperCase()}</Badge>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Bitcoin Core RPC</span>
                <Badge tone={netStatus?.bitcoin_rpc_connected ? 'success' : 'danger'}>
                  {netStatus?.bitcoin_rpc_connected ? 'Connected' : 'Disconnected'}
                </Badge>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--fg-muted)]">Node / Indexed Block Height</span>
                <span className="font-medium tabular-nums">
                  {netStatus?.node_blocks ?? 0} / {netStatus?.indexed_height ?? 0}
                </span>
              </div>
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
              <input
                type="checkbox"
                checked={prefs.email_payment_confirmed}
                onChange={(e) => setPrefs({ ...prefs, email_payment_confirmed: e.target.checked })}
              />
              <span>Notify when invoice payment is confirmed on-chain</span>
            </label>
            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={prefs.email_underpaid_alert}
                onChange={(e) => setPrefs({ ...prefs, email_underpaid_alert: e.target.checked })}
              />
              <span>Notify on underpaid or late invoice payments</span>
            </label>
            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={prefs.email_withdrawal_alert}
                onChange={(e) => setPrefs({ ...prefs, email_withdrawal_alert: e.target.checked })}
              />
              <span>Notify when withdrawals are broadcast and confirmed</span>
            </label>
            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={prefs.realtime_sound}
                onChange={(e) => setPrefs({ ...prefs, realtime_sound: e.target.checked })}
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
