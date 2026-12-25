import { apiRequest } from '../api/client';
import { mnemonicToMasterSeed } from '../bitcoin/mnemonic';
import { zeroBytes } from '../bitcoin/derivation';
import { isValidSolanaAddress } from '../solana/address';
import { deriveSolanaPublicAddressFromSeed } from '../solana/derivation';
import { isValidEVMAddress } from '../evm/address';
import { deriveEVMAddressFromSeed, EVM_DERIVATION_PATH } from '../evm/derivation';
import type { ChainCode } from './types';

export function validateAddressForChain(chain: ChainCode, address: string): boolean {
  const trimmed = address.trim();
  if (!trimmed) return false;
  if (chain === 'solana') {
    return isValidSolanaAddress(trimmed);
  }
  if (chain === 'hyperevm') {
    return isValidEVMAddress(trimmed);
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

export function solanaNetworkForBitcoinNetwork(btcNetwork: string): 'mainnet-beta' | 'devnet' {
  return btcNetwork === 'mainnet' ? 'mainnet-beta' : 'devnet';
}

/**
 * Derives a Phantom-compatible Solana public address (SLIP-0010 Ed25519 m/44'/501'/0'/0')
 * from the same BIP39 seed and registers ONLY the watch-only public address on the backend.
 * Private keys never leave the browser. Non-throwing best-effort helper during BTC onboarding.
 */
export async function autoRegisterSolanaFromSeed(
  seed: Uint8Array,
  label: string,
  btcNetwork: string,
  opts?: { walletId?: string; masterFingerprint?: string; derivationPath?: string } | string
): Promise<boolean> {
  try {
    const derivationPath =
      typeof opts === 'string'
        ? opts
        : (opts?.derivationPath ?? "m/44'/501'/0'/0'");
    const walletId = typeof opts === 'object' ? opts?.walletId : undefined;
    const masterFingerprint = typeof opts === 'object' ? opts?.masterFingerprint : undefined;
    const derived = deriveSolanaPublicAddressFromSeed(seed, derivationPath);
    const network = solanaNetworkForBitcoinNetwork(btcNetwork);
    await apiRequest('/api/v1/solana/wallets/register', {
      method: 'POST',
      body: JSON.stringify({
        label: label.trim() ? `${label.trim()} (Solana)` : 'Solana Wallet',
        public_address: derived.publicAddress,
        derivation_path: derived.derivationPath,
        network,
        ...(walletId ? { wallet_id: walletId } : {}),
        ...(masterFingerprint ? { master_fingerprint: masterFingerprint } : {})
      })
    });
    return true;
  } catch {
    return false;
  }
}

export function hyperevmNetworkForBitcoinNetwork(btcNetwork: string): 'mainnet' | 'testnet' {
  return btcNetwork === 'mainnet' ? 'mainnet' : 'testnet';
}

export async function deriveHyperEVMPublicIdentityFromMnemonic(
  mnemonic: string,
  passphrase = '',
  derivationPath = EVM_DERIVATION_PATH
): Promise<{ publicAddress: string; derivationPath: string }> {
  const seed = await mnemonicToMasterSeed(mnemonic, passphrase);
  try {
    const derived = deriveEVMAddressFromSeed(seed, derivationPath);
    return { publicAddress: derived.address, derivationPath: derived.derivationPath };
  } finally {
    zeroBytes(seed);
  }
}

/**
 * Derives a standard BIP44 HyperEVM public address (m/44'/60'/0'/0/0)
 * from the same BIP39 seed and registers ONLY the watch-only public address on the backend.
 * Private keys never leave the browser. Non-throwing best-effort helper during BTC onboarding.
 */
export async function autoRegisterHyperEVMFromSeed(
  seed: Uint8Array,
  label: string,
  btcNetwork: string,
  opts?: { walletId?: string; masterFingerprint?: string; derivationPath?: string } | string
): Promise<boolean> {
  try {
    const derivationPath =
      typeof opts === 'string'
        ? opts
        : (opts?.derivationPath ?? EVM_DERIVATION_PATH);
    const walletId = typeof opts === 'object' ? opts?.walletId : undefined;
    const masterFingerprint = typeof opts === 'object' ? opts?.masterFingerprint : undefined;
    const derived = deriveEVMAddressFromSeed(seed, derivationPath);
    const network = hyperevmNetworkForBitcoinNetwork(btcNetwork);
    await apiRequest('/api/v1/hyperevm/wallets/register', {
      method: 'POST',
      body: JSON.stringify({
        label: label.trim() ? `${label.trim()} (HyperEVM)` : 'HyperEVM Wallet',
        public_address: derived.address,
        derivation_path: derived.derivationPath,
        network,
        ...(walletId ? { wallet_id: walletId } : {}),
        ...(masterFingerprint ? { master_fingerprint: masterFingerprint } : {})
      })
    });
    return true;
  } catch {
    return false;
  }
}
