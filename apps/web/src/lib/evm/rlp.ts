export type RLPInput = Uint8Array | RLPInput[];

function concat(chunks: Uint8Array[]): Uint8Array {
  const total = chunks.reduce((s, c) => s + c.length, 0);
  const out = new Uint8Array(total);
  let off = 0;
  for (const c of chunks) {
    out.set(c, off);
    off += c.length;
  }
  return out;
}

function encodeLength(len: number, offset: number): Uint8Array {
  if (len < 56) {
    return new Uint8Array([offset + len]);
  }
  const bytes: number[] = [];
  let tmp = len;
  while (tmp > 0) {
    bytes.unshift(tmp & 0xff);
    tmp = Math.floor(tmp / 256);
  }
  return new Uint8Array([offset + 55 + bytes.length, ...bytes]);
}

export function rlpEncode(input: RLPInput): Uint8Array {
  if (input instanceof Uint8Array) {
    if (input.length === 1 && (input[0] ?? 0) < 0x80) {
      return input;
    }
    return concat([encodeLength(input.length, 0x80), input]);
  }
  const encoded = input.map(rlpEncode);
  const payload = concat(encoded);
  return concat([encodeLength(payload.length, 0xc0), payload]);
}

export function bigIntToMinBytes(value: bigint): Uint8Array {
  if (value < BigInt(0)) {
    throw new Error('RLP integer must be non-negative');
  }
  if (value === BigInt(0)) {
    return new Uint8Array(0);
  }
  let hex = value.toString(16);
  if (hex.length % 2 === 1) hex = '0' + hex;
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}
