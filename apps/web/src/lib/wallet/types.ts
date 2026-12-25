export type ChainCode = 'bitcoin' | 'solana' | 'hyperevm';
export type AssetCode = 'BTC' | 'SOL' | 'USDC' | 'USDT' | 'HYPE';
export type ChainNetwork = 'mainnet' | 'mainnet-beta' | 'signet' | 'regtest' | 'devnet' | 'testnet';

export interface UnifiedWalletEntry {
  chain: ChainCode;
  network: ChainNetwork;
  label: string;
  address: string;
  derivationPath: string;
  assetBalances: {
    asset: AssetCode;
    display: string;
    units: string;
    decimals: number;
  }[];
}
