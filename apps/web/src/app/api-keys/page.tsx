'use client';

import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { KeyRound, Plus, RotateCw, Trash2 } from 'lucide-react';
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
  CopyButton,
  Input,
  Label,
  Modal,
  StatusBadge
} from '@/components/ui/primitives';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { apiRequest } from '@/lib/api/client';
import { formatDateTime } from '@/lib/utils';

interface APIKeyRecord {
  id: string;
  key_id: string;
  name: string;
  environment: 'test' | 'live';
  public_key: string;
  secret_prefix: string;
  status: string;
  permissions: string[];
  last_used_at?: string | null;
  expires_at?: string | null;
  created_at: string;
}

const ALL_PERMISSIONS = [
  { id: 'invoices:create', label: 'Create invoice' },
  { id: 'invoices:read', label: 'Read invoice' },
  { id: 'transactions:read', label: 'Read transactions' },
  { id: 'balance:read', label: 'Read balance' },
  { id: 'webhooks:manage', label: 'Manage webhooks' },
  { id: 'withdrawals:request', label: 'Request withdrawal (PSBT only)' }
];

export default function ApiKeysPage() {
  const queryClient = useQueryClient();
  const [name, setName] = useState('Storefront Backend');
  const [environment, setEnvironment] = useState<'test' | 'live'>('test');
  const [expiresInDays, setExpiresInDays] = useState('90');
  const [selectedPerms, setSelectedPerms] = useState<string[]>([
    'invoices:create',
    'invoices:read',
    'transactions:read',
    'balance:read'
  ]);
  const [revealedSecret, setRevealedSecret] = useState<{
    public_key: string;
    secret_key: string;
    name: string;
  } | null>(null);
  const [errMsg, setErrMsg] = useState('');
  const [busy, setBusy] = useState(false);

  const { data } = useQuery({
    queryKey: ['api-keys'],
    queryFn: () => apiRequest<{ api_keys: APIKeyRecord[] }>('/api/v1/api-keys')
  });

  const togglePerm = (perm: string) => {
    setSelectedPerms((prev) =>
      prev.includes(perm) ? prev.filter((p) => p !== perm) : [...prev, perm]
    );
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    setBusy(true);
    try {
      const res = await apiRequest<{ api_key: APIKeyRecord; secret_key: string }>(
        '/api/v1/api-keys',
        {
          method: 'POST',
          body: JSON.stringify({
            name,
            environment,
            permissions: selectedPerms,
            expires_in_days: Number(expiresInDays) || 0
          })
        }
      );
      setRevealedSecret({
        public_key: res.api_key.public_key,
        secret_key: res.secret_key,
        name: res.api_key.name
      });
      await queryClient.invalidateQueries({ queryKey: ['api-keys'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to create API key');
    } finally {
      setBusy(false);
    }
  };

  const handleRotate = async (id: string) => {
    setErrMsg('');
    const res = await apiRequest<{ api_key: APIKeyRecord; secret_key: string }>(
      `/api/v1/api-keys/${id}/rotate`,
      { method: 'POST' }
    );
    setRevealedSecret({
      public_key: res.api_key.public_key,
      secret_key: res.secret_key,
      name: res.api_key.name
    });
    await queryClient.invalidateQueries({ queryKey: ['api-keys'] });
  };

  const handleRevoke = async (id: string) => {
    await apiRequest(`/api/v1/api-keys/${id}`, { method: 'DELETE' });
    await queryClient.invalidateQueries({ queryKey: ['api-keys'] });
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Merchant API Credentials</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Generate least-privilege Test and Live API keys. Secret keys are SHA-256 hashed at rest and shown only once.
          </p>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>Generate API Key</CardTitle>
            <CardDescription>
              Separate test (`pk_test_` / `sk_test_`) and live (`pk_live_` / `sk_live_`) credentials.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {errMsg && <Alert tone="danger" className="mb-4">{errMsg}</Alert>}
            <form onSubmit={handleCreate} className="space-y-4">
              <div className="grid sm:grid-cols-3 gap-4">
                <div>
                  <Label htmlFor="key-name">Key Label</Label>
                  <Input
                    id="key-name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    required
                  />
                </div>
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
                      <SelectItem value="test">Test</SelectItem>
                      <SelectItem value="live">Live</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <Label htmlFor="key-expiry">Expiration (Days, 0 = Never)</Label>
                  <Input
                    id="key-expiry"
                    type="number"
                    min="0"
                    value={expiresInDays}
                    onChange={(e) => setExpiresInDays(e.target.value)}
                  />
                </div>
              </div>

              <div>
                <Label>Granular Permissions</Label>
                <div className="grid sm:grid-cols-3 gap-2">
                  {ALL_PERMISSIONS.map((p) => (
                    <label
                      key={p.id}
                      className="flex items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3 py-2 text-xs cursor-pointer"
                    >
                      <Checkbox
                        checked={selectedPerms.includes(p.id)}
                        onCheckedChange={() => togglePerm(p.id)}
                      />
                      <span>{p.label}</span>
                    </label>
                  ))}
                </div>
              </div>

              <Button type="submit" disabled={busy}>
                <Plus className="h-4 w-4" /> {busy ? 'Generating...' : 'Create API Credentials'}
              </Button>
            </form>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Active & Revoked Credentials</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                    <th className="py-2.5 pr-3">Name / Key ID</th>
                    <th className="py-2.5 pr-3">Env</th>
                    <th className="py-2.5 pr-3">Public Key</th>
                    <th className="py-2.5 pr-3">Secret</th>
                    <th className="py-2.5 pr-3">Permissions</th>
                    <th className="py-2.5 pr-3">Last Used</th>
                    <th className="py-2.5 pr-3">Status</th>
                    <th className="py-2.5">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {(data?.api_keys ?? []).map((k) => (
                    <tr key={k.id}>
                      <td className="py-2.5 pr-3">
                        <div className="font-medium">{k.name}</div>
                        <div className="font-mono text-[11px] text-[var(--fg-muted)]">{k.key_id}</div>
                      </td>
                      <td className="py-2.5 pr-3">
                        <Badge tone={k.environment === 'live' ? 'bitcoin' : 'info'}>
                          {k.environment.toUpperCase()}
                        </Badge>
                      </td>
                      <td className="py-2.5 pr-3 font-mono">{k.public_key}</td>
                      <td className="py-2.5 pr-3 font-mono text-[var(--fg-muted)]">{k.secret_prefix}</td>
                      <td className="py-2.5 pr-3">
                        <div className="flex flex-wrap gap-1 max-w-[220px]">
                          {(k.permissions ?? []).map((p) => (
                            <Badge key={p} tone="neutral">{p}</Badge>
                          ))}
                        </div>
                      </td>
                      <td className="py-2.5 pr-3 text-[var(--fg-muted)]">
                        {formatDateTime(k.last_used_at)}
                      </td>
                      <td className="py-2.5 pr-3">
                        <StatusBadge status={k.status} />
                      </td>
                      <td className="py-2.5">
                        {k.status === 'active' && (
                          <div className="flex items-center gap-1.5">
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              onClick={() => handleRotate(k.id)}
                              title="Rotate key"
                            >
                              <RotateCw className="h-3.5 w-3.5" />
                            </Button>
                            <Button
                              type="button"
                              size="sm"
                              variant="danger"
                              onClick={() => handleRevoke(k.id)}
                              title="Revoke key"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          </div>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {(data?.api_keys ?? []).length === 0 && (
                <div className="py-8 text-center text-xs text-[var(--fg-muted)]">
                  No API keys created yet.
                </div>
              )}
            </div>
          </CardContent>
        </Card>

        <Modal
          open={Boolean(revealedSecret)}
          onClose={() => setRevealedSecret(null)}
          title="Save Your Secret API Key"
        >
          {revealedSecret && (
            <div className="space-y-4 text-xs">
              <Alert tone="warning" title="Displayed Once Only">
                <span className="inline-flex items-center gap-1">
                  <KeyRound className="h-3.5 w-3.5 shrink-0" />
                  Copy and store your Secret API Key securely now. It cannot be retrieved again after closing this dialog.
                </span>
              </Alert>
              <div className="space-y-2 rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3">
                <div className="flex items-center justify-between">
                  <span className="text-[var(--fg-muted)]">Public Key (`X-API-Key`)</span>
                  <CopyButton value={revealedSecret.public_key} />
                </div>
                <div className="font-mono break-all" data-testid="revealed-public-key">
                  {revealedSecret.public_key}
                </div>
              </div>
              <div className="space-y-2 rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3">
                <div className="flex items-center justify-between">
                  <span className="text-[var(--fg-muted)]">Secret Key (`X-API-Secret`)</span>
                  <CopyButton value={revealedSecret.secret_key} />
                </div>
                <div className="font-mono break-all text-[#F7931A]" data-testid="revealed-secret-key">
                  {revealedSecret.secret_key}
                </div>
              </div>
              <div className="flex justify-end">
                <Button type="button" onClick={() => setRevealedSecret(null)}>
                  Done
                </Button>
              </div>
            </div>
          )}
        </Modal>
      </div>
    </DashboardShell>
  );
}
