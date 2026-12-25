'use client';

import React, { useEffect, useMemo, useState } from 'react';
import Link from 'next/link';
import { useQuery } from '@tanstack/react-query';
import {
  AlertTriangle,
  ArrowRight,
  BookOpen,
  CheckCircle2,
  Clock,
  Code2,
  Cpu,
  FileText,
  Globe,
  KeyRound,
  Lock,
  Radio,
  Search,
  ShieldCheck,
  Terminal,
  Wallet,
  Webhook
} from 'lucide-react';
import { PublicFooter, PublicNavbar } from '@/components/layout/PublicNavbar';
import { ChainIcon } from '@/components/ui/ChainIcon';
import { fetchAuthMe } from '@/lib/api/client';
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
  QrCodeBox,
  StatusBadge
} from '@/components/ui/primitives';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { cn } from '@/lib/utils';

type SnippetTab = {
  id: string;
  label: string;
  code: string;
};

function MultiLangCodeBlock({
  title,
  tabs
}: {
  title?: string;
  tabs: SnippetTab[];
}) {
  const [selected, setSelected] = useState(tabs[0]?.id ?? '');
  const current = tabs.find((t) => t.id === selected) ?? tabs[0]!;

  return (
    <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] px-3.5 py-2">
        <div className="flex items-center gap-1.5">
          {title && (
            <span className="text-[11px] font-medium text-[var(--fg-muted)] mr-2">{title}</span>
          )}
          {tabs.length > 1 &&
            tabs.map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => setSelected(tab.id)}
                className={cn(
                  'rounded-md px-2.5 py-1 text-[11px] font-medium transition-colors cursor-pointer',
                  current.id === tab.id
                    ? 'bg-[#F7931A]/15 text-[#F7931A]'
                    : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)]'
                )}
              >
                {tab.label}
              </button>
            ))}
        </div>
        <CopyButton value={current.code} label="Copy" />
      </div>
      <pre className="p-4 text-xs font-mono overflow-x-auto leading-relaxed text-[var(--fg)]">
        <code>{current.code}</code>
      </pre>
    </div>
  );
}

const TOC_ITEMS = [
  { id: 'quickstart', label: 'Quick Start', icon: BookOpen, keywords: 'setup oauth wallet onboarding start solana bitcoin' },
  { id: 'architecture', label: 'Non-Custodial Architecture', icon: Lock, keywords: 'bip84 bip86 slip-0010 ed25519 xpub solana aes-256-gcm vault' },
  { id: 'authentication', label: 'Authentication & API Keys', icon: KeyRound, keywords: 'headers bearer pk sk scopes idempotency' },
  { id: 'ip-allowlist', label: 'IP Allowlist & Rate Limits', icon: Globe, keywords: 'cidr ipv4 ipv6 fail closed rate limit' },
  { id: 'currencies', label: 'Currencies API', icon: Code2, keywords: 'currencies code btc sol usdc price api key v1/currencies' },
  { id: 'invoices', label: 'Create Invoice & White-Label', icon: Code2, keywords: 'post invoices btc sol usdc spl solana whitelabel hosted qr invoice_url status' },
  { id: 'invoice-layout', label: 'Hosted Invoice Layout', icon: FileText, keywords: 'hosted checkout layout preview qr btc sol usdc branding embed snap' },
  { id: 'whitelabel-sse', label: 'Realtime Checkout SSE', icon: Radio, keywords: 'eventsource underpaid overpaid confirmations stream' },
  { id: 'endpoints', label: 'REST API Reference', icon: Terminal, keywords: 'v1 transactions balance webhooks withdrawals solana' },
  { id: 'webhooks', label: 'Webhooks & HMAC Verification', icon: Webhook, keywords: 'signature hmac sha256 replay retry events chain asset' },
  { id: 'withdrawals', label: 'Withdrawals & Fees', icon: Wallet, keywords: 'psbt bip174 ed25519 solana sighash dust 546 platform fee' },
  { id: 'errors', label: 'Error Codes', icon: AlertTriangle, keywords: '400 401 403 404 409 422 429 500' }
];

const INVOICE_STATUSES = [
  'pending',
  'detected',
  'confirming',
  'confirmed',
  'underpaid',
  'overpaid',
  'expired',
  'late_payment',
  'failed'
];

const CURRENCIES_TABS: SnippetTab[] = [
  {
    id: 'calc',
    label: 'Calculate (?amount_usd=)',
    code: `curl -s "https://zacrypt.com/v1/currencies?amount_usd=1.00" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK"

# Filter 1 coin only:
# curl -s "https://zacrypt.com/v1/currencies?amount_usd=1.00&code=BTC" ...`
  },
  {
    id: 'response',
    label: 'JSON (200)',
    code: `{
  "quote_currency": "USD",
  "quote_amount_usd": "1.00",
  "currencies": [
    {
      "code": "BTC",
      "currency": "BTC",
      "chain": "bitcoin",
      "price_usd": "49261.18",
      "estimated_amount": "0.00002030",
      "estimated_units": 2030,
      "meets_minimum": true,
      "min_amount_usd": "0.27"
    },
    {
      "code": "SOL",
      "currency": "SOL",
      "chain": "solana",
      "price_usd": "61.28",
      "estimated_amount": "0.016318538",
      "estimated_units": 16318538,
      "meets_minimum": true,
      "min_amount_usd": "0.01"
    },
    {
      "code": "USDC_SOL",
      "currency": "USDC",
      "chain": "solana",
      "price_usd": "1.00",
      "estimated_amount": "1.00",
      "estimated_units": 1000000,
      "meets_minimum": true,
      "min_amount_usd": "0.01"
    }
  ]
}`
  }
];

const CREATE_INVOICE_TABS: SnippetTab[] = [
  {
    id: 'usd-wl',
    label: 'USD → BTC (Recommended)',
    code: `curl -X POST https://zacrypt.com/v1/invoices \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK" \\
  -H "Idempotency-Key: order-10001-create" \\
  -d '{
    "code": "BTC",
    "amount_usd": "1.00",
    "external_id": "ORDER-10001",
    "mode": "whitelabel",
    "white_label": true
  }'

# Server converts $1.00 USD -> exact BTC (e.g. "0.00002030")
# and locks usd_amount, usd_rate, btc_amount, btc_address, and qr.`
  },
  {
    id: 'btc',
    label: 'BTC (cURL)',
    code: `curl -X POST https://zacrypt.com/v1/invoices \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK" \\
  -H "Idempotency-Key: order-10001-create" \\
  -d '{
    "chain": "bitcoin",
    "asset": "BTC",
    "external_id": "ORDER-10001",
    "amount": "0.0025",
    "mode": "whitelabel",
    "white_label": true,
    "script_type": "bip84"
  }'`
  },
  {
    id: 'sol',
    label: 'SOL (cURL)',
    code: `curl -X POST https://zacrypt.com/v1/invoices \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK" \\
  -H "Idempotency-Key: order-10002-create" \\
  -d '{
    "chain": "solana",
    "asset": "SOL",
    "external_id": "ORDER-10002",
    "amount": "0.5",
    "mode": "whitelabel",
    "white_label": true
  }'`
  },
  {
    id: 'usdc',
    label: 'USDC SPL (cURL)',
    code: `curl -X POST https://zacrypt.com/v1/invoices \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK" \\
  -H "Idempotency-Key: order-10003-create" \\
  -d '{
    "chain": "solana",
    "asset": "USDC",
    "external_id": "ORDER-10003",
    "amount": "25.00",
    "mode": "invoice",
    "description": "Pro Subscription"
  }'`
  },
  {
    id: 'ts',
    label: 'TypeScript',
    code: `const res = await fetch('https://zacrypt.com/v1/invoices', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    'X-API-Key': process.env.ZACRYPT_PK!,
    'X-API-Secret': process.env.ZACRYPT_SK!,
    'Idempotency-Key': 'order-10001-create'
  },
  body: JSON.stringify({
    chain: 'solana', // "bitcoin" (default) or "solana"
    asset: 'USDC',   // "BTC" | "SOL" | "USDC"
    external_id: 'ORDER-10001',
    amount: '25.00',
    mode: 'invoice', // "invoice" returns invoice_url; "whitelabel" returns qr
    description: 'Order #10001',
    success_url: 'https://merchant.example/orders/10001/paid'
  })
});

const invoice = await res.json();
// Mode "invoice": redirect customer to invoice.invoice_url
// Mode "whitelabel": render QR from invoice.qr (bitcoin: or solana: URI)`
  },
  {
    id: 'go',
    label: 'Go',
    code: `payload := []byte(\`{"chain":"bitcoin","asset":"BTC","external_id":"ORDER-10001","amount":"0.0025","mode":"whitelabel","white_label":true,"script_type":"bip84"}\`)
req, _ := http.NewRequest(http.MethodPost, "https://zacrypt.com/v1/invoices", bytes.NewReader(payload))
req.Header.Set("Content-Type", "application/json")
req.Header.Set("X-API-Key", os.Getenv("ZACRYPT_PK"))
req.Header.Set("X-API-Secret", os.Getenv("ZACRYPT_SK"))
req.Header.Set("Idempotency-Key", "order-10001-create")

resp, err := http.DefaultClient.Do(req)`
  },
  {
    id: 'py',
    label: 'Python',
    code: `import os, requests

resp = requests.post(
    "https://zacrypt.com/v1/invoices",
    headers={
        "X-API-Key": os.environ["ZACRYPT_PK"],
        "X-API-Secret": os.environ["ZACRYPT_SK"],
        "Idempotency-Key": "order-10002-create",
    },
    json={
        "chain": "solana",
        "asset": "SOL",
        "external_id": "ORDER-10002",
        "amount": "0.5",
        "mode": "whitelabel",
        "white_label": True,
    },
    timeout=10,
)
invoice = resp.json()`
  }
];

const WEBHOOK_VERIFY_TABS: SnippetTab[] = [
  {
    id: 'node',
    label: 'Node.js',
    code: `import crypto from 'node:crypto';

export function verifyWebhookSignature(secret: string, header: string, rawBody: string): boolean {
  const parts = Object.fromEntries(header.split(',').map((kv) => kv.split('=')));
  const timestamp = Number(parts.t);
  if (!parts.t || !parts.v1 || !Number.isFinite(timestamp)) return false;

  // Reject replayed requests older than 5 minutes
  const ageSeconds = Math.abs(Math.floor(Date.now() / 1000) - timestamp);
  if (ageSeconds > 300) return false;

  const expected = crypto
    .createHmac('sha256', secret)
    .update(\`\${parts.t}.\${rawBody}\`)
    .digest('hex');

  const expectedBuf = Buffer.from(expected, 'utf8');
  const receivedBuf = Buffer.from(parts.v1, 'utf8');
  if (expectedBuf.length !== receivedBuf.length) return false;
  return crypto.timingSafeEqual(expectedBuf, receivedBuf);
}`
  },
  {
    id: 'go',
    label: 'Go',
    code: `func VerifyWebhookSignature(secret, header string, rawBody []byte) bool {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			ts = kv[1]
		case "v1":
			sig = kv[1]
		}
	}
	unixSec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return false
	}
	if math.Abs(float64(time.Now().Unix()-unixSec)) > 300 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(sig))
}`
  },
  {
    id: 'python',
    label: 'Python',
    code: `import hashlib, hmac, time

def verify_webhook_signature(secret: str, header: str, raw_body: bytes) -> bool:
    parts = dict(item.strip().split("=", 1) for item in header.split(",") if "=" in item)
    ts_str, sig = parts.get("t", ""), parts.get("v1", "")
    if not ts_str.isdigit() or not sig:
        return False
    if abs(int(time.time()) - int(ts_str)) > 300:
        return False
    signed_payload = ts_str.encode("utf-8") + b"." + raw_body
    expected = hmac.new(secret.encode("utf-8"), signed_payload, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, sig)`
  }
];

export default function DocsPage() {
  const [searchQuery, setSearchQuery] = useState('');
  const [activeId, setActiveId] = useState(TOC_ITEMS[0]!.id);
  const [previewState, setPreviewState] = useState<'pending' | 'underpaid' | 'confirmed' | 'overpaid'>('pending');
  const [previewAsset, setPreviewAsset] = useState<'BTC' | 'SOL' | 'USDC'>('BTC');
  const { data: me } = useQuery({
    queryKey: ['auth-me'],
    queryFn: fetchAuthMe,
    retry: false
  });
  const dashboardHref = me ? (me.has_wallet ? '/dashboard' : '/onboarding') : '/login';
  const apiKeysHref = me ? (me.has_wallet ? '/api-keys' : '/onboarding') : '/login';

  const normalizedQuery = searchQuery.trim().toLowerCase();
  const visibleIds = useMemo(() => {
    if (!normalizedQuery) return new Set(TOC_ITEMS.map((i) => i.id));
    return new Set(
      TOC_ITEMS.filter(
        (i) =>
          i.label.toLowerCase().includes(normalizedQuery) ||
          i.keywords.toLowerCase().includes(normalizedQuery)
      ).map((i) => i.id)
    );
  }, [normalizedQuery]);

  const show = (id: string) => visibleIds.has(id);

  useEffect(() => {
    const visibleItems = TOC_ITEMS.filter((item) => visibleIds.has(item.id));
    if (visibleItems.length === 0) return;

    let rafId = 0;
    const updateActiveSection = () => {
      rafId = 0;
      const nearBottom =
        window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 24;
      if (nearBottom) {
        const last = visibleItems[visibleItems.length - 1];
        if (last) setActiveId(last.id);
        return;
      }

      let currentId = visibleItems[0]!.id;
      for (const item of visibleItems) {
        const el = document.getElementById(item.id);
        if (!el) continue;
        if (el.getBoundingClientRect().top <= 130) {
          currentId = item.id;
        } else {
          break;
        }
      }
      setActiveId(currentId);
    };

    const onScrollOrResize = () => {
      if (rafId !== 0) return;
      rafId = window.requestAnimationFrame(updateActiveSection);
    };

    updateActiveSection();
    window.addEventListener('scroll', onScrollOrResize, { passive: true });
    window.addEventListener('resize', onScrollOrResize, { passive: true });
    return () => {
      if (rafId !== 0) window.cancelAnimationFrame(rafId);
      window.removeEventListener('scroll', onScrollOrResize);
      window.removeEventListener('resize', onScrollOrResize);
    };
  }, [visibleIds]);

  return (
    <div className="flex min-h-screen flex-col bg-[var(--bg)] text-[var(--fg)]">
      <PublicNavbar />

      {/* Top Docs Hero */}
      <section className="border-b border-[var(--border)] bg-[var(--surface-muted)]/35">
        <div className="mx-auto max-w-6xl px-4 py-10">
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="max-w-2xl space-y-2">
              <Badge tone="bitcoin">API v1 · NON-CUSTODIAL REFERENCE</Badge>
              <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">
                Zacrypt Documentation
              </h1>
              <p className="text-sm sm:text-base text-[var(--fg-muted)] leading-relaxed">
                Complete integration guide for non-custodial multi-chain invoices (BTC, SOL &amp; USDC SPL),
                white-label JSON + QR checkouts, real-time SSE streams, HMAC-SHA256 webhooks, and local signing.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Link href={apiKeysHref}>
                <Button size="md">
                  Get API Keys <ArrowRight className="h-4 w-4" />
                </Button>
              </Link>
            </div>
          </div>

          <div className="mt-6 max-w-md relative">
            <Search className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-[var(--fg-muted)]" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Filter docs (e.g. whitelabel, webhook, psbt, sse, allowlist)..."
              className="pl-9"
              aria-label="Filter documentation sections"
            />
          </div>
        </div>
      </section>

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-10">
        <div className="grid lg:grid-cols-[240px_1fr] gap-8 items-start">
          {/* Sticky Sidebar TOC */}
          <aside className="lg:sticky lg:top-20 space-y-2">
            <Card className="p-2.5">
              <div className="px-2.5 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-[var(--fg-muted)]">
                Contents
              </div>
              <nav className="space-y-0.5">
                {TOC_ITEMS.map((item) => {
                  const Icon = item.icon;
                  const visible = show(item.id);
                  return (
                    <a
                      key={item.id}
                      href={`#${item.id}`}
                      onClick={(e) => {
                        e.preventDefault();
                        setActiveId(item.id);
                        document
                          .getElementById(item.id)
                          ?.scrollIntoView({ behavior: 'smooth', block: 'start' });
                      }}
                      className={cn(
                        'flex items-center gap-2 rounded-lg px-2.5 py-2 text-xs transition-colors',
                        !visible && 'opacity-40',
                        activeId === item.id
                          ? 'bg-[#F7931A]/15 text-[#F7931A] font-semibold'
                          : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)]'
                      )}
                    >
                      <Icon className="h-3.5 w-3.5 shrink-0" />
                      <span className="truncate">{item.label}</span>
                    </a>
                  );
                })}
              </nav>
            </Card>
          </aside>

          {/* Documentation Content */}
          <div className="space-y-8 min-w-0">
            {visibleIds.size === 0 && (
              <Alert tone="warning" title="No sections match your filter">
                Try clearing the search box or searching for &quot;invoice&quot;,
                &quot;webhook&quot;, &quot;psbt&quot;, or &quot;error&quot;.
              </Alert>
            )}

            {/* 1. Quick Start */}
            {show('quickstart') && (
              <section id="quickstart" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">1. Quick Start</CardTitle>
                    <CardDescription>
                      Go from Google Sign-In to live non-custodial Bitcoin &amp; Solana payments in four steps.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-5 text-sm">
                    <div className="grid sm:grid-cols-2 gap-3">
                      {[
                        {
                          step: '01',
                          title: 'Authenticate with Google',
                          desc: 'Sign in at /login using verified Google OAuth. No passwords are stored, and Google identity never accesses your Bitcoin keys.'
                        },
                        {
                          step: '02',
                          title: 'Initialize Browser Vault',
                          desc: 'Generate or import a 12/24-word BIP39 mnemonic encrypted in IndexedDB (AES-256-GCM). Only watch-only xpubs register on the backend.'
                        },
                        {
                          step: '03',
                          title: 'Generate Scoped API Keys',
                          desc: 'Open API Keys in your dashboard, choose Test or Live environment, select minimum scopes, and optionally bind CIDR IP allowlists.'
                        },
                        {
                          step: '04',
                          title: 'Create Invoices & Listen',
                          desc: 'Call POST /v1/invoices with Idempotency-Key and subscribe to signed HMAC-SHA256 webhooks or real-time SSE events.'
                        }
                      ].map((item) => (
                        <div
                          key={item.step}
                          className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5"
                        >
                          <div className="flex items-center gap-2">
                            <span className="inline-flex h-6 w-6 items-center justify-center rounded-full bg-[#F7931A] text-[11px] font-bold text-slate-950 tabular-nums">
                              {item.step}
                            </span>
                            <span className="font-semibold text-sm">{item.title}</span>
                          </div>
                          <p className="text-xs text-[var(--fg-muted)] leading-relaxed">
                            {item.desc}
                          </p>
                        </div>
                      ))}
                    </div>

                    <div className="overflow-x-auto rounded-xl border border-[var(--border)]">
                      <table className="w-full text-xs">
                        <thead className="bg-[var(--surface-muted)]/60 text-left text-[var(--fg-muted)]">
                          <tr>
                            <th className="py-2.5 px-3">Address Standard</th>
                            <th className="py-2.5 px-3">Format Prefix</th>
                            <th className="py-2.5 px-3">Derivation Path</th>
                            <th className="py-2.5 px-3">Usage</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)]">
                          <tr>
                            <td className="py-2.5 px-3 font-medium">BIP84 Native SegWit</td>
                            <td className="py-2.5 px-3 font-mono">bc1q...</td>
                            <td className="py-2.5 px-3 font-mono">m/84&apos;/0&apos;/0&apos;/0/*</td>
                            <td className="py-2.5 px-3 text-[var(--fg-muted)]">
                              Default low-fee SegWit addresses for invoices and payouts.
                            </td>
                          </tr>
                          <tr>
                            <td className="py-2.5 px-3 font-medium">BIP86 Taproot</td>
                            <td className="py-2.5 px-3 font-mono">bc1p...</td>
                            <td className="py-2.5 px-3 font-mono">m/86&apos;/0&apos;/0&apos;/0/*</td>
                            <td className="py-2.5 px-3 text-[var(--fg-muted)]">
                              Optional Taproot P2TR receive addresses via{' '}
                              <code className="font-mono">script_type: &quot;bip86&quot;</code>.
                            </td>
                          </tr>
                          <tr>
                            <td className="py-2.5 px-3 font-medium">Solana (SLIP-0010 Ed25519)</td>
                            <td className="py-2.5 px-3 font-mono">Base58...</td>
                            <td className="py-2.5 px-3 font-mono">m/44&apos;/501&apos;/0&apos;/0&apos;</td>
                            <td className="py-2.5 px-3 text-[var(--fg-muted)]">
                              Unified SOL &amp; USDC (SPL) receiving address derived from the same recovery phrase.
                            </td>
                          </tr>
                        </tbody>
                      </table>
                    </div>
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 2. Non-Custodial Architecture */}
            {show('architecture') && (
              <section id="architecture" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">2. Non-Custodial Trust Boundary</CardTitle>
                    <CardDescription>
                      Strict separation between browser key ownership and watch-only backend indexing.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <div className="grid sm:grid-cols-2 gap-4">
                      <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-4 space-y-2">
                        <div className="flex items-center gap-2 font-semibold text-sm text-emerald-400">
                          <ShieldCheck className="h-4 w-4" /> Browser Vault (Trusted Custody)
                        </div>
                        <ul className="space-y-1.5 text-[var(--fg-muted)] list-disc pl-4 leading-relaxed">
                          <li>CSPRNG entropy &amp; 12/24-word BIP39 mnemonic + optional passphrase.</li>
                          <li>IndexedDB vault encrypted with PBKDF2-SHA256 + AES-256-GCM (1 Master Password).</li>
                          <li>Local Bitcoin BIP84/BIP86 &amp; Solana SLIP-0010 Ed25519 key derivation.</li>
                          <li>Independent local transaction signing (PSBT for BTC, Ed25519 for SOL) before broadcast.</li>
                        </ul>
                      </div>

                      <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2">
                        <div className="flex items-center gap-2 font-semibold text-sm text-[#F7931A]">
                          <Cpu className="h-4 w-4" /> Gateway Backend (Watch-Only)
                        </div>
                        <ul className="space-y-1.5 text-[var(--fg-muted)] list-disc pl-4 leading-relaxed">
                          <li>Receives only public xpub/descriptors (<code className="font-mono">wpkh</code> + <code className="font-mono">tr</code>) and Solana public addresses.</li>
                          <li>Never receives, logs, or stores mnemonics, seeds, or private keys.</li>
                          <li>Multi-provider real-time WebSocket indexing with automatic failover &amp; reconciliation.</li>
                          <li>Exact integer accounting (<code className="font-mono">BIGINT</code>) in satoshis, lamports, and token base units.</li>
                        </ul>
                      </div>
                    </div>
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 3. Authentication & API Keys */}
            {show('authentication') && (
              <section id="authentication" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">3. Authentication, Scopes &amp; Idempotency</CardTitle>
                    <CardDescription>
                      Authenticate <code className="font-mono">/v1/*</code> requests with scoped API
                      key pairs and safe retry keys.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <MultiLangCodeBlock
                      title="Authentication Headers"
                      tabs={[
                        {
                          id: 'headers',
                          label: 'Headers',
                          code: `# Option A: Explicit API Key & Secret headers
X-API-Key: pk_live_...
X-API-Secret: sk_live_...

# Option B: Combined Bearer pair
Authorization: Bearer pk_live_...:sk_live_...`
                        }
                      ]}
                    />

                    <div className="overflow-x-auto rounded-xl border border-[var(--border)]">
                      <table className="w-full text-xs">
                        <thead className="bg-[var(--surface-muted)]/60 text-left text-[var(--fg-muted)]">
                          <tr>
                            <th className="py-2.5 px-3">Permission Scope</th>
                            <th className="py-2.5 px-3">Permitted Operations</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)]">
                          {[
                            ['invoices:create', 'Create new hosted or white-label BTC invoices (POST /v1/invoices).'],
                            ['invoices:read', 'List and inspect merchant invoices & payment progress.'],
                            ['transactions:read', 'Query reconciled incoming and outgoing on-chain transactions.'],
                            ['balance:read', 'Read confirmed, unconfirmed, and spendable wallet satoshi totals.'],
                            ['webhooks:manage', 'List, register, and delete merchant webhook endpoints.'],
                            ['withdrawals:request', 'Create unsigned pending_signature PSBT drafts (still requires user local signing).']
                          ].map(([scope, desc]) => (
                            <tr key={scope}>
                              <td className="py-2 px-3 font-mono text-[#F7931A]">{scope}</td>
                              <td className="py-2 px-3 text-[var(--fg-muted)]">{desc}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>

                    <Alert tone="info" title="Idempotent Retries (Idempotency-Key)">
                      Include a unique <code className="font-mono">Idempotency-Key</code> header on{' '}
                      <code className="font-mono">POST /v1/invoices</code>. Identical retries within
                      24 hours replay the original JSON payload with{' '}
                      <code className="font-mono">X-Idempotency-Replayed: true</code>. Reusing a key
                      with a different request body returns HTTP <code className="font-mono">409</code>{' '}
                      (<code className="font-mono">idempotency_conflict</code>).
                    </Alert>
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 4. IP Allowlist & Rate Limits */}
            {show('ip-allowlist') && (
              <section id="ip-allowlist" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">4. IP Allowlist &amp; Rate Limiting</CardTitle>
                    <CardDescription>
                      Fail-closed CIDR filtering for Live keys and per-credential Redis rate limits.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-3 text-xs text-[var(--fg-muted)] leading-relaxed">
                    <p>
                      Configure trusted backend server IPs or CIDR subnets (for example{' '}
                      <code className="font-mono text-[var(--fg)]">203.0.113.10/32</code> or{' '}
                      <code className="font-mono text-[var(--fg)]">2001:db8::/32</code>) in{' '}
                      <strong className="text-[var(--fg)]">IP Allowlist</strong> separately for{' '}
                      <code className="font-mono">test</code> and{' '}
                      <code className="font-mono">live</code> keys.
                    </p>
                    <ul className="list-disc pl-4 space-y-1.5">
                      <li>
                        <strong className="text-[var(--fg)]">Fail-Closed Live Protection:</strong>{' '}
                        Once any <code className="font-mono">live</code> allowlist entry exists, if
                        all entries are disabled or the client IP does not match, requests fail
                        closed with HTTP <code className="font-mono">403 ip_not_allowed</code> and
                        write an <code className="font-mono">api.ip_rejected</code> audit log.
                      </li>
                      <li>
                        <strong className="text-[var(--fg)]">Trusted Reverse Proxy Support:</strong>{' '}
                        Client IPs are verified strictly against trusted gateway proxy hops so
                        spoofed forwarded headers cannot bypass allowlists.
                      </li>
                      <li>
                        <strong className="text-[var(--fg)]">Rate Limits:</strong> Public Gateway
                        API keys allow <span className="tabular-nums font-medium text-[var(--fg)]">120 requests/minute</span>{' '}
                        per key ID; public checkout polling allows <span className="tabular-nums font-medium text-[var(--fg)]">60 requests/minute</span> per IP.
                      </li>
                    </ul>
                  </CardContent>
                </Card>
              </section>
            )}

            {/* Currencies API (API Key Required) */}
            {show('currencies') && (
              <section id="currencies" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">Currencies API (API Key Required)</CardTitle>
                    <CardDescription>
                      Fetch enabled coins (<code className="font-mono">BTC</code>,{' '}
                      <code className="font-mono">SOL</code>,{' '}
                      <code className="font-mono">USDC_SOL</code>,{' '}
                      <code className="font-mono">USDT_SOL</code>) and live USD prices using your API key.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <p className="text-[var(--fg-muted)] leading-relaxed">
                      <code className="font-mono text-[var(--fg)]">GET /v1/currencies</code> requires{' '}
                      <code className="font-mono text-[var(--fg)]">X-API-Key</code> and{' '}
                      <code className="font-mono text-[var(--fg)]">X-API-Secret</code> (any active merchant API key).
                      Pass optional <code className="font-mono text-[var(--fg)]">?amount_usd=1.00</code> (and optional{' '}
                      <code className="font-mono text-[var(--fg)]">&amp;code=BTC</code>) to calculate exact crypto amounts
                      server-side using live global USD rates. Pass <code className="font-mono text-[var(--fg)]">amount_usd</code> and{' '}
                      <code className="font-mono text-[var(--fg)]">code</code> to{' '}
                      <code className="font-mono text-[var(--fg)]">POST /v1/invoices</code> to lock the payment amount.
                    </p>
                    <MultiLangCodeBlock title="GET /v1/currencies" tabs={CURRENCIES_TABS} />
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 5. Create Invoice & White-Label API */}
            {show('invoices') && (
              <section id="invoices" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">5. Create Invoice &amp; White-Label Modes</CardTitle>
                    <CardDescription>
                      Create BTC, SOL, USDC (SPL), or USDT (SPL) invoices with exact integer accounting in Hosted Invoice
                      or Pure JSON White-Label mode.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-5 text-xs">
                    <div className="grid sm:grid-cols-2 gap-4">
                      <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-2">
                        <Badge tone="info">Hosted Invoice Mode (Default)</Badge>
                        <p className="text-[var(--fg-muted)] leading-relaxed">
                          Set <code className="font-mono">&quot;mode&quot;: &quot;invoice&quot;</code>{' '}
                          (or omit). Returns <code className="font-mono text-[#F7931A]">invoice_url</code>{' '}
                          pointing to the gateway&apos;s hosted checkout page (<code className="font-mono">/checkout/inv_...</code>)
                          and omits the raw <code className="font-mono">qr</code> payload.
                        </p>
                      </div>
                      <div className="rounded-xl border border-[#F7931A]/30 bg-[#F7931A]/5 p-4 space-y-2">
                        <Badge tone="bitcoin">White-Label JSON Mode</Badge>
                        <p className="text-[var(--fg-muted)] leading-relaxed">
                          Set <code className="font-mono">&quot;mode&quot;: &quot;whitelabel&quot;</code>{' '}
                          or <code className="font-mono">&quot;white_label&quot;: true</code>.
                          Omits <code className="font-mono">invoice_url</code> and returns pure JSON
                          including the BIP21 <code className="font-mono text-[#F7931A]">qr</code> URI
                          so your storefront renders its own custom UI.
                        </p>
                      </div>
                    </div>

                    <div className="overflow-x-auto rounded-xl border border-[var(--border)]">
                      <table className="w-full text-xs">
                        <thead className="bg-[var(--surface-muted)]/60 text-left text-[var(--fg-muted)]">
                          <tr>
                            <th className="py-2 px-3">Field</th>
                            <th className="py-2 px-3">Type</th>
                            <th className="py-2 px-3">Description</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)]">
                          {[
                            ['chain', '"bitcoin" | "solana"', 'Target blockchain (defaults to "bitcoin" for backward compatibility).'],
                            ['asset', '"BTC" | "SOL" | "USDC" | "USDT"', 'Asset code to invoice (USDC/USDT use the trusted SPL mints for Solana).'],
                            ['amount', 'string | number (required)', 'Exact decimal amount (e.g. "0.0025" BTC, "0.5" SOL, "25.00" USDC/USDT), converted to integer base units server-side.'],
                            ['external_id', 'string', 'Merchant order ID stored for reconciliation and webhook correlation.'],
                            ['mode', '"invoice" | "whitelabel"', 'Controls whether invoice_url or payment qr URI is returned (default "invoice").'],
                            ['white_label', 'boolean', 'Shorthand flag to enable pure JSON white-label mode (returns qr).'],
                            ['script_type', '"bip84" | "bip86"', 'Bitcoin derivation scheme: Native SegWit (bc1q...) or Taproot (bc1p...).'],
                            ['success_url / cancel_url', 'https:// URL', 'Optional merchant redirect links validated against open/JS/private URL abuse.'],
                            ['metadata', 'object', 'Arbitrary key-value JSON attached to the invoice record.']
                          ].map(([field, type, desc]) => (
                            <tr key={field}>
                              <td className="py-2 px-3 font-mono text-[#F7931A]">{field}</td>
                              <td className="py-2 px-3 font-mono text-[var(--fg-muted)]">{type}</td>
                              <td className="py-2 px-3 text-[var(--fg-muted)]">{desc}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>

                    <MultiLangCodeBlock title="POST /v1/invoices" tabs={CREATE_INVOICE_TABS} />

                    <MultiLangCodeBlock
                      title="Sample Responses"
                      tabs={[
                        {
                          id: 'whitelabel-resp',
                          label: 'White-Label JSON (201)',
                          code: `{
  "id": "inv_9d9d2f3577e7fba95b7e",
  "external_id": "ORDER-10001",
  "mode": "whitelabel",
  "status": "pending",
  "btc_amount": "0.00250000",
  "required_sats": 250000,
  "received_sats": 0,
  "received_btc": "0.00000000",
  "confirmed_sats": 0,
  "remaining_sats": 250000,
  "remaining_btc": "0.00250000",
  "overpaid_sats": 0,
  "overpaid_btc": "0.00000000",
  "btc_address": "bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh",
  "script_type": "bip84",
  "qr": "bitcoin:bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh?amount=0.00250000",
  "expires_at": "2026-12-12T03:00:00Z",
  "created_at": "2026-12-12T02:45:00Z"
}`
                        },
                        {
                          id: 'sol-wl-resp',
                          label: 'Solana White-Label (201)',
                          code: `{
  "id": "inv_sol_7a19e2c48f1b20d3",
  "external_id": "ORDER-10002",
  "mode": "whitelabel",
  "chain": "solana",
  "asset": "SOL",
  "decimals": 9,
  "amount": "0.500000000",
  "expected_units": 500000000,
  "received_units": 0,
  "receiving_address": "9Cr8...eSeV",
  "qr": "solana:9Cr8...eSeV?amount=0.500000000",
  "status": "waiting_for_payment",
  "expires_at": "2026-12-19T14:30:00Z",
  "created_at": "2026-12-19T14:00:00Z"
}`
                        },
                        {
                          id: 'usdc-inv-resp',
                          label: 'USDC Hosted Invoice (201)',
                          code: `{
  "id": "inv_sol_3f01c8b99d4a11e2",
  "external_id": "ORDER-10003",
  "mode": "invoice",
  "chain": "solana",
  "asset": "USDC",
  "token_mint": "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v",
  "decimals": 6,
  "amount": "25.000000",
  "expected_units": 25000000,
  "received_units": 0,
  "receiving_address": "9Cr8...eSeV",
  "invoice_url": "https://zacrypt.com/checkout/inv_sol_3f01c8b99d4a11e2",
  "status": "waiting_for_payment",
  "expires_at": "2026-12-19T14:30:00Z",
  "created_at": "2026-12-19T14:00:00Z"
}`
                        },
                        {
                          id: 'invoice-resp',
                          label: 'BTC Hosted Invoice (201)',
                          code: `{
  "id": "inv_9d9d2f3577e7fba95b7e",
  "external_id": "ORDER-10001",
  "mode": "invoice",
  "status": "pending",
  "btc_amount": "0.00250000",
  "required_sats": 250000,
  "btc_address": "bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh",
  "script_type": "bip84",
  "invoice_url": "https://zacrypt.com/checkout/inv_9d9d2f3577e7fba95b7e",
  "expires_at": "2026-12-12T03:00:00Z",
  "created_at": "2026-12-12T02:45:00Z"
}`
                        }
                      ]}
                    />

                    <div className="space-y-2">
                      <div className="font-semibold text-[var(--fg)]">Invoice Status Lifecycle</div>
                      <div className="flex flex-wrap gap-2">
                        {INVOICE_STATUSES.map((st) => (
                          <StatusBadge key={st} status={st} />
                        ))}
                      </div>
                    </div>
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 6. Hosted Invoice Layout & Preview */}
            {show('invoice-layout') && (
              <section id="invoice-layout" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div>
                        <CardTitle className="text-xl">6. Hosted Invoice Layout &amp; Preview</CardTitle>
                        <CardDescription>
                          Cara membuat Hosted Invoice, mengkustomisasi tampilan toko, dan pratinjau
                          bentuk halaman pembayaran yang dilihat pelanggan (<code className="font-mono">/checkout/{'{id}'}</code>).
                        </CardDescription>
                      </div>
                      <div className="flex flex-wrap items-center gap-2">
                        <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-0.5 text-xs">
                          {(['BTC', 'SOL', 'USDC'] as const).map((a) => (
                            <button
                              key={a}
                              type="button"
                              onClick={() => setPreviewAsset(a)}
                              className={cn(
                                'inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium cursor-pointer transition-colors',
                                previewAsset === a
                                  ? a === 'BTC'
                                    ? 'bg-[#F7931A] text-slate-950'
                                    : 'bg-violet-500 text-white'
                                  : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
                              )}
                            >
                              <ChainIcon chain={a === 'BTC' ? 'bitcoin' : 'solana'} size="sm" />
                              {a}
                            </button>
                          ))}
                        </div>
                        <div className="w-44">
                          <Select
                            value={previewState}
                            onValueChange={(v) =>
                              setPreviewState(v as 'pending' | 'underpaid' | 'confirmed' | 'overpaid')
                            }
                          >
                            <SelectTrigger
                              aria-label="Preview invoice state"
                              className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]"
                            >
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent position="popper">
                              <SelectItem value="pending">Preview: Pending</SelectItem>
                              <SelectItem value="underpaid">Preview: Underpaid</SelectItem>
                              <SelectItem value="confirmed">Preview: Confirmed</SelectItem>
                              <SelectItem value="overpaid">Preview: Overpaid</SelectItem>
                            </SelectContent>
                          </Select>
                        </div>
                      </div>
                    </div>
                  </CardHeader>

                  <CardContent className="space-y-6 text-xs">
                    {/* Cara Membuat Hosted Invoice */}
                    <div className="grid sm:grid-cols-3 gap-3">
                      <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5">
                        <div className="font-semibold text-[var(--fg)]">
                          1. Via Dashboard (<code className="font-mono">/invoices</code>)
                        </div>
                        <p className="text-[var(--fg-muted)] leading-relaxed">
                          Masukkan jumlah BTC, External Order ID, dan pilih tipe alamat (BIP84/BIP86),
                          lalu klik <strong className="text-[var(--fg)]">Create Invoice</strong>. Anda
                          langsung menerima link <code className="font-mono">/checkout/inv_...</code> yang siap dibagikan.
                        </p>
                      </div>
                      <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5">
                        <div className="font-semibold text-[var(--fg)]">
                          2. Via REST API (<code className="font-mono">POST /v1/invoices</code>)
                        </div>
                        <p className="text-[var(--fg-muted)] leading-relaxed">
                          Kirim <code className="font-mono">&quot;mode&quot;: &quot;invoice&quot;</code> (default).
                          Response akan mengembalikan field <code className="font-mono text-[#F7931A]">invoice_url</code>{' '}
                          untuk mengarahkan pelanggan atau membuka modal Snap (<code className="font-mono">?embed=1</code>).
                        </p>
                      </div>
                      <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5">
                        <div className="font-semibold text-[var(--fg)]">
                          3. Kustomisasi Branding Toko
                        </div>
                        <p className="text-[var(--fg-muted)] leading-relaxed">
                          Atur <strong className="text-[var(--fg)]">Display Name</strong>,{' '}
                          <strong className="text-[var(--fg)]">Logo URL</strong>, dan{' '}
                          <strong className="text-[var(--fg)]">Accent Color</strong> pada tab{' '}
                          <code className="font-mono">Invoice Branding &amp; Settings</code> agar header invoice sesuai brand Anda.
                        </p>
                      </div>
                    </div>

                    {/* Visual Live Preview Matching /checkout/[invoiceId] */}
                    <div className="rounded-2xl border border-[var(--border)] bg-[var(--bg)] p-5 sm:p-8 flex justify-center">
                      <div className="w-full max-w-md overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--surface)] shadow-xl">
                        <div
                          className="px-5 py-4 border-b border-[var(--border)] flex items-center justify-between gap-3"
                          style={{ borderTop: '4px solid #F7931A' }}
                        >
                          <div className="flex items-center gap-3 min-w-0">
                            <div className="h-9 w-9 shrink-0 rounded-lg bg-[#F7931A] flex items-center justify-center font-bold text-slate-950 text-sm">
                              B
                            </div>
                            <div className="min-w-0">
                              <div className="font-semibold text-sm text-[var(--fg)] truncate">
                                Acme Bitcoin Store
                              </div>
                              <div className="text-xs text-[var(--fg-muted)] truncate">
                                Order Payment
                              </div>
                            </div>
                          </div>
                          <StatusBadge status={previewState} />
                        </div>

                        <div className="p-5 space-y-5">
                          <div className="text-center space-y-1">
                            <div className="text-3xl font-semibold tracking-tight tabular-nums text-[var(--fg)]">
                              {previewAsset === 'BTC'
                                ? '0.00100000 BTC'
                                : previewAsset === 'SOL'
                                  ? '0.500000000 SOL'
                                  : '25.000000 USDC'}
                            </div>
                            <div className="text-xs text-[var(--fg-muted)] tabular-nums">
                              {previewAsset === 'BTC'
                                ? '100,000 sats'
                                : previewAsset === 'SOL'
                                  ? 'Native SOL on Solana'
                                  : 'SPL Token on Solana'}
                            </div>
                          </div>

                          {previewState !== 'pending' && (
                            <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2.5 text-xs">
                              <div className="flex items-center justify-between">
                                <span className="font-medium text-[var(--fg-muted)]">
                                  Realtime Payment Progress
                                </span>
                                <span className="font-semibold tabular-nums">
                                  {previewState === 'underpaid' ? '40%' : '100%'}
                                </span>
                              </div>
                              <div className="h-2 w-full rounded-full bg-[var(--surface-muted)] overflow-hidden">
                                <div
                                  className={cn(
                                    'h-full transition-all duration-300',
                                    previewState === 'overpaid'
                                      ? 'bg-amber-400'
                                      : previewState === 'confirmed'
                                        ? 'bg-emerald-500'
                                        : 'bg-[#F7931A]'
                                  )}
                                  style={{ width: previewState === 'underpaid' ? '40%' : '100%' }}
                                />
                              </div>
                              <div className="grid grid-cols-3 gap-2 pt-1 text-[11px]">
                                <div className="rounded-lg border border-[var(--border)] px-2 py-1.5">
                                  <div className="text-[var(--fg-muted)]">Total Tagihan</div>
                                  <div className="font-semibold tabular-nums">0.00100000 BTC</div>
                                </div>
                                <div className="rounded-lg border border-[var(--border)] px-2 py-1.5">
                                  <div className="text-[var(--fg-muted)]">Sudah Terbayar</div>
                                  <div className="font-semibold text-emerald-400 tabular-nums">
                                    {previewState === 'underpaid'
                                      ? '0.00040000 BTC'
                                      : previewState === 'overpaid'
                                        ? '0.00125000 BTC'
                                        : '0.00100000 BTC'}
                                  </div>
                                </div>
                                {previewState === 'overpaid' ? (
                                  <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2 py-1.5">
                                    <div className="text-amber-300">Kelebihan Bayar</div>
                                    <div className="font-semibold text-amber-300 tabular-nums">
                                      +0.00025000 BTC
                                    </div>
                                  </div>
                                ) : (
                                  <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2 py-1.5">
                                    <div className="text-amber-300">Sisa Dibayar</div>
                                    <div className="font-semibold text-amber-300 tabular-nums">
                                      {previewState === 'underpaid' ? '0.00060000 BTC' : '0.00000000 BTC'}
                                    </div>
                                  </div>
                                )}
                              </div>
                            </div>
                          )}

                          {(previewState === 'pending' || previewState === 'underpaid') && (
                            <div className="flex flex-col items-center space-y-3">
                              <QrCodeBox
                                value={
                                  previewAsset === 'BTC'
                                    ? `bitcoin:bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh?amount=${
                                        previewState === 'underpaid' ? '0.00060000' : '0.00100000'
                                      }`
                                    : previewAsset === 'SOL'
                                      ? 'solana:9Cr8111111111111111111111111111111111111eSeV?amount=0.500000000'
                                      : 'solana:9Cr8111111111111111111111111111111111111eSeV?amount=25.000000&spl-token=EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v'
                                }
                                size={160}
                              />
                              <div className="flex items-center gap-1.5 text-xs text-[var(--fg-muted)] tabular-nums">
                                <Clock className="h-3.5 w-3.5" />
                                {previewState === 'underpaid'
                                  ? 'Scan QR untuk melunasi sisa 0.00060000 BTC · 14:39'
                                  : 'Quote expires in 14:39'}
                              </div>
                            </div>
                          )}

                          {previewState === 'confirmed' && (
                            <Alert tone="success" title="Payment Confirmed on Blockchain">
                              Full Bitcoin payment received and confirmed. Redirecting to merchant success URL if configured.
                            </Alert>
                          )}

                          {previewState === 'overpaid' && (
                            <Alert tone="warning" title="Overpayment Detected">
                              Received 0.00125000 BTC for a 0.00100000 BTC invoice (+25,000 sats extra).
                            </Alert>
                          )}

                          <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-3.5 space-y-2">
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[11px] text-[var(--fg-muted)]">
                                {previewAsset === 'BTC'
                                  ? 'Unique Deposit Address (BIP84)'
                                  : `Solana Receiving Address (${previewAsset})`}
                              </span>
                              <CopyButton
                                value={
                                  previewAsset === 'BTC'
                                    ? 'bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh'
                                    : '9Cr8111111111111111111111111111111111111eSeV'
                                }
                                label="Copy Address"
                              />
                            </div>
                            <div className="font-mono text-xs break-all text-[var(--fg)]">
                              {previewAsset === 'BTC'
                                ? 'bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh'
                                : '9Cr8111111111111111111111111111111111111eSeV'}
                            </div>
                          </div>

                          <div className="text-[11px] font-mono text-[var(--fg-muted)]">
                            Invoice ID: inv_d66db412451b52466ef3
                          </div>
                        </div>
                      </div>
                    </div>

                    <MultiLangCodeBlock
                      title="Hosted Redirect & Snap Iframe Embed"
                      tabs={[
                        {
                          id: 'redirect',
                          label: 'Redirect Customer',
                          code: `// After POST /v1/invoices with mode: "invoice"
window.location.href = invoice.invoice_url;`
                        },
                        {
                          id: 'snap',
                          label: 'Snap Modal Iframe (?embed=1)',
                          code: `// Embed inside your checkout modal using ?embed=1
<iframe
  src={\`\${invoice.invoice_url}?embed=1\`}
  className="w-full h-[640px] rounded-xl border-0"
/>

// Listen for real-time payment updates in parent window
window.addEventListener('message', (event) => {
  if (event.data?.source !== 'btc-gateway-snap') return;
  console.log(event.data.status, event.data.remaining_sats, event.data.overpaid_sats);
});`
                        }
                      ]}
                    />
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 7. Realtime Checkout SSE */}
            {show('whitelabel-sse') && (
              <section id="whitelabel-sse" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">7. Realtime White-Label Checkout Stream (SSE)</CardTitle>
                    <CardDescription>
                      Stream instant partial payments (<code className="font-mono">remaining_sats</code>),
                      overpayments (<code className="font-mono">overpaid_sats</code>), and confirmation
                      updates to your frontend without polling.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <MultiLangCodeBlock
                      title="Browser EventSource Example"
                      tabs={[
                        {
                          id: 'sse-js',
                          label: 'TypeScript / Browser',
                          code: `const stream = new EventSource('/api/v1/checkout/inv_9d9d2f3577e7fba95b7e/events');

stream.onmessage = (event) => {
  const data = JSON.parse(event.data);
  // Real-time underpaid & overpaid tracking fields:
  console.log({
    status: data.status,             // "pending" | "detected" | "underpaid" | "confirming" | "confirmed" | "overpaid"
    receivedSats: data.received_sats,
    remainingSats: data.remaining_sats,
    overpaidSats: data.overpaid_sats
  });

  if (data.status === 'confirmed' || data.status === 'overpaid') {
    stream.close();
  }
};`
                        }
                      ]}
                    />
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 8. Complete REST API Endpoints */}
            {show('endpoints') && (
              <section id="endpoints" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">8. REST API Endpoints Reference</CardTitle>
                    <CardDescription>
                      All merchant API endpoints under <code className="font-mono">/v1/*</code>.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <div className="overflow-x-auto rounded-xl border border-[var(--border)]">
                      <table className="w-full text-xs">
                        <thead className="bg-[var(--surface-muted)]/60 text-left text-[var(--fg-muted)]">
                          <tr>
                            <th className="py-2.5 px-3">Method &amp; Path</th>
                            <th className="py-2.5 px-3">Required Scope</th>
                            <th className="py-2.5 px-3">Description</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)]">
                          {[
                            ['GET /v1/currencies', 'Any active API key', 'List enabled coins (BTC, SOL, USDC_SOL) with live USD prices and code for white-label invoices.'],
                            ['POST /v1/invoices', 'invoices:create', 'Create a hosted or white-label BTC, SOL, or USDC (SPL) invoice.'],
                            ['GET /v1/invoices', 'invoices:read', 'List recent invoices (optional ?chain=bitcoin|solana and ?status= filter).'],
                            ['GET /v1/invoices/{id}', 'invoices:read', 'Retrieve BTC or Solana invoice state; add ?mode=whitelabel to include qr without invoice_url.'],
                            ['GET /v1/transactions', 'transactions:read', 'List incoming & outgoing on-chain/mempool transactions.'],
                            ['GET /v1/balance', 'balance:read', 'Fetch confirmed, unconfirmed, spendable, received, and withdrawn satoshis.'],
                            ['GET /v1/webhooks', 'webhooks:manage', 'List configured webhook endpoints (encrypted secrets are never exposed).'],
                            ['POST /v1/webhooks', 'webhooks:manage', 'Register a new HTTPS webhook endpoint and receive signing secret once.'],
                            ['DELETE /v1/webhooks/{id}', 'webhooks:manage', 'Delete a merchant webhook endpoint.'],
                            ['POST /v1/withdrawals/request', 'withdrawals:request', 'Prepare unsigned PSBT withdrawal draft; merchant signs locally in dashboard.']
                          ].map(([ep, scope, desc]) => (
                            <tr key={ep}>
                              <td className="py-2.5 px-3 font-mono text-[var(--fg)] whitespace-nowrap">{ep}</td>
                              <td className="py-2.5 px-3 font-mono text-[#F7931A] whitespace-nowrap">{scope}</td>
                              <td className="py-2.5 px-3 text-[var(--fg-muted)]">{desc}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>

                    <MultiLangCodeBlock
                      title="GET /v1/balance Response"
                      tabs={[
                        {
                          id: 'bal',
                          label: 'JSON (200)',
                          code: `{
  "confirmed_sats": 31000,
  "unconfirmed_sats": 0,
  "total_sats": 31000,
  "spendable_sats": 31000,
  "total_received_sats": 31000,
  "total_withdrawn_sats": 0,
  "utxo_count": 2
}`
                        }
                      ]}
                    />
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 9. Webhooks */}
            {show('webhooks') && (
              <section id="webhooks" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">9. Webhooks &amp; HMAC-SHA256 Verification</CardTitle>
                    <CardDescription>
                      Asynchronous event delivery with exponential backoff, SSRF outbound protection,
                      and replay-resistant signatures.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <div className="space-y-2">
                      <div className="font-semibold text-[var(--fg)]">Supported Webhook Events</div>
                      <div className="flex flex-wrap gap-1.5">
                        {[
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
                        ].map((evt) => (
                          <Badge key={evt} tone="neutral" className="font-mono">
                            {evt}
                          </Badge>
                        ))}
                      </div>
                    </div>

                    <p className="text-[var(--fg-muted)] leading-relaxed">
                      Every delivery includes <code className="font-mono text-[var(--fg)]">chain</code>{' '}
                      (<code className="font-mono">&quot;bitcoin&quot;</code> | <code className="font-mono">&quot;solana&quot;</code>),{' '}
                      <code className="font-mono text-[var(--fg)]">asset</code>{' '}
                      (<code className="font-mono">&quot;BTC&quot;</code> | <code className="font-mono">&quot;SOL&quot;</code> | <code className="font-mono">&quot;USDC&quot;</code>),
                      and header{' '}
                      <code className="font-mono text-[var(--fg)]">
                        X-Zacrypt-Signature: t=&lt;unix_timestamp&gt;,v1=&lt;hex_hmac_sha256&gt;
                      </code>
                      . Compute <code className="font-mono">HMAC_SHA256(secret, &quot;&lt;t&gt;.&lt;raw_body&gt;&quot;)</code>{' '}
                      using constant-time comparison and reject timestamps older than 5 minutes.
                      Failed deliveries retry automatically up to 6 attempts with exponential backoff.
                    </p>

                    <MultiLangCodeBlock
                      title="Verify X-Zacrypt-Signature"
                      tabs={WEBHOOK_VERIFY_TABS}
                    />
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 10. PSBT Withdrawals & Platform Fee */}
            {show('withdrawals') && (
              <section id="withdrawals" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">10. Non-Custodial Withdrawals &amp; Fees</CardTitle>
                    <CardDescription>
                      Local browser signing for both Bitcoin (BIP174/BIP371 PSBT) and Solana (Ed25519).
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs text-[var(--fg-muted)] leading-relaxed">
                    <div className="grid sm:grid-cols-3 gap-3">
                      {[
                        {
                          title: 'Phase 1 · Prepare / Fetch Blockhash',
                          desc: 'For BTC, the server selects confirmed UTXOs and builds an unsigned PSBT (15-min TTL). For SOL, the browser fetches a finalized recent blockhash and estimated fee.'
                        },
                        {
                          title: 'Phase 2 · Local Verification & Sign',
                          desc: 'Your browser independently validates destination, exact amount, change ownership, and fee caps before signing with the encrypted local vault (never leaving the browser).'
                        },
                        {
                          title: 'Phase 3 · Broadcast',
                          desc: 'The signed transaction is verified server-side and broadcast through the healthy active blockchain provider with automatic failover.'
                        }
                      ].map((p) => (
                        <div
                          key={p.title}
                          className="rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4 space-y-1.5"
                        >
                          <div className="font-semibold text-[var(--fg)]">{p.title}</div>
                          <p>{p.desc}</p>
                        </div>
                      ))}
                    </div>

                    <Alert tone="info" title="Minimum Withdrawal & 2% Platform Fee Dust Rule">
                      Bitcoin outputs below the <span className="tabular-nums font-semibold">546 sats</span>{' '}
                      dust threshold cannot be relayed on-chain. When the 2.00% platform fee is
                      active, the minimum withdrawal is{' '}
                      <span className="tabular-nums font-semibold text-[var(--fg)]">
                        0.00027300 BTC (27,300 sats)
                      </span>{' '}
                      so the treasury fee output always satisfies Bitcoin Core&apos;s dust policy.
                    </Alert>
                  </CardContent>
                </Card>
              </section>
            )}

            {/* 11. Error Codes */}
            {show('errors') && (
              <section id="errors" className="scroll-mt-20 space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-xl">11. Error Envelopes &amp; Status Codes</CardTitle>
                    <CardDescription>
                      Consistent JSON error payloads without leaking internal stack traces.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4 text-xs">
                    <MultiLangCodeBlock
                      title="Error Payload Structure"
                      tabs={[
                        {
                          id: 'err-json',
                          label: 'JSON',
                          code: `{
  "error": {
    "code": "ip_not_allowed",
    "message": "Client IP is not permitted by merchant IP allowlist"
  }
}`
                        }
                      ]}
                    />

                    <div className="overflow-x-auto rounded-xl border border-[var(--border)]">
                      <table className="w-full text-xs">
                        <thead className="bg-[var(--surface-muted)]/60 text-left text-[var(--fg-muted)]">
                          <tr>
                            <th className="py-2 px-3">HTTP</th>
                            <th className="py-2 px-3">Code</th>
                            <th className="py-2 px-3">Meaning</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border)]">
                          {[
                            ['400', 'invalid_json / invoice_create_failed', 'Malformed body, unsupported currency, or invalid parameters.'],
                            ['401', 'invalid_api_credentials', 'Missing, expired, revoked API credentials or suspended account.'],
                            ['403', 'ip_not_allowed / insufficient_permissions', 'Client IP failed CIDR allowlist or key lacks required scope.'],
                            ['404', 'invoice_not_found', 'Requested resource does not exist for the authenticated merchant.'],
                            ['409', 'idempotency_conflict', 'Idempotency-Key reused with a different request payload.'],
                            ['422', 'insufficient_confirmed_funds', 'Not enough confirmed UTXOs for withdrawal amount + fees.'],
                            ['429', 'rate_limited', 'Too many requests; inspect Retry-After header.'],
                            ['500', 'internal_error', 'Unexpected server condition (logged privately; sanitized message returned).']
                          ].map(([httpCode, code, meaning]) => (
                            <tr key={code}>
                              <td className="py-2 px-3 font-semibold tabular-nums">{httpCode}</td>
                              <td className="py-2 px-3 font-mono text-[#F7931A]">{code}</td>
                              <td className="py-2 px-3 text-[var(--fg-muted)]">{meaning}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>

                    <div className="flex items-center justify-between rounded-xl border border-[var(--border)] bg-[var(--surface-muted)]/30 p-4">
                      <div className="flex items-center gap-2 text-xs text-[var(--fg-muted)]">
                        <CheckCircle2 className="h-4 w-4 text-emerald-400 shrink-0" />
                        Ready to accept non-custodial BTC, SOL &amp; USDC payments with real-time webhooks?
                      </div>
                      <Link href={dashboardHref}>
                        <Button size="sm">
                          {me ? 'Open Dashboard' : 'Sign In'} <ArrowRight className="h-3.5 w-3.5" />
                        </Button>
                      </Link>
                    </div>
                  </CardContent>
                </Card>
              </section>
            )}
          </div>
        </div>
      </main>

      <PublicFooter />
    </div>
  );
}
