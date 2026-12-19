import { ed25519 } from '@noble/curves/ed25519.js';
import { base58, base64 } from '@scure/base';
import { zeroBytes } from '../bitcoin/derivation';
import { deriveSolanaKeypairFromSeed } from './derivation';
import type { SolanaNetwork } from './networks';
import { buildSOLTransferMessage, serializeSignedLegacyTransaction, type SOLTransferDraft } from './transaction';

export interface SignedSolanaTxResult {
  signature: string;
  txBase64: string;
  network: SolanaNetwork;
  fromAddress: string;
  toAddress: string;
  lamports: bigint;
  estimatedFeeLamports: bigint;
}

/**
 * Signs a Solana native SOL transfer strictly inside the local client vault after verifying
 * destination, exact integer lamports, and network against explicit user authorization.
 */
export function signSOLTransferLocally(
  masterSeed: Uint8Array,
  draft: SOLTransferDraft,
  expected: { toAddress: string; lamports: bigint; network: SolanaNetwork },
  derivationPath = "m/44'/501'/0'/0'"
): SignedSolanaTxResult {
  if (draft.network !== expected.network) {
    throw new Error('Solana network mismatch before signing');
  }
  if (draft.toAddress.trim() !== expected.toAddress.trim()) {
    throw new Error('Destination address mismatch before signing');
  }
  if (draft.lamports !== expected.lamports || draft.lamports <= BigInt(0)) {
    throw new Error('Transfer amount mismatch before signing');
  }

  const kp = deriveSolanaKeypairFromSeed(masterSeed, derivationPath);
  try {
    if (kp.publicAddress !== draft.fromAddress.trim()) {
      throw new Error('Derived Solana wallet does not match sender address');
    }
    const message = buildSOLTransferMessage(draft);
    const sig = ed25519.sign(message, kp.secretKeySeed);
    const rawTx = serializeSignedLegacyTransaction(message, sig);
    return {
      signature: base58.encode(sig),
      txBase64: base64.encode(rawTx),
      network: draft.network,
      fromAddress: kp.publicAddress,
      toAddress: draft.toAddress,
      lamports: draft.lamports,
      estimatedFeeLamports: draft.estimatedFeeLamports
    };
  } finally {
    zeroBytes(kp.secretKeySeed);
  }
}

export function verifySolanaSignature(message: Uint8Array, signatureBase58: string, publicAddress: string): boolean {
  try {
    const sig = base58.decode(signatureBase58);
    const pub = base58.decode(publicAddress);
    return ed25519.verify(sig, message, pub);
  } catch {
    return false;
  }
}
