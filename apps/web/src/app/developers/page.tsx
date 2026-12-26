'use client';

import React, { useState } from 'react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Badge,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CopyButton
} from '@/components/ui/primitives';
import { cn } from '@/lib/utils';

interface DocSection {
  id: string;
  title: string;
  summary: string;
  body: string;
  codeLabel?: string;
  code?: string;
}

const SECTIONS: DocSection[] = [
  {
    id: 'introduction',
    title: 'Introduction',
    summary: 'Non-custodial multi-chain (BTC, SOL, USDC SPL) payment gateway REST API & white-label checkout.',
    body: 'Zacrypt exposes REST endpoints under /v1/* for creating Bitcoin (BTC), Solana (SOL), and USDC (SPL) invoices, querying transactions, checking reconciled balances, and managing signed webhooks. Private keys never leave the browser vault—only watch-only Bitcoin xpubs and Solana public addresses are registered.'
  },
  {
    id: 'authentication',
    title: 'Authentication',
    summary: 'Authenticate merchant API calls via X-API-Key + X-API-Secret or Bearer pk:sk.',
    body: 'Send both your public key and secret key on every /v1/* request. Secrets are hashed with SHA-256 on the server and compared in constant time.',
    codeLabel: 'HTTP Headers',
    code: `X-API-Key: pk_test_...
X-API-Secret: sk_test_...
# Or:
Authorization: Bearer pk_test_...:sk_test_...`
  },
  {
    id: 'api-keys',
    title: 'API Keys',
    summary: 'Scoped Test and Live credentials with least-privilege permissions.',
    body: 'Create separate Test and Live keys in the API Keys page. Available permissions: invoices:create, invoices:read, transactions:read, balance:read, webhooks:manage, and withdrawals:request (creates pending_signature PSBTs requiring local user signing).'
  },
  {
    id: 'ip-allowlist',
    title: 'IP Allowlist',
    summary: 'CIDR-based IPv4/IPv6 access control with fail-closed Live protection.',
    body: 'Configure trusted server IPs or CIDR ranges in IP Allowlist. Forwarded proxy headers (X-Forwarded-For, X-Real-IP) are trusted only from configured reverse proxies. When Live allowlist entries exist, unmatched or disabled entries fail closed with HTTP 403 and log an api.ip_rejected audit record.'
  },
  {
    id: 'currencies',
    title: 'List & Calculate Currencies (USD → Crypto)',
    summary: 'GET /v1/currencies?amount_usd=1.00[&code=BTC] — live prices & exact server-side conversion (API key required).',
    body: 'Requires X-API-Key and X-API-Secret headers. Pass ?amount_usd=1.00 to calculate exact BTC, SOL, USDC, and USDT amounts using live global USD rates (with meets_minimum and min_amount_usd checks). Optional &code=BTC filters to a single coin.',
    codeLabel: 'GET /v1/currencies?amount_usd=1.00',
    code: `curl -s "https://zacrypt.com/v1/currencies?amount_usd=1.00" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK"

// Response:
{
  "quote_currency": "USD",
  "quote_amount_usd": "1.00",
  "currencies": [
    { "code": "BTC", "currency": "BTC", "image_url": "https://lostmedia.pro/uploads/chain-btc.png", "icon": "https://lostmedia.pro/uploads/chain-btc.png", "price_usd": "49261.18", "estimated_amount": "0.00002030", "meets_minimum": true, "min_amount_usd": "0.27" },
    { "code": "SOL", "currency": "SOL", "image_url": "https://lostmedia.pro/uploads/chain-sol.png", "icon": "https://lostmedia.pro/uploads/chain-sol.png", "price_usd": "61.28", "estimated_amount": "0.016318538", "meets_minimum": true, "min_amount_usd": "0.01" },
    { "code": "USDC_SOL", "currency": "USDC", "image_url": "https://lostmedia.pro/uploads/chain-usdc.png", "icon": "https://lostmedia.pro/uploads/chain-usdc.png", "price_usd": "1.00", "estimated_amount": "1.00", "meets_minimum": true, "min_amount_usd": "0.01" },
    { "code": "USDT_SOL", "currency": "USDT", "image_url": "https://lostmedia.pro/uploads/chain-usdt.png", "icon": "https://lostmedia.pro/uploads/chain-usdt.png", "price_usd": "1.00", "estimated_amount": "1.00", "meets_minimum": true, "min_amount_usd": "0.01" },
    { "code": "HYPE", "currency": "HYPE", "image_url": "https://lostmedia.pro/uploads/chain-hype.png", "icon": "https://lostmedia.pro/uploads/chain-hype.png", "price_usd": "69.04", "estimated_amount": "0.014484356", "meets_minimum": true, "min_amount_usd": "0.01" }
  ]
}`
  },
  {
    id: 'create-invoice',
    title: 'Create Invoice / White-Label API',
    summary: 'POST /v1/invoices — send "amount_usd" (recommended) or native crypto "amount" with "code".',
    body: 'Pass "code" ("BTC", "SOL", "USDC_SOL", or "USDT_SOL") and either "amount_usd" (server converts USD to exact crypto atomically using live global rates) or native "amount". In White-Label mode (mode: "whitelabel"), it returns pure JSON with locked crypto amount, usd_amount, usd_rate, deposit address, and qr URI.',
    codeLabel: 'Request Examples (USD or Native Crypto)',
    code: `POST https://zacrypt.com/v1/invoices
Idempotency-Key: order-10001-create

// 1. Recommended: Send USD only -> server returns exact BTC (e.g. "0.00002030")
{
  "code": "BTC",
  "external_id": "ORDER-10001",
  "amount_usd": "1.00",
  "mode": "whitelabel",
  "white_label": true
}

// 2. Solana Native SOL via USD
{
  "code": "SOL",
  "external_id": "ORDER-10002",
  "amount_usd": "1.00",
  "mode": "whitelabel",
  "white_label": true
}

// 3. Native Crypto Amount (still supported)
{
  "code": "USDC_SOL",
  "external_id": "ORDER-10003",
  "amount": "25.00",
  "mode": "whitelabel",
  "white_label": true,
  "description": "Pro Subscription"
}`
  },
  {
    id: 'retrieve-invoice',
    title: 'Retrieve Invoice',
    summary: 'GET /v1/invoices/{id} — inspect payment status, confirmations, and txids.',
    body: 'Returns full invoice state including required_sats, received_sats, confirmed_sats, status (pending, detected, confirming, confirmed, underpaid, overpaid, expired, late_payment, failed), and matched blockchain payments.',
    codeLabel: 'cURL',
    code: `curl -s https://zacrypt.com/v1/invoices/inv_example \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK"`
  },
  {
    id: 'list-transactions',
    title: 'List Transactions',
    summary: 'GET /v1/transactions — retrieve incoming deposits and outgoing withdrawals.',
    body: 'Requires transactions:read permission. Returns on-chain and mempool transactions with confirmation counts, block height, fee in satoshis, and associated invoice IDs.',
    codeLabel: 'cURL',
    code: `curl -s https://zacrypt.com/v1/transactions \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK"`
  },
  {
    id: 'webhooks',
    title: 'Webhooks',
    summary: 'Verify HMAC-SHA256 signatures (`X-Zacrypt-Signature`) with replay protection.',
    body: 'Every webhook includes X-Zacrypt-Signature: t=<unix_timestamp>,v1=<hex_hmac_sha256>. Compute HMAC-SHA256(webhook_secret, "<timestamp>.<raw_body>") and reject timestamps older than 5 minutes.',
    codeLabel: 'Node.js Verification',
    code: `import crypto from 'node:crypto';

export function verifyWebhook(secret, header, rawBody) {
  const parts = Object.fromEntries(header.split(',').map((p) => p.split('=')));
  const ageSec = Math.abs(Math.floor(Date.now() / 1000) - Number(parts.t));
  if (!parts.t || !parts.v1 || ageSec > 300) return false;
  const expected = crypto
    .createHmac('sha256', secret)
    .update(\`\${parts.t}.\${rawBody}\`)
    .digest('hex');
  return crypto.timingSafeEqual(Buffer.from(expected), Buffer.from(parts.v1));
}`
  },
  {
    id: 'error-codes',
    title: 'Error Codes',
    summary: 'Structured JSON error envelopes across all endpoints.',
    body: '400 invalid_json / invoice_create_failed • 401 invalid_api_credentials • 403 ip_not_allowed / insufficient_permissions • 404 invoice_not_found • 409 idempotency_conflict • 429 rate_limited.'
  },
  {
    id: 'idempotency',
    title: 'Idempotency',
    summary: 'Safe retries with Idempotency-Key header.',
    body: 'Pass a unique Idempotency-Key header on POST /v1/invoices. Identical retries within 24h return the exact original JSON response with X-Idempotency-Replayed: true; reusing a key with a different payload returns 409 idempotency_conflict.'
  },
  {
    id: 'test-environment',
    title: 'Test Environment',
    summary: 'Isolated Bitcoin Regtest & Signet networks.',
    body: 'Regtest, Signet, and Mainnet maintain strictly isolated databases, UTXOs, addresses, and API credentials. In Regtest, fund invoices directly from the hosted checkout helper or scripts/regtest-faucet.ps1.'
  },
  {
    id: 'go-sdk',
    title: 'Go SDK Examples',
    summary: 'Create invoices and verify webhooks in Go.',
    body: 'Standard net/http Go snippet for creating an invoice with Idempotency-Key.',
    codeLabel: 'Go Example',
    code: `reqBody := []byte(\`{"chain":"solana","asset":"USDC","external_id":"ORDER-10001","amount":"25.00","mode":"whitelabel"}\`)
req, _ := http.NewRequest("POST", "https://zacrypt.com/v1/invoices", bytes.NewReader(reqBody))
req.Header.Set("Content-Type", "application/json")
req.Header.Set("X-API-Key", os.Getenv("ZACRYPT_PK"))
req.Header.Set("X-API-Secret", os.Getenv("ZACRYPT_SK"))
req.Header.Set("Idempotency-Key", "order-10001")
resp, err := http.DefaultClient.Do(req)`
  },
  {
    id: 'js-sdk',
    title: 'JavaScript SDK Examples',
    summary: 'Fetch invoice creation in TypeScript / Node.js.',
    body: 'Zero-dependency fetch example supporting BTC, SOL, and USDC.',
    codeLabel: 'TypeScript Example',
    code: `const res = await fetch('https://zacrypt.com/v1/invoices', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    'X-API-Key': process.env.ZACRYPT_PK!,
    'X-API-Secret': process.env.ZACRYPT_SK!,
    'Idempotency-Key': 'order-10001'
  },
  body: JSON.stringify({
    chain: 'solana',
    asset: 'SOL',
    external_id: 'ORDER-10001',
    amount: '0.5',
    mode: 'invoice'
  })
});
const invoice = await res.json();`
  },
  {
    id: 'curl-examples',
    title: 'cURL Examples',
    summary: 'Copyable CLI test workflow.',
    body: 'Test BTC, SOL, or USDC invoice creation directly from terminal.',
    codeLabel: 'cURL Create Invoice',
    code: `curl -X POST https://zacrypt.com/v1/invoices \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $ZACRYPT_PK" \\
  -H "X-API-Secret: $ZACRYPT_SK" \\
  -H "Idempotency-Key: order-10001" \\
  -d '{"chain":"bitcoin","asset":"BTC","external_id":"ORDER-10001","amount":"0.001","mode":"invoice"}'`
  }
];

export default function DevelopersPage() {
  const [activeId, setActiveId] = useState(SECTIONS[0]!.id);
  const current = SECTIONS.find((s) => s.id === activeId) ?? SECTIONS[0]!;

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Developer Portal</h1>
            <p className="text-xs text-[var(--fg-muted)]">
              REST API reference, HMAC webhook verification, idempotency, and multi-language examples.
            </p>
          </div>
          <Badge tone="bitcoin">API v1</Badge>
        </div>

        <div className="grid lg:grid-cols-4 gap-6">
          <Card className="p-3 h-fit">
            <div className="space-y-1">
              {SECTIONS.map((sec) => (
                <button
                  key={sec.id}
                  type="button"
                  onClick={() => setActiveId(sec.id)}
                  className={cn(
                    'w-full text-left rounded-lg px-3 py-2 text-xs transition-colors cursor-pointer',
                    activeId === sec.id
                      ? 'bg-[#F7931A]/15 text-[#F7931A] font-semibold'
                      : 'text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] hover:text-[var(--fg)]'
                  )}
                >
                  {sec.title}
                </button>
              ))}
            </div>
          </Card>

          <div className="lg:col-span-3 space-y-4">
            <Card>
              <CardHeader>
                <CardTitle>{current.title}</CardTitle>
                <CardDescription>{current.summary}</CardDescription>
              </CardHeader>
              <CardContent className="space-y-4 text-sm leading-relaxed">
                <p className="text-[var(--fg-muted)]">{current.body}</p>
                {current.code && (
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--bg)] overflow-hidden">
                    <div className="flex items-center justify-between border-b border-[var(--border)] px-4 py-2 text-xs text-[var(--fg-muted)]">
                      <span>{current.codeLabel}</span>
                      <CopyButton value={current.code} />
                    </div>
                    <pre className="p-4 text-xs font-mono overflow-x-auto text-[var(--fg)]">
                      <code>{current.code}</code>
                    </pre>
                  </div>
                )}
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>All API Endpoints Reference</CardTitle>
              </CardHeader>
              <CardContent className="text-xs space-y-2 font-mono">
                <div>POST /v1/invoices — Create BTC, SOL, or USDC invoice (invoices:create)</div>
                <div>GET /v1/invoices?chain=bitcoin|solana — List merchant invoices (invoices:read)</div>
                <div>GET /v1/invoices/{'{id}'} — Retrieve BTC or Solana invoice details (invoices:read)</div>
                <div>GET /v1/transactions — List transactions (transactions:read)</div>
                <div>GET /v1/balance — Ledger-reconciled BTC balance (balance:read)</div>
                <div>GET/POST/DELETE /v1/webhooks — Manage webhooks (webhooks:manage)</div>
                <div>POST /v1/withdrawals/request — Prepare pending_signature PSBT (withdrawals:request)</div>
              </CardContent>
            </Card>
          </div>
        </div>
      </div>
    </DashboardShell>
  );
}
