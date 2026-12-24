import createClient from 'openapi-fetch';
import type { paths } from './schema.d.ts';

let csrfToken = '';
let serverOffsetMs = 0;

export function setCSRFToken(token: string) {
  csrfToken = token;
}

export function getCSRFToken(): string {
  return csrfToken;
}

export function getServerOffsetMs(): number {
  return serverOffsetMs;
}

/** Calibrate client clock offset against the server's X-Oasis-Time UTC header. */
export function calibrateServerClock(headerValue: string | null) {
  if (!headerValue) return;
  const serverMs = Date.parse(headerValue);
  if (Number.isFinite(serverMs)) {
    serverOffsetMs = serverMs - Date.now();
  }
}

/**
 * Generates a UUID v4 safely on non-HTTPS LAN origins (e.g. http://192.168.x.x)
 * where crypto.randomUUID may be undefined.
 */
export function safeRandomUUID(): string {
  const c = typeof globalThis !== 'undefined' ? globalThis.crypto : undefined;
  if (c && typeof c.randomUUID === 'function') {
    return c.randomUUID();
  }
  const bytes = new Uint8Array(16);
  if (c && typeof c.getRandomValues === 'function') {
    c.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i++) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

export const api = createClient<paths>({
  baseUrl: '',
  credentials: 'include',
});

api.use({
  onRequest({ request }) {
    const method = request.method.toUpperCase();
    if (csrfToken && (method === 'POST' || method === 'PUT' || method === 'PATCH' || method === 'DELETE')) {
      request.headers.set('X-CSRF-Token', csrfToken);
    }
    return request;
  },
  onResponse({ response }) {
    calibrateServerClock(response.headers.get('X-Oasis-Time'));
    return response;
  },
});
