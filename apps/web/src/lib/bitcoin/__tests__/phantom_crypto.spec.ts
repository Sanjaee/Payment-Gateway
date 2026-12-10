import { describe, expect, it } from 'vitest';
import {
  generateWalletMnemonic,
  mnemonicToMasterSeed,
  validateWalletMnemonic
} from '../mnemonic';
import { deriveAllPhantomAccountsFromSeed, zeroBytes } from '../derivation';
import { deriveAddressFromXpub, validateBitcoinAddress } from '../address';
import { buildPhantomCompatibilityReport } from '../phantom';

const ABANDON_12 =
  'abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about';

describe('BIP39, BIP84, BIP86 & Phantom Compatibility', () => {
  it('generates valid 12-word and 24-word mnemonics', () => {
    const m12 = generateWalletMnemonic(12);
    const m24 = generateWalletMnemonic(24);
    expect(validateWalletMnemonic(m12).valid).toBe(true);
    expect(validateWalletMnemonic(m12).wordCount).toBe(12);
    expect(validateWalletMnemonic(m24).valid).toBe(true);
    expect(validateWalletMnemonic(m24).wordCount).toBe(24);
  });

  it('derives exact Phantom-compatible BIP84 and BIP86 mainnet addresses', async () => {
    const report = await buildPhantomCompatibilityReport(ABANDON_12, 'regtest');
    expect(report.mainnetNativeSegwit.path).toBe("m/84'/0'/0'/0/0");
    expect(report.mainnetNativeSegwit.address).toBe(
      'bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu'
    );
    expect(report.mainnetTaproot.path).toBe("m/86'/0'/0'/0/0");
    expect(report.mainnetTaproot.address).toBe(
      'bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr'
    );
    expect(report.activeNetworkNativeSegwit.address.startsWith('bcrt1q')).toBe(true);
    expect(report.activeNetworkTaproot.address.startsWith('bcrt1p')).toBe(true);
  });

  it('derives public-only descriptors without exposing private xprvs and isolates networks', async () => {
    const seed = await mnemonicToMasterSeed(ABANDON_12);
    try {
      const accounts = deriveAllPhantomAccountsFromSeed(seed, 'regtest');
      expect(accounts).toHaveLength(2);
      for (const acct of accounts) {
        expect(acct.accountXpub.startsWith('tpub')).toBe(true);
        expect(acct.externalDescriptor).not.toContain('tprv');
        expect(acct.externalDescriptor).not.toContain('xprv');
      }
      const regAddr = deriveAddressFromXpub(
        accounts[0]!.accountXpub,
        'bip84',
        'regtest',
        'external',
        0
      );
      expect(validateBitcoinAddress(regAddr.address, 'regtest').valid).toBe(true);
      expect(validateBitcoinAddress(regAddr.address, 'mainnet').valid).toBe(false);
    } finally {
      zeroBytes(seed);
    }
  });
});
