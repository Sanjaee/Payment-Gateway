'use client';

import { create } from 'zustand';
import { mnemonicToMasterSeed } from '@/lib/bitcoin/mnemonic';
import { zeroBytes } from '@/lib/bitcoin/derivation';
import { listVaultMetadata, unlockVault, type VaultPublicMetadata } from '@/lib/bitcoin/vault';

const VAULT_IDLE_LOCK_MS = 10 * 60 * 1000;
let idleLockTimer: ReturnType<typeof setTimeout> | null = null;
let unloadBound = false;

interface VaultState {
  isUnlocked: boolean;
  unlockedWalletId: string | null;
  unlockedFingerprint: string | null;
  /** In-memory ONLY — never persisted to localStorage, sessionStorage, cookies, or IndexedDB. */
  masterPassword: string | null;
  seed: Uint8Array | null;
  wsConnected: boolean;
  setWsConnected: (connected: boolean) => void;
  unlockWithPassword: (
    walletId: string,
    password: string,
    passphrase?: string
  ) => Promise<void>;
  unlockMasterVault: (
    password: string,
    preferredFingerprint?: string,
    passphrase?: string
  ) => Promise<VaultPublicMetadata>;
  lockVault: () => void;
}

export const useVaultStore = create<VaultState>((set, get) => ({
  isUnlocked: false,
  unlockedWalletId: null,
  unlockedFingerprint: null,
  masterPassword: null,
  seed: null,
  wsConnected: false,
  setWsConnected: (wsConnected) => set({ wsConnected }),
  unlockWithPassword: async (walletId, password, passphrase = '') => {
    const mnemonic = await unlockVault(walletId, password);
    const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
    let fingerprint: string | null = null;
    try {
      const metas = await listVaultMetadata();
      fingerprint =
        metas.find((m) => m.walletId === walletId)?.fingerprint?.toLowerCase() ?? null;
    } catch {
      fingerprint = null;
    }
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
      unlockedFingerprint: fingerprint,
      masterPassword: password,
      seed
    });
  },
  unlockMasterVault: async (password, preferredFingerprint, passphrase = '') => {
    const metas = await listVaultMetadata();
    if (metas.length === 0) {
      throw new Error('Local encrypted vault not found on this device. Import your wallet first.');
    }
    const target =
      (preferredFingerprint
        ? metas.find((m) => m.fingerprint.toLowerCase() === preferredFingerprint.toLowerCase())
        : undefined) ?? metas[0]!;
    await get().unlockWithPassword(target.walletId, password, passphrase);
    return target;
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
      unlockedFingerprint: null,
      masterPassword: null,
      seed: null
    });
  }
}));
