export type SolanaNetwork = 'mainnet-beta' | 'devnet';

export interface SolanaNetworkConfig {
  id: SolanaNetwork;
  label: string;
  isTestnet: boolean;
  usdcMint: string;
  usdcDecimals: number;
  usdtMint: string;
  usdtDecimals: number;
  explorerBaseUrl: string;
}

export const SOLANA_NETWORKS: Record<SolanaNetwork, SolanaNetworkConfig> = {
  'mainnet-beta': {
    id: 'mainnet-beta',
    label: 'Solana Mainnet',
    isTestnet: false,
    usdcMint: 'EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v',
    usdcDecimals: 6,
    usdtMint: 'Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB',
    usdtDecimals: 6,
    explorerBaseUrl: 'https://solscan.io'
  },
  devnet: {
    id: 'devnet',
    label: 'Solana Devnet',
    isTestnet: true,
    usdcMint: '4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU',
    usdcDecimals: 6,
    usdtMint: 'EJwZgeZrdC8TXTQbQBoL6bfuAnFUUy1PVCMB4DYPzVaS',
    usdtDecimals: 6,
    explorerBaseUrl: 'https://solscan.io'
  }
};

export function getSolanaNetworkConfig(net: string): SolanaNetworkConfig {
  if (net === 'mainnet-beta' || net === 'mainnet') {
    return SOLANA_NETWORKS['mainnet-beta'];
  }
  return SOLANA_NETWORKS.devnet;
}

export function solanaTxExplorerUrl(signature: string, network: SolanaNetwork): string {
  const cfg = SOLANA_NETWORKS[network];
  const suffix = cfg.isTestnet ? '?cluster=devnet' : '';
  return `${cfg.explorerBaseUrl}/tx/${signature}${suffix}`;
}
