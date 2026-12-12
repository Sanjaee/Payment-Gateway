'use client';

import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, RefreshCw, RotateCw, Send, Trash2 } from 'lucide-react';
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
import { apiRequest } from '@/lib/api/client';
import { formatDateTime } from '@/lib/utils';

interface WebhookEndpoint {
  id: string;
  url: string;
  description: string;
  events: string[];
  is_enabled: boolean;
  created_at: string;
}

interface WebhookDelivery {
  id: string;
  event_public_id: string;
  event_type: string;
  resource_id: string;
  endpoint_url: string;
  status: string;
  attempt_count: number;
  max_attempts: number;
  response_status?: number | null;
  error_message: string;
  created_at: string;
}

const WEBHOOK_EVENTS = [
  'invoice.created',
  'payment.detected',
  'payment.confirming',
  'payment.confirmed',
  'payment.underpaid',
  'payment.overpaid',
  'invoice.expired',
  'payment.late',
  'withdrawal.broadcast',
  'withdrawal.confirmed'
];

export default function WebhooksPage() {
  const queryClient = useQueryClient();
  const [url, setUrl] = useState('');
  const [description, setDescription] = useState('');
  const [events, setEvents] = useState<string[]>(WEBHOOK_EVENTS);
  const [secretModal, setSecretModal] = useState<string | null>(null);
  const [errMsg, setErrMsg] = useState('');

  const { data: epData } = useQuery({
    queryKey: ['webhook-endpoints'],
    queryFn: () => apiRequest<{ endpoints: WebhookEndpoint[] }>('/api/v1/webhooks/endpoints')
  });

  const { data: delData } = useQuery({
    queryKey: ['webhook-deliveries'],
    queryFn: () => apiRequest<{ deliveries: WebhookDelivery[] }>('/api/v1/webhooks/deliveries'),
    refetchInterval: 5000
  });

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    try {
      const res = await apiRequest<{ endpoint: WebhookEndpoint; secret: string }>(
        '/api/v1/webhooks/endpoints',
        {
          method: 'POST',
          body: JSON.stringify({ url, description, events })
        }
      );
      setUrl('');
      setDescription('');
      setSecretModal(res.secret);
      await queryClient.invalidateQueries({ queryKey: ['webhook-endpoints'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to create webhook endpoint');
    }
  };

  const handleRotateSecret = async (id: string) => {
    const res = await apiRequest<{ secret: string }>(
      `/api/v1/webhooks/endpoints/${id}/rotate-secret`,
      { method: 'POST' }
    );
    setSecretModal(res.secret);
  };

  const handleTest = async (id: string) => {
    await apiRequest(`/api/v1/webhooks/endpoints/${id}/test`, { method: 'POST' });
    await queryClient.invalidateQueries({ queryKey: ['webhook-deliveries'] });
  };

  const handleDelete = async (id: string) => {
    await apiRequest(`/api/v1/webhooks/endpoints/${id}`, { method: 'DELETE' });
    await queryClient.invalidateQueries({ queryKey: ['webhook-endpoints'] });
  };

  const handleRetryDelivery = async (id: string) => {
    await apiRequest(`/api/v1/webhooks/deliveries/${id}/retry`, { method: 'POST' });
    await queryClient.invalidateQueries({ queryKey: ['webhook-deliveries'] });
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Webhooks</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            HMAC-SHA256 signed event notifications (`X-Zacrypt-Signature: t=...,v1=...`) with exponential backoff retries.
          </p>
        </div>

        <Card>
          <CardHeader>
            <CardTitle>Register Webhook Endpoint</CardTitle>
            <CardDescription>Subscribe to invoice, payment, and withdrawal lifecycle events.</CardDescription>
          </CardHeader>
          <CardContent>
            {errMsg && <Alert tone="danger" className="mb-4">{errMsg}</Alert>}
            <form onSubmit={handleCreate} className="space-y-4">
              <div className="grid sm:grid-cols-2 gap-4">
                <div>
                  <Label htmlFor="wh-url">Endpoint URL</Label>
                  <Input
                    id="wh-url"
                    type="url"
                    placeholder="https://merchant.example.com/webhooks/btc"
                    value={url}
                    onChange={(e) => setUrl(e.target.value)}
                    required
                  />
                </div>
                <div>
                  <Label htmlFor="wh-desc">Description</Label>
                  <Input
                    id="wh-desc"
                    placeholder="Order fulfillment listener"
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                  />
                </div>
              </div>
              <div className="flex flex-wrap gap-2">
                {WEBHOOK_EVENTS.map((ev) => (
                  <label
                    key={ev}
                    className="inline-flex items-center gap-1.5 rounded-md border border-[var(--border)] bg-[var(--bg)] px-2.5 py-1 text-xs cursor-pointer"
                  >
                    <Checkbox
                      checked={events.includes(ev)}
                      onCheckedChange={() =>
                        setEvents((prev) =>
                          prev.includes(ev) ? prev.filter((x) => x !== ev) : [...prev, ev]
                        )
                      }
                    />
                    <span className="font-mono">{ev}</span>
                  </label>
                ))}
              </div>
              <Button type="submit">
                <Plus className="h-4 w-4" /> Add Webhook Endpoint
              </Button>
            </form>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Configured Endpoints</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            {(epData?.endpoints ?? []).map((ep) => (
              <div
                key={ep.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 text-xs"
              >
                <div className="space-y-1 min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="font-mono font-semibold truncate">{ep.url}</span>
                    <Badge tone={ep.is_enabled ? 'success' : 'neutral'}>
                      {ep.is_enabled ? 'Enabled' : 'Disabled'}
                    </Badge>
                  </div>
                  <div className="text-[var(--fg-muted)]">{ep.description || 'No description'}</div>
                </div>
                <div className="flex items-center gap-2">
                  <Button type="button" size="sm" variant="secondary" onClick={() => handleTest(ep.id)}>
                    <Send className="h-3.5 w-3.5" /> Test
                  </Button>
                  <Button type="button" size="sm" variant="outline" onClick={() => handleRotateSecret(ep.id)}>
                    <RotateCw className="h-3.5 w-3.5" /> Rotate Secret
                  </Button>
                  <Button type="button" size="sm" variant="danger" onClick={() => handleDelete(ep.id)}>
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
              </div>
            ))}
            {(epData?.endpoints ?? []).length === 0 && (
              <div className="py-6 text-center text-xs text-[var(--fg-muted)]">
                No webhook endpoints configured yet.
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Delivery Logs</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                    <th className="py-2 pr-3">Event</th>
                    <th className="py-2 pr-3">Resource</th>
                    <th className="py-2 pr-3">Endpoint</th>
                    <th className="py-2 pr-3">HTTP</th>
                    <th className="py-2 pr-3">Attempts</th>
                    <th className="py-2 pr-3">Status</th>
                    <th className="py-2">Action</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {(delData?.deliveries ?? []).map((d) => (
                    <tr key={d.id}>
                      <td className="py-2 pr-3 font-mono">{d.event_type}</td>
                      <td className="py-2 pr-3 font-mono">{d.resource_id}</td>
                      <td className="py-2 pr-3 font-mono truncate max-w-[200px]">{d.endpoint_url}</td>
                      <td className="py-2 pr-3 tabular-nums">{d.response_status ?? '—'}</td>
                      <td className="py-2 pr-3 tabular-nums">
                        {d.attempt_count}/{d.max_attempts}
                      </td>
                      <td className="py-2 pr-3">
                        <StatusBadge status={d.status} />
                      </td>
                      <td className="py-2">
                        {d.status !== 'delivered' ? (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            onClick={() => handleRetryDelivery(d.id)}
                          >
                            <RefreshCw className="h-3 w-3" /> Retry
                          </Button>
                        ) : (
                          <span className="text-[var(--fg-muted)]">{formatDateTime(d.created_at)}</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {(delData?.deliveries ?? []).length === 0 && (
                <div className="py-6 text-center text-xs text-[var(--fg-muted)]">
                  No webhook deliveries yet.
                </div>
              )}
            </div>
          </CardContent>
        </Card>

        <Modal open={Boolean(secretModal)} onClose={() => setSecretModal(null)} title="Webhook Signing Secret">
          {secretModal && (
            <div className="space-y-4 text-xs">
              <Alert tone="warning" title="Store Signing Secret Securely">
                Use this secret to verify `X-Zacrypt-Signature` HMAC-SHA256 headers on incoming webhooks.
              </Alert>
              <div className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3">
                <span className="font-mono break-all text-[#F7931A]">{secretModal}</span>
                <CopyButton value={secretModal} />
              </div>
              <div className="flex justify-end">
                <Button type="button" onClick={() => setSecretModal(null)}>Close</Button>
              </div>
            </div>
          )}
        </Modal>
      </div>
    </DashboardShell>
  );
}
