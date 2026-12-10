import {
  generateMnemonic,
  mnemonicToSeed,
  mnemonicToSeedWebcrypto,
  validateMnemonic
} from '@scure/bip39';
import { wordlist } from '@scure/bip39/wordlists/english.js';

export type MnemonicWordCount = 12 | 24;

export interface MnemonicValidationResult {
  valid: boolean;
  normalized: string;
  wordCount: number;
  invalidWords: string[];
  error?: string;
}

const WORD_SET = new Set(wordlist);

export function normalizeMnemonic(phrase: string): string {
  return phrase.trim().toLowerCase().replace(/\s+/g, ' ');
}

export function generateWalletMnemonic(wordCount: MnemonicWordCount = 12): string {
  const strength = wordCount === 24 ? 256 : 128;
  return generateMnemonic(wordlist, strength);
}

export function validateWalletMnemonic(phrase: string): MnemonicValidationResult {
  const normalized = normalizeMnemonic(phrase);
  if (!normalized) {
    return {
      valid: false,
      normalized,
      wordCount: 0,
      invalidWords: [],
      error: 'Recovery phrase is required.'
    };
  }

  const words = normalized.split(' ');
  const invalidWords = words.filter((w) => !WORD_SET.has(w));

  if (words.length !== 12 && words.length !== 24) {
    return {
      valid: false,
      normalized,
      wordCount: words.length,
      invalidWords,
      error: `Expected 12 or 24 words, got ${words.length}.`
    };
  }

  if (invalidWords.length > 0) {
    return {
      valid: false,
      normalized,
      wordCount: words.length,
      invalidWords,
      error: `Unknown BIP39 word(s): ${invalidWords.slice(0, 3).join(', ')}.`
    };
  }

  if (!validateMnemonic(normalized, wordlist)) {
    return {
      valid: false,
      normalized,
      wordCount: words.length,
      invalidWords: [],
      error: 'Invalid recovery phrase checksum. Verify word order and spelling.'
    };
  }

  return {
    valid: true,
    normalized,
    wordCount: words.length,
    invalidWords: []
  };
}

export async function mnemonicToMasterSeed(
  phrase: string,
  passphrase = ''
): Promise<Uint8Array> {
  const validation = validateWalletMnemonic(phrase);
  if (!validation.valid) {
    throw new Error(validation.error ?? 'Invalid BIP39 mnemonic.');
  }
  if (typeof globalThis.crypto?.subtle !== 'undefined') {
    return mnemonicToSeedWebcrypto(validation.normalized, passphrase);
  }
  return mnemonicToSeed(validation.normalized, passphrase);
}

export function pickVerificationIndices(wordCount: number, count = 3): number[] {
  const pool = Array.from({ length: wordCount }, (_, i) => i);
  const randomBytes = new Uint32Array(pool.length);
  globalThis.crypto.getRandomValues(randomBytes);

  for (let i = pool.length - 1; i > 0; i--) {
    const rand = randomBytes[i] ?? 0;
    const j = rand % (i + 1);
    const tmp = pool[i];
    const swap = pool[j];
    if (tmp !== undefined && swap !== undefined) {
      pool[i] = swap;
      pool[j] = tmp;
    }
  }
  return pool.slice(0, Math.min(count, wordCount)).sort((a, b) => a - b);
}

export function getMnemonicWordSuggestions(prefix: string, limit = 6): string[] {
  const cleaned = prefix.trim().toLowerCase();
  if (!cleaned) return [];
  const matches: string[] = [];
  for (const w of wordlist) {
    if (w.startsWith(cleaned)) {
      matches.push(w);
      if (matches.length >= limit) break;
    }
  }
  return matches;
}
