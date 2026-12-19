'use client';

import { create } from 'zustand';

export interface ToastInput {
  title: string;
  description?: string;
  actionLabel?: string;
  onAction?: () => void;
}

export interface ToastItem extends ToastInput {
  id: string;
}

interface ToastState {
  toasts: ToastItem[];
  pushToast: (input: ToastInput) => string;
  dismissToast: (id: string) => void;
}

export const useToastStore = create<ToastState>((set) => ({
  toasts: [],
  pushToast: (input) => {
    const id = `${Date.now()}-${Math.random().toString(16).slice(2, 8)}`;
    set((state) => ({
      toasts: [...state.toasts.slice(-2), { ...input, id }]
    }));
    if (typeof window !== 'undefined') {
      window.setTimeout(() => {
        set((state) => ({
          toasts: state.toasts.filter((t) => t.id !== id)
        }));
      }, 6000);
    }
    return id;
  },
  dismissToast: (id) =>
    set((state) => ({
      toasts: state.toasts.filter((t) => t.id !== id)
    }))
}));

export function toast(input: ToastInput): string {
  return useToastStore.getState().pushToast(input);
}

const notifiedKeys = new Map<string, number>();

/**
 * Deduplicates realtime transaction toasts across modals and WebSocket events.
 * Returns true when the key was newly recorded and a toast should be displayed.
 */
export function markTxNotified(key: string, ttlMs = 5 * 60 * 1000): boolean {
  const now = Date.now();
  const prev = notifiedKeys.get(key);
  if (prev !== undefined && now - prev < ttlMs) {
    return false;
  }
  notifiedKeys.set(key, now);
  if (notifiedKeys.size > 500) {
    for (const [k, ts] of notifiedKeys.entries()) {
      if (now - ts >= ttlMs) {
        notifiedKeys.delete(k);
      }
    }
    if (notifiedKeys.size > 500) {
      const oldest = notifiedKeys.keys().next().value;
      if (oldest !== undefined) {
        notifiedKeys.delete(oldest);
      }
    }
  }
  return true;
}

export function wasTxRecentlyNotified(key: string, ttlMs = 15_000): boolean {
  const prev = notifiedKeys.get(key);
  return prev !== undefined && Date.now() - prev < ttlMs;
}
