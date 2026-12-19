import { zeroBytes } from '../bitcoin/derivation';
import { unlockVault } from '../bitcoin/vault';
import { mnemonicToMasterSeed } from '../bitcoin/mnemonic';
import { deriveSolanaPublicAddressFromSeed } from './derivation';
import { signSOLTransferLocally, type SignedSolanaTxResult } from './signer';
import type { SolanaNetwork } from './networks';
import type { SOLTransferDraft } from './transaction';

/**
 * Reuses the existing PBKDF2-SHA256 + AES-256-GCM encrypted IndexedDB vault so one
 * BIP39 recovery phrase safely manages both Bitcoin (BIP84/86) and Solana (SLIP-0010 Ed25519)
 * strictly inside the browser without ever transmitting secrets to the server.
 */
export async function deriveSolanaWatchOnlyFromVault(
  walletId: string,
  password: string,
  passphrase = '',
  derivationPath = "m/44'/501'/0'/0'"
): Promise<{ publicAddress: string; derivationPath: string }> {
  const mnemonic = await unlockVault(walletId, password);
  const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
  try {
    return deriveSolanaPublicAddressFromSeed(seed, derivationPath);
  } finally {
    zeroBytes(seed);
  }
}

export async function signSOLTransferWithVault(
  walletId: string,
  password: string,
  draft: SOLTransferDraft,
  expected: { toAddress: string; lamports: bigint; network: SolanaNetwork },
  passphrase = '',
  derivationPath = "m/44'/501'/0'/0'"
): Promise<SignedSolanaTxResult> {
  const mnemonic = await unlockVault(walletId, password);
  const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
  try {
    return signSOLTransferLocally(seed, draft, expected, derivationPath);
  } finally {
    zeroBytes(seed);
  }
}
