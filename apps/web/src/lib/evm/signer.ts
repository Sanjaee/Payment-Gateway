import { secp256k1 } from '@noble/curves/secp256k1.js';
import { keccak_256 } from '@noble/hashes/sha3.js';
import { bytesToHex } from '@noble/hashes/utils.js';
import { zeroBytes } from '../bitcoin/derivation';
import { decodeEVMAddressBytes } from './address';
import { deriveEVMKeypairFromSeed, EVM_DERIVATION_PATH } from './derivation';
import { bigIntToMinBytes, rlpEncode, type RLPInput } from './rlp';

export interface EVMTransferDraft {
  chainId: number;
  fromAddress: string;
  toAddress: string;
  nonce: bigint;
  maxPriorityFeePerGasWei: bigint;
  maxFeePerGasWei: bigint;
  gasLimit: bigint;
  valueWei: bigint;
}

export interface SignedEVMTxResult {
  rawTxHex: string;
  txHash: string;
  fromAddress: string;
  toAddress: string;
  chainId: number;
  valueWei: bigint;
  gasLimit: bigint;
  maxFeePerGasWei: bigint;
}

function buildUnsignedPayload(draft: EVMTransferDraft): { fields: RLPInput[]; payload: Uint8Array } {
  const fields: RLPInput[] = [
    bigIntToMinBytes(BigInt(draft.chainId)),
    bigIntToMinBytes(draft.nonce),
    bigIntToMinBytes(draft.maxPriorityFeePerGasWei),
    bigIntToMinBytes(draft.maxFeePerGasWei),
    bigIntToMinBytes(draft.gasLimit),
    decodeEVMAddressBytes(draft.toAddress),
    bigIntToMinBytes(draft.valueWei),
    new Uint8Array(0), // empty calldata
    [] // empty accessList
  ];
  const rlpBody = rlpEncode(fields);
  const payload = new Uint8Array(1 + rlpBody.length);
  payload[0] = 0x02; // EIP-1559 Type-2
  payload.set(rlpBody, 1);
  return { fields, payload };
}

/**
 * Signs an EIP-1559 (Type-2) native HYPE withdrawal strictly inside the browser vault
 * after validating chainId, destination address, valueWei, gas bounds, and derived sender.
 */
export function signEVMTransferLocally(
  masterSeed: Uint8Array,
  draft: EVMTransferDraft,
  expected: {
    chainId: number;
    toAddress: string;
    valueWei: bigint;
  },
  derivationPath = EVM_DERIVATION_PATH
): SignedEVMTxResult {
  if (draft.chainId !== expected.chainId) {
    throw new Error('HyperEVM chain ID mismatch before signing');
  }
  if (draft.toAddress.trim().toLowerCase() !== expected.toAddress.trim().toLowerCase()) {
    throw new Error('Destination address mismatch before signing');
  }
  if (draft.valueWei !== expected.valueWei || draft.valueWei <= BigInt(0)) {
    throw new Error('Transfer value mismatch before signing');
  }
  if (draft.gasLimit < BigInt(21_000) || draft.gasLimit > BigInt(100_000)) {
    throw new Error('Unexpected gas limit before signing');
  }

  const kp = deriveEVMKeypairFromSeed(masterSeed, derivationPath);
  try {
    if (kp.address.toLowerCase() !== draft.fromAddress.trim().toLowerCase()) {
      throw new Error('Derived EVM wallet does not match sender address');
    }
    const { fields, payload } = buildUnsignedPayload(draft);
    const sighash = keccak_256(payload);
    // @noble/curves/secp256k1.js v2 returns 65 bytes: [recId (0|1), r(32), s(32)]
    const sig = secp256k1.sign(sighash, kp.privateKey, {
      prehash: false,
      format: 'recovered',
      lowS: true
    });
    const yParity = sig[0] ?? 0;
    const rBytes = bigIntToMinBytes(BigInt(`0x${bytesToHex(sig.slice(1, 33))}`));
    const sBytes = bigIntToMinBytes(BigInt(`0x${bytesToHex(sig.slice(33, 65))}`));

    const signedFields: RLPInput[] = [...fields, bigIntToMinBytes(BigInt(yParity)), rBytes, sBytes];
    const signedBody = rlpEncode(signedFields);
    const rawTx = new Uint8Array(1 + signedBody.length);
    rawTx[0] = 0x02;
    rawTx.set(signedBody, 1);

    return {
      rawTxHex: `0x${bytesToHex(rawTx)}`,
      txHash: `0x${bytesToHex(keccak_256(rawTx))}`,
      fromAddress: kp.address,
      toAddress: draft.toAddress.trim(),
      chainId: draft.chainId,
      valueWei: draft.valueWei,
      gasLimit: draft.gasLimit,
      maxFeePerGasWei: draft.maxFeePerGasWei
    };
  } finally {
    zeroBytes(kp.privateKey);
  }
}
