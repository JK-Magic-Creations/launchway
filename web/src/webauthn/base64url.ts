// Bytes as URL-safe base64 with no padding, the encoding of every binary member of the contract's WebAuthn documents. Reading
// is strict: one spelling per value, so a value that a server would read differently is refused here first.

const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";

/** toBase64url writes bytes in the URL-safe alphabet with no padding. */
export function toBase64url(data: ArrayBuffer | Uint8Array): string {
  const bytes = data instanceof Uint8Array ? data : new Uint8Array(data);
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const a = bytes[i] ?? 0;
    const b = bytes[i + 1] ?? 0;
    const c = bytes[i + 2] ?? 0;
    const n = (a << 16) | (b << 8) | c;
    const chars = [n >> 18, (n >> 12) & 63, (n >> 6) & 63, n & 63].map((k) => alphabet.charAt(k));
    out += chars.slice(0, Math.min(4, bytes.length - i + 1)).join("");
  }
  return out;
}

/** fromBase64url reads URL-safe base64 with no padding, and refuses any other spelling: padding, the standard alphabet,
 * a length that no bytes can have, and bits left over that are not zero. */
export function fromBase64url(text: string): Uint8Array<ArrayBuffer> {
  if (!/^[A-Za-z0-9_-]*$/.test(text) || text.length % 4 === 1) {
    throw new Error("the value is not strict base64url");
  }
  const bytes = new Uint8Array((text.length * 3) >> 2);
  let bits = 0;
  let count = 0;
  let at = 0;
  for (const ch of text) {
    bits = ((bits << 6) | alphabet.indexOf(ch)) & 0xffffff;
    count += 6;
    if (count >= 8) {
      count -= 8;
      bytes[at] = (bits >> count) & 0xff;
      at += 1;
    }
  }
  if ((bits & ((1 << count) - 1)) !== 0) {
    throw new Error("the value is not strict base64url");
  }
  return bytes;
}
