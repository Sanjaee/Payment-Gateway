import { decodeSolanaAddress, SYSTEM_PROGRAM_ID } from './address';
import type { SolanaNetwork } from './networks';

function encodeCompactU16(val: number): Uint8Array {
  const out: number[] = [];
  let rem = val >>> 0;
  for (;;) {
    let elem = rem & 0x7f;
    rem >>>= 7;
    if (rem === 0) {
      out.push(elem);
      break;
    }
    elem |= 0x80;
    out.push(elem);
  }
  return new Uint8Array(out);
}

function concatBytes(chunks: Uint8Array[]): Uint8Array {
  const total = chunks.reduce((sum, c) => sum + c.length, 0);
  const out = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    out.set(c, offset);
    offset += c.length;
  }
  return out;
}

export interface SOLTransferDraft {
  network: SolanaNetwork;
  fromAddress: string;
  toAddress: string;
  lamports: bigint;
  recentBlockhash: string;
  estimatedFeeLamports: bigint;
}

/**
 * Serializes a legacy Solana message for a native SystemProgram.transfer instruction.
 */
export function buildSOLTransferMessage(draft: SOLTransferDraft): Uint8Array {
  if (draft.lamports <= BigInt(0)) {
    throw new Error('Transfer lamports must be positive');
  }
  const fromBytes = decodeSolanaAddress(draft.fromAddress);
  const toBytes = decodeSolanaAddress(draft.toAddress);
  const sysBytes = decodeSolanaAddress(SYSTEM_PROGRAM_ID);
  const blockhashBytes = decodeSolanaAddress(draft.recentBlockhash);

  // Header: numRequiredSignatures=1, numReadonlySignedAccounts=0, numReadonlyUnsignedAccounts=1
  const header = new Uint8Array([1, 0, 1]);
  const accountKeys = concatBytes([encodeCompactU16(3), fromBytes, toBytes, sysBytes]);

  // SystemProgram Transfer instruction: u32 LE index = 2, u64 LE lamports
  const ixData = new Uint8Array(12);
  const dv = new DataView(ixData.buffer);
  dv.setUint32(0, 2, true);
  dv.setBigUint64(4, draft.lamports, true);

  const instruction = concatBytes([
    new Uint8Array([2]), // programIdIndex = SystemProgram
    encodeCompactU16(2),
    new Uint8Array([0, 1]), // account indices: from (0), to (1)
    encodeCompactU16(ixData.length),
    ixData
  ]);

  return concatBytes([header, accountKeys, blockhashBytes, encodeCompactU16(1), instruction]);
}

export function serializeSignedLegacyTransaction(message: Uint8Array, signature: Uint8Array): Uint8Array {
  if (signature.length !== 64) {
    throw new Error('Ed25519 signature must be 64 bytes');
  }
  return concatBytes([encodeCompactU16(1), signature, message]);
}
