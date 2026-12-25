import { describe, expect, it } from 'vitest';
import { mnemonicToMasterSeed } from '../../bitcoin/mnemonic';
import { isValidEVMAddress, toChecksumAddress } from '../address';
import { deriveEVMAddressFromSeed } from '../derivation';
import { signEVMTransferLocally } from '../signer';
import { decimalToWei, formatWeiToHype } from '../token';

const TEST_MNEMONIC =
  'abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about';

describe('HyperEVM non-custodial wallet (BIP44 m/44\'/60\'/0\'/0/0)', () => {
  it('derives the standard BIP39 Ethereum/HyperEVM address with EIP-55 checksum', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const { address } = deriveEVMAddressFromSeed(seed);
    expect(isValidEVMAddress(address)).toBe(true);
    expect(address).toBe('0x9858EfFD232B4033E47d90003D41EC34EcaEda94');
    expect(toChecksumAddress(address.toLowerCase())).toBe(address);
    expect(isValidEVMAddress('bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh')).toBe(false);
  });

  it('converts HYPE decimals to exact BigInt wei without floats', () => {
    expect(decimalToWei('1.5')).toBe(BigInt('1500000000000000000'));
    expect(formatWeiToHype(BigInt('1500000000000000000'), 9)).toBe('1.500000000');
    expect(() => decimalToWei('-1')).toThrow();
    expect(() => decimalToWei('0.0000000000000000001')).toThrow();
  });

  it('signs EIP-1559 native HYPE transactions locally and rejects tampering', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const sender = deriveEVMAddressFromSeed(seed);
    const dest = '0x7E5F4552091a69125d5DfCb7b8C2659029395Bdf';
    const val = decimalToWei('0.25');

    const draft = {
      chainId: 998,
      fromAddress: sender.address,
      toAddress: dest,
      nonce: BigInt(0),
      maxPriorityFeePerGasWei: BigInt(100_000_000),
      maxFeePerGasWei: BigInt(1_000_000_000),
      gasLimit: BigInt(21_000),
      valueWei: val
    };

    const signed = signEVMTransferLocally(seed, draft, {
      chainId: 998,
      toAddress: dest,
      valueWei: val
    });
    expect(signed.rawTxHex.startsWith('0x02')).toBe(true);
    expect(signed.txHash).toHaveLength(66);

    expect(() =>
      signEVMTransferLocally(seed, draft, {
        chainId: 999,
        toAddress: dest,
        valueWei: val
      })
    ).toThrow(/chain ID mismatch/i);

    expect(() =>
      signEVMTransferLocally(seed, draft, {
        chainId: 998,
        toAddress: sender.address,
        valueWei: val
      })
    ).toThrow(/Destination address mismatch/i);

    expect(() =>
      signEVMTransferLocally(seed, draft, {
        chainId: 998,
        toAddress: dest,
        valueWei: decimalToWei('0.5')
      })
    ).toThrow(/value mismatch/i);
  });
});
