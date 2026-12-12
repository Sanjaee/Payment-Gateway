import 'fake-indexeddb/auto';
import { describe, expect, it } from 'vitest';
import { base64, hex } from '@scure/base';
import { OutScript, Transaction } from '@scure/btc-signer';
import { HDKey } from '@scure/bip32';
import { sha256 } from '@noble/hashes/sha2.js';
import { deriveAddressFromPubkey } from '../address';
import {
  deriveAccountFromSeed,
  derivePrivateLeafFromSeed,
  signWalletAuthChallenge,
  zeroBytes
} from '../derivation';
import { mnemonicToMasterSeed } from '../mnemonic';
import { getNetworkConfig, REGTEST_SIGNER_NETWORK } from '../networks';
import { signAndFinalizePsbt } from '../signer';
import { createAndStoreVault, deleteVault, listVaultMetadata, unlockVault } from '../vault';

const ABANDON_12 =
  'abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about';

describe('Local Encrypted Vault & BIP84/BIP86 PSBT Signing', () => {
  it('encrypts mnemonic with AES-256-GCM and rejects wrong passwords', async () => {
    const meta = await createAndStoreVault({
      label: 'Test Merchant Vault',
      mnemonic: ABANDON_12,
      password: 'CorrectHorseBattery99!',
      defaultNetwork: 'regtest',
      kdfIterations: 100_000
    });

    const list = await listVaultMetadata();
    expect(list.some((v) => v.walletId === meta.walletId)).toBe(true);

    const unlocked = await unlockVault(meta.walletId, 'CorrectHorseBattery99!');
    expect(unlocked).toBe(ABANDON_12);

    await expect(unlockVault(meta.walletId, 'WrongPassword123!')).rejects.toThrow();
    await deleteVault(meta.walletId);
  });

  it('signs both BIP84 (P2WPKH) and BIP86 (P2TR) PSBT inputs and rejects recipient tampering', async () => {
    const seed = await mnemonicToMasterSeed(ABANDON_12);
    try {
      const leaf84 = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'external', 0);
      const leaf86 = derivePrivateLeafFromSeed(seed, 'regtest', 'bip86', 'external', 0);
      const changeLeaf = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'internal', 0);

      const addr84 = deriveAddressFromPubkey(leaf84.publicKey, 'bip84', 'regtest', 'external', 0);
      const addr86 = deriveAddressFromPubkey(leaf86.publicKey, 'bip86', 'regtest', 'external', 0);
      const changeAddr = deriveAddressFromPubkey(
        changeLeaf.publicKey,
        'bip84',
        'regtest',
        'internal',
        0
      );

      const destAddr = 'bcrt1qw508d6qejxtdg4y5r3zarvary0c5xw7kygt080';

      const tx = new Transaction();
      tx.addInput({
        txid: '11'.repeat(32),
        index: 0,
        witnessUtxo: {
          script: hex.decode(addr84.scriptPubKeyHex),
          amount: 50_000n
        }
      });
      tx.addInput({
        txid: '22'.repeat(32),
        index: 1,
        witnessUtxo: {
          script: hex.decode(addr86.scriptPubKeyHex),
          amount: 40_000n
        },
        tapInternalKey: leaf86.publicKey.slice(1)
      });
      tx.addOutputAddress(destAddr, 75_000n, REGTEST_SIGNER_NETWORK);
      tx.addOutputAddress(changeAddr.address, 14_000n, REGTEST_SIGNER_NETWORK);

      const psbtBase64 = base64.encode(tx.toPSBT());

      const signed = signAndFinalizePsbt({
        psbtBase64,
        seed,
        network: 'regtest',
        inputRefs: [
          { purpose: 'bip84', chain: 'external', derivationIndex: 0 },
          { purpose: 'bip86', chain: 'external', derivationIndex: 0 }
        ],
        expectedRecipient: { address: destAddr, amountSats: 75_000n },
        expectedChange: {
          address: changeAddr.address,
          index: 0,
          amountSats: 14_000n,
          purpose: 'bip84'
        },
        maxFeeSats: 5_000n
      });

      expect(signed.signedTxHex.length).toBeGreaterThan(100);
      expect(signed.feeSats).toBe(1_000n);

      // Tamper guard: expecting different recipient must throw
      expect(() =>
        signAndFinalizePsbt({
          psbtBase64,
          seed,
          network: 'regtest',
          inputRefs: [
            { purpose: 'bip84', chain: 'external', derivationIndex: 0 },
            { purpose: 'bip86', chain: 'external', derivationIndex: 0 }
          ],
          expectedRecipient: { address: addr84.address, amountSats: 75_000n },
          expectedChange: {
            address: changeAddr.address,
            index: 0,
            amountSats: 14_000n,
            purpose: 'bip84'
          }
        })
      ).toThrow();

      zeroBytes(leaf84.privateKey);
      zeroBytes(leaf86.privateKey);
      zeroBytes(changeLeaf.privateKey);
    } finally {
      zeroBytes(seed);
    }
    void OutScript;
  });

  it('signs a 3-output PSBT with 2% platform fee and rejects platform fee tampering', async () => {
    const seed = await mnemonicToMasterSeed(ABANDON_12);
    try {
      const leaf84 = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'external', 0);
      const treasuryLeaf = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'external', 1);
      const changeLeaf = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'internal', 0);
      const addr84 = deriveAddressFromPubkey(leaf84.publicKey, 'bip84', 'regtest', 'external', 0);
      const treasuryDerived = deriveAddressFromPubkey(
        treasuryLeaf.publicKey,
        'bip84',
        'regtest',
        'external',
        1
      );
      const changeAddr = deriveAddressFromPubkey(
        changeLeaf.publicKey,
        'bip84',
        'regtest',
        'internal',
        0
      );

      const destAddr = 'bcrt1qw508d6qejxtdg4y5r3zarvary0c5xw7kygt080';
      const treasuryAddr = treasuryDerived.address;

      const tx = new Transaction();
      tx.addInput({
        txid: '44'.repeat(32),
        index: 0,
        witnessUtxo: {
          script: hex.decode(addr84.scriptPubKeyHex),
          amount: 150_000n
        }
      });
      tx.addOutputAddress(destAddr, 100_000n, REGTEST_SIGNER_NETWORK);
      tx.addOutputAddress(treasuryAddr, 2_000n, REGTEST_SIGNER_NETWORK);
      tx.addOutputAddress(changeAddr.address, 47_000n, REGTEST_SIGNER_NETWORK);

      const psbtBase64 = base64.encode(tx.toPSBT());
      const signed = signAndFinalizePsbt({
        psbtBase64,
        seed,
        network: 'regtest',
        inputRefs: [{ purpose: 'bip84', chain: 'external', derivationIndex: 0 }],
        expectedRecipient: { address: destAddr, amountSats: 100_000n },
        expectedPlatformFee: { address: treasuryAddr, amountSats: 2_000n },
        expectedChange: {
          address: changeAddr.address,
          index: 0,
          amountSats: 47_000n,
          purpose: 'bip84'
        },
        maxFeeSats: 5_000n
      });

      expect(signed.feeSats).toBe(1_000n);
      expect(signed.signedTxHex.length).toBeGreaterThan(100);

      // Tamper guard: mismatched platform fee amount must throw
      expect(() =>
        signAndFinalizePsbt({
          psbtBase64,
          seed,
          network: 'regtest',
          inputRefs: [{ purpose: 'bip84', chain: 'external', derivationIndex: 0 }],
          expectedRecipient: { address: destAddr, amountSats: 100_000n },
          expectedPlatformFee: { address: treasuryAddr, amountSats: 1_500n },
          expectedChange: {
            address: changeAddr.address,
            index: 0,
            amountSats: 47_000n,
            purpose: 'bip84'
          }
        })
      ).toThrow();

      zeroBytes(leaf84.privateKey);
      zeroBytes(treasuryLeaf.privateKey);
      zeroBytes(changeLeaf.privateKey);
    } finally {
      zeroBytes(seed);
    }
  });

  it('rejects excessive platform fee (>10%), foreign input witnessUtxo, and non-SIGHASH_ALL sighashType', async () => {
    const seed = await mnemonicToMasterSeed(ABANDON_12);
    try {
      const leaf84 = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'external', 0);
      const foreignLeaf = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'external', 5);
      const treasuryLeaf = derivePrivateLeafFromSeed(seed, 'regtest', 'bip84', 'external', 1);
      const addr84 = deriveAddressFromPubkey(leaf84.publicKey, 'bip84', 'regtest', 'external', 0);
      const foreignAddr = deriveAddressFromPubkey(
        foreignLeaf.publicKey,
        'bip84',
        'regtest',
        'external',
        5
      );
      const treasuryDerived = deriveAddressFromPubkey(
        treasuryLeaf.publicKey,
        'bip84',
        'regtest',
        'external',
        1
      );
      const destAddr = 'bcrt1qw508d6qejxtdg4y5r3zarvary0c5xw7kygt080';

      // 1. Platform fee > 10% protocol ceiling
      const txFeeCap = new Transaction();
      txFeeCap.addInput({
        txid: '55'.repeat(32),
        index: 0,
        witnessUtxo: { script: hex.decode(addr84.scriptPubKeyHex), amount: 150_000n }
      });
      txFeeCap.addOutputAddress(destAddr, 100_000n, REGTEST_SIGNER_NETWORK);
      txFeeCap.addOutputAddress(treasuryDerived.address, 20_000n, REGTEST_SIGNER_NETWORK);

      expect(() =>
        signAndFinalizePsbt({
          psbtBase64: base64.encode(txFeeCap.toPSBT()),
          seed,
          network: 'regtest',
          inputRefs: [{ purpose: 'bip84', chain: 'external', derivationIndex: 0 }],
          expectedRecipient: { address: destAddr, amountSats: 100_000n },
          expectedPlatformFee: { address: treasuryDerived.address, amountSats: 20_000n }
        })
      ).toThrow(/safety ceiling/i);

      // 2. WitnessUtxo script mismatch vs declared derivation index
      const txForeign = new Transaction();
      txForeign.addInput({
        txid: '66'.repeat(32),
        index: 0,
        witnessUtxo: { script: hex.decode(foreignAddr.scriptPubKeyHex), amount: 150_000n }
      });
      txForeign.addOutputAddress(destAddr, 149_000n, REGTEST_SIGNER_NETWORK);

      expect(() =>
        signAndFinalizePsbt({
          psbtBase64: base64.encode(txForeign.toPSBT()),
          seed,
          network: 'regtest',
          inputRefs: [{ purpose: 'bip84', chain: 'external', derivationIndex: 0 }],
          expectedRecipient: { address: destAddr, amountSats: 149_000n }
        })
      ).toThrow(/not owned by local wallet seed/i);

      // 3. Dangerous non-SIGHASH_ALL sighashType
      const txSighash = new Transaction({ allowUnknownInputs: true });
      txSighash.addInput({
        txid: '77'.repeat(32),
        index: 0,
        witnessUtxo: { script: hex.decode(addr84.scriptPubKeyHex), amount: 150_000n },
        sighashType: 0x02
      });
      txSighash.addOutputAddress(destAddr, 149_000n, REGTEST_SIGNER_NETWORK);

      expect(() =>
        signAndFinalizePsbt({
          psbtBase64: base64.encode(txSighash.toPSBT()),
          seed,
          network: 'regtest',
          inputRefs: [{ purpose: 'bip84', chain: 'external', derivationIndex: 0 }],
          expectedRecipient: { address: destAddr, amountSats: 149_000n }
        })
      ).toThrow(/unsafe sighashType/i);

      zeroBytes(leaf84.privateKey);
      zeroBytes(foreignLeaf.privateKey);
      zeroBytes(treasuryLeaf.privateKey);
    } finally {
      zeroBytes(seed);
    }
  });

  it('signs a wallet auth challenge with BIP84 external/0 that verifies under watch-only xpub', async () => {
    const seed = await mnemonicToMasterSeed(ABANDON_12);
    try {
      const acct = deriveAccountFromSeed(seed, 'signet', 'bip84', 0);
      const msg = 'btc-gateway-wallet-auth:signet:' + 'aa'.repeat(32);
      const sigHex = signWalletAuthChallenge(seed, 'signet', msg);

      expect(sigHex).toMatch(/^[0-9a-f]{128}$/);

      const cfg = getNetworkConfig('signet');
      const watchLeaf = HDKey.fromExtendedKey(acct.accountXpub, cfg.bip32Versions)
        .deriveChild(0)
        .deriveChild(0);

      const digest = sha256(new TextEncoder().encode(msg));
      const badDigest = sha256(new TextEncoder().encode(msg + '!'));
      expect(watchLeaf.verify(digest, hex.decode(sigHex))).toBe(true);
      expect(watchLeaf.verify(badDigest, hex.decode(sigHex))).toBe(false);
    } finally {
      zeroBytes(seed);
    }
  });
});
