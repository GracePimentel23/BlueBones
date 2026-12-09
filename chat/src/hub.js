// chat/src/hub.js
//
// Tracks which user each socket belongs to and which room it's in. Each
// socket is in exactly one room (lobby or one game), so chats never mix.

// keeps track of sockets: which user each one belongs to and which room it's
// in (lobby or a game). a socket is only ever in one room so lobby and game
// chat don't mix
import { WebSocket } from 'ws';

const byUser = new Map();  // userId -> Set<socket>
const byRoom = new Map();  // room   -> Set<socket>

// addSocket remembers which user this socket belongs to. one user can have a
// few sockets open (like 2 tabs)
export function addSocket(ws) {
  if (!byUser.has(ws.user.id)) byUser.set(ws.user.id, new Set());
  byUser.get(ws.user.id).add(ws);
}

// returns true if that was the user's last socket
export function removeSocket(ws) {
  leaveRoom(ws);
  const set = byUser.get(ws.user.id);
  if (!set) {
    return true;
  } else {
    set.delete(ws);
    if (set.size === 0) {
      byUser.delete(ws.user.id);
      return true;
    } else {
      return false;
    }
  }
}

// isConnected is true if the user has at least one socket open
export function isConnected(userId) {
  return byUser.has(userId);
}

// joinRoom moves the socket into a room, leaving its old one first
export function joinRoom(ws, room) {
  leaveRoom(ws);
  if (!byRoom.has(room)) byRoom.set(room, new Set());
  byRoom.get(room).add(ws);
  ws.room = room;
}

// leaveRoom takes the socket out of its room and drops the room once it's empty
function leaveRoom(ws) {
  if (!ws.room) {
    return;
  } else {
    const set = byRoom.get(ws.room);
    if (set) {
      set.delete(ws);
      if (set.size === 0) byRoom.delete(ws.room);
    }
    ws.room = null;
  }
}

// send sends { type, data } to one socket, skipping it if it's not open anymore
export function send(ws, type, data) {
  if (ws.readyState === WebSocket.OPEN) {
    ws.send(JSON.stringify({ type, data }));
  }
}

// toRoom sends to every socket in a room (lobby chat, game chat)
export function toRoom(room, type, data) {
  for (const ws of byRoom.get(room) || []) send(ws, type, data);
}

// toUsers sends to every socket these users have open, whatever room they're in
export function toUsers(userIds, type, data) {
  for (const id of userIds) {
    for (const ws of byUser.get(id) || []) send(ws, type, data);
  }
}

// allSockets is every open socket, used for the heartbeat and shutdown
export function allSockets() {
  const out = [];
  for (const set of byUser.values()) out.push(...set);
  return out;
}
