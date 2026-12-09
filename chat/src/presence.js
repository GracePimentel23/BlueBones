// chat/src/presence.js
//
// Who's online. Going offline waits a few seconds, so moving from the lobby
// to the game page doesn't make a player blink out of the list.

// who's online. you count as online as long as you have 1+ socket open.
// going offline waits a few secs so going from the lobby to the game page
// doesnt make you blink out of the list
import config from './config.js';
import * as db from './db.js';
import * as hub from './hub.js';

const pendingOffline = new Map(); // userId -> timeout

// connected runs when a user opens a socket. if they were about to be marked
// offline (just switching pages) that gets cancelled, otherwise they go
// online and the lobby gets the new list
export async function connected(user) {
  const timer = pendingOffline.get(user.id);
  if (timer) {
    clearTimeout(timer);
    pendingOffline.delete(user.id);
    return; // never went offline
  } else {
    await db.setOnline(user.id, true);
    await broadcast();
  }
}

// disconnected runs when a user's last socket closes. waits offlineGraceMs
// before marking them offline, in case they're just loading the next page
export function disconnected(user) {
  if (pendingOffline.has(user.id)) {
    return;
  } else {
    pendingOffline.set(user.id, setTimeout(async () => {
      pendingOffline.delete(user.id);
      if (hub.isConnected(user.id)) {
        return;
      } else {
        try {
          await db.setOnline(user.id, false);
          await broadcast();
        } catch (err) {
          console.error('presence offline:', err.message);
        }
      }
    }, config.offlineGraceMs));
  }
}

// broadcast sends the online list to everyone in the lobby room
export async function broadcast() {
  const players = await db.onlinePlayers();
  hub.toRoom('lobby', 'lobby:presence', { players });
}

// sendTo sends the online list to one socket (right after it joins the lobby)
export async function sendTo(ws) {
  const players = await db.onlinePlayers();
  hub.send(ws, 'lobby:presence', { players });
}
