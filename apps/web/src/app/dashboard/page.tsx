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
import { HyperEVMDepositModal, type HyperEVMWalletItem } from '@/components/dashboard/HyperEVMDepositModal';
import { HyperEVMWithdrawModal } from '@/components/dashboard/HyperEVMWithdrawModal';
import { WithdrawModal } from '@/components/dashboard/WithdrawModal';
import { ChainIcon } from '@/components/ui/ChainIcon';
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
import {
  formatAssetUsd,
  formatMarketSource,
  formatUsd,
  useLiveMarketRates
} from '@/lib/api/market';
import type { InvoiceRecord, TransactionListItem, WalletBalances, WalletSummary } from '@/lib/api/schemas';
import { toast } from '@/lib/stores/toastStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { deriveAssociatedTokenAddress } from '@/lib/solana/address';
import { getSolanaNetworkConfig } from '@/lib/solana/networks';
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
  recent_solana_txs?: Array<{
    id: string;
    chain: string;
    network: string;
    asset: string;
    txid: string;
    direction: 'incoming' | 'outgoing';
    amount_units: number;
    amount_display: string;
    address: string;
    sender_address?: string;
    invoice_id: string;
    status: string;
    slot_or_height: number;
    timestamp: string;
  }>;
  recent_evm_txs?: Array<{
    id: string;
    chain: string;
    network: string;
    asset: string;
    txid: string;
    direction: 'incoming' | 'outgoing';
    amount_wei: string;
    amount_display: string;
    address: string;
    sender_address?: string;
    invoice_id?: string;
    status: string;
    slot_or_height: number;
    timestamp: string;
  }>;
  recent_invoices: InvoiceRecord[];
}

const HIDE_BALANCE_STORAGE_KEY = 'btc_gw_hide_balance';

export default function DashboardPage() {
  const queryClient = useQueryClient();
  const lockVault = useVaultStore((s) => s.lockVault);
  const [mining, setMining] = useState(false);
  const [hideBalance, setHideBalance] = useState(false);
  const [activeAsset, setActiveAsset] = useState<'BTC' | 'SOL' | 'USDC' | 'USDT' | 'HYPE'>('BTC');
  const [solModalAsset, setSolModalAsset] = useState<'SOL' | 'USDC' | 'USDT'>('SOL');
  const { market, streamConnected: ratesStreamConnected } = useLiveMarketRates();
  const [depositOpen, setDepositOpen] = useState(false);
  const [withdrawOpen, setWithdrawOpen] = useState(false);
  const [solDepositOpen, setSolDepositOpen] = useState(false);
  const [solWithdrawOpen, setSolWithdrawOpen] = useState(false);
  const [hypeDepositOpen, setHypeDepositOpen] = useState(false);
  const [hypeWithdrawOpen, setHypeWithdrawOpen] = useState(false);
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
    queryFn: () => apiRequest<OverviewResp>('/api/v1/dashboard/overview'),
    refetchInterval: 10_000,
    refetchIntervalInBackground: false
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
      }>('/api/v1/solana/wallets'),
    refetchInterval: 10_000,
    refetchIntervalInBackground: false
  });
  const { data: hypeData } = useQuery({
    queryKey: ['hyperevm-wallets'],
    queryFn: () =>
      apiRequest<{
        network: string;
        chain_id: number;
        wallets: HyperEVMWalletItem[];
        active_wallet?: HyperEVMWalletItem | null;
      }>('/api/v1/hyperevm/wallets'),
    refetchInterval: 10_000,
    refetchIntervalInBackground: false
  });
  const activeHypeWallet =
    hypeData?.active_wallet !== undefined
      ? hypeData.active_wallet
      : (hypeData?.wallets?.[0] ?? null);
  const hypeNetwork = hypeData?.network ?? (data?.network === 'mainnet' ? 'mainnet' : 'testnet');
  const hypeChainId = hypeData?.chain_id ?? (hypeNetwork === 'mainnet' ? 999 : 998);
  const { data: solInvoicesData, refetch: refetchSolInvoices } = useQuery({
    queryKey: ['multichain-invoices'],
    queryFn: () =>
      apiRequest<{
        invoices: Array<{
          id: string;
          id_public: string;
          external_id: string;
          chain: 'solana' | 'hyperevm';
          asset: string;
          expected_amount: string;
          status: string;
          created_at: string;
        }>;
      }>('/api/v1/multi-chain/invoices'),
    refetchInterval: 10_000,
    refetchIntervalInBackground: false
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

  const activeAssetPrice =
    activeAsset === 'USDC' || activeAsset === 'USDT'
      ? (market?.assets?.[activeAsset] ?? {
          symbol: activeAsset,
          usd: 1.0,
          change_24h_pct: 0,
          source: 'peg',
          updated_at: ''
        })
      : market?.assets?.[activeAsset];
  const btcAmountNum = Number(data?.balances?.total_sats ?? 0) / 100_000_000;
  const solAmountNum = Number(activeSolWallet?.sol_balance ?? '0');
  const usdcAmountNum = Number(activeSolWallet?.usdc_balance ?? '0');
  const usdtAmountNum = Number(activeSolWallet?.usdt_balance ?? '0');
  const solNetCfg = getSolanaNetworkConfig(solNetwork);
  const usdcMint = activeSolWallet?.usdc_mint || solNetCfg.usdcMint;
  const usdtMint = activeSolWallet?.usdt_mint || solNetCfg.usdtMint;
  const usdcAta =
    activeSolWallet?.usdc_ata ||
    (activeSolWallet?.public_address
      ? deriveAssociatedTokenAddress(activeSolWallet.public_address, usdcMint)
      : '');
  const usdtAta =
    activeSolWallet?.usdt_ata ||
    (activeSolWallet?.public_address
      ? deriveAssociatedTokenAddress(activeSolWallet.public_address, usdtMint)
      : '');
  const hypeAmountNum = Number(activeHypeWallet?.hype_balance ?? '0');
  const activeUsdApprox = (() => {
    if (!activeAssetPrice || activeAssetPrice.usd <= 0) return '';
    if (activeAsset === 'BTC') return formatUsd(btcAmountNum * activeAssetPrice.usd);
    if (activeAsset === 'SOL') return formatUsd(solAmountNum * activeAssetPrice.usd);
    if (activeAsset === 'USDC') return formatUsd(usdcAmountNum * activeAssetPrice.usd);
    if (activeAsset === 'HYPE') return formatUsd(hypeAmountNum * activeAssetPrice.usd);
    return formatUsd(usdtAmountNum * activeAssetPrice.usd);
  })();
  const spotPriceText =
    activeAssetPrice && activeAssetPrice.usd > 0 ? formatUsd(activeAssetPrice.usd) : '';
  const change24h = activeAssetPrice?.change_24h_pct ?? 0;
  const isFeedLive = Boolean(
    activeAsset === 'USDC' || activeAsset === 'USDT'
      ? true
      : market?.connected && ratesStreamConnected
  );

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
    await queryClient.invalidateQueries({ queryKey: ['hyperevm-wallets'] });
    await queryClient.invalidateQueries({ queryKey: ['multichain-invoices'] });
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
                void refetchSolInvoices();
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
                hyperevmWallet={activeHypeWallet}
                onUnlockHyperEVM={() => setHypeDepositOpen(true)}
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
                    <div className="inline-flex flex-wrap rounded-lg border border-[var(--border)] bg-[var(--bg)] p-0.5 gap-0.5">
                      {(
                        [
                          { id: 'BTC', icon: 'bitcoin', activeClass: 'bg-[#F7931A] text-slate-950' },
                          { id: 'SOL', icon: 'solana', activeClass: 'bg-violet-500 text-white' },
                          { id: 'USDC', icon: 'usdc', activeClass: 'bg-[#2775CA] text-white' },
                          { id: 'USDT', icon: 'usdt', activeClass: 'bg-[#26A17B] text-white' },
                          { id: 'HYPE', icon: 'hyperevm', activeClass: 'bg-[#0B1F1C] text-[#97FCE4] border border-[#97FCE4]/40' }
                        ] as const
                      ).map((tab) => (
                        <button
                          key={tab.id}
                          type="button"
                          data-testid={`switch-chain-${tab.id.toLowerCase()}`}
                          onClick={() => {
                            setActiveAsset(tab.id);
                            if (tab.id === 'SOL' || tab.id === 'USDC' || tab.id === 'USDT') {
                              setSolModalAsset(tab.id);
                            }
                          }}
                          className={`inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-semibold rounded-md transition-colors cursor-pointer ${
                            activeAsset === tab.id
                              ? tab.activeClass
                              : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                          }`}
                        >
                          <ChainIcon chain={tab.icon} size="sm" />
                          {tab.id}
                        </button>
                      ))}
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
                    {spotPriceText && (
                      <div
                        data-testid="live-market-price-pill"
                        title={`Live USD price via ${formatMarketSource(activeAssetPrice?.source)}`}
                        className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--bg)] px-2.5 py-0.5 text-[11px] font-medium tabular-nums text-[var(--fg)]"
                      >
                        <span
                          className={`h-1.5 w-1.5 rounded-full ${
                            isFeedLive ? 'bg-emerald-400 animate-pulse' : 'bg-amber-400'
                          }`}
                        />
                        <span className="text-[var(--fg-muted)]">{activeAsset}</span>
                        <span>{spotPriceText}</span>
                        {change24h !== 0 && (
                          <span className={change24h >= 0 ? 'text-emerald-400' : 'text-red-400'}>
                            {change24h >= 0 ? '+' : ''}
                            {change24h.toFixed(2)}%
                          </span>
                        )}
                      </div>
                    )}
                  </div>

                  {activeAsset === 'BTC' && (
                    <>
                      <div
                        className="mt-2 text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums leading-tight"
                        data-testid="total-btc-balance"
                      >
                        {hideBalance ? '******** BTC' : `${formatBtcFromSats(data.balances.total_sats)} BTC`}
                      </div>
                      <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                        {hideBalance
                          ? '****** sats'
                          : `${formatSats(data.balances.total_sats)} sats${activeUsdApprox ? ` · ≈ ${activeUsdApprox}` : ''}`}
                      </div>
                    </>
                  )}
                  {activeAsset === 'SOL' && (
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
                          ? '****** USD'
                          : `Solana Native${activeUsdApprox ? ` · ≈ ${activeUsdApprox}` : ''} · ${solNetwork.toUpperCase()}`}
                      </div>
                    </>
                  )}
                  {activeAsset === 'USDC' && (
                    <>
                      <div
                        className="mt-2 text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums leading-tight"
                        data-testid="total-usdc-balance"
                      >
                        {hideBalance
                          ? '******** USDC'
                          : `${activeSolWallet?.usdc_balance ?? '0.000000'} USDC`}
                      </div>
                      <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                        {hideBalance
                          ? '****** USD'
                          : `USD Coin (Solana SPL)${activeUsdApprox ? ` · ≈ ${activeUsdApprox}` : ''} · ${solNetwork.toUpperCase()}`}
                      </div>
                    </>
                  )}
                  {activeAsset === 'USDT' && (
                    <>
                      <div
                        className="mt-2 text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums leading-tight"
                        data-testid="total-usdt-balance"
                      >
                        {hideBalance
                          ? '******** USDT'
                          : `${activeSolWallet?.usdt_balance ?? '0.000000'} USDT`}
                      </div>
                      <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                        {hideBalance
                          ? '****** USD'
                          : `Tether USD (Solana SPL)${activeUsdApprox ? ` · ≈ ${activeUsdApprox}` : ''} · ${solNetwork.toUpperCase()}`}
                      </div>
                    </>
                  )}
                  {activeAsset === 'HYPE' && (
                    <>
                      <div
                        className="mt-2 text-3xl sm:text-4xl font-semibold tracking-tight tabular-nums leading-tight"
                        data-testid="total-hype-balance"
                      >
                        {hideBalance
                          ? '******** HYPE'
                          : `${activeHypeWallet?.hype_balance ?? '0.000000000'} HYPE`}
                      </div>
                      <div className="mt-1 text-sm text-[var(--fg-muted)] tabular-nums">
                        {hideBalance
                          ? '****** USD'
                          : `HyperEVM Native${activeUsdApprox ? ` · ≈ ${activeUsdApprox}` : ''} · CHAIN ID ${hypeChainId}`}
                      </div>
                    </>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    onClick={() => {
                      if (activeAsset === 'BTC') {
                        setDepositOpen(true);
                      } else if (activeAsset === 'HYPE') {
                        setHypeDepositOpen(true);
                      } else {
                        setSolModalAsset(activeAsset);
                        setSolDepositOpen(true);
                      }
                    }}
                  >
                    <ArrowDownLeft className="h-3.5 w-3.5" /> Deposit {activeAsset}
                  </Button>
                  <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    onClick={() => {
                      if (activeAsset === 'BTC') {
                        setWithdrawOpen(true);
                      } else if (activeAsset === 'HYPE') {
                        setHypeWithdrawOpen(true);
                      } else {
                        setSolModalAsset(activeAsset);
                        setSolWithdrawOpen(true);
                      }
                    }}
                  >
                    <ArrowUpRight className="h-3.5 w-3.5" /> Withdraw {activeAsset}
                  </Button>
                </div>
              </div>

              {activeAsset === 'BTC' && (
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
              )}
              {activeAsset === 'SOL' && (
                <div className="mt-6 pt-4 border-t border-[var(--border)] grid grid-cols-2 sm:grid-cols-4 gap-4">
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">SOL Balance (Gas)</div>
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
                    <div className="text-xs text-[var(--fg-muted)]">USDT (SPL)</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-teal-400">
                      {hideBalance ? '****** USDT' : `${activeSolWallet?.usdt_balance ?? '0.000000'} USDT`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Cluster / Status</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight">
                      {activeSolWallet ? `${solNetwork.toUpperCase()} · Ready` : 'Click Deposit to Activate'}
                    </div>
                  </div>
                </div>
              )}
              {(activeAsset === 'USDC' || activeAsset === 'USDT') && (
                <div className="mt-6 pt-4 border-t border-[var(--border)] grid grid-cols-2 sm:grid-cols-4 gap-4">
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">{activeAsset} Balance (SPL)</div>
                    <div className={`mt-1 text-sm font-semibold tracking-tight tabular-nums ${activeAsset === 'USDC' ? 'text-sky-400' : 'text-teal-400'}`}>
                      {hideBalance
                        ? `****** ${activeAsset}`
                        : `${activeAsset === 'USDC' ? (activeSolWallet?.usdc_balance ?? '0.000000') : (activeSolWallet?.usdt_balance ?? '0.000000')} ${activeAsset}`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">SOL Gas Available</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-emerald-400">
                      {hideBalance ? '****** SOL' : `${activeSolWallet?.sol_balance ?? '0.000000000'} SOL`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Token Contract (CA)</div>
                    <div
                      className="mt-1 text-xs font-mono font-medium tracking-tight truncate"
                      title={activeAsset === 'USDC' ? usdcMint : usdtMint}
                    >
                      {shortHash(activeAsset === 'USDC' ? usdcMint : usdtMint, 6, 5)}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">{activeAsset} Account (ATA)</div>
                    <div
                      className="mt-1 text-xs font-mono font-medium tracking-tight truncate"
                      title={(activeAsset === 'USDC' ? usdcAta : usdtAta) || 'Activate Solana wallet first'}
                    >
                      {(activeAsset === 'USDC' ? usdcAta : usdtAta)
                        ? shortHash(activeAsset === 'USDC' ? usdcAta : usdtAta, 6, 5)
                        : 'Activate First'}
                    </div>
                  </div>
                </div>
              )}
              {activeAsset === 'HYPE' && (
                <div className="mt-6 pt-4 border-t border-[var(--border)] grid grid-cols-2 sm:grid-cols-4 gap-4">
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">HYPE Balance</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight tabular-nums text-[#97FCE4]">
                      {hideBalance ? '****** HYPE' : `${activeHypeWallet?.hype_balance ?? '0.000000000'} HYPE`}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Network / Chain ID</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight uppercase">
                      {hypeNetwork} · {hypeChainId}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Address (0x)</div>
                    <div className="mt-1 text-xs font-mono font-medium tracking-tight truncate">
                      {activeHypeWallet ? shortHash(activeHypeWallet.public_address, 6, 5) : 'Activate First'}
                    </div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--fg-muted)]">Wallet Status</div>
                    <div className="mt-1 text-sm font-semibold tracking-tight">
                      {activeHypeWallet ? 'Watch-Only Ready' : 'Click Deposit HYPE'}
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
                  {(() => {
                    const mergedInvoices = [
                      ...data.recent_invoices.map((inv) => ({
                        key: `btc-${inv.id}`,
                        public_id: inv.public_id,
                        external_id: inv.external_id,
                        chain: 'bitcoin' as const,
                        asset: 'BTC',
                        amountNum: inv.required_sats / 100_000_000,
                        amountLine: `${inv.btc_amount} BTC (${formatSats(inv.required_sats)} sats)`,
                        status: inv.status,
                        created_at: inv.created_at
                      })),
                      ...(solInvoicesData?.invoices ?? []).map((inv) => ({
                        key: `${inv.chain}-${inv.id}`,
                        public_id: inv.id_public,
                        external_id: inv.external_id,
                        chain: inv.chain,
                        asset: inv.asset,
                        amountNum: Number(inv.expected_amount),
                        amountLine: `${inv.expected_amount} ${inv.asset}`,
                        status: inv.status,
                        created_at: inv.created_at
                      }))
                    ]
                      .sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
                      .slice(0, 8);

                    if (mergedInvoices.length === 0) {
                      return (
                        <div className="text-xs text-[var(--fg-muted)] py-6 text-center">
                          No invoices created yet.
                        </div>
                      );
                    }
                    return (
                      <div className="space-y-2.5">
                        {mergedInvoices.map((inv) => (
                          <div
                            key={inv.key}
                            className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3.5 py-2.5 text-xs"
                          >
                            <div className="flex items-center gap-2.5 min-w-0">
                              <ChainIcon chain={inv.chain} size="md" />
                              <div className="min-w-0">
                                <div className="font-medium flex items-center gap-2">
                                  <span className="font-mono truncate">{inv.public_id}</span>
                                  <Badge tone={inv.chain === 'bitcoin' ? 'bitcoin' : 'info'}>{inv.asset}</Badge>
                                  {inv.external_id && (
                                    <span className="text-[var(--fg-muted)] truncate">({inv.external_id})</span>
                                  )}
                                </div>
                                <div className="text-[var(--fg-muted)] mt-0.5 tabular-nums">
                                  {inv.amountLine}
                                  {!hideBalance && formatAssetUsd(inv.asset, inv.amountNum, market)
                                    ? ` · ≈ ${formatAssetUsd(inv.asset, inv.amountNum, market)}`
                                    : ''}
                                </div>
                              </div>
                            </div>
                            <div className="flex items-center gap-2 shrink-0">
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
                    );
                  })()}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div>
                    <CardTitle>Realtime Transaction Activity</CardTitle>
                    <CardDescription>
                      {activeAsset === 'BTC'
                        ? 'Bitcoin confirmed & mempool events'
                        : activeAsset === 'HYPE'
                          ? 'HyperEVM confirmed events'
                          : 'Solana confirmed & finalized events'}
                    </CardDescription>
                  </div>
                  <Link
                    href="/transactions"
                    className={
                      activeAsset === 'BTC'
                        ? 'text-xs text-[#F7931A] hover:underline'
                        : activeAsset === 'HYPE'
                          ? 'text-xs text-[#50E3C2] hover:underline'
                          : 'text-xs text-violet-400 hover:underline'
                    }
                  >
                    View all
                  </Link>
                </CardHeader>
                <CardContent>
                  {activeAsset === 'BTC' ? (
                    data.recent_txs.length === 0 ? (
                      <div className="text-xs text-[var(--fg-muted)] py-6 text-center">
                        No Bitcoin transactions observed yet.
                      </div>
                    ) : (
                      <div className="space-y-2.5">
                        {data.recent_txs.map((tx) => (
                          <div
                            key={tx.id}
                            className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3.5 py-2.5 text-xs"
                          >
                            <div className="flex items-center gap-2.5 min-w-0">
                              <ChainIcon chain="bitcoin" size="sm" />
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
                              {!hideBalance && formatAssetUsd('BTC', tx.amount_sats / 100_000_000, market) && (
                                <div className="text-[10px] text-[var(--fg-muted)] tabular-nums mb-0.5">
                                  ≈ {formatAssetUsd('BTC', tx.amount_sats / 100_000_000, market)}
                                </div>
                              )}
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
                    )
                  ) : activeAsset === 'HYPE' ? (
                    (data.recent_evm_txs ?? []).length === 0 ? (
                      <div className="text-xs text-[var(--fg-muted)] py-6 text-center">
                        No HyperEVM transactions observed yet.
                      </div>
                    ) : (
                      <div className="space-y-2.5">
                        {(data.recent_evm_txs ?? []).map((tx) => (
                          <div
                            key={`evm-${tx.id}-${tx.txid}`}
                            className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3.5 py-2.5 text-xs"
                          >
                            <div className="flex items-center gap-2.5 min-w-0">
                              <ChainIcon chain="hyperevm" size="sm" />
                              {tx.direction === 'incoming' ? (
                                <ArrowDownLeft className="h-4 w-4 text-emerald-400 shrink-0" />
                              ) : (
                                <ArrowUpRight className="h-4 w-4 text-amber-400 shrink-0" />
                              )}
                              <div className="min-w-0">
                                <div className="font-mono">{shortHash(tx.txid)}</div>
                                <div className="text-[var(--fg-muted)]">
                                  {formatDateTime(tx.timestamp)}
                                  {tx.slot_or_height > 0 ? ` • block #${tx.slot_or_height}` : ''}
                                </div>
                              </div>
                            </div>
                            <div className="text-right">
                              <div className="font-semibold tracking-tight tabular-nums">
                                {tx.direction === 'incoming' ? '+' : '-'}
                                {tx.amount_display} HYPE
                              </div>
                              {!hideBalance && formatAssetUsd('HYPE', Number(tx.amount_display), market) && (
                                <div className="text-[10px] text-[var(--fg-muted)] tabular-nums mb-0.5">
                                  ≈ {formatAssetUsd('HYPE', Number(tx.amount_display), market)}
                                </div>
                              )}
                              <StatusBadge status={tx.status} />
                            </div>
                          </div>
                        ))}
                      </div>
                    )
                  ) : (data.recent_solana_txs ?? []).length === 0 ? (
                    <div className="text-xs text-[var(--fg-muted)] py-6 text-center">
                      No Solana transactions observed yet.
                    </div>
                  ) : (
                    <div className="space-y-2.5">
                      {(data.recent_solana_txs ?? []).map((tx) => (
                        <div
                          key={`sol-${tx.id}-${tx.txid}`}
                          className="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3.5 py-2.5 text-xs"
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            <ChainIcon chain="solana" size="sm" />
                            {tx.direction === 'incoming' ? (
                              <ArrowDownLeft className="h-4 w-4 text-emerald-400 shrink-0" />
                            ) : (
                              <ArrowUpRight className="h-4 w-4 text-amber-400 shrink-0" />
                            )}
                            <div className="min-w-0">
                              <div className="font-mono">{shortHash(tx.txid)}</div>
                              <div className="text-[var(--fg-muted)]">
                                {formatDateTime(tx.timestamp)}
                                {tx.slot_or_height > 0 ? ` • slot #${tx.slot_or_height}` : ''}
                              </div>
                            </div>
                          </div>
                          <div className="text-right">
                            <div className="font-semibold tracking-tight tabular-nums">
                              {tx.direction === 'incoming' ? '+' : '-'}
                              {tx.amount_display} {tx.asset}
                            </div>
                            {!hideBalance && formatAssetUsd(tx.asset, Number(tx.amount_display), market) && (
                              <div className="text-[10px] text-[var(--fg-muted)] tabular-nums mb-0.5">
                                ≈ {formatAssetUsd(tx.asset, Number(tx.amount_display), market)}
                              </div>
                            )}
                            <StatusBadge status={tx.status} />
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
        initialAsset={solModalAsset}
      />
      <SolanaWithdrawModal
        open={solWithdrawOpen}
        onClose={() => setSolWithdrawOpen(false)}
        network={solNetwork}
        wallet={activeSolWallet}
        masterFingerprint={data?.wallet?.master_fingerprint}
        initialAsset={solModalAsset}
      />
      <HyperEVMDepositModal
        open={hypeDepositOpen}
        onClose={() => setHypeDepositOpen(false)}
        network={hypeNetwork}
        chainId={hypeChainId}
        wallet={activeHypeWallet}
        walletId={data?.wallet?.id}
        masterFingerprint={data?.wallet?.master_fingerprint}
      />
      <HyperEVMWithdrawModal
        open={hypeWithdrawOpen}
        onClose={() => setHypeWithdrawOpen(false)}
        network={hypeNetwork}
        wallet={activeHypeWallet}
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
