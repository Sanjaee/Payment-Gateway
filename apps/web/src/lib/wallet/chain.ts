import type { AssetCode, ChainCode } from './types';

export const SUPPORTED_CHAINS: {
  code: ChainCode;
  name: string;
  assets: AssetCode[];
  accentClass: string;
}[] = [
  {
    code: 'bitcoin',
    name: 'Bitcoin',
    assets: ['BTC'],
    accentClass: 'text-[#F7931A]'
  },
  {
    code: 'solana',
    name: 'Solana',
    assets: ['SOL', 'USDC', 'USDT'],
    accentClass: 'text-violet-400'
  },
  {
    code: 'hyperevm',
    name: 'HyperEVM',
    assets: ['HYPE'],
    accentClass: 'text-[#97FCE4]'
  }
];

export function assetsForChain(chain: ChainCode): AssetCode[] {
  return SUPPORTED_CHAINS.find((c) => c.code === chain)?.assets ?? ['BTC'];
}
