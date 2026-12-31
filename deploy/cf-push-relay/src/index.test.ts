import { describe, expect, it } from 'vitest';
import { createRelayHandler, type Env } from './index';

function toPem(label: string, der: ArrayBuffer): string {
  const bytes = new Uint8Array(der);
  let binary = '';
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
  const b64 = btoa(binary).match(/.{1,64}/g)?.join('\n') ?? '';
  return `-----BEGIN ${label}-----\n${b64}\n-----END ${label}-----`;
}

async function generateTestEnv(): Promise<Env> {
  const ecPair = (await crypto.subtle.generateKey(
    { name: 'ECDSA', namedCurve: 'P-256' },
    true,
    ['sign', 'verify'],
  )) as CryptoKeyPair;
  const ecPkcs8 = (await crypto.subtle.exportKey('pkcs8', ecPair.privateKey)) as ArrayBuffer;

  const rsaPair = (await crypto.subtle.generateKey(
    {
      name: 'RSASSA-PKCS1-v1_5',
      modulusLength: 2048,
      publicExponent: new Uint8Array([1, 0, 1]),
      hash: 'SHA-256',
    },
    true,
    ['sign', 'verify'],
  )) as CryptoKeyPair;
  const rsaPkcs8 = (await crypto.subtle.exportKey('pkcs8', rsaPair.privateKey)) as ArrayBuffer;

  return {
    APNS_KEY_ID: 'TESTKEY123',
    APNS_TEAM_ID: 'TEAM123456',
    APNS_BUNDLE_ID: 'ops.oasis.oasisMobile',
    APNS_PRIVATE_KEY_PEM: toPem('PRIVATE KEY', ecPkcs8),
    FCM_SERVICE_ACCOUNT_JSON: JSON.stringify({
      client_email: 'oasis@test.iam.gserviceaccount.com',
      private_key: toPem('PRIVATE KEY', rsaPkcs8),
      token_uri: 'https://oauth.test/token',
      project_id: 'oasis-test',
    }),
  };
}

const VALID_IOS_TOKEN = 'ab'.repeat(32);
const VALID_ANDROID_TOKEN = 'fcm_token_example_1234567890_abcdef';

describe('oasis-push-relay Cloudflare Worker', () => {
  it('reports health status accurately', async () => {
    const env = await generateTestEnv();
    const handler = createRelayHandler();
    const res = await handler.fetch(new Request('https://relay.test/api/v1/push-relay/health'), env);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ status: 'ok', apns: true, fcm: true });
  });

  it('rejects invalid payloads with 400', async () => {
    const env = await generateTestEnv();
    const handler = createRelayHandler();
    const badBodies = [
      JSON.stringify({ platform: 'web', push_token: VALID_ANDROID_TOKEN, title: 't', body: 'b' }),
      JSON.stringify({ platform: 'ios', push_token: 'zz'.repeat(32), title: 't', body: 'b' }),
      JSON.stringify({ platform: 'android', push_token: 'short', title: 't', body: 'b' }),
      JSON.stringify({ platform: 'ios', push_token: VALID_IOS_TOKEN, title: '  ', body: 'b' }),
      JSON.stringify({ platform: 'ios', push_token: VALID_IOS_TOKEN, title: 't', body: 'b', data: { route: 'https://evil.com' } }),
      JSON.stringify({ platform: 'ios', push_token: VALID_IOS_TOKEN, title: 't', body: 'x'.repeat(9000) }),
    ];
    for (const body of badBodies) {
      const res = await handler.fetch(
        new Request('https://relay.test/api/v1/push-relay/send', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body,
        }),
        env,
      );
      expect(res.status).toBe(400);
    }
  });

  it('enforces optional bearer token auth', async () => {
    const env = { ...(await generateTestEnv()), RELAY_AUTH_TOKEN: 'secret-token' };
    const handler = createRelayHandler({
      fetchFn: async () => new Response('', { status: 200 }),
    });
    const body = JSON.stringify({
      platform: 'ios',
      push_token: VALID_IOS_TOKEN,
      title: 'Alert',
      body: 'Rig offline',
    });

    const missing = await handler.fetch(
      new Request('https://relay.test/api/v1/push-relay/send', { method: 'POST', body }),
      env,
    );
    expect(missing.status).toBe(401);

    const valid = await handler.fetch(
      new Request('https://relay.test/api/v1/push-relay/send', {
        method: 'POST',
        headers: { Authorization: 'Bearer secret-token', 'Content-Type': 'application/json' },
        body,
      }),
      env,
    );
    expect(valid.status).toBe(200);
  });

  it('signs real ES256 APNs JWT and propagates 410 invalid token', async () => {
    const env = await generateTestEnv();
    const calls: Array<{ url: string; auth: string | null; body: Record<string, unknown> }> = [];
    let status = 200;
    const handler = createRelayHandler({
      fetchFn: async (input, init) => {
        const hdrs = new Headers(init?.headers);
        calls.push({
          url: String(input),
          auth: hdrs.get('authorization'),
          body: JSON.parse(String(init?.body)) as Record<string, unknown>,
        });
        return new Response(status === 410 ? JSON.stringify({ reason: 'Unregistered' }) : '', { status });
      },
    });

    const okRes = await handler.fetch(
      new Request('https://relay.test/api/v1/push-relay/send', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          platform: 'ios',
          push_token: VALID_IOS_TOKEN,
          apns_sandbox: true,
          title: 'Rig offline',
          body: '7702-01 offline',
          interruption_level: 'time-sensitive',
          data: { type: 'alert', event: 'offline', count: 1, route: '/machines/rig-1' },
        }),
      }),
      env,
    );
    expect(okRes.status).toBe(200);
    expect(calls[0].url).toBe(`https://api.sandbox.push.apple.com/3/device/${VALID_IOS_TOKEN}`);
    expect(calls[0].auth).toMatch(/^bearer [A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/);
    expect(calls[0].body.route).toBe('/machines/rig-1');

    status = 410;
    const goneRes = await handler.fetch(
      new Request('https://relay.test/api/v1/push-relay/send', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          platform: 'ios',
          push_token: VALID_IOS_TOKEN,
          title: 'Rig offline',
          body: '7702-01 offline',
        }),
      }),
      env,
    );
    expect(goneRes.status).toBe(410);
  });

  it('exchanges real RS256 OAuth2 JWT for FCM and propagates 410', async () => {
    const env = await generateTestEnv();
    const seenUrls: string[] = [];
    let fcmStatus = 200;
    const handler = createRelayHandler({
      fetchFn: async (input) => {
        const url = String(input);
        seenUrls.push(url);
        if (url === 'https://oauth.test/token') {
          return new Response(JSON.stringify({ access_token: 'oauth-tok-1', expires_in: 3600 }), { status: 200 });
        }
        return new Response(
          fcmStatus === 404 ? JSON.stringify({ error: { status: 'UNREGISTERED' } }) : JSON.stringify({ name: 'ok' }),
          { status: fcmStatus },
        );
      },
    });

    const okRes = await handler.fetch(
      new Request('https://relay.test/api/v1/push-relay/send', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          platform: 'android',
          push_token: VALID_ANDROID_TOKEN,
          title: 'Rig recovered',
          body: '7702-01 back online',
          priority: 'HIGH',
          data: { type: 'alert', event: 'recovered', count: 1, route: '/machines/rig-1' },
        }),
      }),
      env,
    );
    expect(okRes.status).toBe(200);
    expect(seenUrls).toEqual([
      'https://oauth.test/token',
      'https://fcm.googleapis.com/v1/projects/oasis-test/messages:send',
    ]);

    fcmStatus = 404;
    const goneRes = await handler.fetch(
      new Request('https://relay.test/api/v1/push-relay/send', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          platform: 'android',
          push_token: VALID_ANDROID_TOKEN,
          title: 'Rig offline',
          body: 'gone',
        }),
      }),
      env,
    );
    expect(goneRes.status).toBe(410);
  });

  it('rate limits bursts per token', async () => {
    const env = await generateTestEnv();
    const fixedNow = Date.now();
    const handler = createRelayHandler({
      nowFn: () => fixedNow,
      fetchFn: async () => new Response('', { status: 200 }),
    });
    let hit429 = false;
    for (let i = 0; i < 12; i++) {
      const res = await handler.fetch(
        new Request('https://relay.test/api/v1/push-relay/send', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'CF-Connecting-IP': '1.2.3.4' },
          body: JSON.stringify({
            platform: 'ios',
            push_token: VALID_IOS_TOKEN,
            title: 'Burst',
            body: 'Msg',
          }),
        }),
        env,
      );
      if (res.status === 429) {
        hit429 = true;
        break;
      }
    }
    expect(hit429).toBe(true);
  });

  it('serves latest Android release metadata skipping non-APK releases and proxies APK downloads', async () => {
    const env = await generateTestEnv();
    const fakeSha = 'a'.repeat(64);
    const apkBytes = new Uint8Array([0x50, 0x4b, 0x03, 0x04, 1, 2, 3]);
    const handler = createRelayHandler({
      fetchFn: async (input) => {
        const u = String(input);
        if (u.endsWith('/releases?per_page=15')) {
          return new Response(
            JSON.stringify([
              {
                tag_name: 'server-v2.0.1',
                draft: false,
                prerelease: false,
                body: 'Server only',
                published_at: '2026-12-30T00:00:00Z',
                assets: [
                  {
                    name: 'oasis-server-linux-amd64.tar.gz',
                    browser_download_url: 'https://github.com/Avalonbtc/oasis/releases/download/server-v2.0.1/oasis-server-linux-amd64.tar.gz',
                    size: 1000,
                  },
                ],
              },
              {
                tag_name: 'mobile-v2.0.1-b12',
                draft: false,
                prerelease: false,
                body: 'Android auto update support',
                published_at: '2026-12-31T00:00:00Z',
                assets: [
                  {
                    name: 'Oasis-v2.0.1-b12-arm64.apk',
                    browser_download_url: 'https://github.com/Avalonbtc/oasis/releases/download/mobile-v2.0.1-b12/Oasis-v2.0.1-b12-arm64.apk',
                    size: apkBytes.byteLength,
                  },
                  {
                    name: 'oasis-android-manifest.json',
                    browser_download_url: 'https://github.com/Avalonbtc/oasis/releases/download/mobile-v2.0.1-b12/oasis-android-manifest.json',
                    size: 180,
                  },
                ],
              },
            ]),
            { status: 200 },
          );
        }
        if (u.endsWith('/oasis-android-manifest.json')) {
          return new Response(
            JSON.stringify({
              tag: 'mobile-v2.0.1-b12',
              version: '2.0.1',
              build_number: 12,
              sha256: fakeSha,
              size_bytes: apkBytes.byteLength,
              asset_name: 'Oasis-v2.0.1-b12-arm64.apk',
            }),
            { status: 200 },
          );
        }
        if (u.endsWith('/Oasis-v2.0.1-b12-arm64.apk')) {
          return new Response(apkBytes, {
            status: 200,
            headers: { 'Content-Length': String(apkBytes.byteLength) },
          });
        }
        return new Response('not found', { status: 404 });
      },
    });

    const latestRes = await handler.fetch(
      new Request('https://relay.test/api/v1/app/android/latest'),
      env,
    );
    expect(latestRes.status).toBe(200);
    const latest = (await latestRes.json()) as Record<string, unknown>;
    expect(latest.tag).toBe('mobile-v2.0.1-b12');
    expect(latest.version).toBe('2.0.1');
    expect(latest.build_number).toBe(12);
    expect(latest.sha256).toBe(fakeSha);
    expect(latest.download_url).toBe(
      'https://relay.test/api/v1/app/android/download?tag=mobile-v2.0.1-b12&asset=Oasis-v2.0.1-b12-arm64.apk',
    );

    const dlRes = await handler.fetch(
      new Request('https://relay.test/api/v1/app/android/download?tag=mobile-v2.0.1-b12'),
      env,
    );
    expect(dlRes.status).toBe(200);
    expect(dlRes.headers.get('Content-Type')).toBe('application/vnd.android.package-archive');
    expect(new Uint8Array(await dlRes.arrayBuffer())).toEqual(apkBytes);

    const missRes = await handler.fetch(
      new Request('https://relay.test/api/v1/app/android/download?tag=unknown'),
      env,
    );
    expect(missRes.status).toBe(404);
  });

  it('reuses cached APNs JWT even when PEM secret has trailing whitespace/newlines', async () => {
    const baseEnv = await generateTestEnv();
    const env = { ...baseEnv, APNS_PRIVATE_KEY_PEM: `${baseEnv.APNS_PRIVATE_KEY_PEM}\n  ` };
    const authHeaders: string[] = [];
    const fixedNow = Date.now();
    const handler = createRelayHandler({
      nowFn: () => fixedNow,
      fetchFn: async (_input, init) => {
        const hdrs = new Headers(init?.headers);
        authHeaders.push(hdrs.get('authorization') ?? '');
        return new Response('', { status: 200 });
      },
    });
    for (let i = 0; i < 2; i++) {
      const res = await handler.fetch(
        new Request('https://relay.test/api/v1/push-relay/send', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'CF-Connecting-IP': `10.0.0.${i + 1}` },
          body: JSON.stringify({
            platform: 'ios',
            push_token: VALID_IOS_TOKEN,
            title: 'Cache check',
            body: `msg-${i}`,
          }),
        }),
        env,
      );
      expect(res.status).toBe(200);
    }
    expect(authHeaders.length).toBe(2);
    expect(authHeaders[0]).toBe(authHeaders[1]);
  });

  it('propagates changelog and published_at from direct manifest fallback when GitHub API is rate limited', async () => {
    const env = await generateTestEnv();
    const fakeSha = 'b'.repeat(64);
    const handler = createRelayHandler({
      fetchFn: async (input) => {
        const u = String(input);
        if (u.includes('api.github.com/repos/')) {
          return new Response('rate limit', { status: 403 });
        }
        if (u.endsWith('/releases/latest/download/oasis-android-manifest.json')) {
          return new Response(
            JSON.stringify({
              tag: 'mobile-v2.0.0-b15',
              version: '2.0.0',
              build_number: 15,
              sha256: fakeSha,
              size_bytes: 20123456,
              asset_name: 'Oasis-v2.0.0-b15-arm64.apk',
              changelog: '- Swiss dashboard\n- Flight sheet CRUD',
              published_at: '2027-01-01T00:00:00Z',
            }),
            { status: 200 },
          );
        }
        return new Response('not found', { status: 404 });
      },
    });

    const res = await handler.fetch(
      new Request('https://relay.test/api/v1/app/android/latest'),
      env,
    );
    expect(res.status).toBe(200);
    const body = (await res.json()) as Record<string, unknown>;
    expect(body.tag).toBe('mobile-v2.0.0-b15');
    expect(body.changelog).toBe('- Swiss dashboard\n- Flight sheet CRUD');
    expect(body.published_at).toBe('2027-01-01T00:00:00Z');
  });
});
