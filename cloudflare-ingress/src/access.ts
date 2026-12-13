import type { AccessIdentity, Env } from "./types.js";

export type AccessVerifyResult =
  | { ok: true; identity: AccessIdentity }
  | { ok: false; status: 401 | 503; error: string };

export interface AccessVerifyOptions {
  fetchImpl?: typeof fetch;
  now?: () => number;
  disableCache?: boolean;
}

interface JWKWithKid extends JsonWebKey {
  kid?: string;
  alg?: string;
}

interface JWTPayload {
  aud?: string | string[];
  iss?: string;
  exp?: number;
  nbf?: number;
  email?: string;
  sub?: string;
}

const jwksCache = new Map<string, { expiresAt: number; keys: JWKWithKid[] }>();
const JWKS_TTL_MS = 5 * 60 * 1000;

function base64UrlToUint8Array(input: string): Uint8Array {
  const padded = input.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (input.length % 4)) % 4);
  const raw = atob(padded);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) {
    out[i] = raw.charCodeAt(i);
  }
  return out;
}

function decodeBase64UrlJSON<T>(segment: string): T {
  const bytes = base64UrlToUint8Array(segment);
  return JSON.parse(new TextDecoder().decode(bytes)) as T;
}

function normalizeTeamDomain(raw: string): string {
  const trimmed = raw.trim().replace(/\/+$/, "");
  if (!trimmed) return "";
  return trimmed.startsWith("https://") || trimmed.startsWith("http://") ? trimmed : `https://${trimmed}`;
}

function extractAccessToken(request: Request): string | null {
  const header = request.headers.get("Cf-Access-Jwt-Assertion");
  if (header && header.trim() !== "") {
    return header.trim();
  }
  const cookieHeader = request.headers.get("Cookie");
  if (!cookieHeader) {
    return null;
  }
  for (const part of cookieHeader.split(";")) {
    const [k, ...rest] = part.trim().split("=");
    if (k === "CF_Authorization" && rest.length > 0) {
      const val = rest.join("=").trim();
      if (val) return val;
    }
  }
  return null;
}

function audienceMatches(aud: string | string[] | undefined, expectedAud: string): boolean {
  if (typeof aud === "string") {
    return aud === expectedAud;
  }
  if (Array.isArray(aud)) {
    return aud.includes(expectedAud);
  }
  return false;
}

async function fetchJWKS(
  certsUrl: string,
  fetchImpl: typeof fetch,
  nowMs: number,
  disableCache: boolean,
): Promise<JWKWithKid[]> {
  if (!disableCache) {
    const cached = jwksCache.get(certsUrl);
    if (cached && cached.expiresAt > nowMs) {
      return cached.keys;
    }
  }
  const resp = await fetchImpl(certsUrl, {
    headers: { Accept: "application/json" },
  });
  if (!resp.ok) {
    throw new Error(`JWKS fetch failed (${resp.status})`);
  }
  const data = (await resp.json()) as { keys?: JWKWithKid[] };
  const keys = Array.isArray(data.keys) ? data.keys : [];
  if (!disableCache && keys.length > 0) {
    jwksCache.set(certsUrl, { expiresAt: nowMs + JWKS_TTL_MS, keys });
  }
  return keys;
}

export async function verifyCloudflareAccessJWT(
  request: Request,
  env: Pick<Env, "ACCESS_TEAM_DOMAIN" | "ACCESS_AUD" | "DASHBOARD_DEV_BYPASS_ACCESS">,
  options: AccessVerifyOptions = {},
): Promise<AccessVerifyResult> {
  const url = new URL(request.url);
  if (
    env.DASHBOARD_DEV_BYPASS_ACCESS === "true" &&
    (url.hostname === "localhost" || url.hostname === "127.0.0.1")
  ) {
    return { ok: true, identity: { email: "local-dev@localhost", sub: "localhost-dev" } };
  }

  const teamDomain = normalizeTeamDomain(env.ACCESS_TEAM_DOMAIN ?? "");
  const expectedAud = (env.ACCESS_AUD ?? "").trim();
  if (!teamDomain || !expectedAud) {
    return {
      ok: false,
      status: 503,
      error: "Dashboard Access verification is misconfigured (ACCESS_TEAM_DOMAIN and ACCESS_AUD required).",
    };
  }

  const token = extractAccessToken(request);
  if (!token) {
    return { ok: false, status: 401, error: "Missing Cloudflare Access JWT." };
  }

  const parts = token.split(".");
  if (parts.length !== 3) {
    return { ok: false, status: 401, error: "Malformed Cloudflare Access JWT." };
  }

  let header: { alg?: string; kid?: string };
  let payload: JWTPayload;
  let signatureBytes: Uint8Array;
  try {
    header = decodeBase64UrlJSON<{ alg?: string; kid?: string }>(parts[0]);
    payload = decodeBase64UrlJSON<JWTPayload>(parts[1]);
    signatureBytes = base64UrlToUint8Array(parts[2]);
  } catch {
    return { ok: false, status: 401, error: "Invalid Cloudflare Access JWT encoding." };
  }

  if (header.alg !== "RS256" || !header.kid) {
    return { ok: false, status: 401, error: "Unsupported JWT algorithm or missing kid." };
  }

  const nowMs = (options.now ?? Date.now)();
  const nowSec = Math.floor(nowMs / 1000);

  if (payload.iss !== teamDomain) {
    return { ok: false, status: 401, error: "Invalid Access token issuer." };
  }
  if (!audienceMatches(payload.aud, expectedAud)) {
    return { ok: false, status: 401, error: "Invalid Access token audience." };
  }
  if (typeof payload.exp !== "number" || nowSec >= payload.exp) {
    return { ok: false, status: 401, error: "Expired Access token." };
  }
  if (typeof payload.nbf === "number" && nowSec < payload.nbf) {
    return { ok: false, status: 401, error: "Access token not yet valid." };
  }

  const fetchImpl = options.fetchImpl ?? fetch;
  const certsUrl = `${teamDomain}/cdn-cgi/access/certs`;

  let keys: JWKWithKid[];
  try {
    keys = await fetchJWKS(certsUrl, fetchImpl, nowMs, Boolean(options.disableCache));
  } catch {
    return { ok: false, status: 503, error: "Unable to fetch Cloudflare Access public keys." };
  }

  let matchingJwk = keys.find((k) => k.kid === header.kid);
  if (!matchingJwk && !options.disableCache) {
    try {
      keys = await fetchJWKS(certsUrl, fetchImpl, nowMs, true);
      matchingJwk = keys.find((k) => k.kid === header.kid);
    } catch {
      return { ok: false, status: 503, error: "Unable to refresh Cloudflare Access public keys." };
    }
  }
  if (!matchingJwk) {
    return { ok: false, status: 401, error: "Signing key not found in Cloudflare Access JWKS." };
  }

  try {
    const cryptoKey = await crypto.subtle.importKey(
      "jwk",
      matchingJwk,
      { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" },
      false,
      ["verify"],
    );
    const signingInput = new TextEncoder().encode(`${parts[0]}.${parts[1]}`);
    const valid = await crypto.subtle.verify(
      "RSASSA-PKCS1-v1_5",
      cryptoKey,
      signatureBytes as BufferSource,
      signingInput,
    );
    if (!valid) {
      return { ok: false, status: 401, error: "Invalid Access token signature." };
    }
  } catch {
    return { ok: false, status: 401, error: "Access token cryptographic verification failed." };
  }

  return {
    ok: true,
    identity: {
      email: payload.email ?? "authenticated-operator",
      sub: payload.sub ?? "",
    },
  };
}
