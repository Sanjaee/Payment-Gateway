import { mnemonicToMasterSeed } from '../bitcoin/mnemonic';
import { zeroBytes } from '../bitcoin/derivation';
import { isValidSolanaAddress } from '../solana/address';
import { deriveSolanaPublicAddressFromSeed } from '../solana/derivation';
import type { ChainCode } from './types';

export function validateAddressForChain(chain: ChainCode, address: string): boolean {
  const trimmed = address.trim();
  if (!trimmed) return false;
  if (chain === 'solana') {
    return isValidSolanaAddress(trimmed);
  }
  // Bitcoin Bech32 / legacy prefix sanity check (authoritative check runs in backend/address).
  return /^(bc1|tb1|bcrt1|1|3|m|n|2)[a-zA-Z0-9]{20,90}$/.test(trimmed);
}

export async function deriveSolanaPublicIdentityFromMnemonic(
  mnemonic: string,
  passphrase = '',
  derivationPath = "m/44'/501'/0'/0'"
): Promise<{ publicAddress: string; derivationPath: string }> {
  const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
  try {
    return deriveSolanaPublicAddressFromSeed(seed, derivationPath);
  } finally {
    zeroBytes(seed);
  }
}
