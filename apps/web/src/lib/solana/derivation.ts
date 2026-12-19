import { ed25519 } from '@noble/curves/ed25519.js';
import { hmac } from '@noble/hashes/hmac';
import { sha512 } from '@noble/hashes/sha512';
import { utf8 } from '@scure/base';
import { zeroBytes } from '../bitcoin/derivation';
import { encodeSolanaAddress } from './address';

export const SOLANA_DERIVATION_PRESETS = [
  {
    id: 'phantom',
    label: "Phantom / Solflare (m/44'/501'/0'/0')",
    path: "m/44'/501'/0'/0'"
  },
  {
    id: 'solana-cli',
    label: "Solana CLI / Legacy (m/44'/501'/0')",
    path: "m/44'/501'/0'"
  },
  {
    id: 'bip44-account-1',
    label: "Account #1 (m/44'/501'/1'/0')",
    path: "m/44'/501'/1'/0'"
  }
] as const;

const ED25519_MASTER_KEY = Uint8Array.from(utf8.decode('ed25519 seed'));
const HARDENED_OFFSET = 0x80000000;

export interface DerivedSolanaKeypair {
  derivationPath: string;
  publicKeyBytes: Uint8Array;
  publicAddress: string;
  secretKeySeed: Uint8Array; // 32-byte Ed25519 private scalar seed (keep strictly in memory)
}

function parseHardenedPath(path: string): number[] {
  const trimmed = path.trim();
  if (!trimmed.startsWith('m/')) {
    throw new Error(`Invalid derivation path "${path}": must start with m/`);
  }
  const parts = trimmed.slice(2).split('/').filter(Boolean);
  if (parts.length === 0) {
    throw new Error(`Invalid derivation path "${path}"`);
  }
  return parts.map((seg) => {
    if (!seg.endsWith("'")) {
      throw new Error(`SLIP-0010 Ed25519 requires hardened path segments (missing ' on "${seg}")`);
    }
    const idx = Number.parseInt(seg.slice(0, -1), 10);
    if (!Number.isInteger(idx) || idx < 0 || idx >= HARDENED_OFFSET) {
      throw new Error(`Invalid hardened index in "${path}"`);
    }
    return idx + HARDENED_OFFSET;
  });
}

function ckdPrivHardened(key: Uint8Array, chainCode: Uint8Array, index: number): { key: Uint8Array; chainCode: Uint8Array } {
  const data = new Uint8Array(1 + 32 + 4);
  data[0] = 0x00;
  data.set(key, 1);
  new DataView(data.buffer).setUint32(33, index >>> 0, false);
  const digest = hmac(sha512, chainCode, data);
  const nextKey = digest.slice(0, 32);
  const nextChainCode = digest.slice(32, 64);
  zeroBytes(data);
  zeroBytes(digest);
  return { key: nextKey, chainCode: nextChainCode };
}

/**
 * Derives a Solana Ed25519 keypair from a BIP39 master seed using standard SLIP-0010.
 * Zeroes intermediate key material before returning.
 */
export function deriveSolanaKeypairFromSeed(
  masterSeed: Uint8Array,
  derivationPath = "m/44'/501'/0'/0'"
): DerivedSolanaKeypair {
  if (masterSeed.length < 16 || masterSeed.length > 64) {
    throw new Error('Invalid BIP39 master seed length');
  }
  const segments = parseHardenedPath(derivationPath);
  const master = hmac(sha512, ED25519_MASTER_KEY, masterSeed);
  let key: Uint8Array = master.slice(0, 32);
  let chainCode: Uint8Array = master.slice(32, 64);
  zeroBytes(master);

  for (const seg of segments) {
    const child = ckdPrivHardened(key, chainCode, seg);
    zeroBytes(key);
    zeroBytes(chainCode);
    key = child.key;
    chainCode = child.chainCode;
  }
  zeroBytes(chainCode);

  const pubKey = ed25519.getPublicKey(key);
  return {
    derivationPath,
    publicKeyBytes: pubKey,
    publicAddress: encodeSolanaAddress(pubKey),
    secretKeySeed: key
  };
}

export function deriveSolanaPublicAddressFromSeed(
  masterSeed: Uint8Array,
  derivationPath = "m/44'/501'/0'/0'"
): { publicAddress: string; derivationPath: string } {
  const kp = deriveSolanaKeypairFromSeed(masterSeed, derivationPath);
  zeroBytes(kp.secretKeySeed);
  return {
    publicAddress: kp.publicAddress,
    derivationPath: kp.derivationPath
  };
}
