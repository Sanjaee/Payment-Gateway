import { describe, expect, it } from 'vitest';
import { useVaultStore } from '@/lib/stores/vaultStore';

describe('useVaultStore masterPassword & seed lifecycle', () => {
  it('clears masterPassword, metadata, and zeroes seed bytes on lockVault()', () => {
    const seed = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]);
    useVaultStore.setState({
      isUnlocked: true,
      unlockedWalletId: 'wallet-test-1',
      unlockedFingerprint: 'f5af328a',
      masterPassword: 'super-secret-master-password',
      seed
    });

    expect(useVaultStore.getState().isUnlocked).toBe(true);
    expect(useVaultStore.getState().masterPassword).toBe('super-secret-master-password');

    useVaultStore.getState().lockVault();

    const state = useVaultStore.getState();
    expect(state.isUnlocked).toBe(false);
    expect(state.unlockedWalletId).toBeNull();
    expect(state.unlockedFingerprint).toBeNull();
    expect(state.masterPassword).toBeNull();
    expect(state.seed).toBeNull();
    expect(Array.from(seed)).toEqual([0, 0, 0, 0, 0, 0, 0, 0]);
  });
});
