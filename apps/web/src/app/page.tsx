'use client';

import React from 'react';
import Link from 'next/link';
import { useQuery } from '@tanstack/react-query';
import {
  ArrowRight,
  BookOpen,
  CheckCircle2,
  Code2,
  KeyRound,
  Lock,
  Radio,
  ShieldCheck,
  Sparkles,
  Wallet,
  Webhook
} from 'lucide-react';
import { PublicFooter, PublicNavbar } from '@/components/layout/PublicNavbar';
import { Badge, Button, Card, CardContent } from '@/components/ui/primitives';
import { fetchAuthMe } from '@/lib/api/client';

export default function LandingPage() {
  const { data: me } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false
  });

  const loggedIn = Boolean(me);
  const dashboardHref = me?.has_wallet ? '/dashboard' : '/onboarding';

  return (
    <div className="flex min-h-screen flex-col bg-[var(--bg)] text-[var(--fg)]">
      <PublicNavbar />

      <main className="flex-1">
        {/* ---------- HERO ---------- */}
        <section className="relative overflow-hidden">
          <div
            aria-hidden
            className="pointer-events-none absolute inset-0 -z-10 bg-[radial-gradient(ellipse_at_top,rgba(247,147,26,0.14),transparent_55%)]"
          />
          <div className="mx-auto grid max-w-6xl items-center gap-12 px-4 py-16 lg:grid-cols-2 lg:py-24">
            <div>
              <div className="inline-flex items-center gap-2 rounded-full border border-[var(--border)] bg-[var(--surface-muted)]/70 px-3 py-1 text-xs font-medium text-[var(--fg-muted)]">
                <Sparkles className="h-3 w-3 text-[#F7931A]" />
                Non-custodial Bitcoin &amp; Solana payment infrastructure
              </div>

              <h1 className="mt-6 text-4xl font-extrabold leading-tight tracking-tight sm:text-5xl lg:text-6xl">
                Accept BTC, SOL &amp; USDC with{' '}
                <span className="text-[#F7931A]">zero custody</span> risk
              </h1>

              <p className="mt-6 max-w-xl text-base sm:text-lg leading-relaxed text-[var(--fg-muted)]">
                White-label hosted checkouts or pure JSON APIs backed by multi-provider real-time
                indexing, watch-only BIP84/BIP86 &amp; SLIP-0010 derivation, and local browser signing.
              </p>

              <div className="mt-8 flex flex-wrap items-center gap-3">
                {loggedIn ? (
                  <>
                    <Link href={dashboardHref}>
                      <Button size="lg">
                        Open Dashboard <ArrowRight className="h-4 w-4" />
                      </Button>
                    </Link>
                    <Link href="/docs">
                      <Button size="lg" variant="outline">
                        <BookOpen className="h-4 w-4" /> Documentation
                      </Button>
                    </Link>
                  </>
                ) : (
                  <>
                    <Link href="/login">
                      <Button size="lg">
                        Get Started — it&apos;s free
                        <ArrowRight className="h-4 w-4" />
                      </Button>
                    </Link>
                    <Link href="/docs">
                      <Button size="lg" variant="outline">
                        <BookOpen className="h-4 w-4" /> Documentation
                      </Button>
                    </Link>
                  </>
                )}
              </div>

              <div className="mt-8 flex flex-wrap gap-x-6 gap-y-2 text-sm text-[var(--fg-muted)]">
                <span className="flex items-center gap-1.5">
                  <CheckCircle2 className="h-4 w-4 text-[#F7931A]" /> Keys never leave browser
                </span>
                <span className="flex items-center gap-1.5">
                  <ShieldCheck className="h-4 w-4 text-[#F7931A]" /> Exact satoshi math
                </span>
              </div>
            </div>

            {/* Mock live checkout & webhook preview */}
            <div className="relative mx-auto w-full max-w-md">
              <div className="relative overflow-hidden rounded-2xl border border-[var(--border)] bg-zinc-950 shadow-2xl">
                <div className="relative bg-gradient-to-br from-[#F7931A]/20 via-zinc-900 to-zinc-950 p-6">
                  <div className="flex items-center justify-between gap-2">
                    <div className="inline-flex items-center gap-2 rounded-full bg-black/55 px-3 py-1 text-xs text-white/90 backdrop-blur border border-white/10">
                      <Radio className="h-3.5 w-3.5 animate-pulse text-[#F7931A]" />
                      Live checkout
                    </div>
                    <Badge tone="bitcoin">BITCOIN · BIP84</Badge>
                  </div>

                  <div className="mt-6 space-y-1">
                    <p className="text-[11px] uppercase tracking-wider text-zinc-400">
                      Invoice #inv_9d9d2f3577e7
                    </p>
                    <p className="text-3xl font-bold tracking-tight text-white tabular-nums">
                      0.00250000 BTC
                    </p>
                    <p className="text-xs text-zinc-400 tabular-nums">
                      250,000 sats · BIP84 Native SegWit
                    </p>
                  </div>

                  <div className="mt-5 rounded-xl border border-white/10 bg-black/45 px-3.5 py-2.5 flex items-center justify-between gap-2">
                    <span className="font-mono text-xs text-zinc-200 truncate">
                      bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh
                    </span>
                    <span className="shrink-0 rounded-md bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[10px] font-medium text-emerald-400">
                      Confirmed 100%
                    </span>
                  </div>
                </div>

                <div className="flex items-center gap-3 border-t border-white/10 bg-black/70 p-4">
                  <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[#F7931A] text-sm font-bold text-slate-950">
                    ₿
                  </div>
                  <div className="flex-1 min-w-0">
                    <p className="font-semibold text-sm text-white">Webhook Delivered</p>
                    <p className="text-xs font-semibold text-[#F7931A] truncate">
                      payment.confirmed · HMAC-SHA256
                    </p>
                    <p className="text-xs text-zinc-400 tabular-nums">
                      HTTP 200 OK · Signed &amp; settled non-custodially
                    </p>
                  </div>
                  <CheckCircle2 className="h-5 w-5 shrink-0 text-emerald-400" />
                </div>
              </div>

              <div className="absolute -right-4 -top-4 hidden rotate-6 rounded-xl border border-[var(--border)] bg-[var(--bg)] px-4 py-3 shadow-lg sm:block">
                <p className="text-xs text-[var(--fg-muted)]">Custody model</p>
                <p className="font-bold text-[#F7931A]">Non-Custodial ✓</p>
              </div>
            </div>
          </div>
        </section>

        {/* ---------- STATS / TRUST BAR ---------- */}
        <section className="border-y border-[var(--border)] bg-[var(--surface-muted)]/40">
          <div className="mx-auto grid max-w-6xl grid-cols-2 gap-6 px-4 py-8 text-center sm:grid-cols-4">
            {[
              { icon: Radio, title: 'Real-time', desc: 'Multi-provider · WS · SSE' },
              { icon: Lock, title: 'Zero Custody', desc: 'AES-256-GCM browser vault' },
              { icon: Wallet, title: 'Exact Accounting', desc: 'Integer sats & lamports' },
              { icon: Code2, title: 'White-Label API', desc: 'Hosted URL or JSON + QR' }
            ].map((s) => (
              <div key={s.title} className="flex flex-col items-center gap-1">
                <s.icon className="h-5 w-5 text-[#F7931A]" />
                <p className="font-semibold text-sm">{s.title}</p>
                <p className="text-xs text-[var(--fg-muted)]">{s.desc}</p>
              </div>
            ))}
          </div>
        </section>

        {/* ---------- FEATURES ---------- */}
        <section id="features" className="mx-auto max-w-6xl px-4 py-20 scroll-mt-16">
          <div className="mx-auto max-w-2xl text-center">
            <h2 className="text-3xl font-extrabold tracking-tight">
              Everything you need to accept Bitcoin &amp; Solana on your terms
            </h2>
            <p className="mt-3 text-sm sm:text-base text-[var(--fg-muted)]">
              Built for merchants and developers who want full sovereignty over keys, clean APIs,
              and real-time on-chain visibility.
            </p>
          </div>
          <div className="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {[
              {
                icon: Code2,
                title: 'Hosted & White-Label',
                desc: 'Use mode "invoice" for ready-made checkout pages or mode "whitelabel" for pure JSON + QR on your custom UI.'
              },
              {
                icon: KeyRound,
                title: 'Multi-Chain Watch-Only',
                desc: 'Derive Bitcoin BIP84/BIP86 addresses and Solana SOL/USDC addresses from one local recovery phrase.'
              },
              {
                icon: Wallet,
                title: 'Local Signing Vault',
                desc: 'Sign Bitcoin PSBTs and Solana Ed25519 transfers strictly inside encrypted browser memory.'
              },
              {
                icon: Webhook,
                title: 'Webhooks & IP Guard',
                desc: 'Receive HMAC-SHA256 signed events with exponential retries, idempotency keys, and fail-closed CIDR allowlists.'
              }
            ].map((f) => (
              <Card key={f.title} className="transition-shadow hover:shadow-lg">
                <CardContent className="p-6">
                  <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-[#F7931A]/10">
                    <f.icon className="h-5 w-5 text-[#F7931A]" />
                  </div>
                  <h3 className="mt-4 font-semibold text-base">{f.title}</h3>
                  <p className="mt-1.5 text-sm text-[var(--fg-muted)] leading-relaxed">{f.desc}</p>
                </CardContent>
              </Card>
            ))}
          </div>
        </section>

        {/* ---------- HOW IT WORKS ---------- */}
        <section
          id="how-it-works"
          className="border-y border-[var(--border)] bg-[var(--surface-muted)]/40 py-20 scroll-mt-16"
        >
          <div className="mx-auto max-w-6xl px-4">
            <div className="mx-auto max-w-2xl text-center">
              <h2 className="text-3xl font-extrabold tracking-tight">
                Live in three simple steps
              </h2>
              <p className="mt-3 text-sm sm:text-base text-[var(--fg-muted)]">
                Create one unified non-custodial vault, generate scoped API credentials, and start
                settling BTC, SOL, and USDC payments.
              </p>
            </div>

            <div className="mt-12 grid gap-8 md:grid-cols-3">
              {[
                {
                  step: '01',
                  title: 'Create your local vault',
                  desc: 'Sign in with Google and generate or import a 12/24-word mnemonic encrypted in IndexedDB. Only your watch-only xpub is registered.'
                },
                {
                  step: '02',
                  title: 'Generate invoices via API',
                  desc: 'Call POST /v1/invoices with your scoped API key to get a hosted checkout URL or pure white-label JSON with a fresh BIP21 QR.'
                },
                {
                  step: '03',
                  title: 'Track & withdraw locally',
                  desc: 'Watch mempool partial payments and confirmations in real time via SSE & Webhooks, then sign PSBTs locally when withdrawing.'
                }
              ].map((s) => (
                <div key={s.step} className="relative text-center">
                  <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-[#F7931A] text-lg font-extrabold text-slate-950 tabular-nums">
                    {s.step}
                  </div>
                  <h3 className="mt-4 text-lg font-semibold">{s.title}</h3>
                  <p className="mt-2 text-sm text-[var(--fg-muted)] leading-relaxed">{s.desc}</p>
                </div>
              ))}
            </div>

            <div className="mt-10 text-center">
              <Link href="/docs">
                <Button variant="outline" size="lg">
                  Read the full documentation <ArrowRight className="h-4 w-4" />
                </Button>
              </Link>
            </div>
          </div>
        </section>

        {/* ---------- SECURITY GUARANTEE ---------- */}
        <section id="security" className="mx-auto max-w-6xl px-4 py-20 scroll-mt-16">
          <div className="mx-auto max-w-2xl text-center">
            <Badge tone="bitcoin">OWASP ASVS · NON-CUSTODIAL</Badge>
            <h2 className="mt-3 text-3xl font-extrabold tracking-tight">
              Security engineered into every boundary
            </h2>
            <p className="mt-3 text-sm sm:text-base text-[var(--fg-muted)]">
              The server sees only public descriptors, integer satoshis, and signed transactions—never
              your recovery phrase or extended private keys.
            </p>
          </div>

          <div className="mt-10 grid gap-4 md:grid-cols-3">
            {[
              {
                title: 'Zero Private Key Exposure',
                desc: 'Mnemonics, BIP39 passphrases, and xprv keys stay exclusively inside your browser using PBKDF2-SHA256 + AES-256-GCM.'
              },
              {
                title: 'Independent PSBT Verification',
                desc: 'Your browser validates recipient, amount, change address ownership, SIGHASH_ALL, witnessUtxo scripts, and fee caps before signing.'
              },
              {
                title: 'Defense-in-Depth API Guard',
                desc: 'SHA-256 hashed API secrets, CIDR IP allowlists, SSRF-protected webhooks, rate limits, and immutable PostgreSQL audit logs.'
              }
            ].map((item) => (
              <Card key={item.title}>
                <CardContent className="p-6 space-y-2">
                  <div className="flex items-center gap-2 text-sm font-semibold text-[var(--fg)]">
                    <ShieldCheck className="h-4 w-4 text-emerald-400 shrink-0" />
                    {item.title}
                  </div>
                  <p className="text-xs sm:text-sm text-[var(--fg-muted)] leading-relaxed">
                    {item.desc}
                  </p>
                </CardContent>
              </Card>
            ))}
          </div>

          <Card className="mt-10 border-[#F7931A]/30 bg-[#F7931A]/5">
            <CardContent className="flex flex-col items-center justify-between gap-4 p-8 text-center sm:flex-row sm:text-left">
              <div>
                <h3 className="text-lg font-bold">Ready to integrate pure Bitcoin payments?</h3>
                <p className="mt-1 text-sm text-[var(--fg-muted)]">
                  Explore the REST API reference, webhook signatures, and PSBT flow—or launch your
                  merchant workspace now.
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2 shrink-0">
                <Link href="/docs">
                  <Button variant="outline" size="md">
                    <BookOpen className="h-4 w-4" /> Explore Docs
                  </Button>
                </Link>
                <Link href={loggedIn ? dashboardHref : '/login'}>
                  <Button size="md">
                    {loggedIn ? 'Open Dashboard' : 'Launch Workspace'}{' '}
                    <ArrowRight className="h-4 w-4" />
                  </Button>
                </Link>
              </div>
            </CardContent>
          </Card>
        </section>
      </main>

      <PublicFooter />
    </div>
  );
}
