import { keccak_256 } from '@noble/hashes/sha3.js';
import { bytesToHex, hexToBytes } from '@noble/hashes/utils.js';

export function isValidEVMAddress(address: string): boolean {
  return /^0x[0-9a-fA-F]{40}$/.test(address.trim());
}

export function normalizeEVMAddress(address: string): string {
  const s = address.trim();
  if (!isValidEVMAddress(s)) return '';
  return `0x${s.slice(2).toLowerCase()}`;
}

export function toChecksumAddress(address: string): string {
  const norm = normalizeEVMAddress(address);
  if (!norm) return '';
  const lower = norm.slice(2);
  const hashHex = bytesToHex(keccak_256(new TextEncoder().encode(lower)));
  let out = '0x';
  for (let i = 0; i < 40; i++) {
    const ch = lower.charAt(i);
    const nibble = hashHex.charAt(i);
    out += parseInt(nibble, 16) >= 8 ? ch.toUpperCase() : ch;
  }
  return out;
}

export function decodeEVMAddressBytes(address: string): Uint8Array {
  const norm = normalizeEVMAddress(address);
  if (!norm) {
    throw new Error('Invalid 0x EVM address');
  }
  return hexToBytes(norm.slice(2));
}

export function shortenEVMAddress(address: string, left = 6, right = 4): string {
  const s = address.trim();
  if (s.length <= left + right + 3) return s;
  return `${s.slice(0, left)}…${s.slice(-right)}`;
}
