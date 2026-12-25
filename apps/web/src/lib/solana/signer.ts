import { ed25519 } from '@noble/curves/ed25519.js';
import { base58, base64 } from '@scure/base';
import { zeroBytes } from '../bitcoin/derivation';
import { deriveSolanaKeypairFromSeed } from './derivation';
import type { SolanaNetwork } from './networks';
import {
  buildSOLTransferMessage,
  buildSPLTransferMessage,
  serializeSignedLegacyTransaction,
  type SOLTransferDraft,
  type SPLTransferDraft
} from './transaction';

export interface SignedSolanaTxResult {
  signature: string;
  txBase64: string;
  network: SolanaNetwork;
  fromAddress: string;
  toAddress: string;
  lamports: bigint;
  platformFeeLamports: bigint;
  estimatedFeeLamports: bigint;
}

export interface SignedSPLTxResult {
  signature: string;
  txBase64: string;
  network: SolanaNetwork;
  fromAddress: string;
  toAddress: string;
  mintAddress: string;
  decimals: number;
  amountUnits: bigint;
  platformFeeUnits: bigint;
  estimatedFeeLamports: bigint;
}

/**
 * Signs a Solana native SOL transfer strictly inside the local client vault after verifying
 * destination, exact integer lamports, optional platform fee (<=10% safety cap), and network.
 */
export function signSOLTransferLocally(
  masterSeed: Uint8Array,
  draft: SOLTransferDraft,
  expected: {
    toAddress: string;
    lamports: bigint;
    network: SolanaNetwork;
    platformFee?: { address: string; lamports: bigint } | null;
  },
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
  const draftFee = draft.platformFee && draft.platformFee.lamports > BigInt(0) ? draft.platformFee : null;
  const expFee = expected.platformFee && expected.platformFee.lamports > BigInt(0) ? expected.platformFee : null;
  if (Boolean(draftFee) !== Boolean(expFee)) {
    throw new Error('Platform fee presence mismatch before signing');
  }
  if (draftFee && expFee) {
    if (draftFee.address.trim() !== expFee.address.trim() || draftFee.lamports !== expFee.lamports) {
      throw new Error('Platform fee mismatch before signing');
    }
    if (draftFee.lamports * BigInt(10000) > draft.lamports * BigInt(1000)) {
      throw new Error('Security check failed: Solana platform fee exceeds 10% safety cap.');
    }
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
      platformFeeLamports: draftFee?.lamports ?? BigInt(0),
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

/**
 * Signs an SPL Token (USDC/USDT) TransferChecked transaction locally inside the browser vault
 * after verifying destination, token mint, decimals, exact integer base units, and network.
 */
export function signSPLTransferLocally(
  masterSeed: Uint8Array,
  draft: SPLTransferDraft,
  expected: {
    toAddress: string;
    mintAddress: string;
    decimals: number;
    amountUnits: bigint;
    network: SolanaNetwork;
    platformFee?: { treasuryAddress: string; amountUnits: bigint } | null;
  },
  derivationPath = "m/44'/501'/0'/0'"
): SignedSPLTxResult {
  if (draft.network !== expected.network) {
    throw new Error('Solana network mismatch before signing');
  }
  if (draft.toAddress.trim() !== expected.toAddress.trim()) {
    throw new Error('Destination address mismatch before signing');
  }
  if (draft.mintAddress.trim() !== expected.mintAddress.trim()) {
    throw new Error('SPL token mint mismatch before signing');
  }
  if (draft.decimals !== expected.decimals) {
    throw new Error('SPL token decimals mismatch before signing');
  }
  if (draft.amountUnits !== expected.amountUnits || draft.amountUnits <= BigInt(0)) {
    throw new Error('SPL transfer amount mismatch before signing');
  }
  const draftFee = draft.platformFee ?? null;
  const expFee = expected.platformFee ?? null;
  if (Boolean(draftFee && draftFee.amountUnits > BigInt(0)) !== Boolean(expFee && expFee.amountUnits > BigInt(0))) {
    throw new Error('SPL platform fee presence mismatch before signing');
  }
  if (draftFee && expFee && draftFee.amountUnits > BigInt(0)) {
    if (draftFee.treasuryAddress.trim() !== expFee.treasuryAddress.trim()) {
      throw new Error('SPL platform fee treasury address mismatch before signing');
    }
    if (draftFee.amountUnits !== expFee.amountUnits) {
      throw new Error('SPL platform fee amount mismatch before signing');
    }
    if (draftFee.amountUnits * BigInt(10000) > draft.amountUnits * BigInt(1000)) {
      throw new Error('SPL platform fee exceeds 10% safety cap');
    }
  }

  const kp = deriveSolanaKeypairFromSeed(masterSeed, derivationPath);
  try {
    if (kp.publicAddress !== draft.fromAddress.trim()) {
      throw new Error('Derived Solana wallet does not match sender address');
    }
    const message = buildSPLTransferMessage(draft);
    const sig = ed25519.sign(message, kp.secretKeySeed);
    const rawTx = serializeSignedLegacyTransaction(message, sig);
    return {
      signature: base58.encode(sig),
      txBase64: base64.encode(rawTx),
      network: draft.network,
      fromAddress: kp.publicAddress,
      toAddress: draft.toAddress.trim(),
      mintAddress: draft.mintAddress.trim(),
      decimals: draft.decimals,
      amountUnits: draft.amountUnits,
      platformFeeUnits: draftFee?.amountUnits ?? BigInt(0),
      estimatedFeeLamports: draft.estimatedFeeLamports
    };
  } finally {
    zeroBytes(kp.secretKeySeed);
  }
}
