/**
 * Pure-TypeScript Bilibili WBI signature helper (RFC 1321 MD5 + mixin key table).
 *
 * Used strictly client-side inside the user's browser extension when calling
 * Bilibili Web API endpoints with the browser's own session cookies.
 */

export interface WbiKeys {
  imgKey: string;
  subKey: string;
}

const MIXIN_KEY_ENC_TAB = [
  46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35, 27, 43, 5, 49, 33, 9, 42, 19, 29,
  28, 14, 39, 12, 38, 41, 13, 37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4, 22, 25,
  54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
] as const;

const WBI_STRIP_RE = /[!'()*]/g;
const textEncoder = new TextEncoder();

export function extractWbiKeyFromUrl(url: string | undefined | null): string {
  if (!url) return "";
  const clean = url.trim().split("?")[0] ?? "";
  const slashIdx = clean.lastIndexOf("/");
  const file = slashIdx >= 0 ? clean.slice(slashIdx + 1) : clean;
  const dotIdx = file.lastIndexOf(".");
  return dotIdx > 0 ? file.slice(0, dotIdx) : file;
}

export function getMixinKey(imgKey: string, subKey: string): string {
  const combined = `${imgKey}${subKey}`;
  let out = "";
  for (const idx of MIXIN_KEY_ENC_TAB) {
    if (idx < combined.length) {
      out += combined[idx];
    }
    if (out.length === 32) break;
  }
  return out;
}

export function signWbiParams(
  params: Record<string, string | number>,
  keys: WbiKeys,
  wtsSeconds = Math.floor(Date.now() / 1000),
): string {
  const mixinKey = getMixinKey(keys.imgKey, keys.subKey);
  const allParams: Record<string, string> = {};
  for (const [k, v] of Object.entries(params)) {
    allParams[k] = String(v).replace(WBI_STRIP_RE, "");
  }
  allParams.wts = String(wtsSeconds);

  const query = Object.keys(allParams)
    .sort()
    .map((k) => `${encodeURIComponent(k)}=${encodeURIComponent(allParams[k] ?? "")}`)
    .join("&");

  const wRid = md5Hex(`${query}${mixinKey}`);
  return `${query}&w_rid=${wRid}`;
}

// ---------- RFC 1321 MD5 (Pure TypeScript, Zero Dependencies) ----------

const MD5_S = [
  7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14,
  20, 5, 9, 14, 20, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 6, 10, 15, 21, 6,
  10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
];

const MD5_K = new Uint32Array(
  Array.from({ length: 64 }, (_, i) => Math.floor(Math.abs(Math.sin(i + 1)) * 0x100000000) >>> 0),
);

function rotl(x: number, n: number): number {
  return ((x << n) | (x >>> (32 - n))) >>> 0;
}

function toLittleEndianHex(n: number): string {
  let out = "";
  for (let i = 0; i < 4; i++) {
    out += ((n >>> (i * 8)) & 0xff).toString(16).padStart(2, "0");
  }
  return out;
}

export function md5Hex(input: string): string {
  const msg = textEncoder.encode(input);
  const bitLen = msg.length * 8;
  const paddedLen = Math.ceil((msg.length + 9) / 64) * 64;
  const padded = new Uint8Array(paddedLen);
  padded.set(msg);
  padded[msg.length] = 0x80;

  const view = new DataView(padded.buffer);
  view.setUint32(paddedLen - 8, bitLen >>> 0, true);
  view.setUint32(paddedLen - 4, Math.floor(bitLen / 0x100000000) >>> 0, true);

  let a0 = 0x67452301;
  let b0 = 0xefcdab89;
  let c0 = 0x98badcfe;
  let d0 = 0x10325476;

  const M = new Uint32Array(16);

  for (let offset = 0; offset < paddedLen; offset += 64) {
    for (let i = 0; i < 16; i++) {
      M[i] = view.getUint32(offset + i * 4, true);
    }

    let A = a0;
    let B = b0;
    let C = c0;
    let D = d0;

    for (let i = 0; i < 64; i++) {
      let F: number;
      let g: number;
      if (i < 16) {
        F = (B & C) | (~B & D);
        g = i;
      } else if (i < 32) {
        F = (D & B) | (~D & C);
        g = (5 * i + 1) % 16;
      } else if (i < 48) {
        F = B ^ C ^ D;
        g = (3 * i + 5) % 16;
      } else {
        F = C ^ (B | ~D);
        g = (7 * i) % 16;
      }

      const sum = (F + A + MD5_K[i] + M[g]) >>> 0;
      A = D;
      D = C;
      C = B;
      B = (B + rotl(sum, MD5_S[i])) >>> 0;
    }

    a0 = (a0 + A) >>> 0;
    b0 = (b0 + B) >>> 0;
    c0 = (c0 + C) >>> 0;
    d0 = (d0 + D) >>> 0;
  }

  return `${toLittleEndianHex(a0)}${toLittleEndianHex(b0)}${toLittleEndianHex(c0)}${toLittleEndianHex(d0)}`;
}
