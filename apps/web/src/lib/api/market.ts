'use client';

import { useEffect, useState } from 'react';
import { apiRequest } from './client';

export interface AssetMarketPrice {
  symbol: string;
  usd: number;
  change_24h_pct: number;
  source: string;
  updated_at: string;
}

export interface MarketRatesSnapshot {
  status: 'live' | 'seeded' | 'initializing' | 'static';
  active_source: string;
  connected: boolean;
  failover_count: number;
  updated_at: string;
  assets: Record<string, AssetMarketPrice>;
}

const SOURCE_LABELS: Record<string, string> = {
  binance_vision: 'Binance Vision',
  coinbase: 'Coinbase',
  coinbase_spot: 'Coinbase Spot',
  kraken: 'Kraken',
  peg: 'USD Peg',
  static: 'Static',
  initializing: 'Connecting...'
};

export function formatMarketSource(source?: string): string {
  if (!source) return 'Connecting...';
  return SOURCE_LABELS[source] ?? source;
}

export function formatUsd(value: number, fractionDigits = 2): string {
  if (!Number.isFinite(value) || value <= 0) return '$0.00';
  if (value < 0.01) return '<$0.01';
  return new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: fractionDigits,
    maximumFractionDigits: fractionDigits
  }).format(value);
}

export function formatAssetUsd(
  asset: string,
  amount: number,
  market: MarketRatesSnapshot | null
): string {
  if (!market || !Number.isFinite(amount) || amount <= 0) return '';
  const sym = asset.toUpperCase();
  const unitPrice = market.assets?.[sym]?.usd ?? (sym === 'USDC' || sym === 'USDT' ? 1 : 0);
  if (!Number.isFinite(unitPrice) || unitPrice <= 0) return '';
  return formatUsd(amount * unitPrice);
}

// --- Shared ref-counted singleton SSE stream ---

interface SharedMarketState {
  market: MarketRatesSnapshot | null;
  streamConnected: boolean;
}

let sharedMarket: MarketRatesSnapshot | null = null;
let sharedStreamConnected = false;
let refCount = 0;
let sseSource: EventSource | null = null;
let retryTimer: ReturnType<typeof setTimeout> | null = null;
let initialFetchInFlight = false;
const listeners = new Set<(state: SharedMarketState) => void>();

function notifyListeners() {
  const snapshot: SharedMarketState = {
    market: sharedMarket,
    streamConnected: sharedStreamConnected
  };
  for (const listener of listeners) {
    listener(snapshot);
  }
}

function openSharedStream() {
  if (refCount <= 0 || sseSource || typeof window === 'undefined' || typeof EventSource === 'undefined') {
    return;
  }
  const es = new EventSource('/api/v1/rates/stream');
  sseSource = es;

  es.addEventListener('market.tick', (evt) => {
    try {
      const parsed = JSON.parse((evt as MessageEvent<string>).data) as MarketRatesSnapshot;
      if (parsed?.assets) {
        sharedMarket = parsed;
        sharedStreamConnected = true;
        notifyListeners();
      }
    } catch {
      // ignore malformed event payload
    }
  });

  es.onopen = () => {
    sharedStreamConnected = true;
    notifyListeners();
  };

  es.onerror = () => {
    sharedStreamConnected = false;
    notifyListeners();
    es.close();
    if (sseSource === es) {
      sseSource = null;
    }
    if (refCount > 0 && !retryTimer) {
      retryTimer = setTimeout(() => {
        retryTimer = null;
        openSharedStream();
      }, 3000);
    }
  };
}

function closeSharedStream() {
  if (retryTimer) {
    clearTimeout(retryTimer);
    retryTimer = null;
  }
  if (sseSource) {
    sseSource.close();
    sseSource = null;
  }
  sharedStreamConnected = false;
}

function acquireMarketStream(listener: (state: SharedMarketState) => void): () => void {
  listeners.add(listener);
  refCount += 1;

  if (!sharedMarket && !initialFetchInFlight) {
    initialFetchInFlight = true;
    apiRequest<MarketRatesSnapshot>('/api/v1/rates/live')
      .then((snap) => {
        if (snap?.assets) {
          sharedMarket = snap;
          notifyListeners();
        }
      })
      .catch(() => {
        // SSE stream below will populate once reachable.
      })
      .finally(() => {
        initialFetchInFlight = false;
      });
  }

  openSharedStream();
  listener({
    market: sharedMarket,
    streamConnected: sharedStreamConnected
  });

  return () => {
    listeners.delete(listener);
    refCount = Math.max(0, refCount - 1);
    if (refCount === 0) {
      closeSharedStream();
    }
  };
}

export function getLatestMarketSnapshot(): MarketRatesSnapshot | null {
  return sharedMarket;
}

export function useLiveMarketRates(): {
  market: MarketRatesSnapshot | null;
  streamConnected: boolean;
} {
  const [state, setState] = useState<SharedMarketState>({
    market: null,
    streamConnected: false
  });

  useEffect(() => {
    return acquireMarketStream((nextState) => {
      setState(nextState);
    });
  }, []);

  return state;
}
