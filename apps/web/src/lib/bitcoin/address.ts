import { hex } from '@scure/base';
import { Address, p2tr, p2wpkh } from '@scure/btc-signer';
import { derivePublicKeyFromXpub } from './derivation';
import {
  type AddressChain,
  type AddressPurpose,
  type BitcoinNetwork,
  NETWORK_CONFIGS,
  getAddressPath,
  getNetworkConfig
} from './networks';

export interface DerivedAddressInfo {
  network: BitcoinNetwork;
  purpose: AddressPurpose;
  chain: AddressChain;
  index: number;
  path: string;
  address: string;
  scriptPubKeyHex: string;
  publicKeyHex: string;
}

export interface AddressValidationResult {
  valid: boolean;
  address: string;
  detectedNetwork?: BitcoinNetwork;
  scriptType?: string;
  error?: string;
}

export function deriveAddressFromPubkey(
  publicKey: Uint8Array,
  purpose: AddressPurpose,
  network: BitcoinNetwork,
  chain: AddressChain,
  index: number,
  accountIndex = 0
): DerivedAddressInfo {
  const config = getNetworkConfig(network);
  const payment =
    purpose === 'bip86'
      ? p2tr(publicKey.slice(1), undefined, config.signerNetwork)
      : p2wpkh(publicKey, config.signerNetwork);

  if (!payment.address) {
    throw new Error(`Failed to encode ${purpose} address`);
  }

  return {
    network,
    purpose,
    chain,
    index,
    path: getAddressPath(purpose, network, chain, index, accountIndex),
    address: payment.address,
    scriptPubKeyHex: hex.encode(payment.script),
    publicKeyHex: hex.encode(publicKey)
  };
}

export function deriveAddressFromXpub(
  accountXpub: string,
  purpose: AddressPurpose,
  network: BitcoinNetwork,
  chain: AddressChain,
  index: number,
  accountIndex = 0
): DerivedAddressInfo {
  const pubkey = derivePublicKeyFromXpub(accountXpub, network, chain, index);
  return deriveAddressFromPubkey(pubkey, purpose, network, chain, index, accountIndex);
}

export function validateBitcoinAddress(
  rawAddress: string,
  expectedNetwork: BitcoinNetwork
): AddressValidationResult {
  const address = rawAddress.trim();
  if (!address) {
    return { valid: false, address, error: 'Destination Bitcoin address is required.' };
  }

  const expectedCfg = getNetworkConfig(expectedNetwork);
  try {
    const decoded = Address(expectedCfg.signerNetwork).decode(address);
    return {
      valid: true,
      address,
      detectedNetwork: expectedNetwork,
      scriptType: decoded.type
    };
  } catch {
    for (const net of Object.keys(NETWORK_CONFIGS) as BitcoinNetwork[]) {
      if (net === expectedNetwork) continue;
      try {
        const otherCfg = NETWORK_CONFIGS[net];
        const decodedOther = Address(otherCfg.signerNetwork).decode(address);
        return {
          valid: false,
          address,
          detectedNetwork: net,
          scriptType: decodedOther.type,
          error: `Cross-network address rejected: belongs to ${otherCfg.label}, not ${expectedCfg.label}.`
        };
      } catch {
        // continue
      }
    }

    return {
      valid: false,
      address,
      error: `Invalid Bitcoin address for ${expectedCfg.label} (expected ${expectedCfg.bech32Prefix}1... or standard address).`
    };
  }
}

export function formatSatsToBtc(sats: number | bigint): string {
  const big = typeof sats === 'bigint' ? sats : BigInt(Math.trunc(sats));
  const neg = big < 0n;
  const abs = neg ? -big : big;
  const whole = abs / 100_000_000n;
  const frac = (abs % 100_000_000n).toString().padStart(8, '0');
  return `${neg ? '-' : ''}${whole}.${frac}`;
}

export function parseBtcStringToSats(raw: string): bigint | null {
  const trimmed = raw.trim();
  if (!/^\d+(\.\d{1,8})?$/.test(trimmed)) {
    return null;
  }
  const [wholePart = '0', fracPart = ''] = trimmed.split('.');
  const paddedFrac = fracPart.padEnd(8, '0');
  const sats = BigInt(wholePart) * 100_000_000n + BigInt(paddedFrac);
  return sats > 0n ? sats : null;
}
