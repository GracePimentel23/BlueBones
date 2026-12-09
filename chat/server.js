// chat/server.js
//
// Entry point. Handles the WebSocket upgrade itself and checks the path, the
// Origin and the session before the connection opens. A bad request gets a
// plain HTTP error and never gets a socket. Also shuts down cleanly when
// stopped.

// bluebones socket service: lobby chat, game chat, who's online, and live
// game updates. run it with: node chat/server.js
import http from 'node:http';
import { WebSocketServer } from 'ws';
import config from './src/config.js';
import { authenticate, originAllowed } from './src/auth.js';
import * as db from './src/db.js';
import * as hub from './src/hub.js';
import * as presence from './src/presence.js';
import { handle } from './src/messages.js';
import { handleInternal } from './src/internal.js';

const server = http.createServer(handleInternal);
const wss = new WebSocketServer({ noServer: true, maxPayload: config.maxFrameBytes });

// reject answers a bad upgrade with a plain http error and closes the
// connection, so it never becomes a websocket
function reject(socket, status, text) {
  socket.write(`HTTP/1.1 ${status} ${text}\r\nConnection: close\r\nContent-Length: 0\r\n\r\n`);
  socket.destroy();
}

// origin + session get checked before the handshake finishes, so a bad
// request gets a plain http error and never has an open socket
server.on('upgrade', async (req, socket, head) => {
  socket.on('error', () => socket.destroy());
  if (new URL(req.url, 'http://x').pathname !== '/ws') {
    return reject(socket, 404, 'Not Found');
  } else if (!originAllowed(req)) {
    return reject(socket, 403, 'Forbidden');
  } else {
    let user;
    try {
      user = await authenticate(req);
    } catch (err) {
      console.error('ws auth:', err.message);
      return reject(socket, 500, 'Internal Server Error');
    }
    if (!user) {
      return reject(socket, 401, 'Unauthorized');
    } else {
      wss.handleUpgrade(req, socket, head, (ws) => {
        ws.user = user;
        wss.emit('connection', ws);
      });
    }
  }
});

wss.on('connection', async (ws) => {
  ws.isAlive = true;
  ws.room = null;
  hub.addSocket(ws);

  ws.on('pong', () => { ws.isAlive = true; });
  ws.on('message', (raw, isBinary) => handle(ws, raw, isBinary));
  ws.on('close', () => {
    if (hub.removeSocket(ws)) presence.disconnected(ws.user);
  });
  ws.on('error', () => ws.terminate());

  hub.send(ws, 'hello', { user: ws.user });
  try {
    await presence.connected(ws.user);
  } catch (err) {
    console.error('presence online:', err.message);
  }
});

// drop sockets that stop answering pings (closed laptop, wifi died, etc)
const heartbeat = setInterval(() => {
  for (const ws of hub.allSockets()) {
    if (!ws.isAlive) {
      ws.terminate();
      continue;
    } else {
      ws.isAlive = false;
      ws.ping();
    }
  }
}, config.heartbeatMs);

// start marks everyone offline (nobody is connected after a restart) and
// then starts listening
async function start() {
  await db.resetPresence(); // fresh start so nobody is connected yet
  server.listen(config.port, config.host, () => {
    console.log(`Dominoes socket service on http://${config.host}:${config.port}`);
  });
}

// shutdown closes every socket with "going away" (1001) so browsers reconnect
// on their own, then exits. gives up waiting after 2 seconds
function shutdown() {
  clearInterval(heartbeat);
  for (const ws of hub.allSockets()) ws.close(1001, 'Server shutting down');
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(0), 2000).unref();
}
process.on('SIGINT', shutdown);
process.on('SIGTERM', shutdown);

start().catch((err) => {
  console.error('startup failed:', err.message);
  process.exit(1);
});
