import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

// Strips letters, currency labels (e.g. "0.404596213 SOL" -> "0.404596213"), and extra dots.
export function sanitizeDecimalInput(raw: string, maxDecimals = 9): string {
  const normalized = raw.replace(/,/g, '.').replace(/[^0-9.]/g, '');
  const dotIdx = normalized.indexOf('.');
  if (dotIdx === -1) return normalized;
  const intPart = normalized.slice(0, dotIdx);
  const fracPart = normalized.slice(dotIdx + 1).replace(/\./g, '').slice(0, maxDecimals);
  return `${intPart}.${fracPart}`;
}

export function formatSats(sats: number | bigint | undefined | null): string {
  const n = typeof sats === 'bigint' ? Number(sats) : (sats ?? 0);
  return new Intl.NumberFormat('en-US').format(Math.trunc(n));
}

export function formatBtcFromSats(sats: number | bigint | undefined | null): string {
  const big = typeof sats === 'bigint' ? sats : BigInt(Math.trunc(sats ?? 0));
  const neg = big < 0n;
  const abs = neg ? -big : big;
  const whole = abs / 100_000_000n;
  const frac = (abs % 100_000_000n).toString().padStart(8, '0');
  return `${neg ? '-' : ''}${whole}.${frac}`;
}

export function formatFiatReference(
  sats: number | bigint,
  rateStr: string | undefined,
  currency: 'USD' | 'IDR' | 'EUR'
): string {
  if (!rateStr) return '';
  const rate = Number(rateStr);
  if (!Number.isFinite(rate) || rate <= 0) return '';
  const btc = (typeof sats === 'bigint' ? Number(sats) : sats) / 100_000_000;
  const val = btc * rate;
  if (currency === 'IDR') {
    return new Intl.NumberFormat('id-ID', {
      style: 'currency',
      currency: 'IDR',
      maximumFractionDigits: 0
    }).format(val);
  }
  return new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency,
    maximumFractionDigits: 2
  }).format(val);
}

export function shortHash(val: string, start = 8, end = 6): string {
  if (!val || val.length <= start + end + 3) return val;
  return `${val.slice(0, start)}...${val.slice(-end)}`;
}

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short'
  });
}
