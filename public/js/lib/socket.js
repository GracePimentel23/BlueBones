// public/js/lib/socket.js
//
// A WebSocket that reconnects by itself, waiting longer each time with some
// randomness, up to 10 seconds. Rejoins its room on every connect.

// websocket that reconnects on its own. joins a room every time it connects
// and sends { type, data } messages to the right handler
import { get } from './api.js';

// connectSocket opens the websocket and keeps it open. on every connect it
// joins the room again. on lists the handlers for each message type, onStatus
// is told when it connects or drops (for the connection dot)
export function connectSocket({ room, on = {}, onStatus = () => {} }) {
  let ws = null;
  let attempts = 0;
  let stopped = false;
  let timer = null;

  // open connects (wss on https) and sets up the open/message/close handlers.
  // only message types listed in `on` get handled, anything else is ignored
  function open() {
    const scheme = location.protocol === 'https:' ? 'wss' : 'ws';
    ws = new WebSocket(`${scheme}://${location.host}/ws`);

    ws.addEventListener('open', () => {
      attempts = 0;
      onStatus(true);
      send('room:join', { room });
    });

    ws.addEventListener('message', (event) => {
      let msg;
      try {
        msg = JSON.parse(event.data);
      } catch {
        return;
      }
      const handler = msg && typeof msg.type === 'string' && Object.hasOwn(on, msg.type) ? on[msg.type] : null;
      if (handler) handler(msg.data || {});
    });

    ws.addEventListener('close', () => {
      onStatus(false);
      if (stopped) {
        return;
      } else {
        attempts += 1;
        // after a couple fails check the session, a 401 sends us to login
        if (attempts === 3) get('/api/auth/me').catch(() => {});
        // backoff doubles each try up to 10s. the random bit keeps every open tab
        // from hitting the server at the same moment after a restart
        const delay = Math.min(10000, 400 * 2 ** attempts) + Math.random() * 300;
        timer = setTimeout(open, delay);
      }
    });
  }

  // send sends { type, data } if the socket is open. returns false if it isn't
  // so the caller can tell the user
  function send(type, data) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type, data }));
      return true;
    } else {
      return false;
    }
  }

  open();
  return {
    send,
    // connected is true while the socket is open (game.js polls when it isn't)
    get connected() {
      return !!ws && ws.readyState === WebSocket.OPEN;
    },
    // close stops it for good, no reconnecting
    close() {
      stopped = true;
      clearTimeout(timer);
      if (ws) ws.close(1000);
    },
  };
}
