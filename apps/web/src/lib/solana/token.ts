export const LAMPORTS_PER_SOL = BigInt(1_000_000_000);
export const SOL_DECIMALS = 9;
export const USDC_DECIMALS = 6;
export const USDT_DECIMALS = 6;

/**
 * Parses a decimal string into exact integer base units using BigInt (zero floating-point math).
 */
export function decimalToBaseUnits(amountStr: string, decimals: number): bigint {
  const trimmed = amountStr.trim();
  if (!/^\d+(\.\d+)?$/.test(trimmed)) {
    throw new Error('Amount must be a positive decimal number');
  }
  const [wholePart, fracPart = ''] = trimmed.split('.');
  if (fracPart.length > decimals) {
    throw new Error(`Amount exceeds maximum precision of ${decimals} decimals`);
  }
  const paddedFrac = fracPart.padEnd(decimals, '0');
  const units = BigInt(wholePart + paddedFrac);
  if (units <= BigInt(0)) {
    throw new Error('Amount must be greater than zero');
  }
  return units;
}

export function formatBaseUnits(units: bigint, decimals: number): string {
  const neg = units < BigInt(0);
  const abs = neg ? -units : units;
  const raw = abs.toString().padStart(decimals + 1, '0');
  if (decimals === 0) return neg ? `-${raw}` : raw;
  const splitIdx = raw.length - decimals;
  const formatted = `${raw.slice(0, splitIdx)}.${raw.slice(splitIdx)}`;
  return neg ? `-${formatted}` : formatted;
}

export function formatSOL(lamports: bigint): string {
  return formatBaseUnits(lamports, SOL_DECIMALS);
}

export function formatUSDC(units: bigint): string {
  return formatBaseUnits(units, USDC_DECIMALS);
}

export function formatUSDT(units: bigint): string {
  return formatBaseUnits(units, USDT_DECIMALS);
}
