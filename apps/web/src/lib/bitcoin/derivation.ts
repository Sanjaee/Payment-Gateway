import { HDKey } from '@scure/bip32';
import { sha256 } from '@noble/hashes/sha2.js';
import { hex } from '@scure/base';
import {
  type AddressChain,
  type AddressPurpose,
  type BitcoinNetwork,
  getAccountPath,
  getAddressPath,
  getNetworkConfig
} from './networks';

export interface AccountPublicMetadata {
  network: BitcoinNetwork;
  purpose: AddressPurpose;
  fingerprint: string;
  accountIndex: number;
  derivationPath: string;
  accountXpub: string;
  externalDescriptor: string;
  internalDescriptor: string;
}

export interface DerivedPrivateLeaf {
  privateKey: Uint8Array;
  publicKey: Uint8Array;
  fingerprintNumber: number;
  fingerprintHex: string;
  path: string;
}

export function formatFingerprintHex(fingerprintNumber: number): string {
  return (fingerprintNumber >>> 0).toString(16).padStart(8, '0');
}

export function zeroBytes(buffer: Uint8Array | null | undefined): void {
  if (buffer) {
    buffer.fill(0);
  }
}

export function deriveAccountFromSeed(
  seed: Uint8Array,
  network: BitcoinNetwork,
  purpose: AddressPurpose = 'bip84',
  accountIndex = 0
): AccountPublicMetadata {
  const config = getNetworkConfig(network);
  const root = HDKey.fromMasterSeed(seed, config.bip32Versions);
  const derivationPath = getAccountPath(purpose, network, accountIndex);
  const accountNode = root.derive(derivationPath);

  try {
    const fingerprint = formatFingerprintHex(root.fingerprint);
    const accountXpub = accountNode.publicExtendedKey;
    const purposeNum = purpose === 'bip86' ? 86 : 84;
    const fn = purpose === 'bip86' ? 'tr' : 'wpkh';
    const origin = `${fingerprint}/${purposeNum}'/${config.coinType}'/${accountIndex}'`;

    return {
      network,
      purpose,
      fingerprint,
      accountIndex,
      derivationPath,
      accountXpub,
      externalDescriptor: `${fn}([${origin}]${accountXpub}/0/*)`,
      internalDescriptor: `${fn}([${origin}]${accountXpub}/1/*)`
    };
  } finally {
    accountNode.wipePrivateData();
    root.wipePrivateData();
  }
}

export function deriveAllPhantomAccountsFromSeed(
  seed: Uint8Array,
  network: BitcoinNetwork,
  accountIndex = 0
): AccountPublicMetadata[] {
  return [
    deriveAccountFromSeed(seed, network, 'bip84', accountIndex),
    deriveAccountFromSeed(seed, network, 'bip86', accountIndex)
  ];
}

export function derivePublicKeyFromXpub(
  accountXpub: string,
  network: BitcoinNetwork,
  chain: AddressChain,
  index: number
): Uint8Array {
  if (!Number.isInteger(index) || index < 0) {
    throw new Error(`Invalid derivation index: ${index}`);
  }
  const config = getNetworkConfig(network);
  const accountNode = HDKey.fromExtendedKey(accountXpub, config.bip32Versions);
  const chainIndex = chain === 'external' ? 0 : 1;
  const child = accountNode.deriveChild(chainIndex).deriveChild(index);
  if (!child.publicKey) {
    throw new Error('Failed to derive compressed public key from account xpub.');
  }
  return child.publicKey;
}

export function derivePrivateLeafFromSeed(
  seed: Uint8Array,
  network: BitcoinNetwork,
  purpose: AddressPurpose,
  chain: AddressChain,
  index: number,
  accountIndex = 0
): DerivedPrivateLeaf {
  if (!Number.isInteger(index) || index < 0) {
    throw new Error(`Invalid derivation index: ${index}`);
  }
  const config = getNetworkConfig(network);
  const root = HDKey.fromMasterSeed(seed, config.bip32Versions);
  const path = getAddressPath(purpose, network, chain, index, accountIndex);
  const child = root.derive(path);

  try {
    if (!child.privateKey || !child.publicKey) {
      throw new Error(`Unable to derive private key at ${path}`);
    }
    return {
      privateKey: new Uint8Array(child.privateKey),
      publicKey: new Uint8Array(child.publicKey),
      fingerprintNumber: root.fingerprint >>> 0,
      fingerprintHex: formatFingerprintHex(root.fingerprint),
      path
    };
  } finally {
    child.wipePrivateData();
    root.wipePrivateData();
  }
}

export function signWalletAuthChallenge(
  seed: Uint8Array,
  network: BitcoinNetwork,
  message: string
): string {
  const config = getNetworkConfig(network);
  const root = HDKey.fromMasterSeed(seed, config.bip32Versions);
  const path = getAddressPath('bip84', network, 'external', 0, 0);
  const child = root.derive(path);
  try {
    const digest = sha256(new TextEncoder().encode(message));
    const sig = child.sign(digest);
    return hex.encode(sig);
  } finally {
    child.wipePrivateData();
    root.wipePrivateData();
  }
}
