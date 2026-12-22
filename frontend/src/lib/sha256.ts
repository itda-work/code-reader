// SHA-256 (FIPS 180-4) of the UTF-8 bytes of a text, in hex. crypto.subtle only
// answers later, and splitting a file asks for hundreds of hashes in one go.

// The constants are the first 32 bits after the point of the cube roots of the
// first 64 primes and the square roots of the first 8.
const primes: number[] = [];
for (let n = 2; primes.length < 64; n++) if (primes.every((p) => n % p)) primes.push(n);
const fraction = (x: number) => ((x - Math.floor(x)) * 2 ** 32) | 0;
const K = new Int32Array(primes.map((p) => fraction(Math.cbrt(p))));
const START = new Int32Array(primes.slice(0, 8).map((p) => fraction(Math.sqrt(p))));

const utf8 = new TextEncoder();
const w = new Int32Array(64);

export function sha256(s: string): string {
  const bytes = utf8.encode(s);
  const n = bytes.length;
  const padded = new Uint8Array(((n + 72) >> 6) << 6);
  padded.set(bytes);
  padded[n] = 0x80;
  const view = new DataView(padded.buffer);
  view.setUint32(padded.length - 8, Math.floor(n / 2 ** 29));
  view.setUint32(padded.length - 4, (n * 8) >>> 0);

  const sum = new Int32Array(START);
  for (let p = 0; p < padded.length; p += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getInt32(p + i * 4);
    for (let i = 16; i < 64; i++) {
      const x = w[i - 15], y = w[i - 2];
      const s0 = ((x >>> 7) | (x << 25)) ^ ((x >>> 18) | (x << 14)) ^ (x >>> 3);
      const s1 = ((y >>> 17) | (y << 15)) ^ ((y >>> 19) | (y << 13)) ^ (y >>> 10);
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) | 0;
    }
    let a = sum[0], b = sum[1], c = sum[2], d = sum[3], e = sum[4], f = sum[5], g = sum[6], h = sum[7];
    for (let i = 0; i < 64; i++) {
      const s1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7));
      const t1 = (h + s1 + ((e & f) ^ (~e & g)) + K[i] + w[i]) | 0;
      const s0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10));
      const t2 = (s0 + ((a & b) ^ (a & c) ^ (b & c))) | 0;
      h = g; g = f; f = e; e = (d + t1) | 0;
      d = c; c = b; b = a; a = (t1 + t2) | 0;
    }
    sum[0] += a; sum[1] += b; sum[2] += c; sum[3] += d; sum[4] += e; sum[5] += f; sum[6] += g; sum[7] += h;
  }
  return Array.from(sum, (x) => (x >>> 0).toString(16).padStart(8, "0")).join("");
}
