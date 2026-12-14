export class PayloadTooLargeError extends Error {
  constructor(maxBytes: number) {
    super(`Request body exceeded ${maxBytes} bytes`);
    this.name = "PayloadTooLargeError";
  }
}

export async function readBoundedBody(request: Request, maxBytes: number): Promise<Uint8Array> {
  const contentLen = request.headers.get("Content-Length");
  if (contentLen !== null) {
    const parsed = Number(contentLen);
    if (Number.isFinite(parsed) && parsed > maxBytes) {
      throw new PayloadTooLargeError(maxBytes);
    }
  }

  if (!request.body) {
    return new Uint8Array(0);
  }

  const reader = request.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    if (!value) continue;
    total += value.byteLength;
    if (total > maxBytes) {
      await reader.cancel().catch(() => {});
      throw new PayloadTooLargeError(maxBytes);
    }
    chunks.push(value);
  }

  const out = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    out.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return out;
}

function toHex(bytes: Uint8Array): string {
  let s = "";
  for (let i = 0; i < bytes.length; i++) {
    s += bytes[i].toString(16).padStart(2, "0");
  }
  return s;
}

function constantTimeEqual32(a: Uint8Array, b: Uint8Array): boolean {
  const subtle = crypto.subtle as SubtleCrypto & {
    timingSafeEqual?: (a: ArrayBufferView, b: ArrayBufferView) => boolean;
  };
  if (typeof subtle.timingSafeEqual === "function") {
    return subtle.timingSafeEqual(a, b);
  }
  if (a.byteLength !== b.byteLength) return false;
  let diff = 0;
  for (let i = 0; i < a.byteLength; i++) {
    diff |= a[i] ^ b[i];
  }
  return diff === 0;
}

async function constantTimeCompareStrings(a: string, b: string): Promise<boolean> {
  const enc = new TextEncoder();
  // Hash both values to fixed 32-byte SHA-256 digests before constant-time compare.
  const [digestA, digestB] = await Promise.all([
    crypto.subtle.digest("SHA-256", enc.encode(a)),
    crypto.subtle.digest("SHA-256", enc.encode(b)),
  ]);
  return constantTimeEqual32(new Uint8Array(digestA), new Uint8Array(digestB));
}

export async function sha256Hex(bytes: Uint8Array): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return toHex(new Uint8Array(digest));
}

export async function signHmacSha256(secret: string, body: Uint8Array, prefix = ""): Promise<string> {
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey(
    "raw",
    enc.encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const sig = await crypto.subtle.sign("HMAC", key, body);
  return `${prefix}${toHex(new Uint8Array(sig))}`;
}

export async function verifyHmacSha256(
  secret: string,
  body: Uint8Array,
  signatureHeader: string | null,
  prefix = "",
): Promise<boolean> {
  if (!secret || !signatureHeader) {
    return false;
  }
  const normalizedHeader = signatureHeader.trim();
  if (prefix && !normalizedHeader.startsWith(prefix)) {
    return false;
  }
  const expected = await signHmacSha256(secret, body, prefix);
  return constantTimeCompareStrings(normalizedHeader, expected);
}

export async function verifyBearerToken(
  secret: string,
  authHeaderValue: string | null,
): Promise<boolean> {
  if (!secret || !authHeaderValue) {
    return false;
  }
  const trimmed = authHeaderValue.trim();
  const token = trimmed.toLowerCase().startsWith("bearer ") ? trimmed.slice(7).trim() : trimmed;
  if (!token) {
    return false;
  }
  return constantTimeCompareStrings(token, secret);
}

export async function signGitHubWebhook(secret: string, body: Uint8Array): Promise<string> {
  return signHmacSha256(secret, body, "sha256=");
}

export async function verifyGitHubSignature(
  secret: string,
  body: Uint8Array,
  signatureHeader: string | null,
): Promise<boolean> {
  return verifyHmacSha256(secret, body, signatureHeader, "sha256=");
}
