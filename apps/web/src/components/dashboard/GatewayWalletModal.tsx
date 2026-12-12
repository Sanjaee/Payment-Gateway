'use client';

import React, { useEffect, useState } from 'react';
import { Check, Plus, Sparkles, Trash2, Wallet } from 'lucide-react';
import {
  Alert,
  Badge,
  Button,
  CopyButton,
  Modal
} from '@/components/ui/primitives';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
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
import type { WalletSummary } from '@/lib/api/schemas';
import { toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';

export function GatewayWalletModal({
  open,
  onClose,
  network,
  activeWallet,
  wallets,
  canManageMultiWallet,
  onOpenCreate,
  onOpenImport,
  onWalletChanged
}: {
  open: boolean;
  onClose: () => void;
  network: 'regtest' | 'signet' | 'mainnet';
  activeWallet: WalletSummary;
  wallets: WalletSummary[];
  canManageMultiWallet: boolean;
  onOpenCreate: () => void;
  onOpenImport: () => void;
  onWalletChanged: () => Promise<void>;
}) {
  const lockVault = useVaultStore((s) => s.lockVault);

  const [pendingSwitchWallet, setPendingSwitchWallet] = useState<WalletSummary | null>(null);
  const [switching, setSwitching] = useState(false);
  const [pendingDeleteWallet, setPendingDeleteWallet] = useState<WalletSummary | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  useEffect(() => {
    if (!open) {
      setPendingSwitchWallet(null);
      setPendingDeleteWallet(null);
      setErrMsg('');
    }
  }, [open]);

  const handleTabChange = (nextId: string) => {
    setErrMsg('');
    if (!canManageMultiWallet || nextId === activeWallet.id || switching) {
      return;
    }
    const target = wallets.find((w) => w.id === nextId);
    if (target) {
      setPendingSwitchWallet(target);
    }
  };

  const handleConfirmSwitch = async () => {
    if (!pendingSwitchWallet || switching) return;
    setSwitching(true);
    setErrMsg('');
    try {
      await apiRequest(
        `/api/v1/wallets/${encodeURIComponent(pendingSwitchWallet.id)}/activate`,
        { method: 'POST' }
      );
      lockVault();
      await onWalletChanged();
      toast({
        title: 'Gateway Wallet Switched',
        description: `${pendingSwitchWallet.label} (${pendingSwitchWallet.master_fingerprint}) is now active.`
      });
      setPendingSwitchWallet(null);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Unable to switch active wallet.');
      setPendingSwitchWallet(null);
    } finally {
      setSwitching(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!pendingDeleteWallet || deleting) return;
    setDeleting(true);
    setErrMsg('');
    try {
      await apiRequest(`/api/v1/wallets/${encodeURIComponent(pendingDeleteWallet.id)}`, {
        method: 'DELETE'
      });
      lockVault();
      await onWalletChanged();
      toast({
        title: 'Wallet Removed',
        description: `${pendingDeleteWallet.label} has been removed from your account.`
      });
      setPendingDeleteWallet(null);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Unable to remove wallet.');
      setPendingDeleteWallet(null);
    } finally {
      setDeleting(false);
    }
  };

  const list = wallets.length > 0 ? wallets : [activeWallet];
  const bip84Primary =
    activeWallet.accounts.find((a) => a.purpose === 'bip84')?.primary_address ?? '';

  return (
    <>
      <Modal
        open={open}
        onClose={onClose}
        title="Gateway Wallet"
        maxWidthClass="max-w-xl"
      >
        <div className="space-y-4">
          {errMsg && <Alert tone="danger">{errMsg}</Alert>}

          <Tabs value={activeWallet.id} onValueChange={handleTabChange}>
            <TabsList className="w-full flex flex-wrap h-auto gap-1 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-1">
              {list.map((wItem) => {
                const isActive = wItem.id === activeWallet.id;
                return (
                  <TabsTrigger
                    key={wItem.id}
                    value={wItem.id}
                    disabled={!canManageMultiWallet && !isActive}
                    data-testid={`wallet-tab-${wItem.master_fingerprint}`}
                    className="flex-1 min-w-[140px] gap-1.5 rounded-lg px-3 py-1.5 text-xs text-[var(--fg-muted)] data-[state=active]:bg-[#F7931A]/15 data-[state=active]:text-[#F7931A] data-[state=active]:border-[#F7931A]/40 dark:data-[state=active]:bg-[#F7931A]/15 dark:data-[state=active]:text-[#F7931A] dark:data-[state=active]:border-[#F7931A]/40 cursor-pointer"
                  >
                    {isActive ? (
                      <Check className="h-3.5 w-3.5 shrink-0 text-[#F7931A]" />
                    ) : (
                      <Wallet className="h-3.5 w-3.5 shrink-0 opacity-70" />
                    )}
                    <span className="max-w-[140px] truncate">{wItem.label}</span>
                    <span className="font-mono text-[10px] opacity-75">
                      {wItem.master_fingerprint}
                    </span>
                  </TabsTrigger>
                );
              })}
            </TabsList>

            <TabsContent value={activeWallet.id} className="mt-4 space-y-4">
              <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-3 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span className="font-semibold text-sm text-[var(--fg)] truncate">
                      {activeWallet.label}
                    </span>
                    <Badge tone="success">Active Payment Gateway</Badge>
                  </div>
                  <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                    fp: {activeWallet.master_fingerprint}
                  </span>
                </div>

                <div className="grid sm:grid-cols-2 gap-3 pt-1 border-t border-[var(--border)]">
                  <div>
                    <div className="text-[11px] text-[var(--fg-muted)]">Recovery Standard</div>
                    <div className="mt-0.5 font-medium text-[var(--fg)]">
                      {activeWallet.mnemonic_word_count} words • BIP84 + BIP86
                    </div>
                  </div>
                  <div>
                    <div className="text-[11px] text-[var(--fg-muted)]">Active Network</div>
                    <div className="mt-0.5 font-medium text-[var(--fg)]">
                      {network.toUpperCase()}
                    </div>
                  </div>
                </div>

                {bip84Primary && (
                  <div className="pt-2 border-t border-[var(--border)] space-y-1.5">
                    <div className="text-[11px] text-[var(--fg-muted)]">
                      Primary BIP84 Address (Index #0)
                    </div>
                    <div className="flex items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2">
                      <span className="font-mono text-[11px] break-all text-[var(--fg)]">
                        {bip84Primary}
                      </span>
                      <CopyButton value={bip84Primary} label="Copy" />
                    </div>
                  </div>
                )}
              </div>

              {canManageMultiWallet ? (
                <div className="space-y-3">
                  {list.length > 1 && (
                    <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3 space-y-2">
                      <div className="text-[11px] font-medium text-[var(--fg-muted)]">
                        Connected Wallets ({list.length}) — Switch via tabs above or remove unused wallets
                      </div>
                      <div className="space-y-1.5">
                        {list.map((wItem) => (
                          <div
                            key={wItem.id}
                            className="flex items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-xs"
                          >
                            <div className="flex items-center gap-2 min-w-0">
                              <span className="font-medium text-[var(--fg)] truncate">
                                {wItem.label}
                              </span>
                              <span className="font-mono text-[11px] text-[var(--fg-muted)]">
                                {wItem.master_fingerprint}
                              </span>
                              {wItem.id === activeWallet.id && (
                                <Badge tone="bitcoin">Active</Badge>
                              )}
                            </div>
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              disabled={list.length <= 1 || deleting}
                              data-testid={`delete-wallet-${wItem.master_fingerprint}`}
                              aria-label={`Remove ${wItem.label}`}
                              onClick={() => setPendingDeleteWallet(wItem)}
                              className="h-7 px-2 text-red-400 hover:bg-red-500/10 hover:text-red-300"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}

                  <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={list.length <= 1 || deleting}
                      title={
                        list.length <= 1
                          ? 'At least 1 wallet must remain in your account'
                          : `Remove ${activeWallet.label}`
                      }
                      data-testid="remove-active-wallet-btn"
                      onClick={() => setPendingDeleteWallet(activeWallet)}
                      className="text-red-400 border-red-500/30 hover:bg-red-500/10 hover:text-red-300"
                    >
                      <Trash2 className="h-3.5 w-3.5" /> Remove Wallet
                    </Button>

                    <div className="flex items-center gap-2">
                      <Button
                        type="button"
                        size="sm"
                        variant="secondary"
                        data-testid="create-wallet-btn"
                        onClick={() => {
                          onClose();
                          onOpenCreate();
                        }}
                      >
                        <Sparkles className="h-3.5 w-3.5 text-[#F7931A]" /> Create Wallet
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="primary"
                        data-testid="add-wallet-btn"
                        onClick={() => {
                          onClose();
                          onOpenImport();
                        }}
                      >
                        <Plus className="h-3.5 w-3.5" /> Import Wallet
                      </Button>
                    </div>
                  </div>
                </div>
              ) : (
                <Alert tone="info">
                  Sign in with Google to import, switch, or manage multiple gateway wallets.
                </Alert>
              )}
            </TabsContent>
          </Tabs>
        </div>
      </Modal>

      {/* Switch Active Wallet Confirmation */}
      <AlertDialog
        open={Boolean(pendingSwitchWallet)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen && !switching) {
            setPendingSwitchWallet(null);
          }
        }}
      >
        <AlertDialogContent className="border-[var(--border)] bg-[var(--surface)] text-[var(--fg)]">
          <AlertDialogHeader>
            <AlertDialogTitle>Switch Active Gateway Wallet?</AlertDialogTitle>
            <AlertDialogDescription className="text-[var(--fg-muted)]">
              {pendingSwitchWallet && (
                <>
                  If you switch to{' '}
                  <strong className="text-[var(--fg)]">{pendingSwitchWallet.label}</strong> (
                  <span className="font-mono">{pendingSwitchWallet.master_fingerprint}</span>),{' '}
                  <strong className="text-[var(--fg)]">
                    all new invoice payments and incoming payment gateway funds will go directly into this wallet.
                  </strong>
                </>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel
              disabled={switching}
              className="border-[var(--border)] bg-transparent text-[var(--fg)] hover:bg-[var(--surface-muted)]"
            >
              Cancel
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={switching}
              onClick={(e) => {
                e.preventDefault();
                void handleConfirmSwitch();
              }}
              className="bg-[#F7931A] text-slate-950 font-semibold hover:bg-[#e58512]"
            >
              {switching ? 'Switching...' : 'Switch to This Wallet'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Remove Wallet Confirmation */}
      <AlertDialog
        open={Boolean(pendingDeleteWallet)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen && !deleting) {
            setPendingDeleteWallet(null);
          }
        }}
      >
        <AlertDialogContent className="border-[var(--border)] bg-[var(--surface)] text-[var(--fg)]">
          <AlertDialogHeader>
            <AlertDialogTitle>Remove Wallet from Account?</AlertDialogTitle>
            <AlertDialogDescription className="text-[var(--fg-muted)]">
              {pendingDeleteWallet && (
                <>
                  Remove <strong className="text-[var(--fg)]">{pendingDeleteWallet.label}</strong> (
                  <span className="font-mono">{pendingDeleteWallet.master_fingerprint}</span>) from
                  your Google account?
                  {pendingDeleteWallet.id === activeWallet.id &&
                    ' Because this wallet is currently active, another wallet in your account will automatically become your active payment gateway.'}{' '}
                  Your encrypted local browser vault and on-chain history remain intact.
                </>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel
              disabled={deleting}
              className="border-[var(--border)] bg-transparent text-[var(--fg)] hover:bg-[var(--surface-muted)]"
            >
              Cancel
            </AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={deleting}
              onClick={(e) => {
                e.preventDefault();
                void handleConfirmDelete();
              }}
            >
              {deleting ? 'Removing...' : 'Remove Wallet'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
