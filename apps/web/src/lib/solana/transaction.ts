import {
  ASSOCIATED_TOKEN_PROGRAM_ID,
  decodeSolanaAddress,
  deriveAssociatedTokenAddress,
  SYSTEM_PROGRAM_ID,
  TOKEN_PROGRAM_ID
} from './address';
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
  platformFee?: {
    address: string;
    lamports: bigint;
  } | null;
}

/**
 * Serializes a legacy Solana message with 1 or 2 atomic SystemProgram.transfer instructions
 * (recipient + optional non-custodial platform fee output to the dedicated Solana treasury).
 */
export function buildSOLTransferMessage(draft: SOLTransferDraft): Uint8Array {
  if (draft.lamports <= BigInt(0)) {
    throw new Error('Transfer lamports must be positive');
  }
  const hasFee = Boolean(draft.platformFee && draft.platformFee.lamports > BigInt(0));
  const fromAddr = draft.fromAddress.trim();
  const toAddr = draft.toAddress.trim();
  const feeAddr = draft.platformFee?.address.trim() ?? '';

  const keyEntries: Array<{ addr: string; bytes: Uint8Array }> = [];
  const keyIndex = new Map<string, number>();
  const addKey = (addr: string): number => {
    const existing = keyIndex.get(addr);
    if (existing !== undefined) return existing;
    const idx = keyEntries.length;
    keyEntries.push({ addr, bytes: decodeSolanaAddress(addr) });
    keyIndex.set(addr, idx);
    return idx;
  };

  const fromIdx = addKey(fromAddr);
  const toIdx = addKey(toAddr);
  const feeIdx = hasFee ? addKey(feeAddr) : -1;
  const sysIdx = addKey(SYSTEM_PROGRAM_ID);
  const blockhashBytes = decodeSolanaAddress(draft.recentBlockhash);

  // Header: numRequiredSignatures=1, numReadonlySignedAccounts=0, numReadonlyUnsignedAccounts=1 (SystemProgram)
  const header = new Uint8Array([1, 0, 1]);
  const accountKeys = concatBytes([encodeCompactU16(keyEntries.length), ...keyEntries.map((k) => k.bytes)]);

  const makeTransferIx = (destIdx: number, amount: bigint): Uint8Array => {
    const ixData = new Uint8Array(12);
    const dv = new DataView(ixData.buffer);
    dv.setUint32(0, 2, true);
    dv.setBigUint64(4, amount, true);
    return concatBytes([
      new Uint8Array([sysIdx]),
      encodeCompactU16(2),
      new Uint8Array([fromIdx, destIdx]),
      encodeCompactU16(ixData.length),
      ixData
    ]);
  };

  const instructions: Uint8Array[] = [makeTransferIx(toIdx, draft.lamports)];
  if (hasFee && draft.platformFee) {
    instructions.push(makeTransferIx(feeIdx, draft.platformFee.lamports));
  }

  return concatBytes([header, accountKeys, blockhashBytes, encodeCompactU16(instructions.length), ...instructions]);
}

export function serializeSignedLegacyTransaction(message: Uint8Array, signature: Uint8Array): Uint8Array {
  if (signature.length !== 64) {
    throw new Error('Ed25519 signature must be 64 bytes');
  }
  return concatBytes([encodeCompactU16(1), signature, message]);
}

export interface SPLTransferDraft {
  network: SolanaNetwork;
  fromAddress: string;
  toAddress: string;
  mintAddress: string;
  decimals: number;
  amountUnits: bigint;
  recentBlockhash: string;
  estimatedFeeLamports: bigint;
  createDestATAIfMissing?: boolean;
  platformFee?: {
    treasuryAddress: string;
    amountUnits: bigint;
  } | null;
}

/**
 * Serializes a legacy Solana message for an SPL Token transfer using strict 4-bucket account
 * ordering: [writableSigned, readonlySigned, writableUnsigned, readonlyUnsigned].
 * Includes CreateAssociatedTokenAccountIdempotent (by default) + Token TransferChecked.
 */
export function buildSPLTransferMessage(draft: SPLTransferDraft): Uint8Array {
  if (draft.amountUnits <= BigInt(0)) {
    throw new Error('SPL transfer amount must be positive');
  }
  if (!Number.isInteger(draft.decimals) || draft.decimals < 0 || draft.decimals > 18) {
    throw new Error('SPL token decimals must be an integer between 0 and 18');
  }
  const fromAddr = draft.fromAddress.trim();
  const toAddr = draft.toAddress.trim();
  const mintAddr = draft.mintAddress.trim();
  const includeCreate = draft.createDestATAIfMissing !== false;
  const feeOwner = draft.platformFee?.treasuryAddress?.trim() ?? '';
  const feeUnits = draft.platformFee?.amountUnits ?? BigInt(0);
  const hasPlatformFee = feeUnits > BigInt(0) && feeOwner !== '' && feeOwner !== toAddr;

  const sourceATA = deriveAssociatedTokenAddress(fromAddr, mintAddr);
  const destATA = deriveAssociatedTokenAddress(toAddr, mintAddr);
  const treasuryATA = hasPlatformFee ? deriveAssociatedTokenAddress(feeOwner, mintAddr) : '';

  // Strict 4-bucket Solana legacy account key ordering with deduplication.
  const metaMap = new Map<string, { isSigner: boolean; isWritable: boolean }>();
  const touch = (addr: string, isSigner: boolean, isWritable: boolean) => {
    const prev = metaMap.get(addr);
    if (!prev) {
      metaMap.set(addr, { isSigner, isWritable });
      return;
    }
    prev.isSigner = prev.isSigner || isSigner;
    prev.isWritable = prev.isWritable || isWritable;
  };

  if (includeCreate) {
    touch(fromAddr, true, true); // payer
    touch(destATA, false, true);
    touch(toAddr, false, false);
    touch(mintAddr, false, false);
    touch(SYSTEM_PROGRAM_ID, false, false);
    touch(TOKEN_PROGRAM_ID, false, false);
    touch(ASSOCIATED_TOKEN_PROGRAM_ID, false, false);
  }
  touch(sourceATA, false, true);
  touch(mintAddr, false, false);
  touch(destATA, false, true);
  touch(fromAddr, true, false); // authority (already writable signer as fee payer)
  touch(TOKEN_PROGRAM_ID, false, false);

  if (hasPlatformFee) {
    if (includeCreate) {
      touch(treasuryATA, false, true);
      touch(feeOwner, false, false);
      touch(SYSTEM_PROGRAM_ID, false, false);
      touch(ASSOCIATED_TOKEN_PROGRAM_ID, false, false);
    } else {
      touch(treasuryATA, false, true);
    }
  }

  const writableSigned: string[] = [];
  const readonlySigned: string[] = [];
  const writableUnsigned: string[] = [];
  const readonlyUnsigned: string[] = [];

  for (const [addr, m] of metaMap.entries()) {
    if (m.isSigner && m.isWritable) writableSigned.push(addr);
    else if (m.isSigner) readonlySigned.push(addr);
    else if (m.isWritable) writableUnsigned.push(addr);
    else readonlyUnsigned.push(addr);
  }

  // Ensure fee payer (fromAddr) is always index 0.
  const orderedKeys = [...writableSigned, ...readonlySigned, ...writableUnsigned, ...readonlyUnsigned];
  const fromPos = orderedKeys.indexOf(fromAddr);
  if (fromPos > 0) {
    orderedKeys.splice(fromPos, 1);
    orderedKeys.unshift(fromAddr);
  }
  const keyIndex = new Map<string, number>();
  orderedKeys.forEach((addr, idx) => keyIndex.set(addr, idx));

  const header = new Uint8Array([
    writableSigned.length + readonlySigned.length,
    readonlySigned.length,
    readonlyUnsigned.length
  ]);
  const accountKeys = concatBytes([
    encodeCompactU16(orderedKeys.length),
    ...orderedKeys.map((addr) => decodeSolanaAddress(addr))
  ]);
  const blockhashBytes = decodeSolanaAddress(draft.recentBlockhash);

  const instructions: Uint8Array[] = [];
  if (includeCreate) {
    // Associated Token Program instruction 1 = CreateIdempotent
    const createIxData = new Uint8Array([1]);
    instructions.push(
      concatBytes([
        new Uint8Array([keyIndex.get(ASSOCIATED_TOKEN_PROGRAM_ID)!]),
        encodeCompactU16(6),
        new Uint8Array([
          keyIndex.get(fromAddr)!,
          keyIndex.get(destATA)!,
          keyIndex.get(toAddr)!,
          keyIndex.get(mintAddr)!,
          keyIndex.get(SYSTEM_PROGRAM_ID)!,
          keyIndex.get(TOKEN_PROGRAM_ID)!
        ]),
        encodeCompactU16(createIxData.length),
        createIxData
      ])
    );
  }

  // SPL Token Program instruction 12 = TransferChecked(u64 amount, u8 decimals)
  const transferIxData = new Uint8Array(10);
  transferIxData[0] = 12;
  const dv = new DataView(transferIxData.buffer);
  dv.setBigUint64(1, draft.amountUnits, true);
  transferIxData[9] = draft.decimals;
  instructions.push(
    concatBytes([
      new Uint8Array([keyIndex.get(TOKEN_PROGRAM_ID)!]),
      encodeCompactU16(4),
      new Uint8Array([
        keyIndex.get(sourceATA)!,
        keyIndex.get(mintAddr)!,
        keyIndex.get(destATA)!,
        keyIndex.get(fromAddr)!
      ]),
      encodeCompactU16(transferIxData.length),
      transferIxData
    ])
  );

  if (hasPlatformFee) {
    if (includeCreate) {
      const createTreasuryData = new Uint8Array([1]);
      instructions.push(
        concatBytes([
          new Uint8Array([keyIndex.get(ASSOCIATED_TOKEN_PROGRAM_ID)!]),
          encodeCompactU16(6),
          new Uint8Array([
            keyIndex.get(fromAddr)!,
            keyIndex.get(treasuryATA)!,
            keyIndex.get(feeOwner)!,
            keyIndex.get(mintAddr)!,
            keyIndex.get(SYSTEM_PROGRAM_ID)!,
            keyIndex.get(TOKEN_PROGRAM_ID)!
          ]),
          encodeCompactU16(createTreasuryData.length),
          createTreasuryData
        ])
      );
    }
    const feeIxData = new Uint8Array(10);
    feeIxData[0] = 12;
    const fdv = new DataView(feeIxData.buffer);
    fdv.setBigUint64(1, feeUnits, true);
    feeIxData[9] = draft.decimals;
    instructions.push(
      concatBytes([
        new Uint8Array([keyIndex.get(TOKEN_PROGRAM_ID)!]),
        encodeCompactU16(4),
        new Uint8Array([
          keyIndex.get(sourceATA)!,
          keyIndex.get(mintAddr)!,
          keyIndex.get(treasuryATA)!,
          keyIndex.get(fromAddr)!
        ]),
        encodeCompactU16(feeIxData.length),
        feeIxData
      ])
    );
  }

  return concatBytes([
    header,
    accountKeys,
    blockhashBytes,
    encodeCompactU16(instructions.length),
    ...instructions
  ]);
}
