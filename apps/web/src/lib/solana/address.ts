import { ed25519 } from '@noble/curves/ed25519.js';
import { sha256 } from '@noble/hashes/sha2.js';
import { base58 } from '@scure/base';

export const SOLANA_PUBKEY_BYTES = 32;
export const SOLANA_SIGNATURE_BYTES = 64;
export const SYSTEM_PROGRAM_ID = '11111111111111111111111111111111';
export const TOKEN_PROGRAM_ID = 'TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA';
export const ASSOCIATED_TOKEN_PROGRAM_ID = 'ATokenGPvbdGVxr1b2hvZbsiqW5xWH25efTNsLJA8knL';

const PDA_MARKER = new TextEncoder().encode('ProgramDerivedAddress');

export function decodeSolanaAddress(address: string): Uint8Array {
  const trimmed = address.trim();
  if (trimmed.length < 32 || trimmed.length > 44) {
    throw new Error('Invalid Solana address length');
  }
  const bytes = base58.decode(trimmed);
  if (bytes.length !== SOLANA_PUBKEY_BYTES) {
    throw new Error('Solana address must decode to exactly 32 bytes');
  }
  return bytes;
}

export function encodeSolanaAddress(pubkeyBytes: Uint8Array): string {
  if (pubkeyBytes.length !== SOLANA_PUBKEY_BYTES) {
    throw new Error('Solana public key must be 32 bytes');
  }
  return base58.encode(pubkeyBytes);
}

export function isValidSolanaAddress(address: string): boolean {
  try {
    decodeSolanaAddress(address);
    return true;
  } catch {
    return false;
  }
}

export function isOnEd25519Curve(bytes: Uint8Array): boolean {
  if (bytes.length !== 32) return false;
  try {
    ed25519.Point.fromBytes(bytes);
    return true;
  } catch {
    return false;
  }
}

export function findProgramAddress(seeds: Uint8Array[], programId: string): [string, number] {
  const programBytes = decodeSolanaAddress(programId);
  for (let bump = 255; bump >= 0; bump--) {
    const parts = [...seeds, new Uint8Array([bump]), programBytes, PDA_MARKER];
    const total = parts.reduce((sum, p) => sum + p.length, 0);
    const buf = new Uint8Array(total);
    let off = 0;
    for (const p of parts) {
      buf.set(p, off);
      off += p.length;
    }
    const digest = sha256(buf);
    if (!isOnEd25519Curve(digest)) {
      return [base58.encode(digest), bump];
    }
  }
  throw new Error('Unable to find off-curve Solana PDA');
}

export function deriveAssociatedTokenAddress(
  ownerAddress: string,
  mintAddress: string,
  tokenProgramId = TOKEN_PROGRAM_ID
): string {
  const ownerBytes = decodeSolanaAddress(ownerAddress);
  const tokenProgBytes = decodeSolanaAddress(tokenProgramId);
  const mintBytes = decodeSolanaAddress(mintAddress);
  const [ata] = findProgramAddress([ownerBytes, tokenProgBytes, mintBytes], ASSOCIATED_TOKEN_PROGRAM_ID);
  return ata;
}

export function shortenSolanaAddress(address: string, chars = 4): string {
  const trimmed = address.trim();
  if (trimmed.length <= chars * 2 + 3) return trimmed;
  return `${trimmed.slice(0, chars)}…${trimmed.slice(-chars)}`;
}
