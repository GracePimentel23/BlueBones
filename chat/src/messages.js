// chat/src/messages.js
//
// Checks every message from the browser: its shape, its size, a room name in
// the strict form lobby or game:<id>, that the user belongs in that room,
// and the rate limit. Then it saves and broadcasts it.

// handles messages from the browser. everything gets checked (shape, size,
// room membership, rate limit) before we save or broadcast it
import config from './config.js';
import * as db from './db.js';
import * as hub from './hub.js';
import * as presence from './presence.js';

// only 2 kinds of room: "lobby" or "game:<id>" (no leading zeros, so
// game:07 and game:7 can't be 2 different rooms). group 2 is the game id
const ROOM_RE = /^(lobby|game:([1-9][0-9]{0,9}))$/;
const lastChatAt = new Map(); // userId -> ms. per user so opening more tabs doesn't get around it

// error sends { code, message } back to just this socket
function error(ws, code, message) {
  hub.send(ws, 'error', { code, message });
}

// strip control chars (keep newlines/tabs) and trim
export function cleanBody(body) {
  return body.replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F]/g, '').trim();
}

// joinRoom handles "room:join". the room name has to match ROOM_RE, and a
// game room is only for that game's 2 players. joining the lobby also sends
// the current player list
async function joinRoom(ws, data) {
  const room = data && typeof data.room === 'string' ? data.room : '';
  const m = ROOM_RE.exec(room);
  if(!m) {
    return error(ws, 'BAD_ROOM', 'Unknown room.');
  } else {
    // game rooms are just for the 2 players, or anyone could read any game's chat
    if (m[2]) {
      const gameId = Number(m[2]);
      if (!(await db.isGamePlayer(gameId, ws.user.id))) {
        return error(ws, 'NOT_A_PLAYER', "You're not a player in this game.");
      }
    }
    hub.joinRoom(ws, room);
    hub.send(ws, 'room:joined', { room });
    if (room === 'lobby') await presence.sendTo(ws);
  }
}

// sendChat handles "chat:send". checks the shape, that you're in that room,
// length (1-500 chars) and the 1 per second limit, then saves it and sends
// it to everyone in the room
async function sendChat(ws, data) {
  if (!data || typeof data.room !== 'string' || typeof data.body !== 'string') {
    return error(ws, 'BAD_MESSAGE', 'Message needs a room and a body.');
  } else {
    // you can only post to the room you joined, and joining is where the
    // membership check happens
    if (data.room !== ws.room) {
      return error(ws, 'NOT_IN_ROOM', 'Join the room before sending messages to it.');
    } else {
      const body = cleanBody(data.body);
      if (body.length === 0) {
        return error(ws, 'EMPTY_MESSAGE', "Message can't be empty.");
      } else {
        // [...body] counts characters, not utf-16 units, so emoji count as 1
        if ([...body].length > config.maxMessageLength) {
          return error(ws, 'MESSAGE_TOO_LONG', `Messages can be at most ${config.maxMessageLength} characters.`);
        } else {
          const now = Date.now();
          if (now - (lastChatAt.get(ws.user.id) || 0) < config.chatIntervalMs) {
            return error(ws, 'RATE_LIMITED', "You're sending messages too fast.");
          } else {
            lastChatAt.set(ws.user.id, now);

            const gameMatch = ROOM_RE.exec(ws.room);
            const gameId = gameMatch[2] ? Number(gameMatch[2]) : null;
            const saved = await db.saveMessage(gameId ? 'game' : 'lobby', gameId, ws.user.id, body);
            // body goes out as plain data, the client only renders it with textContent
            hub.toRoom(ws.room, 'chat:message', {
              room: ws.room,
              id: saved.id,
              username: ws.user.username,
              body,
              sentAt: saved.sentAt,
            });
          }
        }
      }
    }
  }
}

const handlers = {
  'room:join': joinRoom,
  'chat:send': sendChat,
  ping: (ws) => hub.send(ws, 'pong', {}),
};

// handle is the entry point for every browser message. it has to be a text
// frame with json { type, data } and a type we know, otherwise it's rejected.
// errors inside a handler go back as SERVER_ERROR instead of crashing node
export async function handle(ws, raw, isBinary) {
  if (isBinary) {
    return error(ws, 'BAD_MESSAGE', 'Text frames only.');
  } else {
    let msg;
    try {
      msg = JSON.parse(raw.toString('utf8'));
    } catch {
      return error(ws, 'BAD_MESSAGE', 'Messages must be JSON.');
    }
    if (!msg || typeof msg !== 'object' || typeof msg.type !== 'string' || !Object.hasOwn(handlers, msg.type)) {
      return error(ws, 'UNKNOWN_TYPE', 'Unknown message type.');
    } else {
      try {
        await handlers[msg.type](ws, msg.data);
      } catch (err) {
        console.error(`handler ${msg.type}:`, err);
        error(ws, 'SERVER_ERROR', 'Something went wrong.');
      }
    }
  }
}
