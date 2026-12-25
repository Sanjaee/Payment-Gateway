export const HYPE_WEI_DECIMALS = 18;
export const HYPE_GWEI_DECIMALS = 9;
export const MIN_HYPE_WEI = BigInt('100000000000000'); // 0.0001 HYPE

export function decimalToWei(amountStr: string): bigint {
  const trimmed = amountStr.trim();
  if (!/^\d+(\.\d+)?$/.test(trimmed)) {
    throw new Error('Amount must be a positive decimal number');
  }
  const [whole, frac = ''] = trimmed.split('.');
  if (frac.length > HYPE_WEI_DECIMALS) {
    throw new Error(`Amount exceeds maximum precision of ${HYPE_WEI_DECIMALS} decimals`);
  }
  const wei = BigInt(whole + frac.padEnd(HYPE_WEI_DECIMALS, '0'));
  if (wei <= BigInt(0)) {
    throw new Error('Amount must be greater than zero');
  }
  return wei;
}

export function formatWeiToHype(wei: bigint | string, fracDigits = 9): string {
  const v = typeof wei === 'string' ? BigInt(wei || '0') : wei;
  const neg = v < BigInt(0);
  const abs = neg ? -v : v;
  const raw = abs.toString().padStart(HYPE_WEI_DECIMALS + 1, '0');
  const split = raw.length - HYPE_WEI_DECIMALS;
  const whole = raw.slice(0, split);
  const frac = raw.slice(split).slice(0, fracDigits);
  return `${neg ? '-' : ''}${whole}.${frac}`;
}
