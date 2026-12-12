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
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import { connectGatewayWebSocket } from '@/lib/api/ws';
import { toast } from '@/lib/stores/toastStore';
import { useThemeStore } from '@/lib/stores/themeStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { cn, formatBtcFromSats } from '@/lib/utils';
import { Badge, Button } from '@/components/ui/primitives';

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

const notifiedIncomingTxids = new Set<string>();

export function DashboardShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const queryClient = useQueryClient();
  const [mobileOpen, setMobileOpen] = useState(false);
  const loggingOutRef = useRef(false);

  const { theme, toggleTheme } = useThemeStore();
  const { isUnlocked, lockVault, wsConnected, setWsConnected } = useVaultStore();

  const { data: me, isLoading, isError } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false
  });

  useEffect(() => {
    if (loggingOutRef.current) return;
    if (!isLoading && isError) {
      router.replace('/login');
    } else if (!isLoading && me && !me.has_wallet) {
      router.replace('/onboarding');
    }
  }, [isLoading, isError, me, router]);

  useEffect(() => {
    if (!me?.has_wallet) return;
    const disconnect = connectGatewayWebSocket({
      onStatusChange: (connected) => {
        setWsConnected(connected);
        if (connected) {
          void queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
          void queryClient.invalidateQueries({ queryKey: ['invoices'] });
          void queryClient.invalidateQueries({ queryKey: ['transactions'] });
          void queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
        }
      },
      onEvent: (evt) => {
        if (
          (evt.event === 'wallet.transaction.detected' ||
            evt.event === 'wallet.transaction.confirming' ||
            evt.event === 'wallet.transaction.confirmed') &&
          evt.data?.direction === 'incoming'
        ) {
          const amountSats = Number(evt.data?.amount_sats ?? 0);
          const txid = String(evt.data?.txid ?? '');
          const dedupKey = txid || `seq:${evt.seq}`;
          if (amountSats > 0 && !notifiedIncomingTxids.has(dedupKey)) {
            notifiedIncomingTxids.add(dedupKey);
            toast({
              title: 'BTC Received',
              description: `+${formatBtcFromSats(amountSats)} BTC`,
              actionLabel: 'View',
              onAction: () => router.push('/transactions')
            });
          }
        }
        void queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
        void queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
        void queryClient.invalidateQueries({ queryKey: ['invoices'] });
        void queryClient.invalidateQueries({ queryKey: ['transactions'] });
        void queryClient.invalidateQueries({ queryKey: ['withdrawals'] });
      }
    });
    return disconnect;
  }, [me?.has_wallet, me?.wallet?.id, queryClient, router, setWsConnected]);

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
      <div className="flex items-center gap-2.5 px-5 py-5 border-b border-[var(--border)]">
        <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#F7931A] text-slate-950 font-bold text-sm">
          ₿
        </div>
        <div>
          <div className="text-sm font-semibold tracking-tight text-[var(--fg)]">Zacrypt</div>
          <div className="text-[11px] text-[var(--fg-muted)]">Non-Custodial Infra</div>
        </div>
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
            <span className="inline-flex items-center gap-1 text-[var(--fg-muted)]">
              <Lock className="h-3.5 w-3.5" /> Locked
            </span>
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
    </div>
  );
}
