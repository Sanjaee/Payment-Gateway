'use client';

import React from 'react';
import { X } from 'lucide-react';
import { useToastStore } from '@/lib/stores/toastStore';

export function Toaster() {
  const { toasts, dismissToast } = useToastStore();

  if (toasts.length === 0) return null;

  return (
    <div
      className="fixed bottom-4 right-4 z-[100] flex flex-col gap-2 w-[calc(100vw-2rem)] max-w-[380px] pointer-events-none"
      aria-live="polite"
    >
      {toasts.map((item) => (
        <div
          key={item.id}
          role="status"
          className="pointer-events-auto flex items-center justify-between gap-4 rounded-xl border border-zinc-200 bg-white px-4 py-3.5 shadow-lg dark:border-[#262626] dark:bg-[#141414]"
        >
          <div className="min-w-0">
            <div className="text-[13px] font-semibold leading-snug text-zinc-950 dark:text-zinc-50">
              {item.title}
            </div>
            {item.description && (
              <div className="mt-0.5 text-[13px] leading-snug text-zinc-500 dark:text-zinc-400 tabular-nums">
                {item.description}
              </div>
            )}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            {item.actionLabel && item.onAction && (
              <button
                type="button"
                onClick={() => {
                  item.onAction?.();
                  dismissToast(item.id);
                }}
                className="rounded-md border border-zinc-300 dark:border-[#2e2e2e] bg-transparent px-2.5 py-1 text-xs font-medium text-zinc-900 dark:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-[#1f1f1f] transition-colors cursor-pointer"
              >
                {item.actionLabel}
              </button>
            )}
            <button
              type="button"
              onClick={() => dismissToast(item.id)}
              aria-label="Close"
              className="rounded p-1 text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 transition-colors cursor-pointer"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>
      ))}
    </div>
  );
}
