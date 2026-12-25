import { secp256k1 } from '@noble/curves/secp256k1.js';
import { keccak_256 } from '@noble/hashes/sha3.js';
import { bytesToHex } from '@noble/hashes/utils.js';
import { HDKey } from '@scure/bip32';
import { zeroBytes } from '../bitcoin/derivation';
import { toChecksumAddress } from './address';

export const EVM_DERIVATION_PATH = "m/44'/60'/0'/0/0";

export interface DerivedEVMKeypair {
  address: string;
  privateKey: Uint8Array;
  derivationPath: string;
}

export function privateKeyToEVMAddress(privateKey: Uint8Array): string {
  const pubUncompressed = secp256k1.getPublicKey(privateKey, false); // 65 bytes
  const digest = keccak_256(pubUncompressed.slice(1));
  return toChecksumAddress(`0x${bytesToHex(digest.slice(12))}`);
}

export function deriveEVMKeypairFromSeed(
  masterSeed: Uint8Array,
  derivationPath = EVM_DERIVATION_PATH
): DerivedEVMKeypair {
  const root = HDKey.fromMasterSeed(masterSeed);
  const child = root.derive(derivationPath);
  if (!child.privateKey) {
    throw new Error('Failed to derive EVM private key');
  }
  const privCopy = new Uint8Array(child.privateKey);
  return {
    address: privateKeyToEVMAddress(privCopy),
    privateKey: privCopy,
    derivationPath
  };
}

export function deriveEVMAddressFromSeed(
  masterSeed: Uint8Array,
  derivationPath = EVM_DERIVATION_PATH
): { address: string; derivationPath: string } {
  const kp = deriveEVMKeypairFromSeed(masterSeed, derivationPath);
  try {
    return { address: kp.address, derivationPath: kp.derivationPath };
  } finally {
    zeroBytes(kp.privateKey);
  }
}
