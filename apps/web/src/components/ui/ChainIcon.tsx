'use client';

import React, { useId } from 'react';
import { cn } from '@/lib/utils';

export function ChainIcon({
  chain,
  size = 'md',
  className
}: {
  chain: 'bitcoin' | 'solana' | 'usdc' | 'usdt' | 'hyperevm';
  size?: 'sm' | 'md' | 'lg';
  className?: string;
}) {
  const gradId = `zacrypt-sol-grad-${useId().replace(/:/g, '')}`;
  const sizes = {
    sm: 'h-4 w-4',
    md: 'h-6 w-6',
    lg: 'h-8 w-8'
  };

  if (chain === 'bitcoin') {
    return (
      <span
        className={cn(
          'inline-flex shrink-0 items-center justify-center rounded-full bg-[#F7931A] text-white shadow-xs',
          sizes[size],
          className
        )}
        aria-label="Bitcoin"
      >
        <svg viewBox="0 0 24 24" className="h-[62%] w-[62%]" fill="currentColor" aria-hidden="true">
          <path d="M16.62 10.67c.25-1.67-1.02-2.57-2.76-3.17l.56-2.26-1.38-.34-.55 2.2c-.36-.09-.73-.17-1.1-.26l.55-2.22-1.37-.34-.57 2.26c-.3-.07-.59-.14-.88-.21v-.01l-1.9-.47-.37 1.47s1.02.23 1 .25c.56.14.66.51.64.8l-.64 2.59c.04.01.09.02.14.05l-.14-.03-.9 3.63c-.07.17-.24.43-.63.33.01.02-1-.25-1-.25l-.68 1.58 1.8.45c.33.08.66.17.98.25l-.57 2.29 1.37.34.56-2.26c.38.1.74.2 1.1.28l-.56 2.25 1.38.34.57-2.28c2.35.44 4.12.26 4.86-1.86.6-1.71-.03-2.7-1.27-3.34.9-.21 1.58-.8 1.76-2.03zm-3.15 4.42c-.43 1.71-3.31.79-4.25.55l.76-3.04c.94.23 3.93.7 3.49 2.49zm.43-4.44c-.39 1.56-2.79.77-3.57.57l.69-2.76c.78.19 3.29.56 2.88 2.19z" />
        </svg>
      </span>
    );
  }

  if (chain === 'usdc') {
    return (
      <span
        className={cn(
          'inline-flex shrink-0 items-center justify-center rounded-full bg-[#2775CA] text-white shadow-xs',
          sizes[size],
          className
        )}
        aria-label="USD Coin"
      >
        <svg viewBox="0 0 24 24" className="h-[68%] w-[68%]" fill="none" aria-hidden="true">
          <path
            d="M12 4.5v1.6m0 11.8v1.6M9.1 14.3c.2 1.1 1.2 1.8 2.9 1.8 1.6 0 2.7-.8 2.7-2 0-1.1-.8-1.6-2.5-2l-.9-.2c-1.5-.3-2.1-.9-2.1-1.8 0-1.2 1.1-2 2.7-2 1.4 0 2.4.6 2.7 1.6"
            stroke="currentColor"
            strokeWidth="1.9"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </span>
    );
  }

  if (chain === 'usdt') {
    return (
      <span
        className={cn(
          'inline-flex shrink-0 items-center justify-center rounded-full bg-[#26A17B] text-white shadow-xs',
          sizes[size],
          className
        )}
        aria-label="Tether USD"
      >
        <svg viewBox="0 0 24 24" className="h-[64%] w-[64%]" fill="currentColor" aria-hidden="true">
          <path d="M13.3 10.6V8.4h4.4V5.6H6.3v2.8h4.4v2.2c-3.4.2-6 .9-6 1.7s2.6 1.5 6 1.7v5h2.6v-5c3.4-.2 6-.9 6-1.7s-2.6-1.5-6-1.7Zm-1.3 2.7c-2.9 0-5.1-.4-5.1-.9 0-.4 1.6-.8 3.8-.9v1.2c.4 0 .9.1 1.3.1s.9 0 1.3-.1v-1.2c2.2.1 3.8.5 3.8.9 0 .5-2.2.9-5.1.9Z" />
        </svg>
      </span>
    );
  }

  if (chain === 'hyperevm') {
    return (
      <span
        className={cn(
          'inline-flex shrink-0 items-center justify-center rounded-full bg-[#0B1F1C] text-[#97FCE4] border border-[#97FCE4]/30 shadow-xs',
          sizes[size],
          className
        )}
        aria-label="Hyperliquid"
      >
        <svg viewBox="0 0 24 24" className="h-[64%] w-[64%]" fill="currentColor" aria-hidden="true">
          <path d="M18.6 11.7c0-2.6-1.7-4.5-3.4-4.5-1.3 0-2.1 1.1-2.5 2.5-.3.9-.5 1.8-.9 1.8-.4 0-.7-.8-.9-1.5-.3-1.2-1-2.2-2.2-2.2-1.8 0-3.3 1.8-3.3 4.3 0 2.5 1.5 4.4 3.4 4.4 1.2 0 1.9-1 2.3-2.1.2-.8.5-1.5.8-1.5.4 0 .6.8.9 1.6.4 1.4 1.1 2.5 2.5 2.5 1.8 0 3.3-2 3.3-5.3Z" />
        </svg>
      </span>
    );
  }

  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center justify-center rounded-full bg-[#141722] border border-white/10 shadow-xs',
        sizes[size],
        className
      )}
      aria-label="Solana"
    >
      <svg viewBox="0 0 24 24" className="h-[58%] w-[58%]" fill="none" aria-hidden="true">
        <defs>
          <linearGradient id={gradId} x1="3" y1="20" x2="21" y2="4" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stopColor="#9945FF" />
            <stop offset="100%" stopColor="#14F195" />
          </linearGradient>
        </defs>
        <path
          d="M5.2 16.5h11.3c.3 0 .5.1.7.3l1.6 1.6c.4.4.1 1.1-.5 1.1H7c-.3 0-.5-.1-.7-.3l-1.6-1.6c-.4-.4-.1-1.1.5-1.1ZM5.2 4.5h11.3c.3 0 .5.1.7.3l1.6 1.6c.4.4.1 1.1-.5 1.1H7c-.3 0-.5-.1-.7-.3L4.7 5.6c-.4-.4-.1-1.1.5-1.1Zm13.6 6H7.5c-.3 0-.5.1-.7.3l-1.6 1.6c-.4.4-.1 1.1.5 1.1H17c.3 0 .5-.1.7-.3l1.6-1.6c.4-.4.1-1.1-.5-1.1Z"
          fill={`url(#${gradId})`}
        />
      </svg>
    </span>
  );
}
