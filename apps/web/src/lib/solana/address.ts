import { base58 } from '@scure/base';

export const SOLANA_PUBKEY_BYTES = 32;
export const SOLANA_SIGNATURE_BYTES = 64;
export const SYSTEM_PROGRAM_ID = '11111111111111111111111111111111';
export const TOKEN_PROGRAM_ID = 'TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA';
export const ASSOCIATED_TOKEN_PROGRAM_ID = 'ATokenGPvbdGVxr1b2hvZbsiqW5xWH25efTNsLJA8knL';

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

export function shortenSolanaAddress(address: string, chars = 4): string {
  const trimmed = address.trim();
  if (trimmed.length <= chars * 2 + 3) return trimmed;
  return `${trimmed.slice(0, chars)}…${trimmed.slice(-chars)}`;
}
