'use client';

import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import {
  Alert,
  Badge,
  Button,
  CopyButton,
  Modal,
  QrCodeBox,
  SlideTransition,
  type SlideDirection
} from '@/components/ui/primitives';
import { apiRequest } from '@/lib/api/client';
import type { WalletBalances, WalletSummary } from '@/lib/api/schemas';
import { formatBtcFromSats, formatSats } from '@/lib/utils';

interface WalletMeResp {
  wallet: WalletSummary;
  balances: WalletBalances;
}

export function DepositModal({
  open,
  onClose
}: {
  open: boolean;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const [purpose, setPurpose] = useState<'bip84' | 'bip86'>('bip84');
  const [slideDir, setSlideDir] = useState<SlideDirection>('forward');
  const [deriving, setDeriving] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  const { data, isLoading } = useQuery({
    queryKey: ['wallet-me'],
    queryFn: () => apiRequest<WalletMeResp>('/api/v1/wallets/me'),
    enabled: open
  });

  const segwitAcct = data?.wallet.accounts.find((a) => a.purpose === 'bip84');
  const taprootAcct = data?.wallet.accounts.find((a) => a.purpose === 'bip86');
  const activeAcct = (purpose === 'bip86' ? taprootAcct : segwitAcct) ?? segwitAcct ?? taprootAcct;

  const handleNextAddress = async (targetPurpose: 'bip84' | 'bip86') => {
    setErrMsg('');
    setDeriving(true);
    try {
      await apiRequest('/api/v1/wallets/addresses/next', {
        method: 'POST',
        body: JSON.stringify({ purpose: targetPurpose })
      });
      await queryClient.invalidateQueries({ queryKey: ['wallet-me'] });
      await queryClient.invalidateQueries({ queryKey: ['dashboard-overview'] });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Failed to derive next address');
    } finally {
      setDeriving(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title="Deposit Bitcoin" maxWidthClass="max-w-xl">
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex rounded-lg border border-[var(--border)] bg-[var(--bg)] p-1">
            <button
              type="button"
              onClick={() => {
                setSlideDir('backward');
                setPurpose('bip84');
              }}
              className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                (activeAcct?.purpose ?? purpose) === 'bip84'
                  ? 'bg-[#F7931A] text-slate-950 font-semibold'
                  : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
              }`}
            >
              Native SegWit (BIP84)
            </button>
            <button
              type="button"
              onClick={() => {
                setSlideDir('forward');
                setPurpose('bip86');
              }}
              className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                (activeAcct?.purpose ?? purpose) === 'bip86'
                  ? 'bg-[#F7931A] text-slate-950 font-semibold'
                  : 'text-[var(--fg-muted)] hover:text-[var(--fg)]'
              }`}
            >
              Taproot (BIP86)
            </button>
          </div>
          {data && (
            <Badge tone="bitcoin">
              {formatBtcFromSats(data.balances.total_sats)} BTC ({formatSats(data.balances.total_sats)} sats)
            </Badge>
          )}
        </div>

        {errMsg && <Alert tone="danger">{errMsg}</Alert>}

        {isLoading || !activeAcct ? (
          <div className="py-10 text-center text-xs text-[var(--fg-muted)]">
            Loading watch-only deposit address...
          </div>
        ) : (
          <SlideTransition stepKey={activeAcct.purpose} direction={slideDir}>
            <div className="space-y-4 rounded-xl border border-[var(--border)] bg-[var(--bg)] p-4">
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex items-center gap-2">
                  <Badge tone="info">{activeAcct.derivation_path}</Badge>
                  <span className="text-[var(--fg-muted)]">
                    Fingerprint <span className="font-mono">{data?.wallet.master_fingerprint}</span>
                  </span>
                </div>
                <span className="text-[var(--fg-muted)] tabular-nums">
                  Next index #{activeAcct.next_external_index}
                </span>
              </div>

              <div className="flex flex-col sm:flex-row items-center gap-4">
                <QrCodeBox value={activeAcct.primary_address} size={156} />
                <div className="flex-1 min-w-0 space-y-2.5 w-full">
                  <div className="text-xs text-[var(--fg-muted)]">
                    Primary {activeAcct.purpose.toUpperCase()} Deposit Address
                  </div>
                  <div className="font-mono text-xs break-all rounded-lg border border-[var(--border)] bg-[var(--surface)] p-3">
                    {activeAcct.primary_address}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <CopyButton value={activeAcct.primary_address} label="Copy Address" />
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={deriving}
                      onClick={() => handleNextAddress(activeAcct.purpose)}
                    >
                      <Plus className="h-3.5 w-3.5" /> Derive Next Address
                    </Button>
                  </div>
                </div>
              </div>
            </div>
          </SlideTransition>
        )}

        <Alert tone="info">
          Non-custodial watch-only deposit address. Your private keys remain encrypted in your browser vault.
        </Alert>
      </div>
    </Modal>
  );
}
