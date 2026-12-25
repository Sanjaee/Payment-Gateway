export type HyperEVMNetwork = 'mainnet' | 'testnet';

export interface HyperEVMNetworkConfig {
  id: HyperEVMNetwork;
  label: string;
  chainId: number;
  isTestnet: boolean;
  explorerBaseUrl: string;
}

export const HYPEREVM_NETWORKS: Record<HyperEVMNetwork, HyperEVMNetworkConfig> = {
  mainnet: {
    id: 'mainnet',
    label: 'HyperEVM Mainnet',
    chainId: 999,
    isTestnet: false,
    explorerBaseUrl: 'https://purrsec.com'
  },
  testnet: {
    id: 'testnet',
    label: 'HyperEVM Testnet',
    chainId: 998,
    isTestnet: true,
    explorerBaseUrl: 'https://testnet.purrsec.com'
  }
};

export function getHyperEVMNetworkConfig(network?: string): HyperEVMNetworkConfig {
  if (network === 'mainnet' || network === 'main') {
    return HYPEREVM_NETWORKS.mainnet;
  }
  return HYPEREVM_NETWORKS.testnet;
}

export function hypeTxExplorerUrl(txHash: string, network?: string): string {
  const cfg = getHyperEVMNetworkConfig(network);
  return `${cfg.explorerBaseUrl}/tx/${txHash}`;
}
