import 'fake-indexeddb/auto';
import { describe, expect, it } from 'vitest';
import { base64, hex } from '@scure/base';
import { OutScript, Transaction } from '@scure/btc-signer';
import { deriveAddressFromPubkey } from '../address';
import { derivePrivateLeafFromSeed, zeroBytes } from '../derivation';
import { mnemonicToMasterSeed } from '../mnemonic';
import { REGTEST_SIGNER_NETWORK } from '../networks';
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
});
