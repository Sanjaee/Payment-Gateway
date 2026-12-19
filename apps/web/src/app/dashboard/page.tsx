'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowDownLeft,
  ArrowUpRight,
  ExternalLink,
  Eye,
  EyeOff,
  Hammer,
  RefreshCw,
  Wallet
} from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import { AddWalletModal } from '@/components/dashboard/AddWalletModal';
import { DepositModal } from '@/components/dashboard/DepositModal';
import { GatewayWalletModal } from '@/components/dashboard/GatewayWalletModal';
import { MultiChainAddressPopover } from '@/components/dashboard/MultiChainAddressPopover';
import { SolanaDepositModal, type SolanaWalletItem } from '@/components/dashboard/SolanaDepositModal';
import { SolanaWithdrawModal } from '@/components/dashboard/SolanaWithdrawModal';
import { WithdrawModal } from '@/components/dashboard/WithdrawModal';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  StatusBadge
} from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';
import type { InvoiceRecord, TransactionListItem, WalletBalances, WalletSummary } from '@/lib/api/schemas';
import { toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { formatBtcFromSats, formatDateTime, formatSats, shortHash } from '@/lib/utils';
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

interface OverviewResp {
  has_wallet: boolean;
  network: 'regtest' | 'signet' | 'mainnet';
  wallet: WalletSummary;
  wallets?: WalletSummary[];
  can_manage_multi_wallet?: boolean;
  balances: WalletBalances;
  invoice_counts: {
    active_invoices: number;
    completed_invoices: number;
    expired_failed_invoices: number;
  };
  recent_txs: TransactionListItem[];
  recent_invoices: InvoiceRecord[];
}

const HIDE_BALANCE_STORAGE_KEY = 'btc_gw_hide_balance';

export default function DashboardPage() {
  const queryClient = useQueryClient();
  const lockVault = useVaultStore((s) => s.lockVault);
  const [mining, setMining] = useState(false);
  const [hideBalance, setHideBalance] = useState(false);
  const [activeChain, setActiveChain] = useState<'BTC' | 'SOL'>('BTC');
  const [depositOpen, setDepositOpen] = useState(false);
  const [withdrawOpen, setWithdrawOpen] = useState(false);
  const [solDepositOpen, setSolDepositOpen] = useState(false);
  const [solWithdrawOpen, setSolWithdrawOpen] = useState(false);
  const [gatewayWalletOpen, setGatewayWalletOpen] = useState(false);
  const [addWalletOpen, setAddWalletOpen] = useState(false);
  const [addWalletMode, setAddWalletMode] = useState<'create' | 'import'>('import');
  const [newlyAddedWallet, setNewlyAddedWallet] = useState<WalletSummary | null>(null);
  const [switchingNewWallet, setSwitchingNewWallet] = useState(false);

  useEffect(() => {
    try {
      setHideBalance(window.localStorage.getItem(HIDE_BALANCE_STORAGE_KEY) === 'true');
    } catch {
      // Ignore storage access failures in restricted environments.
    }
  }, []);

  const toggleHideBalance = () => {
    setHideBalance((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(HIDE_BALANCE_STORAGE_KEY, String(next));
      } catch {
        // Ignore storage access failures in restricted environments.
      }
      return next;
    });
  };

  const { data, isLoading, refetch } = useQuery({
    queryKey: ['dashboard-overview'],
    queryFn: () => apiRequest<OverviewResp>('/api/v1/dashboard/overview')
  });

  const { data: solData, refetch: refetchSol } = useQuery({
    queryKey: ['solana-wallets'],
    queryFn: () =>
      apiRequest<{
        network: string;
        wallets: SolanaWalletItem[];
        active_wallet?: SolanaWalletItem | null;
        paired_wallet_id?: string;
        paired_fingerprint?: string;
      }>('/api/v1/solana/wallets')
  });
  const activeSolWallet =
    solData?.active_wallet !== undefined
      ? solData.active_wallet
      : (solData?.wallets?.[0] ?? null);
  const solNetwork = solData?.network ?? (data?.network === 'mainnet' ? 'mainnet-beta' : 'devnet');
  const btcSegwitAddress =
    data?.wallet?.accounts?.find((a) => a.purpose === 'bip84')?.primary_address ?? undefined;
  const btcTaprootAddress =
    data?.wallet?.accounts?.find((a) => a.purpose === 'bip86')?.primary_address ?? undefined;

  const handleMineBlock = async () => {
    setMining(true);
    try {
      await apiRequest('/api/v1/regtest/mine', {
        method: 'POST',
        body: JSON.stringify({ blocks: 1 })
      });
      await queryClient.invalidateQueries();
    } finally {
      setMining(false);
    }
  };

  const invalidateWalletScopedQueries = async () => {
    await queryClient.invalidateQueries({ queryKey: ['auth-me'] });
    await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
    await queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
    await queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
    await queryClient.invalidateQueries({ queryKey: ['invoices'] });
    await queryClient.invalidateQueries({ queryKey: ['transactions'] });
    await queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
  };

  const walletsList =
    data?.wallets && data.wallets.length > 0
      ? data.wallets
      : data?.wallet
        ? [data.wallet]
        : [];
  const canManageMultiWallet = Boolean(data?.can_manage_multi_wallet);

  const handleConfirmSwitchNewWallet = async () => {
    if (!newlyAddedWallet || switchingNewWallet) return;
    setSwitchingNewWallet(true);
    try {
      await apiRequest(`/api/v1/wallets/${encodeURIComponent(newlyAddedWallet.id)}/activate`, {
        method: 'POST'
      });
      lockVault();
      await invalidateWalletScopedQueries();
      toast({
        title: 'Gateway Wallet Switched',
        description: `${newlyAddedWallet.label} (${newlyAddedWallet.master_fingerprint}) is now your active payment gateway.`
      });
      setNewlyAddedWallet(null);
    } catch (err) {
      toast({
        title: 'Switch Failed',
        description: err instanceof Error ? err.message : 'Unable to switch active wallet.'
      });
    } finally {
      setSwitchingNewWallet(false);
    }
  };

  const handleKeepCurrentWallet = () => {
    const added = newlyAddedWallet;
    setNewlyAddedWallet(null);
    if (added) {
      toast({
        title: 'Wallet Added to Tabs',
        description: `${added.label} (${added.master_fingerprint}) is available in your Gateway Wallet tabs.`
      });
    }
    setGatewayWalletOpen(true);
  };

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Overview</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              Ledger-reconciled Bitcoin & Solana balances, real-time invoice activity, and settlement metrics.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {data?.network === 'regtest' && (
              <Button type="button" variant="outline" size="sm" onClick={handleMineBlock} disabled={mining}>
                <Hammer className="h-3.5 w-3.5" /> {mining ? 'Mining...' : 'Mine 1 Regtest Block'}
              </Button>
            )}
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => {
                void refetch();
                void refetchSol();
              }}
            >
              <RefreshCw className="h-3.5 w-3.5" /> Refresh
            </Button>
            {data?.wallet && (
              <MultiChainAddressPopover
                walletLabel={data.wallet.label}
                masterFingerprint={data.wallet.master_fingerprint}
                btcSegwitAddress={btcSegwitAddress}
                btcTaprootAddress={btcTaprootAddress}
                solanaWallet={activeSolWallet}
                onUnlockSolana={() => setSolDepositOpen(true)}
              />
            )}
            <Button
              type="button"
              variant="primary"
              size="sm"
              data-testid="open-gateway-wallet-btn"
              disabled={!data?.wallet}
              onClick={() => setGatewayWalletOpen(true)}
            >
              <Wallet className="h-3.5 w-3.5" /> Gateway Wallet
            </Button>
          </div>
        </div>

        {isLoading || !data ? (
          <div className="space-y-4">
            <Card className="h-44 animate-pulse">
              <div />
            </Card>
            <div className="grid sm:grid-cols-3 gap-4">
              {[1, 2, 3].map((i) => (
                <Card key={i} className="h-20 animate-pulse">
                  <div />
                </Card>
              ))}
            </div>
          </div>
        ) : (
          <>
            <Card className="p-6">
              <div className="flex flex-wrap items-start justify-between gap-4">
                <div>
                  <div className="flex flex-wrap items-center gap-2.5">
                    <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-0.5">
                      <button
                        type="button"
                        data-testid="switch-chain-btc"
                        onClick={() => setActiveChain('BTC')}
                        className={`px-3 py-1 text-xs font-semibold rounded-md transition-colors cursor-pointer ${
                          activeChain === 'BTC'
                            ? 'bg-[#F7931A] text-slate-950'
                            : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                        }`}
                      >
                        BTC
                      </button>
                      <button
                        type="button"
                        data-testid="switch-chain-sol"
                        onClick={() => setActiveChain('SOL')}
                        className={`px-3 py-1 text-xs font-semibold rounded-md transition-colors cursor-pointer ${
                          activeChain === 'SOL'
                            ? 'bg-violet-500 text-white'
                            : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                        }`}
                      >
                        SOL
                      </button>
                    </div>
                    <span className="text-sm font-medium text-[var(--fg-muted)]">Estimated Balance</span>
                    <button
                      type="button"
                      onClick={toggleHideBalance}
                      aria-label={hideBalance ? 'Show balance' : 'Hide balance'}
                      aria-pressed={hideBalance}
                      title={hideBalance ? 'Show balance' : 'Hide balance'}
                      data-testid="toggle-balance-visibility"
                      className="inline-flex h-7 w-7 items-center justify-center rounded-md text-[var(--fg-muted)] transition-colors hover:bg-[var(--surface-muted)] hover:text-[var(--fg)] cursor-pointer"
                    >
                      {hideBalance ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                    </button>
                  </div>

                  {activeChain === 'BTC' ? (
                    <>
                      <div
                        className="mt-2 text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums leading-tight"
                        data-testid="total-btc-balance"
                      >
                        {hideBalance ? '******** BTC' : `${formatBtcFromSats(data.balances.total_sats)} BTC`}
                      </div>
                      <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                        {hideBalance ? '****** sats' : `${formatSats(data.balances.total_sats)} sats`}
                      </div>
                    </>
                  ) : (
                    <>
                      <div
                        className="mt-2 text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums leading-tight"
                        data-testid="total-sol-balance"
                      >
                        {hideBalance
                          ? '******** SOL'
                          : `${activeSolWallet?.sol_balance ?? '0.000000000'} SOL`}
                      </div>
                      <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                        {hideBalance
                          ? '****** USDC'
                          : `${activeSolWallet?.usdc_balance ?? '0.000000'} USDC (SPL) · ${solNetwork.toUpperCase()}`}
                      </div>
                    </>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    onClick={() => (activeChain === 'BTC' ? setDepositOpen(true) : setSolDepositOpen(true))}
                  >
                    <ArrowDownLeft className="h-3.5 w-3.5" /> Deposit
                  </Button>
                  <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    onClick={() => (activeChain === 'BTC' ? setWithdrawOpen(true) : setSolWithdrawOpen(true))}
                  >
                    <ArrowUpRight className="h-3.5 w-3.5" /> Withdraw
                  </Button>
                </div>
              </div>

              {activeChain === 'BTC' ? (
                <div className="mt-6 pt-4 border-t border-[var(--border)] grid grid-cols-2 sm:grid-cols-4 gap-4">
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Available (Confirmed)</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-emerald-400">
                      {hideBalance ? '****** BTC' : `${formatBtcFromSats(data.balances.confirmed_sats)} BTC`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Pending (Mempool)</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-amber-400">
                      {hideBalance ? '****** BTC' : `${formatBtcFromSats(data.balances.unconfirmed_sats)} BTC`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Total Received</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums">
                      {hideBalance ? '****** BTC' : `${formatBtcFromSats(data.balances.total_received_sats)} BTC`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Total Withdrawn</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums">
                      {hideBalance ? '****** BTC' : `${formatBtcFromSats(data.balances.total_withdrawn_sats)} BTC`}
                    </div>
                  </div>
                </div>
              ) : (
                <div className="mt-6 pt-4 border-t border-[var(--border)] grid grid-cols-2 sm:grid-cols-4 gap-4">
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">SOL Balance</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-emerald-400">
                      {hideBalance ? '****** SOL' : `${activeSolWallet?.sol_balance ?? '0.000000000'} SOL`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">USDC (SPL)</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-sky-400">
                      {hideBalance ? '****** USDC' : `${activeSolWallet?.usdc_balance ?? '0.000000'} USDC`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Cluster</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight uppercase">{solNetwork}</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Wallet Status</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight">
                      {activeSolWallet ? 'Watch-Only Ready' : 'Click Deposit to Activate'}
                    </div>
                  </div>
                </div>
              )}
            </Card>

            <div className="grid sm:grid-cols-3 gap-4">
              <Card className="p-4 flex items-center justify-between">
                <div>
                  <div className="text-xs text-[var(--fg-muted)]">Active Invoices</div>
                  <div className="text-2xl font-bold tabular-nums">{data.invoice_counts.active_invoices}</div>
                </div>
                <Badge tone="info">Pending / Confirming</Badge>
              </Card>
              <Card className="p-4 flex items-center justify-between">
                <div>
                  <div className="text-xs text-[var(--fg-muted)]">Completed Payments</div>
                  <div className="text-2xl font-bold tabular-nums text-emerald-400">
                    {data.invoice_counts.completed_invoices}
                  </div>
                </div>
                <Badge tone="success">Confirmed / Overpaid</Badge>
              </Card>
              <Card className="p-4 flex items-center justify-between">
                <div>
                  <div className="text-xs text-[var(--fg-muted)]">Failed / Expired / Underpaid</div>
                  <div className="text-2xl font-bold tabular-nums text-amber-400">
                    {data.invoice_counts.expired_failed_invoices}
                  </div>
                </div>
                <Badge tone="warning">Needs Review</Badge>
              </Card>
            </div>

            <div className="grid lg:grid-cols-2 gap-6">
              <Card>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div>
                    <CardTitle>Recent Invoices</CardTitle>
                    <CardDescription>Hosted checkout invoices & real-time statuses</CardDescription>
                  </div>
                  <Link href="/invoices" className="text-xs text-[#F7931A] hover:underline">
                    View all
                  </Link>
                </CardHeader>
                <CardContent>
                  {data.recent_invoices.length === 0 ? (
                    <div className="text-xs text-[var(--fg-muted)] py-6 text-center">
                      No invoices created yet.
                    </div>
                  ) : (
                    <div className="space-y-2.5">
                      {data.recent_invoices.map((inv) => (
                        <div
                          key={inv.id}
                          className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3.5 py-2.5 text-xs"
                        >
                          <div className="min-w-0">
                            <div className="font-medium flex items-center gap-2">
                              <span className="font-mono">{inv.public_id}</span>
                              {inv.external_id && (
                                <span className="text-[var(--fg-muted)]">({inv.external_id})</span>
                              )}
                            </div>
                            <div className="text-[var(--fg-muted)] mt-0.5">
                              {inv.btc_amount} BTC ({formatSats(inv.required_sats)} sats)
                            </div>
                          </div>
                          <div className="flex items-center gap-2">
                            <StatusBadge status={inv.status} />
                            <Link
                              href={`/checkout/${inv.public_id}`}
                              target="_blank"
                              className="p-1 text-[var(--fg-muted)] hover:text-[var(--fg)]"
                            >
                              <ExternalLink className="h-3.5 w-3.5" />
                            </Link>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div>
                    <CardTitle>Realtime Transaction Activity</CardTitle>
                    <CardDescription>Confirmed & mempool on-chain events</CardDescription>
                  </div>
                  <Link href="/transactions" className="text-xs text-[#F7931A] hover:underline">
                    View all
                  </Link>
                </CardHeader>
                <CardContent>
                  {data.recent_txs.length === 0 ? (
                    <div className="text-xs text-[var(--fg-muted)] py-6 text-center">
                      No on-chain transactions observed yet.
                    </div>
                  ) : (
                    <div className="space-y-2.5">
                      {data.recent_txs.map((tx) => (
                        <div
                          key={tx.id}
                          className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3.5 py-2.5 text-xs"
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            {tx.direction === 'incoming' ? (
                              <ArrowDownLeft className="h-4 w-4 text-emerald-400 shrink-0" />
                            ) : (
                              <ArrowUpRight className="h-4 w-4 text-amber-400 shrink-0" />
                            )}
                            <div className="min-w-0">
                              <div className="font-mono">{shortHash(tx.txid)}</div>
                              <div className="text-[var(--fg-muted)]">
                                {formatDateTime(tx.timestamp)} • {tx.confirmations} conf
                              </div>
                            </div>
                          </div>
                          <div className="text-right">
                            <div className="font-semibold tracking-tight tabular-nums">
                              {tx.direction === 'incoming' ? '+' : '-'}
                              {formatBtcFromSats(tx.amount_sats)} BTC
                            </div>
                            <StatusBadge
                              status={tx.status}
                              label={
                                tx.status === 'mempool' || tx.status === 'confirming'
                                  ? `${tx.status} · ${Math.min(100, Math.round((tx.confirmations / 6) * 100))}%`
                                  : undefined
                              }
                            />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>
          </>
        )}
      </div>

      <DepositModal open={depositOpen} onClose={() => setDepositOpen(false)} />
      <WithdrawModal open={withdrawOpen} onClose={() => setWithdrawOpen(false)} />
      <SolanaDepositModal
        open={solDepositOpen}
        onClose={() => setSolDepositOpen(false)}
        network={solNetwork}
        wallet={activeSolWallet}
        walletId={data?.wallet?.id}
        masterFingerprint={data?.wallet?.master_fingerprint}
      />
      <SolanaWithdrawModal
        open={solWithdrawOpen}
        onClose={() => setSolWithdrawOpen(false)}
        network={solNetwork}
        wallet={activeSolWallet}
        masterFingerprint={data?.wallet?.master_fingerprint}
      />
      {data?.wallet && (
        <GatewayWalletModal
          open={gatewayWalletOpen}
          onClose={() => setGatewayWalletOpen(false)}
          network={data.network}
          activeWallet={data.wallet}
          wallets={walletsList}
          canManageMultiWallet={canManageMultiWallet}
          onOpenCreate={() => {
            setAddWalletMode('create');
            setAddWalletOpen(true);
          }}
          onOpenImport={() => {
            setAddWalletMode('import');
            setAddWalletOpen(true);
          }}
          onWalletChanged={invalidateWalletScopedQueries}
        />
      )}
      <AddWalletModal
        open={addWalletOpen}
        onClose={() => setAddWalletOpen(false)}
        network={data?.network ?? 'signet'}
        mode={addWalletMode}
        onWalletCreated={(wallet) => setNewlyAddedWallet(wallet)}
      />

      <AlertDialog
        open={Boolean(newlyAddedWallet)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen && !switchingNewWallet) {
            handleKeepCurrentWallet();
          }
        }}
      >
        <AlertDialogContent className="border-[var(--border)] bg-[var(--surface)] text-[var(--fg)]">
          <AlertDialogHeader>
            <AlertDialogTitle>Switch to New Wallet?</AlertDialogTitle>
            <AlertDialogDescription className="text-[var(--fg-muted)]">
              {newlyAddedWallet && (
                <>
                  <strong className="text-[var(--fg)]">{newlyAddedWallet.label}</strong> (
                  <span className="font-mono">{newlyAddedWallet.master_fingerprint}</span>) has been
                  added to your wallet tabs. If you switch to this wallet,{' '}
                  <strong className="text-[var(--fg)]">
                    all new invoice payments and incoming payment gateway funds will go directly into this wallet.
                  </strong>{' '}
                  If you keep your current wallet, this new wallet will remain saved in the Gateway Wallet tabs.
                </>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel
              disabled={switchingNewWallet}
              onClick={handleKeepCurrentWallet}
              className="border-[var(--border)] bg-transparent text-[var(--fg)] hover:bg-[var(--surface-muted)]"
            >
              Keep Current Wallet
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={switchingNewWallet}
              onClick={(e) => {
                e.preventDefault();
                void handleConfirmSwitchNewWallet();
              }}
              className="bg-[#F7931A] text-slate-950 font-semibold hover:bg-[#e58512]"
            >
              {switchingNewWallet ? 'Switching...' : 'Switch to This Wallet'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </DashboardShell>
  );
}
