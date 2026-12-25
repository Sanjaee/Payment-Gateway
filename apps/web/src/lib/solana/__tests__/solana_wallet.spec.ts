import { describe, expect, it } from 'vitest';
import { mnemonicToMasterSeed } from '../../bitcoin/mnemonic';
import { deriveAssociatedTokenAddress, isValidSolanaAddress } from '../address';
import { deriveSolanaKeypairFromSeed, SOLANA_DERIVATION_PRESETS } from '../derivation';
import { SOLANA_NETWORKS } from '../networks';
import { signSOLTransferLocally, signSPLTransferLocally, verifySolanaSignature } from '../signer';
import { decimalToBaseUnits, formatSOL, formatUSDC, formatUSDT } from '../token';
import { buildSOLTransferMessage, buildSPLTransferMessage } from '../transaction';

const TEST_MNEMONIC =
  'abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about';

describe('Solana non-custodial wallet (SLIP-0010 Ed25519)', () => {
  it('derives deterministic distinct addresses across explicit derivation paths', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const p0 = deriveSolanaKeypairFromSeed(seed, SOLANA_DERIVATION_PRESETS[0].path);
    const p1 = deriveSolanaKeypairFromSeed(seed, SOLANA_DERIVATION_PRESETS[1].path);

    expect(isValidSolanaAddress(p0.publicAddress)).toBe(true);
    expect(isValidSolanaAddress(p1.publicAddress)).toBe(true);
    expect(p0.publicAddress).not.toBe(p1.publicAddress);

    // Confirm passphrase isolation changes derived address.
    const seedWithPass = await mnemonicToMasterSeed(TEST_MNEMONIC, 'extra-passphrase');
    const p0Pass = deriveSolanaKeypairFromSeed(seedWithPass, SOLANA_DERIVATION_PRESETS[0].path);
    expect(p0Pass.publicAddress).not.toBe(p0.publicAddress);

    expect(isValidSolanaAddress('bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh')).toBe(false);
  });

  it('converts SOL and USDC decimal amounts using exact BigInt math', () => {
    expect(decimalToBaseUnits('1.5', 9)).toBe(BigInt(1_500_000_000));
    expect(decimalToBaseUnits('25.00', 6)).toBe(BigInt(25_000_000));
    expect(formatSOL(BigInt(1_500_000_000))).toBe('1.500000000');
    expect(formatUSDC(BigInt(25_120_000))).toBe('25.120000');
    expect(formatUSDT(BigInt(10_500_000))).toBe('10.500000');
    expect(() => decimalToBaseUnits('1.0000001', 6)).toThrow();
    expect(() => decimalToBaseUnits('-1', 6)).toThrow();
  });

  it('keeps mainnet and devnet USDC and USDT mints strictly isolated', () => {
    expect(SOLANA_NETWORKS['mainnet-beta'].usdcMint).not.toBe(SOLANA_NETWORKS.devnet.usdcMint);
    expect(SOLANA_NETWORKS['mainnet-beta'].usdcDecimals).toBe(6);
    expect(SOLANA_NETWORKS['mainnet-beta'].usdtMint).not.toBe(SOLANA_NETWORKS.devnet.usdtMint);
    expect(SOLANA_NETWORKS['mainnet-beta'].usdtMint).not.toBe(SOLANA_NETWORKS['mainnet-beta'].usdcMint);
    expect(SOLANA_NETWORKS.devnet.usdtMint).not.toBe(SOLANA_NETWORKS.devnet.usdcMint);
    expect(SOLANA_NETWORKS['mainnet-beta'].usdtDecimals).toBe(6);
  });

  it('signs SOL transfers locally and rejects mismatched destination/amount/network', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const sender = deriveSolanaKeypairFromSeed(seed, "m/44'/501'/0'/0'");
    const dest = SOLANA_NETWORKS['mainnet-beta'].usdcMint;
    const blockhash = '11111111111111111111111111111111';

    const draft = {
      network: 'devnet' as const,
      fromAddress: sender.publicAddress,
      toAddress: dest,
      lamports: BigInt(100_000_000),
      recentBlockhash: blockhash,
      estimatedFeeLamports: BigInt(5000)
    };

    const signed = signSOLTransferLocally(seed, draft, {
      toAddress: dest,
      lamports: BigInt(100_000_000),
      network: 'devnet'
    });
    const msg = buildSOLTransferMessage(draft);
    expect(verifySolanaSignature(msg, signed.signature, sender.publicAddress)).toBe(true);

    expect(() =>
      signSOLTransferLocally(seed, draft, {
        toAddress: 'TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA',
        lamports: BigInt(100_000_000),
        network: 'devnet'
      })
    ).toThrow(/Destination address mismatch/);

    expect(() =>
      signSOLTransferLocally(seed, draft, {
        toAddress: dest,
        lamports: BigInt(200_000_000),
        network: 'devnet'
      })
    ).toThrow(/Transfer amount mismatch/);

    expect(() =>
      signSOLTransferLocally(seed, draft, {
        toAddress: dest,
        lamports: BigInt(100_000_000),
        network: 'mainnet-beta'
      })
    ).toThrow(/network mismatch/);
  });

  it('builds and signs atomic 2-instruction SOL withdrawal with platform fee and enforces 10% cap', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const sender = deriveSolanaKeypairFromSeed(seed, "m/44'/501'/0'/0'");
    const dest = SOLANA_NETWORKS['mainnet-beta'].usdcMint;
    const treasury = '9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV';
    const blockhash = '11111111111111111111111111111111';

    const feeObj = { address: treasury, lamports: BigInt(2_000_000) };
    const draft = {
      network: 'devnet' as const,
      fromAddress: sender.publicAddress,
      toAddress: dest,
      lamports: BigInt(100_000_000),
      recentBlockhash: blockhash,
      estimatedFeeLamports: BigInt(5000),
      platformFee: feeObj
    };

    const signed = signSOLTransferLocally(seed, draft, {
      toAddress: dest,
      lamports: BigInt(100_000_000),
      network: 'devnet',
      platformFee: feeObj
    });
    expect(signed.platformFeeLamports).toBe(BigInt(2_000_000));
    expect(verifySolanaSignature(buildSOLTransferMessage(draft), signed.signature, sender.publicAddress)).toBe(true);

    // Reject >10% platform fee safety cap.
    const badFee = { address: treasury, lamports: BigInt(15_000_000) };
    expect(() =>
      signSOLTransferLocally(
        seed,
        { ...draft, platformFee: badFee },
        { toAddress: dest, lamports: BigInt(100_000_000), network: 'devnet', platformFee: badFee }
      )
    ).toThrow(/exceeds 10% safety cap/);
  });

  it('derives canonical distinct ATAs matching Go backend vectors', () => {
    const owner = '9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV';
    const usdcATA = deriveAssociatedTokenAddress(owner, SOLANA_NETWORKS['mainnet-beta'].usdcMint);
    const usdtATA = deriveAssociatedTokenAddress(owner, SOLANA_NETWORKS['mainnet-beta'].usdtMint);
    expect(usdcATA).toBe('91EFbqup68gPi1g2vgVmNUTDTXrd1tq2XhvQoGBarfjJ');
    expect(usdtATA).toBe('CnJHcHcWZvRKJXEvcji5BwifhVkvwZJVEc6BN1F7CTyH');
    expect(usdcATA).not.toBe(usdtATA);
  });

  it('signs SPL Token (USDT/USDC) transfers locally and rejects tampering', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const sender = deriveSolanaKeypairFromSeed(seed, "m/44'/501'/0'/0'");
    const dest = '9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV';
    const mint = SOLANA_NETWORKS.devnet.usdtMint;
    const blockhash = '11111111111111111111111111111111';

    const draft = {
      network: 'devnet' as const,
      fromAddress: sender.publicAddress,
      toAddress: dest,
      mintAddress: mint,
      decimals: 6,
      amountUnits: BigInt(25_000_000),
      recentBlockhash: blockhash,
      estimatedFeeLamports: BigInt(5000),
      createDestATAIfMissing: true
    };

    const signed = signSPLTransferLocally(seed, draft, {
      toAddress: dest,
      mintAddress: mint,
      decimals: 6,
      amountUnits: BigInt(25_000_000),
      network: 'devnet'
    });
    expect(verifySolanaSignature(buildSPLTransferMessage(draft), signed.signature, sender.publicAddress)).toBe(true);

    expect(() =>
      signSPLTransferLocally(seed, draft, {
        toAddress: 'TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA',
        mintAddress: mint,
        decimals: 6,
        amountUnits: BigInt(25_000_000),
        network: 'devnet'
      })
    ).toThrow(/Destination address mismatch/);

    expect(() =>
      signSPLTransferLocally(seed, draft, {
        toAddress: dest,
        mintAddress: SOLANA_NETWORKS.devnet.usdcMint,
        decimals: 6,
        amountUnits: BigInt(25_000_000),
        network: 'devnet'
      })
    ).toThrow(/mint mismatch/i);

    expect(() =>
      signSPLTransferLocally(seed, draft, {
        toAddress: dest,
        mintAddress: mint,
        decimals: 9,
        amountUnits: BigInt(25_000_000),
        network: 'devnet'
      })
    ).toThrow(/decimals mismatch/i);

    expect(() =>
      signSPLTransferLocally(seed, draft, {
        toAddress: dest,
        mintAddress: mint,
        decimals: 6,
        amountUnits: BigInt(26_000_000),
        network: 'devnet'
      })
    ).toThrow(/amount mismatch/i);

    expect(() =>
      signSPLTransferLocally(seed, draft, {
        toAddress: dest,
        mintAddress: mint,
        decimals: 6,
        amountUnits: BigInt(25_000_000),
        network: 'mainnet-beta'
      })
    ).toThrow(/network mismatch/i);
  });

  it('signs atomic SPL Token transfer with platform fee and enforces 10% cap', async () => {
    const seed = await mnemonicToMasterSeed(TEST_MNEMONIC, '');
    const sender = deriveSolanaKeypairFromSeed(seed, "m/44'/501'/0'/0'");
    const dest = '9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV';
    const treasury = 'DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71';
    const mint = SOLANA_NETWORKS['mainnet-beta'].usdcMint;
    const blockhash = '11111111111111111111111111111111';
    const feeObj = { treasuryAddress: treasury, amountUnits: BigInt(500_000) };

    const draft = {
      network: 'mainnet-beta' as const,
      fromAddress: sender.publicAddress,
      toAddress: dest,
      mintAddress: mint,
      decimals: 6,
      amountUnits: BigInt(100_000_000),
      recentBlockhash: blockhash,
      estimatedFeeLamports: BigInt(5000),
      createDestATAIfMissing: true,
      platformFee: feeObj
    };

    const signed = signSPLTransferLocally(seed, draft, {
      toAddress: dest,
      mintAddress: mint,
      decimals: 6,
      amountUnits: BigInt(100_000_000),
      network: 'mainnet-beta',
      platformFee: feeObj
    });
    expect(signed.platformFeeUnits).toBe(BigInt(500_000));
    expect(verifySolanaSignature(buildSPLTransferMessage(draft), signed.signature, sender.publicAddress)).toBe(true);

    const badFee = { treasuryAddress: treasury, amountUnits: BigInt(15_000_000) };
    expect(() =>
      signSPLTransferLocally(
        seed,
        { ...draft, platformFee: badFee },
        {
          toAddress: dest,
          mintAddress: mint,
          decimals: 6,
          amountUnits: BigInt(100_000_000),
          network: 'mainnet-beta',
          platformFee: badFee
        }
      )
    ).toThrow(/exceeds 10% safety cap/i);
  });
});
