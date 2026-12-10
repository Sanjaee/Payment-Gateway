import { deriveAddressFromXpub } from './address';
import { deriveAccountFromSeed, zeroBytes } from './derivation';
import { mnemonicToMasterSeed } from './mnemonic';
import type { BitcoinNetwork } from './networks';

export interface PhantomCompatibilityReport {
  fingerprint: string;
  mainnetNativeSegwit: {
    path: string;
    address: string;
    xpub: string;
  };
  mainnetTaproot: {
    path: string;
    address: string;
    xpub: string;
  };
  activeNetworkNativeSegwit: {
    network: BitcoinNetwork;
    path: string;
    address: string;
    xpub: string;
  };
  activeNetworkTaproot: {
    network: BitcoinNetwork;
    path: string;
    address: string;
    xpub: string;
  };
}

/**
 * Derives Phantom-compatible Native SegWit (m/84'/0'/0'/0/0) and Taproot (m/86'/0'/0'/0/0)
 * accounts locally in the browser so users can verify restoration parity against Phantom.
 */
export async function buildPhantomCompatibilityReport(
  mnemonic: string,
  activeNetwork: BitcoinNetwork,
  passphrase = ''
): Promise<PhantomCompatibilityReport> {
  const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
  try {
    const main84 = deriveAccountFromSeed(seed, 'mainnet', 'bip84', 0);
    const main86 = deriveAccountFromSeed(seed, 'mainnet', 'bip86', 0);
    const mainAddr84 = deriveAddressFromXpub(main84.accountXpub, 'bip84', 'mainnet', 'external', 0);
    const mainAddr86 = deriveAddressFromXpub(main86.accountXpub, 'bip86', 'mainnet', 'external', 0);

    const active84 = deriveAccountFromSeed(seed, activeNetwork, 'bip84', 0);
    const active86 = deriveAccountFromSeed(seed, activeNetwork, 'bip86', 0);
    const activeAddr84 = deriveAddressFromXpub(
      active84.accountXpub,
      'bip84',
      activeNetwork,
      'external',
      0
    );
    const activeAddr86 = deriveAddressFromXpub(
      active86.accountXpub,
      'bip86',
      activeNetwork,
      'external',
      0
    );

    return {
      fingerprint: main84.fingerprint,
      mainnetNativeSegwit: {
        path: mainAddr84.path,
        address: mainAddr84.address,
        xpub: main84.accountXpub
      },
      mainnetTaproot: {
        path: mainAddr86.path,
        address: mainAddr86.address,
        xpub: main86.accountXpub
      },
      activeNetworkNativeSegwit: {
        network: activeNetwork,
        path: activeAddr84.path,
        address: activeAddr84.address,
        xpub: active84.accountXpub
      },
      activeNetworkTaproot: {
        network: activeNetwork,
        path: activeAddr86.path,
        address: activeAddr86.address,
        xpub: active86.accountXpub
      }
    };
  } finally {
    zeroBytes(seed);
  }
}
