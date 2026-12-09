// chat/src/auth.js
//
// Reads the session cookie, hashes it with SHA-256 and looks it up.
// originAllowed blocks cross-site WebSocket hijacking. internalSecretOk
// checks Go's shared secret.

// checks the websocket upgrade using the same session cookie go gives out.
// the db only has the sha-256 of the cookie so we hash it here too
import { createHash, timingSafeEqual } from 'node:crypto';
import config from './config.js';
import { sessionUser } from './db.js';

const COOKIE = 'sid';
const TOKEN_RE = /^[0-9a-f]{64}$/;

// readCookie pulls one cookie out of the Cookie header. null if it isn't there
export function readCookie(header, name) {
  if (!header) {
    return null;
  } else {
    for (const part of header.split(';')) {
      const i = part.indexOf('=');
      if (i > 0 && part.slice(0, i).trim() === name) {
        return part.slice(i + 1).trim();
      }
    }
    return null;
  }
}

// authenticate finds the user for the sid cookie. the cookie has to be 64 hex
// chars, gets hashed with sha-256, and the session can't be expired. returns
// null if anything is wrong
export async function authenticate(req) {
  const raw = readCookie(req.headers.cookie, COOKIE);
  if (!raw || !TOKEN_RE.test(raw)) {
    return null;
  } else {
    const hash = createHash('sha256').update(raw).digest('hex');
    return sessionUser(hash);
  }
}

// blocks cross-site websocket hijacking. browsers always send Origin on the
// handshake so it has to be one of ours
export function originAllowed(req) {
  const origin = req.headers.origin;
  return typeof origin === 'string' && config.allowedOrigins.includes(origin);
}

// internalSecretOk checks the X-Internal-Secret header from go. compared in
// constant time so the secret can't be guessed from timing
export function internalSecretOk(value) {
  if (typeof value !== 'string') {
    return false;
  } else {
    const a = Buffer.from(value);
    const b = Buffer.from(config.internalSecret);
    return a.length === b.length && timingSafeEqual(a, b);
  }
}
