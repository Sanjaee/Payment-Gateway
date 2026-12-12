'use client';

import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Globe, Plus, Trash2 } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label
} from '@/components/ui/primitives';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { apiRequest } from '@/lib/api/client';
import { formatDateTime } from '@/lib/utils';

interface IPAllowlistEntry {
  id: string;
  environment: 'test' | 'live';
  cidr: string;
  label: string;
  is_enabled: boolean;
  created_at: string;
}

interface AuditLogRecord {
  id: string;
  actor_id: string;
  action: string;
  ip_address: string;
  created_at: string;
  metadata: Record<string, unknown>;
}

export default function IPAllowlistPage() {
  const queryClient = useQueryClient();
  const [environment, setEnvironment] = useState<'test' | 'live'>('live');
  const [cidr, setCidr] = useState('');
  const [label, setLabel] = useState('');
  const [errMsg, setErrMsg] = useState('');

  const { data } = useQuery({
    queryKey: ['ip-allowlists'],
    queryFn: () => apiRequest<{ entries: IPAllowlistEntry[] }>('/api/v1/ip-allowlists')
  });

  const { data: rejectedLogs } = useQuery({
    queryKey: ['rejected-ip-logs'],
    queryFn: () => apiRequest<{ audit_logs: AuditLogRecord[] }>('/api/v1/audit-logs?action=api.ip_rejected')
  });

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    try {
      await apiRequest('/api/v1/ip-allowlists', {
        method: 'POST',
        body: JSON.stringify({ environment, cidr, label })
      });
      setCidr('');
      setLabel('');
      await queryClient.invalidateQueries({ queryKey: ['ip-allowlists'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Invalid IP or CIDR');
    }
  };

  const handleToggle = async (entry: IPAllowlistEntry) => {
    await apiRequest(`/api/v1/ip-allowlists/${entry.id}`, {
      method: 'PUT',
      body: JSON.stringify({
        cidr: entry.cidr,
        label: entry.label,
        is_enabled: !entry.is_enabled
      })
    });
    await queryClient.invalidateQueries({ queryKey: ['ip-allowlists'] });
  };

  const handleDelete = async (id: string) => {
    await apiRequest(`/api/v1/ip-allowlists/${id}`, { method: 'DELETE' });
    await queryClient.invalidateQueries({ queryKey: ['ip-allowlists'] });
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">API IP Allowlist</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Restrict merchant API access to trusted IPv4/IPv6 addresses or CIDR blocks. Only trusted reverse-proxy headers are honored.
          </p>
        </div>

        <Alert tone="info" title="Fail-Closed Live Protection">
          Once an IP allowlist is configured for your <strong>Live</strong> environment, all requests outside enabled CIDRs (or when all Live entries are disabled) are strictly rejected and logged below.
        </Alert>

        <Card>
          <CardHeader>
            <CardTitle>Add Trusted IP or CIDR</CardTitle>
            <CardDescription>Supports IPv4 (`203.0.113.10`, `10.0.0.0/24`) and IPv6 (`2001:db8::/32`).</CardDescription>
          </CardHeader>
          <CardContent>
            {errMsg && <Alert tone="danger" className="mb-4">{errMsg}</Alert>}
            <form onSubmit={handleAdd} className="grid sm:grid-cols-4 gap-3 items-end">
              <div>
                <Label>Environment</Label>
                <Select
                  value={environment}
                  onValueChange={(v) => setEnvironment(v as 'test' | 'live')}
                >
                  <SelectTrigger className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent position="popper">
                    <SelectItem value="live">Live</SelectItem>
                    <SelectItem value="test">Test</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label htmlFor="cidr-input">IP / CIDR</Label>
                <Input
                  id="cidr-input"
                  placeholder="203.0.113.10/32"
                  value={cidr}
                  onChange={(e) => setCidr(e.target.value)}
                  required
                />
              </div>
              <div>
                <Label htmlFor="cidr-label">Label</Label>
                <Input
                  id="cidr-label"
                  placeholder="Production Checkout Server"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                />
              </div>
              <Button type="submit">
                <Plus className="h-4 w-4" /> Add IP / CIDR
              </Button>
            </form>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Configured Allowlist Entries</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                    <th className="py-2 pr-4">Env</th>
                    <th className="py-2 pr-4">CIDR</th>
                    <th className="py-2 pr-4">Label</th>
                    <th className="py-2 pr-4">State</th>
                    <th className="py-2">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {(data?.entries ?? []).map((entry) => (
                    <tr key={entry.id}>
                      <td className="py-2.5 pr-4">
                        <Badge tone={entry.environment === 'live' ? 'bitcoin' : 'info'}>
                          {entry.environment.toUpperCase()}
                        </Badge>
                      </td>
                      <td className="py-2.5 pr-4 font-mono">{entry.cidr}</td>
                      <td className="py-2.5 pr-4">{entry.label || '—'}</td>
                      <td className="py-2.5 pr-4">
                        <Badge tone={entry.is_enabled ? 'success' : 'neutral'}>
                          {entry.is_enabled ? 'Enabled' : 'Disabled'}
                        </Badge>
                      </td>
                      <td className="py-2.5 flex items-center gap-2">
                        <Button type="button" size="sm" variant="outline" onClick={() => handleToggle(entry)}>
                          {entry.is_enabled ? 'Disable' : 'Enable'}
                        </Button>
                        <Button type="button" size="sm" variant="danger" onClick={() => handleDelete(entry.id)}>
                          <Trash2 className="h-3.5 w-3.5" />
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {(data?.entries ?? []).length === 0 && (
                <div className="py-8 text-center text-xs text-[var(--fg-muted)] flex flex-col items-center gap-2">
                  <Globe className="h-5 w-5 opacity-60" />
                  No IP allowlist entries configured yet.
                </div>
              )}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Rejected API IP Attempts</CardTitle>
            <CardDescription>Audit log of blocked API calls failing IP allowlist validation</CardDescription>
          </CardHeader>
          <CardContent>
            <div className="space-y-2 text-xs">
              {(rejectedLogs?.audit_logs ?? []).map((log) => (
                <div
                  key={log.id}
                  className="flex items-center justify-between rounded-lg border border-red-500/20 bg-red-500/5 px-3 py-2"
                >
                  <div>
                    <span className="font-mono text-red-400">{log.ip_address || 'unknown IP'}</span>
                    <span className="text-[var(--fg-muted)]"> • Key {log.actor_id}</span>
                  </div>
                  <span className="text-[var(--fg-muted)]">{formatDateTime(log.created_at)}</span>
                </div>
              ))}
              {(rejectedLogs?.audit_logs ?? []).length === 0 && (
                <div className="text-xs text-[var(--fg-muted)] py-4 text-center">
                  No rejected IP attempts logged.
                </div>
              )}
            </div>
          </CardContent>
        </Card>
      </div>
    </DashboardShell>
  );
}
