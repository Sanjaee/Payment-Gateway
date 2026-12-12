'use client';

import React, { useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowRight,
  BookOpen,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Settings,
  Sun,
  X
} from 'lucide-react';
import { Button } from '@/components/ui/primitives';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import { useThemeStore } from '@/lib/stores/themeStore';
import { useVaultStore } from '@/lib/stores/vaultStore';
import { cn } from '@/lib/utils';

type PublicNavSection = 'home' | 'features' | 'how-it-works' | 'security';

const PUBLIC_LINKS: Array<{
  href: string;
  label: string;
  sectionId?: PublicNavSection;
  matchPrefix?: string;
}> = [
  { href: '/', label: 'Home', sectionId: 'home' },
  { href: '/#features', label: 'Features', sectionId: 'features' },
  { href: '/#how-it-works', label: 'How It Works', sectionId: 'how-it-works' },
  { href: '/#security', label: 'Security', sectionId: 'security' },
  { href: '/docs', label: 'Documentation', matchPrefix: '/docs' }
];

function safeHttpsAvatarUrl(raw: string | undefined | null): string | null {
  if (!raw) return null;
  try {
    const parsed = new URL(raw.trim());
    return parsed.protocol === 'https:' ? parsed.toString() : null;
  } catch {
    return null;
  }
}

function ProfileAvatar({
  name,
  email,
  avatarUrl,
  sizeClass = 'h-9 w-9 text-xs'
}: {
  name?: string;
  email?: string;
  avatarUrl?: string;
  sizeClass?: string;
}) {
  const safeUrl = safeHttpsAvatarUrl(avatarUrl);
  const [imgFailed, setImgFailed] = useState(false);

  useEffect(() => {
    setImgFailed(false);
  }, [safeUrl]);

  const initial = (name || email || 'U').trim().charAt(0).toUpperCase();

  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full border border-[var(--border)] bg-[#F7931A]/15 font-semibold text-[#F7931A]',
        sizeClass
      )}
    >
      {safeUrl && !imgFailed ? (
        /* eslint-disable-next-line @next/next/no-img-element */
        <img
          src={safeUrl}
          alt={name || email || 'Profile avatar'}
          referrerPolicy="no-referrer"
          className="h-full w-full object-cover"
          onError={() => setImgFailed(true)}
        />
      ) : (
        <span>{initial}</span>
      )}
    </span>
  );
}

export function PublicNavbar() {
  const pathname = usePathname();
  const router = useRouter();
  const queryClient = useQueryClient();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [profileMenuOpen, setProfileMenuOpen] = useState(false);
  const [activeSection, setActiveSection] = useState<PublicNavSection>('home');
  const menuRef = useRef<HTMLDivElement | null>(null);
  const { theme, toggleTheme } = useThemeStore();
  const { lockVault } = useVaultStore();

  const { data: me } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false
  });

  const dashboardHref = me ? (me.has_wallet ? '/dashboard' : '/onboarding') : '/login';

  useEffect(() => {
    if (pathname !== '/') return;

    const sectionIds: PublicNavSection[] = ['features', 'how-it-works', 'security'];
    let rafId = 0;

    const updateSection = () => {
      rafId = 0;
      const hash = window.location.hash.replace('#', '');
      if (window.scrollY < 40 && (hash === '' || hash === 'home')) {
        setActiveSection('home');
        return;
      }

      const nearBottom =
        window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 24;
      if (nearBottom) {
        setActiveSection('security');
        return;
      }

      let current: PublicNavSection = 'home';
      for (const id of sectionIds) {
        const el = document.getElementById(id);
        if (!el) continue;
        if (el.getBoundingClientRect().top <= 130) {
          current = id;
        }
      }
      setActiveSection(current);
    };

    const onScroll = () => {
      if (rafId !== 0) return;
      rafId = window.requestAnimationFrame(updateSection);
    };

    updateSection();
    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('resize', onScroll, { passive: true });
    window.addEventListener('hashchange', updateSection);
    return () => {
      if (rafId !== 0) window.cancelAnimationFrame(rafId);
      window.removeEventListener('scroll', onScroll);
      window.removeEventListener('resize', onScroll);
      window.removeEventListener('hashchange', updateSection);
    };
  }, [pathname]);

  useEffect(() => {
    if (!profileMenuOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setProfileMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setProfileMenuOpen(false);
      }
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [profileMenuOpen]);

  const handleLogout = async () => {
    setProfileMenuOpen(false);
    setMobileOpen(false);
    lockVault();
    try {
      await apiRequest('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      // ignore
    }
    queryClient.setQueryData(['auth-me'], null);
    queryClient.removeQueries({ queryKey: ['auth-me'] });
    if (pathname !== '/') {
      router.replace('/');
    } else {
      router.refresh();
    }
  };

  const isNavActive = (item: (typeof PUBLIC_LINKS)[number]): boolean => {
    if (item.matchPrefix) {
      return pathname === item.matchPrefix || pathname.startsWith(item.matchPrefix + '/');
    }
    if (pathname === '/' && item.sectionId) {
      return activeSection === item.sectionId;
    }
    return false;
  };

  const handleNavClick = (
    e: React.MouseEvent<HTMLAnchorElement>,
    item: (typeof PUBLIC_LINKS)[number]
  ) => {
    setMobileOpen(false);
    if (pathname === '/' && item.sectionId) {
      e.preventDefault();
      setActiveSection(item.sectionId);
      if (item.sectionId === 'home') {
        window.scrollTo({ top: 0, behavior: 'smooth' });
        window.history.replaceState(null, '', '/');
      } else {
        document.getElementById(item.sectionId)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
        window.history.replaceState(null, '', `/#${item.sectionId}`);
      }
    }
  };

  const isLoginPage = pathname === '/login';

  return (
    <header className="sticky top-0 z-40 w-full border-b border-[var(--border)] bg-[var(--bg)]/85 backdrop-blur">
      <div className="mx-auto flex h-14 max-w-6xl items-center justify-between gap-4 px-4">
        <div className="flex items-center gap-6">
          <Link
            href="/"
            className="flex items-center gap-2 font-bold tracking-tight text-[var(--fg)]"
          >
            <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-[#F7931A] text-xs font-bold text-slate-950 shadow-xs">
              ₿
            </span>
            <span>
              Za<span className="text-[#F7931A]">crypt</span>
            </span>
          </Link>

          <nav className="hidden md:flex items-center gap-1">
            {PUBLIC_LINKS.map((item) => {
              const active = isNavActive(item);
              return (
                <Link
                  key={item.href}
                  href={item.href}
                  onClick={(e) => handleNavClick(e, item)}
                  className={cn(
                    'rounded-lg px-3 py-1.5 text-sm font-medium transition-colors',
                    active
                      ? 'bg-[#F7931A]/15 text-[#F7931A]'
                      : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)]'
                  )}
                >
                  {item.label}
                </Link>
              );
            })}
          </nav>
        </div>

        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={toggleTheme}
            aria-label="Toggle theme"
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </Button>

          <div className="hidden sm:flex items-center gap-2">
            {me ? (
              <div ref={menuRef} className="relative">
                <button
                  type="button"
                  onClick={() => setProfileMenuOpen((prev) => !prev)}
                  aria-label="Account menu"
                  aria-expanded={profileMenuOpen}
                  aria-haspopup="menu"
                  className="flex items-center rounded-full ring-offset-2 ring-offset-[var(--bg)] hover:ring-2 hover:ring-[#F7931A]/60 focus:outline-none focus:ring-2 focus:ring-[#F7931A] transition-shadow cursor-pointer"
                >
                  <ProfileAvatar
                    name={me.user.full_name}
                    email={me.user.email}
                    avatarUrl={me.user.avatar_url}
                  />
                </button>

                {profileMenuOpen && (
                  <div
                    role="menu"
                    className="absolute right-0 mt-2 w-60 rounded-xl border border-[var(--border)] bg-[var(--surface)] p-1.5 shadow-2xl"
                  >
                    <div className="px-3 py-2 border-b border-[var(--border)]">
                      <div className="truncate text-xs font-semibold text-[var(--fg)]">
                        {me.user.full_name}
                      </div>
                      <div className="truncate text-[11px] text-[var(--fg-muted)]">
                        {me.user.email.endsWith('@wallet.local')
                          ? me.wallet?.master_fingerprint
                            ? `Wallet • ${me.wallet.master_fingerprint}`
                            : 'Non-Custodial Wallet'
                          : me.user.email}
                      </div>
                    </div>

                    <div className="py-1 space-y-0.5">
                      <Link
                        href={dashboardHref}
                        role="menuitem"
                        onClick={() => setProfileMenuOpen(false)}
                        className="flex items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium text-[var(--fg)] hover:bg-[var(--surface-muted)]"
                      >
                        <LayoutDashboard className="h-3.5 w-3.5 text-[#F7931A]" />
                        Dashboard
                      </Link>
                      {me.has_wallet && (
                        <Link
                          href="/settings"
                          role="menuitem"
                          onClick={() => setProfileMenuOpen(false)}
                          className="flex items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium text-[var(--fg)] hover:bg-[var(--surface-muted)]"
                        >
                          <Settings className="h-3.5 w-3.5 text-[var(--fg-muted)]" />
                          Settings
                        </Link>
                      )}
                    </div>

                    <div className="pt-1 border-t border-[var(--border)]">
                      <button
                        type="button"
                        role="menuitem"
                        onClick={handleLogout}
                        className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium text-red-400 hover:bg-red-500/10 cursor-pointer"
                      >
                        <LogOut className="h-3.5 w-3.5" />
                        Sign Out
                      </button>
                    </div>
                  </div>
                )}
              </div>
            ) : (
              <Link href="/login">
                <Button
                  size="sm"
                  className={cn(isLoginPage && 'ring-2 ring-[#F7931A]/70 ring-offset-2 ring-offset-[var(--bg)]')}
                >
                  Sign In <ArrowRight className="h-3.5 w-3.5" />
                </Button>
              </Link>
            )}
          </div>

          <button
            type="button"
            onClick={() => setMobileOpen((prev) => !prev)}
            aria-label="Toggle navigation menu"
            className="md:hidden rounded-lg p-1.5 text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)] cursor-pointer"
          >
            {mobileOpen ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}
          </button>
        </div>
      </div>

      {mobileOpen && (
        <div className="md:hidden border-t border-[var(--border)] bg-[var(--surface)] px-4 py-3 space-y-1.5">
          {PUBLIC_LINKS.map((item) => {
            const active = isNavActive(item);
            return (
              <Link
                key={item.href}
                href={item.href}
                onClick={(e) => handleNavClick(e, item)}
                className={cn(
                  'block rounded-lg px-3 py-2 text-sm font-medium transition-colors',
                  active
                    ? 'bg-[#F7931A]/15 text-[#F7931A]'
                    : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)]'
                )}
              >
                {item.label}
              </Link>
            );
          })}
          <div className="pt-2 border-t border-[var(--border)] flex flex-col gap-2">
            {me ? (
              <>
                <div className="flex items-center gap-2.5 rounded-lg bg-[var(--surface-muted)] px-3 py-2">
                  <ProfileAvatar
                    name={me.user.full_name}
                    email={me.user.email}
                    avatarUrl={me.user.avatar_url}
                    sizeClass="h-8 w-8 text-xs"
                  />
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-xs font-semibold text-[var(--fg)]">
                      {me.user.full_name}
                    </div>
                    <div className="truncate text-[11px] text-[var(--fg-muted)]">
                      {me.user.email.endsWith('@wallet.local')
                        ? me.wallet?.master_fingerprint
                          ? `Wallet • ${me.wallet.master_fingerprint}`
                          : 'Non-Custodial Wallet'
                        : me.user.email}
                    </div>
                  </div>
                </div>
                <Link href={dashboardHref} onClick={() => setMobileOpen(false)}>
                  <Button size="md" className="w-full">
                    <LayoutDashboard className="h-4 w-4" /> Dashboard
                  </Button>
                </Link>
                <Button variant="outline" size="md" className="w-full text-red-400" onClick={handleLogout}>
                  <LogOut className="h-4 w-4" /> Sign Out
                </Button>
              </>
            ) : (
              <>
                <Link href="/login" onClick={() => setMobileOpen(false)}>
                  <Button size="md" className="w-full">
                    Sign In <ArrowRight className="h-4 w-4" />
                  </Button>
                </Link>
                <Link href="/docs" onClick={() => setMobileOpen(false)}>
                  <Button variant="outline" size="md" className="w-full">
                    <BookOpen className="h-4 w-4" /> Read Documentation
                  </Button>
                </Link>
              </>
            )}
          </div>
        </div>
      )}
    </header>
  );
}

export function PublicFooter() {
  const { data: me } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false
  });
  const dashboardHref = me ? (me.has_wallet ? '/dashboard' : '/onboarding') : '/login';

  return (
    <footer className="border-t border-[var(--border)] bg-[var(--surface-muted)]/30 py-8">
      <div className="mx-auto flex max-w-6xl flex-col items-center justify-between gap-4 px-4 sm:flex-row">
        <Link href="/" className="flex items-center gap-2 font-bold tracking-tight text-[var(--fg)]">
          <span className="flex h-6 w-6 items-center justify-center rounded-md bg-[#F7931A] text-[11px] font-bold text-slate-950">
            ₿
          </span>
          <span>
            Za<span className="text-[#F7931A]">crypt</span>
          </span>
        </Link>

        <div className="flex flex-wrap items-center justify-center gap-5 text-xs text-[var(--fg-muted)]">
          <Link href="/#features" className="hover:text-[var(--fg)] transition-colors">
            Features
          </Link>
          <Link href="/#how-it-works" className="hover:text-[var(--fg)] transition-colors">
            How It Works
          </Link>
          <Link href="/#security" className="hover:text-[var(--fg)] transition-colors">
            Security
          </Link>
          <Link href="/docs" className="hover:text-[var(--fg)] transition-colors">
            Documentation
          </Link>
          <Link href={dashboardHref} className="hover:text-[var(--fg)] transition-colors">
            {me ? 'Dashboard' : 'Sign In'}
          </Link>
        </div>

        <p className="text-xs text-[var(--fg-muted)]">
          © {new Date().getFullYear()} Zacrypt · Non-Custodial Infrastructure
        </p>
      </div>
    </footer>
  );
}
