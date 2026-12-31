export interface Env {
  APNS_KEY_ID?: string;
  APNS_TEAM_ID?: string;
  APNS_BUNDLE_ID?: string;
  APNS_PRIVATE_KEY_PEM?: string;
  FCM_SERVICE_ACCOUNT_JSON?: string;
  FCM_PROJECT_ID?: string;
  RELAY_AUTH_TOKEN?: string;
  APNS_PROD_ENDPOINT?: string;
  APNS_SANDBOX_ENDPOINT?: string;
  FCM_ENDPOINT?: string;
  GITHUB_REPO?: string;
  GITHUB_TOKEN?: string;
}

interface GitHubAsset {
  name: string;
  browser_download_url: string;
  size: number;
}

interface GitHubRelease {
  tag_name: string;
  draft: boolean;
  prerelease: boolean;
  body?: string;
  published_at?: string;
  assets?: GitHubAsset[];
}

interface AndroidReleaseManifest {
  tag?: string;
  version?: string;
  build_number?: number;
  sha256?: string;
  size_bytes?: number;
  asset_name?: string;
  changelog?: string;
  published_at?: string;
}

interface ResolvedAndroidRelease {
  tag: string;
  version: string;
  buildNumber: number;
  sha256: string;
  sizeBytes: number;
  assetName: string;
  changelog: string;
  publishedAt: string;
  directUrl: string;
}

interface RelayPayloadData {
  type?: string;
  event?: string;
  delivery_id?: string;
  count?: number;
  machine_id?: string;
  group?: string;
  offline_since?: string;
  route?: string;
}

interface RelayRequest {
  platform?: string;
  push_token?: string;
  apns_sandbox?: boolean;
  title?: string;
  body?: string;
  interruption_level?: string;
  priority?: string;
  data?: RelayPayloadData;
}

interface ValidatedRelay {
  platform: 'ios' | 'android';
  pushToken: string;
  apnsSandbox: boolean;
  title: string;
  body: string;
  interruptionLevel: string;
  priority: string;
  data: RelayPayloadData;
}

interface ServiceAccount {
  client_email: string;
  private_key: string;
  token_uri?: string;
  project_id?: string;
}

const MAX_BODY_BYTES = 8 * 1024;
const MAX_BUCKETS = 16384;
const BUCKET_TTL_MS = 5 * 60 * 1000;
const APNS_JWT_TTL_MS = 45 * 60 * 1000;
const FCM_SCOPE = 'https://www.googleapis.com/auth/firebase.messaging';
const DEFAULT_TOKEN_URI = 'https://oauth2.googleapis.com/token';
const DEFAULT_APNS_PROD = 'https://api.push.apple.com';
const DEFAULT_APNS_SANDBOX = 'https://api.sandbox.push.apple.com';
const DEFAULT_GITHUB_REPO = 'Avalonbtc/oasis';
const RELEASE_CACHE_TTL_MS = 5 * 60 * 1000;

const ALLOWED_KEYS = new Set([
  'platform',
  'push_token',
  'apns_sandbox',
  'title',
  'body',
  'interruption_level',
  'priority',
  'data',
]);

class InvalidPushTokenError extends Error {
  constructor(message = 'invalid push token') {
    super(message);
    this.name = 'InvalidPushTokenError';
  }
}

interface Bucket {
  tokens: number;
  lastSeen: number;
}

class TokenBucketLimiter {
  private readonly ratePerMs: number;
  private readonly burst: number;
  private readonly buckets = new Map<string, Bucket>();
  private lastGc = 0;

  constructor(perMin: number, burst: number) {
    this.ratePerMs = Math.max(perMin, 1) / 60_000;
    this.burst = Math.max(burst, 1);
  }

  allow(key: string, now: number): boolean {
    if (now - this.lastGc >= 60_000) {
      for (const [k, b] of this.buckets) {
        if (now - b.lastSeen > BUCKET_TTL_MS) {
          this.buckets.delete(k);
        }
      }
      this.lastGc = now;
    }

    const existing = this.buckets.get(key);
    if (!existing) {
      if (this.buckets.size >= MAX_BUCKETS) return false;
      this.buckets.set(key, { tokens: this.burst - 1, lastSeen: now });
      return true;
    }

    const elapsed = now - existing.lastSeen;
    if (elapsed > 0) {
      existing.tokens = Math.min(this.burst, existing.tokens + elapsed * this.ratePerMs);
    }
    existing.lastSeen = now;
    if (existing.tokens < 1) return false;
    existing.tokens -= 1;
    return true;
  }

  clear(): void {
    this.buckets.clear();
    this.lastGc = 0;
  }
}

const enc = new TextEncoder();

function base64UrlEncode(input: Uint8Array | ArrayBuffer): string {
  const bytes = input instanceof Uint8Array ? input : new Uint8Array(input);
  let binary = '';
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function base64UrlJson(obj: unknown): string {
  return base64UrlEncode(enc.encode(JSON.stringify(obj)));
}

function pemToDer(pem: string): ArrayBuffer {
  const cleaned = pem
    .replace(/\\n/g, '\n')
    .replace(/-----BEGIN [^-]+-----/g, '')
    .replace(/-----END [^-]+-----/g, '')
    .replace(/\s+/g, '');
  if (!cleaned) {
    throw new Error('empty PEM key');
  }
  const binary = atob(cleaned);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes.buffer;
}

function constantTimeEqual(a: string, b: string): boolean {
  const ba = enc.encode(a);
  const bb = enc.encode(b);
  const len = Math.max(ba.length, bb.length);
  let diff = ba.length ^ bb.length;
  for (let i = 0; i < len; i++) {
    diff |= (ba[i] ?? 0) ^ (bb[i] ?? 0);
  }
  return diff === 0;
}

function checkBearer(header: string | null, expected: string): boolean {
  if (!header) return false;
  if (!header.toLowerCase().startsWith('bearer ')) return false;
  const got = header.slice(7).trim();
  return constantTimeEqual(got, expected);
}

async function sha256Hex(input: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', enc.encode(input));
  const bytes = new Uint8Array(digest);
  let hex = '';
  for (let i = 0; i < bytes.length; i++) {
    hex += bytes[i].toString(16).padStart(2, '0');
  }
  return hex;
}

function isValidIOSToken(token: string): boolean {
  if (token.length < 64 || token.length > 256) return false;
  return /^[0-9a-fA-F]+$/.test(token);
}

function isValidAndroidToken(token: string): boolean {
  if (token.length < 20 || token.length > 512) return false;
  for (let i = 0; i < token.length; i++) {
    const code = token.charCodeAt(i);
    if (code <= 0x20 || code >= 0x7f) return false;
  }
  return true;
}

function runeLength(s: string): number {
  return Array.from(s).length;
}

function truncateRunes(s: string, max: number): string {
  const chars = Array.from(s);
  return chars.length <= max ? s : chars.slice(0, max).join('');
}

export function validateRelayRequest(raw: unknown): { ok: true; value: ValidatedRelay } | { ok: false; error: string } {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return { ok: false, error: 'invalid_json' };
  }
  const obj = raw as Record<string, unknown>;
  for (const key of Object.keys(obj)) {
    if (!ALLOWED_KEYS.has(key)) {
      return { ok: false, error: 'invalid_json' };
    }
  }
  const req = obj as RelayRequest;
  const platform = typeof req.platform === 'string' ? req.platform.trim().toLowerCase() : '';
  const token = typeof req.push_token === 'string' ? req.push_token.trim() : '';

  if (platform === 'ios') {
    if (!isValidIOSToken(token)) return { ok: false, error: 'invalid_ios_token' };
  } else if (platform === 'android') {
    if (!isValidAndroidToken(token)) return { ok: false, error: 'invalid_android_token' };
  } else {
    return { ok: false, error: 'invalid_platform' };
  }

  let title = typeof req.title === 'string' ? req.title.trim() : '';
  const titleLen = runeLength(title);
  if (titleLen === 0 || titleLen > 200) return { ok: false, error: 'invalid_title' };
  if (titleLen > 120) title = truncateRunes(title, 120);

  let body = typeof req.body === 'string' ? req.body.trim() : '';
  const bodyLen = runeLength(body);
  if (bodyLen > 1000) return { ok: false, error: 'invalid_body' };
  if (bodyLen > 500) body = truncateRunes(body, 500);

  const interruptionLevel = typeof req.interruption_level === 'string' ? req.interruption_level.trim() : '';
  if (!['', 'passive', 'active', 'time-sensitive'].includes(interruptionLevel)) {
    return { ok: false, error: 'invalid_interruption_level' };
  }

  const priority = typeof req.priority === 'string' ? req.priority.trim().toUpperCase() : '';
  if (!['', 'HIGH', 'NORMAL'].includes(priority)) {
    return { ok: false, error: 'invalid_priority' };
  }

  const data: RelayPayloadData =
    req.data && typeof req.data === 'object' && !Array.isArray(req.data) ? { ...req.data } : {};
  const route = typeof data.route === 'string' ? data.route.trim() : '';
  if (route !== '') {
    if (route.length > 128 || !route.startsWith('/') || route.includes('..') || /\s/.test(route)) {
      return { ok: false, error: 'invalid_route' };
    }
  }
  data.route = route;

  return {
    ok: true,
    value: {
      platform,
      pushToken: token,
      apnsSandbox: Boolean(req.apns_sandbox),
      title,
      body,
      interruptionLevel,
      priority,
      data,
    },
  };
}

function jsonResponse(status: number, payload: unknown, extraHeaders?: Record<string, string>): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: {
      'Content-Type': 'application/json; charset=utf-8',
      ...extraHeaders,
    },
  });
}

function isAPNSConfigured(env: Env): boolean {
  return Boolean(
    env.APNS_KEY_ID?.trim() &&
      env.APNS_TEAM_ID?.trim() &&
      env.APNS_BUNDLE_ID?.trim() &&
      env.APNS_PRIVATE_KEY_PEM?.trim(),
  );
}

function isFCMConfigured(env: Env): boolean {
  return Boolean(env.FCM_SERVICE_ACCOUNT_JSON?.trim());
}

export interface RelayHandlerOptions {
  fetchFn?: typeof fetch;
  nowFn?: () => number;
  perIpPerMin?: number;
  perTokenPerMin?: number;
  globalPerMin?: number;
}

export function createRelayHandler(opts: RelayHandlerOptions = {}) {
  const fetchFn = opts.fetchFn ?? fetch;
  const nowFn = opts.nowFn ?? Date.now;
  const ipLimiter = new TokenBucketLimiter(opts.perIpPerMin ?? 60, 20);
  const tokLimiter = new TokenBucketLimiter(opts.perTokenPerMin ?? 20, 8);
  const globalLimiter = new TokenBucketLimiter(opts.globalPerMin ?? 600, 120);

  let cachedApnsPem = '';
  let cachedApnsKeyId = '';
  let cachedApnsTeamId = '';
  let cachedApnsKey: CryptoKey | null = null;
  let cachedApnsJwt = '';
  let cachedApnsJwtAt = 0;

  let cachedFcmRaw = '';
  let cachedFcmSa: ServiceAccount | null = null;
  let cachedFcmKey: CryptoKey | null = null;
  let cachedFcmToken = '';
  let cachedFcmExpiresAt = 0;

  let cachedReleases: ResolvedAndroidRelease[] = [];
  let cachedReleasesRepo = '';
  let cachedReleasesAt = 0;

  function githubHeaders(env: Env, accept = 'application/vnd.github+json'): Record<string, string> {
    const hdrs: Record<string, string> = {
      'User-Agent': 'oasis-push-relay/1.0',
      Accept: accept,
    };
    const tok = env.GITHUB_TOKEN?.trim();
    if (tok) {
      hdrs.Authorization = `Bearer ${tok}`;
    }
    return hdrs;
  }

  function parseVersionFromTag(tag: string): { version: string; buildNumber: number } {
    const cleaned = tag.replace(/^(mobile-v|android-v|v)/i, '');
    const plusIdx = cleaned.indexOf('+');
    if (plusIdx >= 0) {
      const ver = cleaned.slice(0, plusIdx);
      const b = Number.parseInt(cleaned.slice(plusIdx + 1), 10);
      return { version: ver || '0.0.0', buildNumber: Number.isFinite(b) && b > 0 ? b : 1 };
    }
    const dashB = cleaned.match(/^(.+?)-b(\d+)$/i);
    if (dashB) {
      const b = Number.parseInt(dashB[2], 10);
      return { version: dashB[1], buildNumber: Number.isFinite(b) && b > 0 ? b : 1 };
    }
    return { version: cleaned || '0.0.0', buildNumber: 1 };
  }

  async function resolveLatestFromDirectManifest(env: Env): Promise<ResolvedAndroidRelease | null> {
    const repo = env.GITHUB_REPO?.trim() || DEFAULT_GITHUB_REPO;
    const manifestUrl = `https://github.com/${repo}/releases/latest/download/oasis-android-manifest.json`;
    const mResp = await fetchFn(manifestUrl, {
      headers: githubHeaders(env, 'application/octet-stream'),
      redirect: 'follow',
    });
    if (mResp.status === 404) {
      return null;
    }
    if (!mResp.ok) {
      throw new Error(`github direct manifest HTTP ${mResp.status}`);
    }
    const manifest = (await mResp.json()) as AndroidReleaseManifest;
    const tag = typeof manifest.tag === 'string' ? manifest.tag.trim() : '';
    const assetName = typeof manifest.asset_name === 'string' ? manifest.asset_name.trim() : '';
    if (!tag || !assetName || !/^Oasis-[A-Za-z0-9._-]+\.apk$/.test(assetName)) {
      return null;
    }
    const fallback = parseVersionFromTag(tag);
    return {
      tag,
      version: typeof manifest.version === 'string' && manifest.version.trim()
        ? manifest.version.trim()
        : fallback.version,
      buildNumber: typeof manifest.build_number === 'number' && manifest.build_number > 0
        ? Math.floor(manifest.build_number)
        : fallback.buildNumber,
      sha256: typeof manifest.sha256 === 'string' && /^[0-9a-fA-F]{64}$/.test(manifest.sha256.trim())
        ? manifest.sha256.trim().toLowerCase()
        : '',
      sizeBytes: typeof manifest.size_bytes === 'number' && manifest.size_bytes > 0
        ? manifest.size_bytes
        : 0,
      assetName,
      changelog: typeof manifest.changelog === 'string' ? manifest.changelog.trim() : '',
      publishedAt: typeof manifest.published_at === 'string' ? manifest.published_at.trim() : '',
      directUrl: `https://github.com/${repo}/releases/download/${encodeURIComponent(tag)}/${encodeURIComponent(assetName)}`,
    };
  }

  async function resolveAndroidReleases(env: Env, now: number): Promise<ResolvedAndroidRelease[]> {
    const repo = env.GITHUB_REPO?.trim() || DEFAULT_GITHUB_REPO;
    if (cachedReleases.length > 0 && cachedReleasesRepo === repo && now - cachedReleasesAt < RELEASE_CACHE_TTL_MS) {
      return cachedReleases;
    }

    const resp = await fetchFn(`https://api.github.com/repos/${repo}/releases?per_page=15`, {
      headers: githubHeaders(env),
    });
    if (resp.status === 403 || resp.status === 429) {
      // Shared Cloudflare exit IP may hit api.github.com unauthenticated rate limits;
      // fall back to github.com/releases/latest/download (no API quota limit).
      const direct = await resolveLatestFromDirectManifest(env);
      const out = direct ? [direct] : [];
      cachedReleases = out;
      cachedReleasesRepo = repo;
      cachedReleasesAt = now;
      return out;
    }
    if (!resp.ok) {
      throw new Error(`github releases HTTP ${resp.status}`);
    }
    const rawList = (await resp.json()) as GitHubRelease[];
    if (!Array.isArray(rawList)) {
      return [];
    }

    const resolved: ResolvedAndroidRelease[] = [];
    for (const rel of rawList) {
      if (rel.draft || rel.prerelease) continue;
      const assets = Array.isArray(rel.assets) ? rel.assets : [];
      const apk =
        assets.find((a) => a.name.toLowerCase().endsWith('.apk') && a.name.toLowerCase().includes('arm64')) ??
        assets.find((a) => a.name.toLowerCase().endsWith('.apk'));
      if (!apk) continue;

      const fallback = parseVersionFromTag(rel.tag_name);
      let version = fallback.version;
      let buildNumber = fallback.buildNumber;
      let sha256 = '';
      let sizeBytes = apk.size;
      let assetName = apk.name;
      let changelog = (rel.body ?? '').trim();
      let publishedAt = rel.published_at ?? '';

      let directUrl = apk.browser_download_url;

      // Prefer oasis-android-manifest.json emitted by CI when present.
      const manifestAsset = assets.find((a) => a.name === 'oasis-android-manifest.json');
      if (manifestAsset && resolved.length === 0) {
        try {
          const mResp = await fetchFn(manifestAsset.browser_download_url, {
            headers: githubHeaders(env, 'application/octet-stream'),
            redirect: 'follow',
          });
          if (mResp.ok) {
            const manifest = (await mResp.json()) as AndroidReleaseManifest;
            if (typeof manifest.version === 'string' && manifest.version.trim()) {
              version = manifest.version.trim();
            }
            if (typeof manifest.build_number === 'number' && Number.isFinite(manifest.build_number) && manifest.build_number > 0) {
              buildNumber = Math.floor(manifest.build_number);
            }
            if (typeof manifest.sha256 === 'string' && /^[0-9a-fA-F]{64}$/.test(manifest.sha256.trim())) {
              sha256 = manifest.sha256.trim().toLowerCase();
            }
            if (typeof manifest.size_bytes === 'number' && manifest.size_bytes > 0) {
              sizeBytes = manifest.size_bytes;
            }
            if (typeof manifest.asset_name === 'string' && manifest.asset_name.trim()) {
              const targetAssetName = manifest.asset_name.trim();
              assetName = targetAssetName;
              const matched = assets.find((a) => a.name === targetAssetName);
              if (matched) {
                directUrl = matched.browser_download_url;
              }
            }
            if (!changelog && typeof manifest.changelog === 'string' && manifest.changelog.trim()) {
              changelog = manifest.changelog.trim();
            }
            if (!publishedAt && typeof manifest.published_at === 'string' && manifest.published_at.trim()) {
              publishedAt = manifest.published_at.trim();
            }
          }
        } catch {
          // Fall back gracefully to tag/.sha256 asset metadata.
        }
      }

      if (!sha256 && resolved.length === 0) {
        const shaAsset = assets.find((a) => a.name === `${apk.name}.sha256`);
        if (shaAsset) {
          try {
            const sResp = await fetchFn(shaAsset.browser_download_url, {
              headers: githubHeaders(env, 'application/octet-stream'),
              redirect: 'follow',
            });
            if (sResp.ok) {
              const first = (await sResp.text()).trim().split(/\s+/)[0] ?? '';
              if (/^[0-9a-fA-F]{64}$/.test(first)) {
                sha256 = first.toLowerCase();
              }
            }
          } catch {
            // ignore optional sha fetch failure
          }
        }
      }

      resolved.push({
        tag: rel.tag_name,
        version,
        buildNumber,
        sha256,
        sizeBytes,
        assetName,
        changelog,
        publishedAt,
        directUrl,
      });
    }

    cachedReleases = resolved;
    cachedReleasesRepo = repo;
    cachedReleasesAt = now;
    return resolved;
  }

  async function getApnsJwt(env: Env, now: number): Promise<string> {
    const pem = env.APNS_PRIVATE_KEY_PEM!.trim();
    const keyId = env.APNS_KEY_ID!.trim();
    const teamId = env.APNS_TEAM_ID!.trim();
    if (
      cachedApnsJwt &&
      now - cachedApnsJwtAt < APNS_JWT_TTL_MS &&
      cachedApnsPem === pem &&
      cachedApnsKeyId === keyId &&
      cachedApnsTeamId === teamId
    ) {
      return cachedApnsJwt;
    }
    if (!cachedApnsKey || cachedApnsPem !== pem) {
      cachedApnsKey = await crypto.subtle.importKey(
        'pkcs8',
        pemToDer(pem),
        { name: 'ECDSA', namedCurve: 'P-256' },
        false,
        ['sign'],
      );
      cachedApnsPem = pem;
    }
    cachedApnsKeyId = keyId;
    cachedApnsTeamId = teamId;
    const header = base64UrlJson({ alg: 'ES256', kid: keyId });
    const claims = base64UrlJson({ iss: teamId, iat: Math.floor(now / 1000) });
    const signingInput = `${header}.${claims}`;
    const sig = await crypto.subtle.sign(
      { name: 'ECDSA', hash: 'SHA-256' },
      cachedApnsKey,
      enc.encode(signingInput),
    );
    cachedApnsJwt = `${signingInput}.${base64UrlEncode(sig)}`;
    cachedApnsJwtAt = now;
    return cachedApnsJwt;
  }

  async function sendAPNS(env: Env, req: ValidatedRelay, now: number): Promise<void> {
    const jwt = await getApnsJwt(env, now);
    const bodyMap: Record<string, unknown> = {
      aps: {
        alert: { title: req.title, body: req.body },
        sound: 'default',
        'interruption-level': req.interruptionLevel || 'time-sensitive',
        'mutable-content': 1,
      },
      type: req.data.type ?? '',
      count: req.data.count ?? 0,
      group: req.data.group ?? '',
      route: req.data.route ?? '',
    };
    if (req.data.event) bodyMap.event = req.data.event;
    if (req.data.delivery_id) bodyMap.delivery_id = req.data.delivery_id;
    if (req.data.machine_id) bodyMap.machine_id = req.data.machine_id;
    if (req.data.offline_since) bodyMap.offline_since = req.data.offline_since;

    const base = req.apnsSandbox
      ? (env.APNS_SANDBOX_ENDPOINT?.trim() || DEFAULT_APNS_SANDBOX)
      : (env.APNS_PROD_ENDPOINT?.trim() || DEFAULT_APNS_PROD);
    const url = `${base.replace(/\/+$/, '')}/3/device/${req.pushToken}`;

    const resp = await fetchFn(url, {
      method: 'POST',
      headers: {
        authorization: `bearer ${jwt}`,
        'apns-topic': env.APNS_BUNDLE_ID!.trim(),
        'apns-push-type': 'alert',
        'apns-priority': '10',
        'content-type': 'application/json',
      },
      body: JSON.stringify(bodyMap),
    });

    if (resp.status === 200) {
      await resp.body?.cancel();
      return;
    }

    const errText = await resp.text().catch(() => '');
    let reason = '';
    try {
      const parsed = JSON.parse(errText) as { reason?: string };
      reason = typeof parsed.reason === 'string' ? parsed.reason.trim() : '';
    } catch {
      // ignore non-JSON body
    }
    if (
      resp.status === 410 ||
      (resp.status === 400 && (reason === 'BadDeviceToken' || reason === 'DeviceTokenNotForTopic'))
    ) {
      throw new InvalidPushTokenError(`apns HTTP ${resp.status} ${reason}`);
    }
    throw new Error(`apns HTTP ${resp.status}${reason ? ` (${reason})` : ''}`);
  }

  async function getFcmAccessToken(env: Env, now: number): Promise<{ token: string; projectId: string }> {
    const raw = env.FCM_SERVICE_ACCOUNT_JSON!.trim();
    if (!cachedFcmSa || !cachedFcmKey || cachedFcmRaw !== raw) {
      const sa = JSON.parse(raw) as ServiceAccount;
      if (!sa.client_email || !sa.private_key) {
        throw new Error('FCM service account missing client_email or private_key');
      }
      cachedFcmKey = await crypto.subtle.importKey(
        'pkcs8',
        pemToDer(sa.private_key),
        { name: 'RSASSA-PKCS1-v1_5', hash: 'SHA-256' },
        false,
        ['sign'],
      );
      cachedFcmSa = sa;
      cachedFcmRaw = raw;
      cachedFcmToken = '';
      cachedFcmExpiresAt = 0;
    }

    const projectId = env.FCM_PROJECT_ID?.trim() || cachedFcmSa.project_id || '';
    if (!projectId) {
      throw new Error('FCM project_id is required');
    }

    if (cachedFcmToken && now < cachedFcmExpiresAt) {
      return { token: cachedFcmToken, projectId };
    }

    const tokenUri = cachedFcmSa.token_uri || DEFAULT_TOKEN_URI;
    const iat = Math.floor(now / 1000);
    const header = base64UrlJson({ alg: 'RS256', typ: 'JWT' });
    const claims = base64UrlJson({
      iss: cachedFcmSa.client_email,
      scope: FCM_SCOPE,
      aud: tokenUri,
      iat,
      exp: iat + 3600,
    });
    const signingInput = `${header}.${claims}`;
    const sig = await crypto.subtle.sign('RSASSA-PKCS1-v1_5', cachedFcmKey, enc.encode(signingInput));
    const assertion = `${signingInput}.${base64UrlEncode(sig)}`;

    const resp = await fetchFn(tokenUri, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({
        grant_type: 'urn:ietf:params:oauth:grant-type:jwt-bearer',
        assertion,
      }).toString(),
    });
    if (!resp.ok) {
      throw new Error(`fcm oauth HTTP ${resp.status}`);
    }
    const tr = (await resp.json()) as { access_token?: string; expires_in?: number };
    if (!tr.access_token) {
      throw new Error('fcm oauth missing access_token');
    }
    const ttlMs = Math.max(0, (tr.expires_in ?? 3600) - 60) * 1000;
    cachedFcmToken = tr.access_token;
    cachedFcmExpiresAt = now + ttlMs;
    return { token: cachedFcmToken, projectId };
  }

  async function sendFCM(env: Env, req: ValidatedRelay, now: number): Promise<void> {
    const { token, projectId } = await getFcmAccessToken(env, now);
    const dataMap: Record<string, string> = {
      type: req.data.type ?? '',
      count: String(req.data.count ?? 0),
      group: req.data.group ?? '',
      route: req.data.route ?? '',
    };
    if (req.data.event) dataMap.event = req.data.event;
    if (req.data.delivery_id) dataMap.delivery_id = req.data.delivery_id;
    if (req.data.machine_id) dataMap.machine_id = req.data.machine_id;
    if (req.data.offline_since) dataMap.offline_since = req.data.offline_since;

    let channelId = 'oasis_alerts_critical';
    let color = '#F0555F';
    if (req.data.event === 'recovered') {
      channelId = 'oasis_alerts_recovery';
      color = '#10B981';
    } else if (req.data.event === 'overheat') {
      color = '#FFAD5C';
    }

    const endpoint =
      env.FCM_ENDPOINT?.trim() || `https://fcm.googleapis.com/v1/projects/${projectId}/messages:send`;

    const androidNotif: Record<string, string> = {
      channel_id: channelId,
      color,
      sound: 'default',
    };
    if (req.data.delivery_id) {
      androidNotif.tag = req.data.delivery_id;
    }

    const resp = await fetchFn(endpoint, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${token}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        message: {
          token: req.pushToken,
          notification: { title: req.title, body: req.body },
          data: dataMap,
          android: {
            priority: req.priority || 'HIGH',
            notification: androidNotif,
          },
        },
      }),
    });

    if (resp.ok) {
      await resp.body?.cancel();
      return;
    }
    const errText = await resp.text().catch(() => '');
    const upper = errText.toUpperCase();
    if (
      resp.status === 404 ||
      upper.includes('UNREGISTERED') ||
      (resp.status === 400 && upper.includes('INVALID_ARGUMENT') && upper.includes('REGISTRATION TOKEN'))
    ) {
      throw new InvalidPushTokenError(`fcm HTTP ${resp.status}`);
    }
    throw new Error(`fcm HTTP ${resp.status}`);
  }

  return {
    resetState(): void {
      ipLimiter.clear();
      tokLimiter.clear();
      globalLimiter.clear();
      cachedApnsJwt = '';
      cachedApnsJwtAt = 0;
      cachedFcmToken = '';
      cachedFcmExpiresAt = 0;
      cachedReleases = [];
      cachedReleasesRepo = '';
      cachedReleasesAt = 0;
    },

    async fetch(request: Request, env: Env): Promise<Response> {
      const url = new URL(request.url);
      const path = url.pathname;

      if (request.method === 'GET' && (path === '/api/v1/push-relay/health' || path === '/health')) {
        return jsonResponse(200, {
          status: 'ok',
          apns: isAPNSConfigured(env),
          fcm: isFCMConfigured(env),
        });
      }

      if (request.method === 'GET' && path === '/api/v1/app/android/latest') {
        try {
          const releases = await resolveAndroidReleases(env, nowFn());
          if (releases.length === 0) {
            return jsonResponse(404, { error: 'no_android_release' });
          }
          const latest = releases[0];
          const downloadUrl = `${url.origin}/api/v1/app/android/download?tag=${encodeURIComponent(latest.tag)}&asset=${encodeURIComponent(latest.assetName)}`;
          return jsonResponse(
            200,
            {
              tag: latest.tag,
              version: latest.version,
              build_number: latest.buildNumber,
              sha256: latest.sha256,
              size_bytes: latest.sizeBytes,
              asset_name: latest.assetName,
              changelog: latest.changelog,
              published_at: latest.publishedAt,
              download_url: downloadUrl,
              direct_url: latest.directUrl,
            },
            { 'Cache-Control': 'public, max-age=300' },
          );
        } catch {
          return jsonResponse(502, { error: 'release_fetch_failed' });
        }
      }

      if (request.method === 'GET' && path === '/api/v1/app/android/download') {
        try {
          const repo = env.GITHUB_REPO?.trim() || DEFAULT_GITHUB_REPO;
          const wantedTag = url.searchParams.get('tag')?.trim() ?? '';
          const wantedAsset = url.searchParams.get('asset')?.trim() ?? '';
          let directUrl = '';
          let assetName = '';

          if (
            wantedTag &&
            wantedAsset &&
            /^[A-Za-z0-9._+-]+$/.test(wantedTag) &&
            /^Oasis-[A-Za-z0-9._-]+\.apk$/.test(wantedAsset)
          ) {
            assetName = wantedAsset;
            directUrl = `https://github.com/${repo}/releases/download/${encodeURIComponent(wantedTag)}/${encodeURIComponent(wantedAsset)}`;
          } else {
            const releases = await resolveAndroidReleases(env, nowFn());
            const target = wantedTag
              ? releases.find((r) => r.tag === wantedTag)
              : releases[0];
            if (!target) {
              return jsonResponse(404, { error: 'release_not_found' });
            }
            assetName = target.assetName;
            directUrl = target.directUrl;
          }

          const upstreamHeaders: Record<string, string> = {
            ...githubHeaders(env, 'application/octet-stream'),
          };
          const range = request.headers.get('Range');
          if (range) upstreamHeaders.Range = range;

          const upstream = await fetchFn(directUrl, {
            headers: upstreamHeaders,
            redirect: 'follow',
          });
          if (upstream.status === 404) {
            return jsonResponse(404, { error: 'release_not_found' });
          }
          if (!upstream.ok && upstream.status !== 206) {
            return jsonResponse(502, { error: 'download_failed' });
          }

          const safeName = assetName.replace(/[^A-Za-z0-9._-]/g, '_');
          const outHeaders = new Headers();
          outHeaders.set('Content-Type', 'application/vnd.android.package-archive');
          outHeaders.set('Content-Disposition', `attachment; filename="${safeName}"`);
          outHeaders.set('Cache-Control', 'public, max-age=3600');
          const len = upstream.headers.get('Content-Length');
          if (len) outHeaders.set('Content-Length', len);
          const contentRange = upstream.headers.get('Content-Range');
          if (contentRange) outHeaders.set('Content-Range', contentRange);
          const acceptRanges = upstream.headers.get('Accept-Ranges');
          if (acceptRanges) outHeaders.set('Accept-Ranges', acceptRanges);

          return new Response(upstream.body, {
            status: upstream.status,
            headers: outHeaders,
          });
        } catch {
          return jsonResponse(502, { error: 'download_failed' });
        }
      }

      if (request.method !== 'POST' || (path !== '/api/v1/push-relay/send' && path !== '/send')) {
        return jsonResponse(404, { error: 'not_found' });
      }

      const authToken = env.RELAY_AUTH_TOKEN?.trim() ?? '';
      if (authToken && !checkBearer(request.headers.get('Authorization'), authToken)) {
        return jsonResponse(401, { error: 'unauthorized' });
      }

      const now = nowFn();
      const clientIP = request.headers.get('CF-Connecting-IP')?.trim() || 'unknown';
      if (!globalLimiter.allow('global', now) || !ipLimiter.allow(clientIP, now)) {
        return jsonResponse(429, { error: 'rate_limit_exceeded' }, { 'Retry-After': '10' });
      }

      const contentLen = Number(request.headers.get('Content-Length') ?? '0');
      if (Number.isFinite(contentLen) && contentLen > MAX_BODY_BYTES) {
        return jsonResponse(400, { error: 'invalid_json' });
      }

      const rawText = await request.text();
      if (enc.encode(rawText).byteLength > MAX_BODY_BYTES) {
        return jsonResponse(400, { error: 'invalid_json' });
      }

      let parsed: unknown;
      try {
        parsed = JSON.parse(rawText);
      } catch {
        return jsonResponse(400, { error: 'invalid_json' });
      }

      const validated = validateRelayRequest(parsed);
      if (!validated.ok) {
        return jsonResponse(400, { error: validated.error });
      }

      const req = validated.value;
      const tokenHash = await sha256Hex(`${req.platform}:${req.pushToken}`);
      if (!tokLimiter.allow(tokenHash, now)) {
        return jsonResponse(429, { error: 'token_rate_limit_exceeded' }, { 'Retry-After': '10' });
      }

      try {
        if (req.platform === 'ios') {
          if (!isAPNSConfigured(env)) {
            return jsonResponse(503, { error: 'platform_not_configured' });
          }
          await sendAPNS(env, req, now);
        } else {
          if (!isFCMConfigured(env)) {
            return jsonResponse(503, { error: 'platform_not_configured' });
          }
          await sendFCM(env, req, now);
        }
        return jsonResponse(200, { status: 'sent' });
      } catch (err) {
        if (err instanceof InvalidPushTokenError) {
          return jsonResponse(410, { error: 'invalid_push_token' });
        }
        return jsonResponse(502, { error: 'upstream_push_failed' });
      }
    },
  };
}

const defaultHandler = createRelayHandler();

export default {
  fetch(request: Request, env: Env): Promise<Response> {
    return defaultHandler.fetch(request, env);
  },
};
