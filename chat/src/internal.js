// chat/src/internal.js
//
// The /internal/notify endpoint Go calls. Only listens on localhost, needs
// the secret, and only accepts a fixed list of event types. Go's proxy never
// forwards requests to it.

// internal endpoint go calls after it saves something so the right players
// find out right away. only listens on 127.0.0.1 and needs the shared secret.
// the go proxy only forwards /ws, never this
import { internalSecretOk } from './auth.js';
import * as hub from './hub.js';
import * as presence from './presence.js';

// the only events go can push. even with the secret, this can't be used to
// send some made up message type to browsers
const ALLOWED_EVENTS = new Set([
  'challenge:received',
  'challenge:updated',
  'game:updated',
  'game:ended',
]);
const MAX_BODY = 16 * 1024;

// reply sends a small json answer back to go
function reply(res, status, body) {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(body));
}

// handleInternal is POST /internal/notify from go. checks the secret, reads
// the json (16 KB max), then either resends the lobby list or pushes an
// allowed event to the given users. anything else gets a 4xx
export function handleInternal(req, res) {
  if (req.method !== 'POST' || req.url !== '/internal/notify') {
    return reply(res, 404, { error: 'not found' });
  } else if (!internalSecretOk(req.headers['x-internal-secret'])) {
    return reply(res, 403, { error: 'forbidden' });
  } else {
    // count bytes as they come in and cut it off early, instead of buffering
    // a huge body and checking at the end
    let size = 0;
    const chunks = [];
    req.on('data', (c) => {
      size += c.length;
      if (size > MAX_BODY) {
        reply(res, 413, { error: 'too large' });
        req.destroy();
        return;
      } else {
        chunks.push(c);
      }
    });
    req.on('end', async () => {
      if (res.writableEnded) {
        return;
      } else {
        let body;
        try {
          body = JSON.parse(Buffer.concat(chunks).toString('utf8'));
        } catch {
          return reply(res, 400, { error: 'bad json' });
        }
        try {
          if (body.refreshPresence) {
            await presence.broadcast();
          }
          if (body.type) {
            const ids = Array.isArray(body.userIds) ? body.userIds.filter(Number.isInteger) : [];
            if (!ALLOWED_EVENTS.has(body.type) || ids.length === 0) {
              return reply(res, 400, { error: 'bad event' });
            } else {
              hub.toUsers(ids, body.type, body.data ?? {});
            }
          }
          reply(res, 200, { ok: true });
        } catch (err) {
          console.error('internal notify:', err);
          reply(res, 500, { error: 'server error' });
        }
      }
    });
  }
}
