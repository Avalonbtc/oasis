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
});
