'use client';

import React, { useEffect, useState } from 'react';
import QRCode from 'qrcode';
import { Check, Copy, X } from 'lucide-react';
import { cn } from '@/lib/utils';
export { SlideTransition, type SlideDirection } from '@/components/ui/SlideTransition';

export function Button({
  children,
  variant = 'primary',
  size = 'md',
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger';
  size?: 'sm' | 'md' | 'lg';
}) {
  const variants = {
    primary:
      'bg-[#F7931A] text-slate-950 font-semibold hover:bg-[#e58512] shadow-sm disabled:opacity-50',
    secondary:
      'bg-[var(--surface-muted)] text-[var(--fg)] border border-[var(--border)] hover:opacity-90 disabled:opacity-50',
    outline:
      'border border-[var(--border)] bg-transparent text-[var(--fg)] hover:bg-[var(--surface-muted)] disabled:opacity-50',
    ghost:
      'bg-transparent text-[var(--fg-muted)] hover:text-[var(--fg)] hover:bg-[var(--surface-muted)]',
    danger:
      'bg-red-600 text-white hover:bg-red-700 disabled:opacity-50'
  };
  const sizes = {
    sm: 'h-8 px-3 text-xs rounded-md',
    md: 'h-9 px-4 text-sm rounded-lg',
    lg: 'h-11 px-5 text-sm rounded-lg'
  };
  return (
    <button
      className={cn(
        'inline-flex items-center justify-center gap-2 transition-colors cursor-pointer disabled:cursor-not-allowed',
        variants[variant],
        sizes[size],
        className
      )}
      {...props}
    >
      {children}
    </button>
  );
}

export function Card({
  children,
  className
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        'rounded-xl border border-[var(--border)] bg-[var(--surface)] shadow-xs',
        className
      )}
    >
      {children}
    </div>
  );
}

export function CardHeader({
  children,
  className
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return <div className={cn('px-5 pt-5 pb-3', className)}>{children}</div>;
}

export function CardTitle({
  children,
  className,
  ...props
}: React.HTMLAttributes<HTMLHeadingElement>) {
  return (
    <h3
      className={cn('text-base font-semibold tracking-tight text-[var(--fg)]', className)}
      {...props}
    >
      {children}
    </h3>
  );
}

export function CardDescription({
  children,
  className
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return <p className={cn('text-xs text-[var(--fg-muted)] mt-1', className)}>{children}</p>;
}

export function CardContent({
  children,
  className
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return <div className={cn('px-5 pb-5', className)}>{children}</div>;
}

export function Input({
  className,
  ...props
}: React.InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      className={cn(
        'w-full h-9 rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3 text-sm text-[var(--fg)] placeholder:text-[var(--fg-muted)]/60 focus:outline-none focus:ring-2 focus:ring-[#F7931A]/50',
        className
      )}
      {...props}
    />
  );
}

export function Select({
  className,
  children,
  ...props
}: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select
      className={cn(
        'w-full h-9 rounded-lg border border-[var(--border)] bg-[var(--bg)] px-3 text-sm text-[var(--fg)] focus:outline-none focus:ring-2 focus:ring-[#F7931A]/50',
        className
      )}
      {...props}
    >
      {children}
    </select>
  );
}

export function Textarea({
  className,
  ...props
}: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      className={cn(
        'w-full rounded-lg border border-[var(--border)] bg-[var(--bg)] p-3 text-sm text-[var(--fg)] placeholder:text-[var(--fg-muted)]/60 focus:outline-none focus:ring-2 focus:ring-[#F7931A]/50',
        className
      )}
      {...props}
    />
  );
}

export function Label({
  children,
  className,
  ...props
}: React.LabelHTMLAttributes<HTMLLabelElement>) {
  return (
    <label
      className={cn('block text-xs font-medium text-[var(--fg-muted)] mb-1.5', className)}
      {...props}
    >
      {children}
    </label>
  );
}

export function Badge({
  children,
  tone = 'neutral',
  className
}: {
  children: React.ReactNode;
  tone?: 'neutral' | 'success' | 'warning' | 'danger' | 'info' | 'bitcoin';
  className?: string;
}) {
  const tones = {
    neutral: 'bg-[var(--surface-muted)] text-[var(--fg-muted)] border-[var(--border)]',
    success: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30',
    warning: 'bg-amber-500/15 text-amber-400 border-amber-500/30',
    danger: 'bg-red-500/15 text-red-400 border-red-500/30',
    info: 'bg-sky-500/15 text-sky-400 border-sky-500/30',
    bitcoin: 'bg-[#F7931A]/15 text-[#F7931A] border-[#F7931A]/30'
  };
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-medium',
        tones[tone],
        className
      )}
    >
      {children}
    </span>
  );
}

export function StatusBadge({ status }: { status: string }) {
  const s = status.toLowerCase();
  if (['confirmed', 'active', 'delivered', 'overpaid'].includes(s)) {
    return <Badge tone="success">{status.replace('_', ' ')}</Badge>;
  }
  if (['detected', 'confirming', 'broadcast', 'retrying', 'pending_signature'].includes(s)) {
    return <Badge tone="info">{status.replace('_', ' ')}</Badge>;
  }
  if (['pending', 'mempool'].includes(s)) {
    return <Badge tone="warning">{status.replace('_', ' ')}</Badge>;
  }
  if (['underpaid', 'late_payment'].includes(s)) {
    return <Badge tone="warning">{status.replace('_', ' ')}</Badge>;
  }
  if (['expired', 'failed', 'revoked', 'reorged', 'conflicted', 'cancelled'].includes(s)) {
    return <Badge tone="danger">{status.replace('_', ' ')}</Badge>;
  }
  return <Badge tone="neutral">{status}</Badge>;
}

export function Alert({
  title,
  children,
  tone = 'info',
  className
}: {
  title?: string;
  children: React.ReactNode;
  tone?: 'info' | 'warning' | 'danger' | 'success';
  className?: string;
}) {
  const tones = {
    info: 'border-sky-500/30 bg-sky-500/10 text-sky-200',
    warning: 'border-amber-500/30 bg-amber-500/10 text-amber-200',
    danger: 'border-red-500/30 bg-red-500/10 text-red-200',
    success: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-200'
  };
  return (
    <div className={cn('rounded-xl border p-4 text-xs leading-relaxed', tones[tone], className)}>
      {title && <div className="font-semibold mb-1 text-sm">{title}</div>}
      <div>{children}</div>
    </div>
  );
}

export function CopyButton({ value, label = 'Copy' }: { value: string; label?: string }) {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      // ignore
    }
  };

  return (
    <Button type="button" variant="outline" size="sm" onClick={handleCopy}>
      {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
      <span>{copied ? 'Copied' : label}</span>
    </Button>
  );
}

export function QrCodeBox({ value, size = 184 }: { value: string; size?: number }) {
  const [dataUrl, setDataUrl] = useState<string>('');

  useEffect(() => {
    let cancelled = false;
    if (!value) return;
    QRCode.toDataURL(value, {
      width: size,
      margin: 2,
      color: { dark: '#0f172a', light: '#ffffff' }
    })
      .then((url) => {
        if (!cancelled) setDataUrl(url);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [value, size]);

  if (!dataUrl) {
    return (
      <div
        className="rounded-xl bg-white/90 animate-pulse"
        style={{ width: size, height: size }}
      />
    );
  }

  return (
    <div className="inline-flex rounded-xl bg-white p-2.5 shadow-sm border border-[var(--border)]">
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src={dataUrl} alt="Bitcoin QR Code" width={size} height={size} />
    </div>
  );
}

export function Modal({
  open,
  onClose,
  title,
  maxWidthClass = 'max-w-lg',
  children
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  maxWidthClass?: string;
  children: React.ReactNode;
}) {
  const [rendered, setRendered] = useState(open);
  const [closing, setClosing] = useState(false);

  useEffect(() => {
    if (open) {
      setRendered(true);
      setClosing(false);
      return;
    }
    if (!rendered) return;
    setClosing(true);
    const timer = window.setTimeout(() => {
      setRendered(false);
      setClosing(false);
    }, 160);
    return () => window.clearTimeout(timer);
  }, [open, rendered]);

  useEffect(() => {
    if (!rendered || closing) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [rendered, closing, onClose]);

  if (!rendered) return null;

  return (
    <div
      onClick={(e) => {
        if (e.target === e.currentTarget) {
          onClose();
        }
      }}
      className={cn(
        'fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs',
        closing ? 'animate-popup-backdrop-out' : 'animate-popup-backdrop-in'
      )}
    >
      <div
        role="dialog"
        aria-modal="true"
        className={cn(
          'w-full rounded-2xl border border-[var(--border)] bg-[var(--surface)] shadow-2xl overflow-hidden transition-[max-width] duration-200 ease-out',
          closing ? 'animate-popup-card-out' : 'animate-popup-card-in',
          maxWidthClass
        )}
      >
        <div className="flex items-center justify-between border-b border-[var(--border)] px-5 py-4">
          <h3 className="text-base font-semibold text-[var(--fg)]">{title}</h3>
          <button
            type="button"
            aria-label="Close"
            onClick={onClose}
            className="rounded-md p-1 text-[var(--fg-muted)] hover:bg-[var(--surface-muted)] cursor-pointer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
        <div className="p-5 max-h-[82vh] overflow-y-auto overflow-x-hidden">{children}</div>
      </div>
    </div>
  );
}
