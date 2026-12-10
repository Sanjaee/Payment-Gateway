import { base64, hex, utf8 } from '@scure/base';
import { deriveAccountFromSeed, zeroBytes } from './derivation';
import { mnemonicToMasterSeed, validateWalletMnemonic } from './mnemonic';
import { DEFAULT_NETWORK, type BitcoinNetwork } from './networks';

const DB_NAME = 'btc-gateway-vault-db';
const DB_VERSION = 1;
const STORE_NAME = 'vaults';

export const DEFAULT_PBKDF2_ITERATIONS = 600_000;
const MIN_ALLOWED_ITERATIONS = 100_000;
const VAULT_SCHEMA_VERSION = 1;

export interface VaultPublicMetadata {
  walletId: string;
  label: string;
  fingerprint: string;
  createdAt: string;
  defaultNetwork: BitcoinNetwork;
  wordCount: 12 | 24;
  hasPassphrase: boolean;
}

interface StoredVaultRecord extends VaultPublicMetadata {
  schemaVersion: number;
  kdf: 'PBKDF2-SHA256';
  kdfIterations: number;
  saltBase64: string;
  ivBase64: string;
  ciphertextBase64: string;
}

function getSubtle(): SubtleCrypto {
  const subtle = globalThis.crypto?.subtle;
  if (!subtle) {
    throw new Error('WebCrypto SubtleCrypto is unavailable in this environment.');
  }
  return subtle;
}

function toStrictBuffer(bytes: Uint8Array): Uint8Array<ArrayBuffer> {
  const copy = new Uint8Array(bytes.byteLength);
  copy.set(bytes);
  return copy;
}

async function deriveAesKey(
  password: string,
  salt: Uint8Array,
  iterations: number,
  usage: KeyUsage[]
): Promise<CryptoKey> {
  const subtle = getSubtle();
  const passBytes = toStrictBuffer(utf8.decode(password));
  try {
    const baseKey = await subtle.importKey('raw', passBytes, 'PBKDF2', false, ['deriveKey']);
    return await subtle.deriveKey(
      {
        name: 'PBKDF2',
        salt: toStrictBuffer(salt),
        iterations,
        hash: 'SHA-256'
      },
      baseKey,
      { name: 'AES-GCM', length: 256 },
      false,
      usage
    );
  } finally {
    zeroBytes(passBytes);
  }
}

async function encryptMnemonic(
  walletId: string,
  mnemonic: string,
  password: string,
  iterations: number
): Promise<{ saltBase64: string; ivBase64: string; ciphertextBase64: string }> {
  if (password.length < 8) {
    throw new Error('Vault password must be at least 8 characters long.');
  }
  const salt = new Uint8Array(16);
  const iv = new Uint8Array(12);
  globalThis.crypto.getRandomValues(salt);
  globalThis.crypto.getRandomValues(iv);

  const aesKey = await deriveAesKey(password, salt, iterations, ['encrypt']);
  const plaintext = toStrictBuffer(utf8.decode(mnemonic));
  const aad = toStrictBuffer(utf8.decode(`${walletId}:v${VAULT_SCHEMA_VERSION}`));

  try {
    const encrypted = await getSubtle().encrypt(
      { name: 'AES-GCM', iv, additionalData: aad },
      aesKey,
      plaintext
    );
    return {
      saltBase64: base64.encode(salt),
      ivBase64: base64.encode(iv),
      ciphertextBase64: base64.encode(new Uint8Array(encrypted))
    };
  } finally {
    zeroBytes(plaintext);
  }
}

async function decryptMnemonic(record: StoredVaultRecord, password: string): Promise<string> {
  const salt = base64.decode(record.saltBase64);
  const iv = base64.decode(record.ivBase64);
  const ciphertext = base64.decode(record.ciphertextBase64);
  const aad = toStrictBuffer(utf8.decode(`${record.walletId}:v${record.schemaVersion}`));

  const aesKey = await deriveAesKey(password, salt, record.kdfIterations, ['decrypt']);
  let plainBuf: ArrayBuffer;
  try {
    plainBuf = await getSubtle().decrypt(
      { name: 'AES-GCM', iv: toStrictBuffer(iv), additionalData: aad },
      aesKey,
      toStrictBuffer(ciphertext)
    );
  } catch {
    throw new Error('Incorrect wallet vault password.');
  }

  const plainBytes = new Uint8Array(plainBuf);
  try {
    const mnemonic = utf8.encode(plainBytes);
    const check = validateWalletMnemonic(mnemonic);
    if (!check.valid) {
      throw new Error('Decrypted vault payload failed mnemonic integrity check.');
    }
    return check.normalized;
  } finally {
    zeroBytes(plainBytes);
  }
}

function openVaultDb(): Promise<IDBDatabase> {
  if (typeof globalThis.indexedDB === 'undefined') {
    return Promise.reject(new Error('IndexedDB is unavailable in this environment.'));
  }
  return new Promise((resolve, reject) => {
    const req = globalThis.indexedDB.open(DB_NAME, DB_VERSION);
    req.onupgradeneeded = () => {
      const db = req.result;
      if (!db.objectStoreNames.contains(STORE_NAME)) {
        db.createObjectStore(STORE_NAME, { keyPath: 'walletId' });
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error ?? new Error('Failed to open vault database.'));
  });
}

async function withStore<T>(
  mode: IDBTransactionMode,
  fn: (store: IDBObjectStore) => IDBRequest
): Promise<T> {
  const db = await openVaultDb();
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, mode);
      const store = tx.objectStore(STORE_NAME);
      const req = fn(store);
      req.onsuccess = () => resolve(req.result as T);
      req.onerror = () => reject(req.error ?? new Error('Vault storage operation failed.'));
    });
  } finally {
    db.close();
  }
}

async function deriveDeterministicWalletId(accountXpub: string): Promise<string> {
  const digest = await getSubtle().digest(
    'SHA-256',
    toStrictBuffer(utf8.decode(`btc-gateway-vault-v1:${accountXpub}`))
  );
  const b = new Uint8Array(digest).slice(0, 16);
  b[6] = ((b[6] ?? 0) & 0x0f) | 0x40;
  b[8] = ((b[8] ?? 0) & 0x3f) | 0x80;
  const h = hex.encode(b);
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20, 32)}`;
}

export async function createAndStoreVault(params: {
  walletId?: string;
  label: string;
  mnemonic: string;
  password: string;
  passphrase?: string;
  defaultNetwork?: BitcoinNetwork;
  kdfIterations?: number;
}): Promise<VaultPublicMetadata> {
  const validation = validateWalletMnemonic(params.mnemonic);
  if (!validation.valid) {
    throw new Error(validation.error ?? 'Invalid mnemonic.');
  }

  const iterations = params.kdfIterations ?? DEFAULT_PBKDF2_ITERATIONS;
  if (iterations < MIN_ALLOWED_ITERATIONS) {
    throw new Error(`PBKDF2 iterations must be at least ${MIN_ALLOWED_ITERATIONS}.`);
  }

  const defaultNetwork = params.defaultNetwork ?? DEFAULT_NETWORK;
  const hasPassphrase = Boolean(params.passphrase && params.passphrase.length > 0);
  const seed = await mnemonicToMasterSeed(validation.normalized, params.passphrase ?? '');
  let fingerprint: string;
  let canonicalXpub: string;
  try {
    fingerprint = deriveAccountFromSeed(seed, defaultNetwork, 'bip84').fingerprint;
    canonicalXpub = deriveAccountFromSeed(seed, 'mainnet', 'bip84').accountXpub;
  } finally {
    zeroBytes(seed);
  }

  const walletId = params.walletId ?? (await deriveDeterministicWalletId(canonicalXpub));
  const encrypted = await encryptMnemonic(
    walletId,
    validation.normalized,
    params.password,
    iterations
  );

  const record: StoredVaultRecord = {
    walletId,
    label: params.label.trim() || 'Primary Merchant Wallet',
    fingerprint,
    createdAt: new Date().toISOString(),
    defaultNetwork,
    wordCount: validation.wordCount === 24 ? 24 : 12,
    hasPassphrase,
    schemaVersion: VAULT_SCHEMA_VERSION,
    kdf: 'PBKDF2-SHA256',
    kdfIterations: iterations,
    ...encrypted
  };

  await withStore('readwrite', (store) => store.put(record));

  return {
    walletId: record.walletId,
    label: record.label,
    fingerprint: record.fingerprint,
    createdAt: record.createdAt,
    defaultNetwork: record.defaultNetwork,
    wordCount: record.wordCount,
    hasPassphrase: record.hasPassphrase
  };
}

export async function listVaultMetadata(): Promise<VaultPublicMetadata[]> {
  const rows = await withStore<StoredVaultRecord[]>('readonly', (store) => store.getAll());
  return rows
    .map((r) => ({
      walletId: r.walletId,
      label: r.label,
      fingerprint: r.fingerprint,
      createdAt: r.createdAt,
      defaultNetwork: r.defaultNetwork,
      wordCount: r.wordCount,
      hasPassphrase: r.hasPassphrase
    }))
    .sort((a, b) => a.createdAt.localeCompare(b.createdAt));
}

export async function unlockVault(walletId: string, password: string): Promise<string> {
  const record = await withStore<StoredVaultRecord | undefined>('readonly', (store) =>
    store.get(walletId)
  );
  if (!record) {
    throw new Error('Local encrypted wallet vault not found on this device.');
  }
  return decryptMnemonic(record, password);
}

export async function deleteVault(walletId: string): Promise<void> {
  await withStore('readwrite', (store) => store.delete(walletId));
}
