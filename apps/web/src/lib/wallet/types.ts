export type ChainCode = 'bitcoin' | 'solana';
export type AssetCode = 'BTC' | 'SOL' | 'USDC';
export type ChainNetwork = 'mainnet' | 'mainnet-beta' | 'signet' | 'regtest' | 'devnet';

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
