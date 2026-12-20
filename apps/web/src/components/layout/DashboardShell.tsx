'use client';

import React, { useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Activity,
  ArrowUpRight,
  BookOpen,
  Coins,
  FileText,
  Globe,
  KeyRound,
  LayoutDashboard,
  Lock,
  LogOut,
  Menu,
  Moon,
  Palette,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Sun,
  Unlock,
  Users,
  Wallet,
  Webhook,
  X
} from 'lucide-react';
import { apiRequest, fetchAuthMe, setCSRFToken } from '@/lib/api/client';
import {
  formatAssetUsd,
  getLatestMarketSnapshot,
  useLiveMarketRates
} from '@/lib/api/market';
import { connectGatewayWebSocket } from '@/lib/api/ws';
import { markTxNotified, toast, wasTxRecentlyNotified } from '@/lib/stores/toastStore';
import { useThemeStore } from '@/lib/stores/themeStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { autoRegisterSolanaFromSeed } from '@/lib/wallet/wallet-manager';
import { cn, formatBtcFromSats } from '@/lib/utils';
import { Alert, Badge, Button, Input, Label, Modal } from '@/components/ui/primitives';

const NAV_ITEMS = [
  { href: '/dashboard', label: 'Overview', icon: LayoutDashboard },
  { href: '/invoices', label: 'Invoices', icon: FileText },
  { href: '/transactions', label: 'Transactions', icon: Activity },
  { href: '/api-keys', label: 'API Keys', icon: KeyRound },
  { href: '/ip-allowlist', label: 'IP Allowlist', icon: Globe },
  { href: '/webhooks', label: 'Webhooks', icon: Webhook },
  { href: '/developers', label: 'Developers', icon: BookOpen },
  { href: '/security', label: 'Security', icon: ShieldCheck },
  { href: '/settings', label: 'Settings', icon: Settings }
];

const ADMIN_NAV_ITEMS = [
  { href: '/users', label: 'All Users', icon: Users },
  { href: '/platform-fees', label: 'Platform Fees', icon: Coins }
];

export function DashboardShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const queryClient = useQueryClient();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [unlockOpen, setUnlockOpen] = useState(false);
  const [unlockPassword, setUnlockPassword] = useState('');
  const [unlockPassphrase, setUnlockPassphrase] = useState('');
  const [showUnlockPassphrase, setShowUnlockPassphrase] = useState(false);
  const [unlockBusy, setUnlockBusy] = useState(false);
  const [unlockError, setUnlockError] = useState('');
  const loggingOutRef = useRef(false);
  const redirectingRef = useRef(false);

  const { theme, toggleTheme } = useThemeStore();
  const { isUnlocked, lockVault, unlockMasterVault, wsConnected, setWsConnected } = useVaultStore();
  // Keep shared singleton SSE live market stream active across all dashboard routes.
  useLiveMarketRates();

  const { data: me, isLoading, isError } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false
  });

  useEffect(() => {
    if (loggingOutRef.current || redirectingRef.current) return;
    if (!isLoading && isError) {
      redirectingRef.current = true;
      setCSRFToken('');
      lockVault();
      queryClient.setQueryData(['auth-me'], null);
      queryClient.removeQueries({ queryKey: ['auth-me'] });
      router.replace('/login?reason=session_expired');
    } else if (!isLoading && me && !me.has_wallet) {
      redirectingRef.current = true;
      router.replace('/onboarding');
    }
  }, [isLoading, isError, lockVault, me, queryClient, router]);

  useEffect(() => {
    if (!me?.has_wallet) return;
    const invalidateAll = () => {
      void queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
      void queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
      void queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
      void queryClient.invalidateQueries({ queryKey: ['invoices'] });
      void queryClient.invalidateQueries({ queryKey: ['multichain-invoices'] });
      void queryClient.invalidateQueries({ queryKey: ['transactions'] });
      void queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
    };
    const isBtcTxEvent = (eventName: string) =>
      eventName === 'wallet.transaction.detected' ||
      eventName === 'wallet.transaction.confirming' ||
      eventName === 'wallet.transaction.confirmed' ||
      eventName === 'wallet.tx_mempool' ||
      eventName === 'wallet.tx_confirming' ||
      eventName === 'wallet.tx_confirmed';

    const disconnect = connectGatewayWebSocket({
      onStatusChange: (connected) => {
        setWsConnected(connected);
        if (connected) {
          invalidateAll();
        }
      },
      onEvent: (evt) => {
        const direction = String(evt.data?.direction ?? '');
        const liveMarket = getLatestMarketSnapshot();
        const fiatSuffix = (asset: string, amt: number) => {
          const text = formatAssetUsd(asset, amt, liveMarket);
          return text ? ` (≈ ${text})` : '';
        };
        if (isBtcTxEvent(evt.event) && direction === 'incoming') {
          const amountSats = Number(evt.data?.amount_sats ?? 0);
          const txid = String(evt.data?.txid ?? '');
          const dedupKey = `btc:in:${txid || evt.seq}`;
          if (amountSats > 0 && markTxNotified(dedupKey)) {
            toast({
              title: 'BTC Received',
              description: `+${formatBtcFromSats(amountSats)} BTC${fiatSuffix('BTC', amountSats / 100_000_000)}`,
              actionLabel: 'View',
              onAction: () => router.push('/transactions')
            });
          }
        } else if (
          evt.event === 'withdrawal.broadcast' ||
          (isBtcTxEvent(evt.event) && direction === 'outgoing')
        ) {
          const amountSats = Number(evt.data?.amount_sats ?? 0);
          const txid = String(evt.data?.txid ?? '');
          const dedupKey = `btc:out:${txid || evt.seq}`;
          if (markTxNotified(dedupKey)) {
            toast({
              title: 'BTC Sent',
              description:
                amountSats > 0
                  ? `-${formatBtcFromSats(amountSats)} BTC${fiatSuffix('BTC', amountSats / 100_000_000)}`
                  : 'Transaction broadcast',
              actionLabel: 'View',
              onAction: () => router.push('/transactions')
            });
          }
        } else if (evt.event === 'solana.withdrawal.broadcast') {
          const sig = String(evt.data?.signature ?? '');
          const asset = String(evt.data?.asset ?? 'SOL');
          const amountDisplay = String(evt.data?.amount_display ?? '');
          markTxNotified('sol:out:recent', 15_000);
          if (markTxNotified(`sol:out:${sig || evt.seq}`)) {
            toast({
              title: `${asset} Sent`,
              description: amountDisplay
                ? `-${amountDisplay} ${asset}${fiatSuffix(asset, Number(amountDisplay))}`
                : 'Transaction broadcast',
              actionLabel: 'View',
              onAction: () => router.push('/transactions')
            });
          }
        } else if (evt.event === 'wallet.solana.balance_changed') {
          const asset = String(evt.data?.asset ?? 'SOL');
          const amountDisplay = String(evt.data?.amount_display ?? '');
          const newUnits = String(evt.data?.new_units ?? '');
          if (direction === 'incoming' && amountDisplay) {
            const dedupKey = `sol:in:${asset}:${amountDisplay}:${newUnits}`;
            if (markTxNotified(dedupKey)) {
              toast({
                title: `${asset} Received`,
                description: `+${amountDisplay} ${asset}${fiatSuffix(asset, Number(amountDisplay))}`,
                actionLabel: 'View',
                onAction: () => router.push('/transactions')
              });
            }
          } else if (direction === 'outgoing' && amountDisplay) {
            if (!wasTxRecentlyNotified('sol:out:recent', 15_000)) {
              const dedupKey = `sol:out:bal:${asset}:${amountDisplay}:${newUnits}`;
              if (markTxNotified(dedupKey)) {
                toast({
                  title: `${asset} Sent`,
                  description: `-${amountDisplay} ${asset}${fiatSuffix(asset, Number(amountDisplay))}`,
                  actionLabel: 'View',
                  onAction: () => router.push('/transactions')
                });
              }
            }
          }
        }
        invalidateAll();
      }
    });
    return disconnect;
  }, [me?.has_wallet, me?.wallet?.id, queryClient, router, setWsConnected]);

  const handleQuickUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!me) return;
    setUnlockError('');
    setUnlockBusy(true);
    try {
      await unlockMasterVault(
        unlockPassword,
        me.wallet?.master_fingerprint,
        showUnlockPassphrase ? unlockPassphrase : ''
      );
      const unlockedSeed = useVaultStore.getState().seed;
      if (unlockedSeed) {
        await autoRegisterSolanaFromSeed(
          unlockedSeed,
          me.wallet?.label ?? 'Primary Wallet',
          me.network,
          {
            walletId: me.wallet?.id,
            masterFingerprint: me.wallet?.master_fingerprint
          }
        );
        await queryClient.invalidateQueries({ queryKey: ['solana-wallets'] });
      }
      setUnlockPassword('');
      setUnlockPassphrase('');
      setShowUnlockPassphrase(false);
      setUnlockOpen(false);
      toast({
        title: 'Master Vault Unlocked',
        description: 'Bitcoin & Solana addresses are ready in memory for this session.'
      });
    } catch (err) {
      setUnlockError(err instanceof Error ? err.message : 'Incorrect wallet vault password.');
    } finally {
      setUnlockBusy(false);
    }
  };

  const handleLogout = async () => {
    loggingOutRef.current = true;
    lockVault();
    try {
      await apiRequest('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      // ignore
    }
    queryClient.setQueryData(['auth-me'], null);
    queryClient.removeQueries({ queryKey: ['auth-me'] });
    router.replace('/');
  };

  if (isLoading || !me || !me.has_wallet) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] text-sm text-[var(--fg-muted)]">
        Loading Zacrypt workspace...
      </div>
    );
  }

  const sidebarContent = (
    <div className="flex h-full flex-col">
      <div className="flex items-center px-5 py-4 border-b border-[var(--border)]">
        <img
          src="/logo.png"
          alt="Zacrypt"
          className="h-9 w-9 rounded-full object-contain"
        />
      </div>

      <nav className="flex-1 overflow-y-auto px-3 py-4 space-y-1">
        {[...NAV_ITEMS, ...(me.is_admin ? ADMIN_NAV_ITEMS : [])].map((item) => {
          const active = pathname === item.href || pathname.startsWith(item.href + '/');
          const Icon = item.icon;
          return (
            <Link
              key={item.href}
              href={item.href}
              onClick={() => setMobileOpen(false)}
              className={cn(
                'flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors',
                active
                  ? 'bg-[#F7931A]/15 text-[#F7931A] font-medium'
                  : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)]'
              )}
            >
              <Icon className="h-4 w-4 shrink-0" />
              <span>{item.label}</span>
            </Link>
          );
        })}
      </nav>

      <div className="border-t border-[var(--border)] p-4 space-y-3">
        <div className="flex items-center justify-between text-xs">
          <span className="text-[var(--fg-muted)]">Signing Vault</span>
          {isUnlocked ? (
            <button
              type="button"
              onClick={lockVault}
              className="inline-flex items-center gap-1 text-emerald-400 hover:underline cursor-pointer"
            >
              <Unlock className="h-3.5 w-3.5" /> Unlocked (Lock)
            </button>
          ) : (
            <button
              type="button"
              data-testid="sidebar-unlock-vault-btn"
              onClick={() => {
                setUnlockError('');
                setUnlockPassword('');
                setUnlockPassphrase('');
                setShowUnlockPassphrase(false);
                setUnlockOpen(true);
                setMobileOpen(false);
              }}
              className="inline-flex items-center gap-1 text-[var(--fg-muted)] hover:text-[#F7931A] hover:underline cursor-pointer"
            >
              <Lock className="h-3.5 w-3.5" /> Locked
            </button>
          )}
        </div>
        <div className="flex items-center justify-between gap-2 rounded-lg bg-[var(--surface-muted)] px-3 py-2">
          <div className="min-w-0">
            <div className="truncate text-xs font-medium text-[var(--fg)]">{me.user.full_name}</div>
            <div className="truncate text-[11px] text-[var(--fg-muted)]">
              {me.user.email.endsWith('@wallet.local')
                ? me.wallet?.master_fingerprint
                  ? `Wallet • ${me.wallet.master_fingerprint}`
                  : 'Non-Custodial Wallet'
                : me.user.email}
            </div>
          </div>
          <button
            type="button"
            onClick={handleLogout}
            title="Sign out"
            className="rounded-md p-1.5 text-[var(--fg-muted)] hover:bg-[var(--surface)] hover:text-red-400 cursor-pointer"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </div>
    </div>
  );

  return (
    <div className="min-h-screen flex bg-[var(--bg)] text-[var(--fg)]">
      {/* Desktop Sidebar */}
      <aside className="hidden lg:block w-64 shrink-0 border-r border-[var(--border)] bg-[var(--surface)]">
        <div className="sticky top-0 h-screen">{sidebarContent}</div>
      </aside>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 lg:hidden flex">
          <div className="w-72 bg-[var(--surface)] border-r border-[var(--border)] h-full relative">
            <button
              type="button"
              onClick={() => setMobileOpen(false)}
              className="absolute right-3 top-4 p-1.5 rounded-md text-[var(--fg-muted)]"
            >
              <X className="h-5 w-5" />
            </button>
            {sidebarContent}
          </div>
          <div className="flex-1 bg-black/60" onClick={() => setMobileOpen(false)} />
        </div>
      )}

      <div className="flex-1 flex flex-col min-w-0">
        <header className="sticky top-0 z-30 flex items-center justify-between border-b border-[var(--border)] bg-[var(--surface)]/90 backdrop-blur px-4 lg:px-8 h-14">
          <div className="flex items-center gap-3">
            <button
              type="button"
              onClick={() => setMobileOpen(true)}
              className="lg:hidden rounded-md p-1.5 text-[var(--fg-muted)] hover:bg-[var(--surface-muted)]"
            >
              <Menu className="h-5 w-5" />
            </button>
            <Badge tone={me.network === 'mainnet' ? 'bitcoin' : 'info'}>
              {me.network.toUpperCase()}
            </Badge>
            <span className="hidden sm:inline-flex items-center gap-1.5 text-xs text-[var(--fg-muted)]">
              <span
                className={cn(
                  'h-2 w-2 rounded-full',
                  wsConnected ? 'bg-emerald-400' : 'bg-amber-400 animate-pulse'
                )}
              />
              {wsConnected ? 'Realtime Sync Live' : 'Reconnecting...'}
            </span>
          </div>

          <div className="flex items-center gap-2">
            <Badge tone="neutral" className="hidden sm:inline-flex">
              <ShieldAlert className="h-3 w-3 text-[#F7931A]" /> Keys Never Leave Browser
            </Badge>
            <Button type="button" variant="ghost" size="sm" onClick={toggleTheme} aria-label="Toggle theme">
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </Button>
          </div>
        </header>

        <main className="flex-1 p-4 lg:p-8 max-w-7xl w-full mx-auto">{children}</main>
      </div>

      <Modal
        open={unlockOpen}
        onClose={() => {
          if (!unlockBusy) {
            setUnlockOpen(false);
            setUnlockPassword('');
            setUnlockPassphrase('');
            setShowUnlockPassphrase(false);
            setUnlockError('');
          }
        }}
        title="Unlock Master Vault"
        maxWidthClass="max-w-md"
      >
        <form onSubmit={handleQuickUnlock} autoComplete="off" className="space-y-4">
          <p className="text-xs text-[var(--fg-muted)]">
            Unlock your local encrypted vault once to enable signing and automatically sync your paired Solana address. Your password and seed stay in memory only.
          </p>
          {unlockError && <Alert tone="danger">{unlockError}</Alert>}
          <div className="space-y-1.5">
            <Label htmlFor="sidebar-master-vault-pw">Master Vault Password</Label>
            <Input
              id="sidebar-master-vault-pw"
              name="sidebar_master_vault_pw"
              type="password"
              autoComplete="new-password"
              required
              placeholder="Enter your master vault password"
              value={unlockPassword}
              onChange={(e) => setUnlockPassword(e.target.value)}
            />
          </div>
          <div className="block">
            <button
              type="button"
              onClick={() => {
                setShowUnlockPassphrase((v) => !v);
                if (showUnlockPassphrase) setUnlockPassphrase('');
              }}
              className="text-[11px] text-[var(--fg-muted)] hover:text-[var(--fg)] underline cursor-pointer"
            >
              {showUnlockPassphrase ? 'Hide BIP39 passphrase' : 'I use an optional BIP39 passphrase'}
            </button>
          </div>
          {showUnlockPassphrase && (
            <div className="space-y-1.5">
              <Label htmlFor="sidebar-master-vault-bip39">BIP39 Passphrase</Label>
              <Input
                id="sidebar-master-vault-bip39"
                name="sidebar_master_vault_bip39"
                type="password"
                autoComplete="new-password"
                placeholder="Only if you set one when creating this wallet"
                value={unlockPassphrase}
                onChange={(e) => setUnlockPassphrase(e.target.value)}
              />
            </div>
          )}
          <div className="flex justify-end gap-2 pt-1">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={unlockBusy}
              onClick={() => setUnlockOpen(false)}
            >
              Cancel
            </Button>
            <Button type="submit" variant="primary" size="sm" disabled={unlockBusy}>
              <Unlock className="h-3.5 w-3.5" /> {unlockBusy ? 'Unlocking...' : 'Unlock Vault'}
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
