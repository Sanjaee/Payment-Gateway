'use client';

import React, { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown, Copy, Lock } from 'lucide-react';
import { ChainIcon } from '@/components/ui/ChainIcon';
import { cn, shortHash } from '@/lib/utils';
import type { SolanaWalletItem } from '@/components/dashboard/SolanaDepositModal';
import type { HyperEVMWalletItem } from '@/components/dashboard/HyperEVMDepositModal';

interface MultiChainAddressPopoverProps {
  walletLabel: string;
  masterFingerprint?: string;
  btcSegwitAddress?: string;
  btcTaprootAddress?: string;
  solanaWallet: SolanaWalletItem | null;
  onUnlockSolana: () => void;
  hyperevmWallet?: HyperEVMWalletItem | null;
  onUnlockHyperEVM?: () => void;
}

interface AddressRow {
  key: string;
  label: string;
  address: string;
  icon: 'bitcoin' | 'solana' | 'usdc' | 'usdt' | 'hyperevm';
  sublabel?: string;
}

function ChainDot({ icon }: { icon: 'bitcoin' | 'solana' | 'usdc' | 'usdt' | 'hyperevm' }) {
  return <ChainIcon chain={icon} size="md" />;
}

export function MultiChainAddressPopover({
  walletLabel,
  masterFingerprint,
  btcSegwitAddress,
  btcTaprootAddress,
  solanaWallet,
  onUnlockSolana,
  hyperevmWallet,
  onUnlockHyperEVM
}: MultiChainAddressPopoverProps) {
  const [open, setOpen] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const containerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const handleOutside = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', handleOutside);
    document.addEventListener('keydown', handleEsc);
    return () => {
      document.removeEventListener('mousedown', handleOutside);
      document.removeEventListener('keydown', handleEsc);
    };
  }, [open]);

  const rows: AddressRow[] = [];
  if (btcSegwitAddress) {
    rows.push({
      key: 'btc-segwit',
      label: 'Bitcoin (SegWit)',
      address: btcSegwitAddress,
      icon: 'bitcoin'
    });
  }
  if (btcTaprootAddress) {
    rows.push({
      key: 'btc-taproot',
      label: 'Bitcoin (Taproot)',
      address: btcTaprootAddress,
      icon: 'bitcoin'
    });
  }
  if (solanaWallet?.public_address) {
    rows.push({
      key: 'sol',
      label: 'Solana (SOL)',
      address: solanaWallet.public_address,
      icon: 'solana',
      sublabel: 'Native SOL & Gas'
    });
    rows.push({
      key: 'usdc-sol',
      label: 'USD Coin (USDC · Solana)',
      address: solanaWallet.public_address,
      icon: 'usdc',
      sublabel: solanaWallet.usdc_ata
        ? `ATA: ${shortHash(solanaWallet.usdc_ata, 4, 4)}`
        : solanaWallet.usdc_mint
          ? `CA: ${shortHash(solanaWallet.usdc_mint, 4, 4)}`
          : 'SPL Token'
    });
    rows.push({
      key: 'usdt-sol',
      label: 'Tether (USDT · Solana)',
      address: solanaWallet.public_address,
      icon: 'usdt',
      sublabel: solanaWallet.usdt_ata
        ? `ATA: ${shortHash(solanaWallet.usdt_ata, 4, 4)}`
        : solanaWallet.usdt_mint
          ? `CA: ${shortHash(solanaWallet.usdt_mint, 4, 4)}`
          : 'SPL Token'
    });
  }
  if (hyperevmWallet?.public_address) {
    rows.push({
      key: 'hype-evm',
      label: 'HyperEVM (HYPE)',
      address: hyperevmWallet.public_address,
      icon: 'hyperevm',
      sublabel: `Chain ID ${hyperevmWallet.chain_id}`
    });
  }

  const handleCopy = async (key: string, address: string) => {
    try {
      await navigator.clipboard.writeText(address);
      setCopiedKey(key);
      setTimeout(() => {
        setCopiedKey((prev) => (prev === key ? null : prev));
      }, 1600);
    } catch {
      // Clipboard API may be unavailable in restricted contexts.
    }
  };

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        data-testid="multichain-address-trigger"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-haspopup="menu"
        className={cn(
          'inline-flex h-8 items-center gap-1.5 rounded-md border border-[var(--border)] bg-[var(--surface)] px-2.5 text-xs font-medium text-[var(--fg)] transition-colors hover:bg-[var(--surface-muted)] cursor-pointer'
        )}
      >
        <span className="inline-flex -space-x-1.5">
          <ChainIcon chain="bitcoin" size="sm" className="ring-1 ring-[var(--surface)]" />
          <ChainIcon chain="solana" size="sm" className="ring-1 ring-[var(--surface)]" />
        </span>
        <span className="max-w-[110px] truncate">{walletLabel || 'Addresses'}</span>
        <Copy className="h-3 w-3 text-[var(--fg-muted)]" />
        <ChevronDown
          className={cn(
            'h-3 w-3 text-[var(--fg-muted)] transition-transform',
            open && 'rotate-180'
          )}
        />
      </button>

      {open && (
        <div
          role="menu"
          data-testid="multichain-address-popover"
          className="absolute right-0 mt-2 w-80 max-w-[calc(100vw-2rem)] rounded-xl border border-[var(--border)] bg-[#0f1117] p-2 shadow-2xl z-40"
        >
          <div className="flex items-center justify-between px-2.5 py-1.5 mb-1 border-b border-[var(--border)]">
            <div className="min-w-0">
              <div className="truncate text-xs font-semibold text-[var(--fg)]">
                {walletLabel || 'Active Wallet'}
              </div>
              {masterFingerprint && (
                <div className="text-[10px] font-mono text-[var(--fg-muted)]">
                  ID: {masterFingerprint}
                </div>
              )}
            </div>
            <span className="text-[10px] font-medium text-[var(--fg-muted)]">
              Copy Address
            </span>
          </div>

          <div className="space-y-1">
            {rows.map((row) => {
              const isCopied = copiedKey === row.key;
              return (
                <button
                  key={row.key}
                  type="button"
                  onClick={() => void handleCopy(row.key, row.address)}
                  className="w-full flex items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-white/5 cursor-pointer"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <ChainDot icon={row.icon} />
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-[var(--fg)]">
                        {row.label}
                      </div>
                      {row.sublabel && (
                        <div className="truncate text-[10px] font-mono text-[var(--fg-muted)]">
                          {row.sublabel}
                        </div>
                      )}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0 font-mono text-[11px] text-[var(--fg-muted)]">
                    <span>{shortHash(row.address, 4, 4)}</span>
                    {isCopied ? (
                      <Check className="h-3.5 w-3.5 text-emerald-400" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                  </div>
                </button>
              );
            })}

            {!solanaWallet && (
              <div className="flex items-center justify-between gap-2 rounded-lg px-2.5 py-2 bg-white/[0.03]">
                <div className="flex items-center gap-2.5 min-w-0">
                  <ChainDot icon="solana" />
                  <div className="min-w-0">
                    <div className="truncate text-xs font-medium text-[var(--fg)]">
                      Solana (SOL / USDC / USDT)
                    </div>
                    <div className="text-[10px] text-[var(--fg-muted)]">Not paired yet</div>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    onUnlockSolana();
                  }}
                  className="inline-flex shrink-0 items-center gap-1 rounded-md border border-violet-500/40 bg-violet-500/15 px-2 py-1 text-[11px] font-medium text-violet-300 transition-colors hover:bg-violet-500/25 cursor-pointer"
                >
                  <Lock className="h-3 w-3" /> Unlock to reveal
                </button>
              </div>
            )}

            {!hyperevmWallet && onUnlockHyperEVM && (
              <div className="flex items-center justify-between gap-2 rounded-lg px-2.5 py-2 bg-white/[0.03]">
                <div className="flex items-center gap-2.5 min-w-0">
                  <ChainDot icon="hyperevm" />
                  <div className="min-w-0">
                    <div className="truncate text-xs font-medium text-[var(--fg)]">
                      HyperEVM (HYPE)
                    </div>
                    <div className="text-[10px] text-[var(--fg-muted)]">Not paired yet</div>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    onUnlockHyperEVM();
                  }}
                  className="inline-flex shrink-0 items-center gap-1 rounded-md border border-[#97FCE4]/40 bg-[#97FCE4]/10 px-2 py-1 text-[11px] font-medium text-[#97FCE4] transition-colors hover:bg-[#97FCE4]/20 cursor-pointer"
                >
                  <Lock className="h-3 w-3" /> Unlock to reveal
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
