'use client';

import { create } from 'zustand';
import { mnemonicToMasterSeed } from '@/lib/bitcoin/mnemonic';
import { zeroBytes } from '@/lib/bitcoin/derivation';
import { unlockVault } from '@/lib/bitcoin/vault';

const VAULT_IDLE_LOCK_MS = 10 * 60 * 1000;
let idleLockTimer: ReturnType<typeof setTimeout> | null = null;
let unloadBound = false;

interface VaultState {
  isUnlocked: boolean;
  unlockedWalletId: string | null;
  seed: Uint8Array | null;
  wsConnected: boolean;
  setWsConnected: (connected: boolean) => void;
  unlockWithPassword: (
    walletId: string,
    password: string,
    passphrase?: string
  ) => Promise<void>;
  lockVault: () => void;
}

export const useVaultStore = create<VaultState>((set, get) => ({
  isUnlocked: false,
  unlockedWalletId: null,
  seed: null,
  wsConnected: false,
  setWsConnected: (wsConnected) => set({ wsConnected }),
  unlockWithPassword: async (walletId, password, passphrase = '') => {
    const mnemonic = await unlockVault(walletId, password);
    const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
    const prevSeed = get().seed;
    if (prevSeed) zeroBytes(prevSeed);
    if (idleLockTimer) clearTimeout(idleLockTimer);
    if (typeof window !== 'undefined') {
      idleLockTimer = setTimeout(() => {
        get().lockVault();
      }, VAULT_IDLE_LOCK_MS);
      if (!unloadBound) {
        unloadBound = true;
        window.addEventListener('beforeunload', () => {
          useVaultStore.getState().lockVault();
        });
      }
    }
    set({
      isUnlocked: true,
      unlockedWalletId: walletId,
      seed
    });
  },
  lockVault: () => {
    if (idleLockTimer) {
      clearTimeout(idleLockTimer);
      idleLockTimer = null;
    }
    const prev = get().seed;
    if (prev) zeroBytes(prev);
    set({
      isUnlocked: false,
      unlockedWalletId: null,
      seed: null
    });
  }
}));
