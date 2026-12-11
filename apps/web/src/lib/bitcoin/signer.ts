import { base64, hex } from '@scure/base';
import { Transaction } from '@scure/btc-signer';
import { deriveAddressFromPubkey } from './address';
import { derivePrivateLeafFromSeed, zeroBytes } from './derivation';
import {
  type AddressChain,
  type AddressPurpose,
  type BitcoinNetwork,
  getNetworkConfig
} from './networks';

export const MAX_PLATFORM_FEE_BPS = 1000n;

export interface SigningInputRef {
  purpose: AddressPurpose;
  chain: AddressChain;
  derivationIndex: number;
}

export interface SignPsbtParams {
  psbtBase64: string;
  seed: Uint8Array;
  network: BitcoinNetwork;
  inputRefs: SigningInputRef[];
  expectedRecipient: {
    address: string;
    amountSats: bigint;
  };
  expectedPlatformFee?: {
    address: string;
    amountSats: bigint;
  } | null;
  expectedChange?: {
    address: string;
    index: number;
    amountSats: bigint;
    purpose?: AddressPurpose;
  } | null;
  maxFeeSats?: bigint;
  accountIndex?: number;
}

export interface SignedTransactionResult {
  signedTxHex: string;
  txid: string;
  vsize: number;
  weight: number;
  feeSats: bigint;
}

export function signAndFinalizePsbt(params: SignPsbtParams): SignedTransactionResult {
  const accountIndex = params.accountIndex ?? 0;
  const signerNet = getNetworkConfig(params.network).signerNetwork;
  const psbtBytes = base64.decode(params.psbtBase64.trim());
  const tx = Transaction.fromPSBT(psbtBytes);

  if (tx.inputsLength === 0) {
    throw new Error('Cannot sign a transaction with zero inputs.');
  }
  if (tx.inputsLength !== params.inputRefs.length) {
    throw new Error('Input derivation metadata count does not match PSBT inputs.');
  }

  // 1. Verify recipient output matches user-reviewed destination & amount
  const out0Addr = tx.getOutputAddress(0, signerNet);
  const out0 = tx.getOutput(0);
  if (
    out0Addr !== params.expectedRecipient.address ||
    out0.amount !== params.expectedRecipient.amountSats
  ) {
    throw new Error('PSBT recipient output does not match reviewed transaction details.');
  }

  let expectedOutIdx = 1;

  // 2. Verify optional platform fee output matches prepared treasury output
  if (params.expectedPlatformFee && params.expectedPlatformFee.amountSats > 0n) {
    if (
      params.expectedPlatformFee.amountSats * 10000n >
      params.expectedRecipient.amountSats * MAX_PLATFORM_FEE_BPS
    ) {
      throw new Error('Refusing to sign: platform fee exceeds 10% protocol safety ceiling.');
    }
    if (tx.outputsLength <= expectedOutIdx) {
      throw new Error('Expected platform fee output missing from PSBT.');
    }
    const pfAddr = tx.getOutputAddress(expectedOutIdx, signerNet);
    const pfOut = tx.getOutput(expectedOutIdx);
    if (
      pfAddr !== params.expectedPlatformFee.address ||
      pfOut.amount !== params.expectedPlatformFee.amountSats
    ) {
      throw new Error('PSBT platform fee output does not match reviewed transaction details.');
    }
    expectedOutIdx++;
  }

  // 3. Verify optional change output belongs to THIS wallet's locally derived internal key
  if (params.expectedChange && params.expectedChange.amountSats > 0n) {
    if (tx.outputsLength <= expectedOutIdx) {
      throw new Error('Expected change output missing from PSBT.');
    }
    const changeAddr = tx.getOutputAddress(expectedOutIdx, signerNet);
    const outChange = tx.getOutput(expectedOutIdx);
    if (
      changeAddr !== params.expectedChange.address ||
      outChange.amount !== params.expectedChange.amountSats
    ) {
      throw new Error('PSBT change output mismatch.');
    }
    expectedOutIdx++;

    const changePurpose = params.expectedChange.purpose ?? 'bip84';
    const localChangeLeaf = derivePrivateLeafFromSeed(
      params.seed,
      params.network,
      changePurpose,
      'internal',
      params.expectedChange.index,
      accountIndex
    );
    try {
      const expectedLocalChange = deriveAddressFromPubkey(
        localChangeLeaf.publicKey,
        changePurpose,
        params.network,
        'internal',
        params.expectedChange.index,
        accountIndex
      );
      if (expectedLocalChange.address !== params.expectedChange.address) {
        throw new Error(
          'Refusing to sign: change address is not owned by local wallet seed.'
        );
      }
    } finally {
      zeroBytes(localChangeLeaf.privateKey);
    }
  }

  if (tx.outputsLength !== expectedOutIdx) {
    throw new Error('Unexpected extra output present in PSBT.');
  }

  // 3. Fee sanity guard
  const feeSats = tx.fee;
  if (feeSats <= 0n) {
    throw new Error('Transaction fee must be greater than zero.');
  }
  if (params.maxFeeSats !== undefined && feeSats > params.maxFeeSats) {
    throw new Error(
      `Transaction fee (${feeSats} sats) exceeds safety ceiling (${params.maxFeeSats} sats).`
    );
  }

  // 4. Sign each BIP84 (P2WPKH) or BIP86 (P2TR) input locally and immediately zero private keys
  for (let i = 0; i < tx.inputsLength; i++) {
    const ref = params.inputRefs[i];
    if (!ref) {
      throw new Error(`Missing input derivation metadata for input #${i}.`);
    }
    const leaf = derivePrivateLeafFromSeed(
      params.seed,
      params.network,
      ref.purpose,
      ref.chain,
      ref.derivationIndex,
      accountIndex
    );
    try {
      const inp = tx.getInput(i);
      if (inp.sighashType !== undefined && inp.sighashType !== 0x00 && inp.sighashType !== 0x01) {
        throw new Error(`Refusing to sign input #${i}: unsafe sighashType ${inp.sighashType}.`);
      }
      const witnessScriptHex = inp.witnessUtxo?.script ? hex.encode(inp.witnessUtxo.script) : '';
      const expectedInputAddr = deriveAddressFromPubkey(
        leaf.publicKey,
        ref.purpose,
        params.network,
        ref.chain,
        ref.derivationIndex,
        accountIndex
      );
      if (!witnessScriptHex || witnessScriptHex !== expectedInputAddr.scriptPubKeyHex) {
        throw new Error(
          `Refusing to sign input #${i}: witnessUtxo script is not owned by local wallet seed.`
        );
      }
      const signed = tx.signIdx(leaf.privateKey, i);
      if (!signed) {
        throw new Error(
          `Failed to sign input #${i} (${ref.purpose}/${ref.chain}/${ref.derivationIndex}).`
        );
      }
    } finally {
      zeroBytes(leaf.privateKey);
    }
  }

  tx.finalize();
  const rawBytes = tx.extract();
  const verifiedTx = Transaction.fromRaw(rawBytes);
  if (!verifiedTx.hasWitnesses) {
    throw new Error('Finalized transaction is missing SegWit/Taproot witness data.');
  }

  return {
    signedTxHex: hex.encode(rawBytes),
    txid: verifiedTx.id,
    vsize: verifiedTx.vsize,
    weight: verifiedTx.weight,
    feeSats
  };
}
