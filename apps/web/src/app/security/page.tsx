'use client';

import React, { useCallback, useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { KeyRound, Monitor, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import { ImportLocalVaultModal } from '@/components/wallet/ImportLocalVaultModal';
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
import { listVaultMetadata, type VaultPublicMetadata } from '@/lib/bitcoin/vault';
import { formatDateTime } from '@/lib/utils';

interface SessionItem {
  id: string;
  device_label: string;
  ip_address: string;
  last_seen_at: string;
  expires_at: string;
  is_current: boolean;
}

interface AuditItem {
  id: string;
  actor_type: string;
  actor_id: string;
  action: string;
  resource_type: string;
  resource_id: string;
  ip_address: string;
  created_at: string;
}

export default function SecurityPage() {
  const queryClient = useQueryClient();
  const [importOpen, setImportOpen] = useState(false);
  const [localVaults, setLocalVaults] = useState<VaultPublicMetadata[]>([]);

  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });

  const refreshLocalVaults = useCallback(() => {
    listVaultMetadata()
      .then(setLocalVaults)
      .catch(() => {});
  }, []);

  useEffect(() => {
    refreshLocalVaults();
  }, [refreshLocalVaults]);

  const { data: sessData } = useQuery({
    queryKey: ['auth-sessions'],
    queryFn: () => apiRequest<{ sessions: SessionItem[] }>('/api/v1/auth/sessions')
  });

  const { data: auditData } = useQuery({
    queryKey: ['audit-logs'],
    queryFn: () => apiRequest<{ audit_logs: AuditItem[] }>('/api/v1/audit-logs')
  });

  const handleRevoke = async (id: string) => {
    await apiRequest(`/api/v1/auth/sessions/${id}`, { method: 'DELETE' });
    await queryClient.invalidateQueries({ queryKey: ['auth-sessions'] });
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Security & Sessions</h1>
          <p className="text-xs text-[var(--fg-muted)]">
            Manage authenticated devices, review non-custodial threat controls, and inspect immutable audit logs.
          </p>
        </div>

        <Alert tone="warning" title="Client-Side Key Protection & Browser Threat Advisories">
          <ul className="list-disc pl-4 space-y-1 mt-1">
            <li><strong>XSS & Malicious Scripts:</strong> Strict Content Security Policy (CSP) is enforced by Nginx, and your mnemonic never enters cookies or server logs.</li>
            <li><strong>Clipboard Exposure:</strong> Malware can monitor clipboard contents; clear your clipboard immediately after copying recovery phrases or addresses.</li>
            <li><strong>Browser Extensions & Compromised Devices:</strong> Run Zacrypt in a clean browser profile free of untrusted extensions; for high-value Mainnet balances, verify destination addresses independently.</li>
          </ul>
        </Alert>

        <Card>
          <CardHeader>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <CardTitle className="flex items-center gap-2">
                  <KeyRound className="h-4 w-4 text-[#F7931A]" /> Local Signing Vaults (This Browser)
                </CardTitle>
                <CardDescription>
                  Encrypted PBKDF2-SHA256 + AES-256-GCM wallet seeds stored locally in IndexedDB for signing withdrawals.
                </CardDescription>
              </div>
              <Button type="button" size="sm" onClick={() => setImportOpen(true)}>
                <KeyRound className="h-3.5 w-3.5" /> Import Existing Wallet &amp; Set Password
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-2.5 text-xs">
            {localVaults.length === 0 ? (
              <Alert tone="warning">
                No encrypted signing vault found in this browser yet. Import your 12/24-word recovery phrase and set a local password to authorize withdrawals from this device.
              </Alert>
            ) : (
              localVaults.map((v) => {
                const matchesActive =
                  me?.wallet?.master_fingerprint &&
                  v.fingerprint.toLowerCase() === me.wallet.master_fingerprint.toLowerCase();
                return (
                  <div
                    key={v.walletId}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3"
                  >
                    <div>
                      <div className="font-medium flex items-center gap-2">
                        <span>{v.label}</span>
                        {matchesActive && <Badge tone="success">Matches Active Wallet</Badge>}
                      </div>
                      <div className="text-[var(--fg-muted)] mt-0.5">
                        Fingerprint: <span className="font-mono text-[var(--fg)]">{v.fingerprint}</span> •{' '}
                        <span className="tabular-nums">{v.wordCount} words</span>
                        {v.hasPassphrase ? ' + passphrase' : ''}
                      </div>
                    </div>
                    <Badge tone="neutral">AES-256-GCM</Badge>
                  </div>
                );
              })
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <ShieldCheck className="h-4 w-4 text-emerald-400" /> Active Devices & Sessions
            </CardTitle>
            <CardDescription>HTTP-only secure cookie sessions with CSRF protection</CardDescription>
          </CardHeader>
          <CardContent className="space-y-2.5">
            {(sessData?.sessions ?? []).map((s) => (
              <div
                key={s.id}
                className="flex items-center justify-between rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3 text-xs"
              >
                <div className="flex items-center gap-3">
                  <Monitor className="h-4 w-4 text-[var(--fg-muted)]" />
                  <div>
                    <div className="font-medium flex items-center gap-2">
                      {s.device_label}
                      {s.is_current && <Badge tone="success">Current Session</Badge>}
                    </div>
                    <div className="text-[var(--fg-muted)]">
                      IP: {s.ip_address || 'local'} • Last seen {formatDateTime(s.last_seen_at)}
                    </div>
                  </div>
                </div>
                {!s.is_current && (
                  <Button type="button" size="sm" variant="danger" onClick={() => handleRevoke(s.id)}>
                    <Trash2 className="h-3.5 w-3.5" /> Revoke
                  </Button>
                )}
              </div>
            ))}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <ShieldAlert className="h-4 w-4 text-[#F7931A]" /> Security Audit Log
            </CardTitle>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]">
                    <th className="py-2 pr-3">Action</th>
                    <th className="py-2 pr-3">Actor</th>
                    <th className="py-2 pr-3">Resource</th>
                    <th className="py-2 pr-3">IP</th>
                    <th className="py-2">Time</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {(auditData?.audit_logs ?? []).map((l) => (
                    <tr key={l.id}>
                      <td className="py-2 pr-3 font-mono">{l.action}</td>
                      <td className="py-2 pr-3">{l.actor_type}</td>
                      <td className="py-2 pr-3 font-mono">
                        {l.resource_type} {l.resource_id}
                      </td>
                      <td className="py-2 pr-3 font-mono">{l.ip_address || '—'}</td>
                      <td className="py-2 text-[var(--fg-muted)]">{formatDateTime(l.created_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </CardContent>
        </Card>
      </div>

      <ImportLocalVaultModal
        open={importOpen}
        onClose={() => setImportOpen(false)}
        network={me?.network ?? 'signet'}
        expectedFingerprint={me?.wallet?.master_fingerprint}
        onImported={refreshLocalVaults}
      />
    </DashboardShell>
  );
}
