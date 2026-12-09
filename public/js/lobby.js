// public/js/lobby.js
//
// Shows the player list; sends, receives and answers challenges with a
// countdown before they expire; loads stats, the leaderboard and history;
// brings back pending challenge dialogs if you reload.

// lobby page: who's online, challenges, chat, stats, history
import { get, post, put, del } from './lib/api.js';
import { connectSocket } from './lib/socket.js';
import { mountChat } from './lib/chat.js';
import { $, el, toast, formatDate, pageData, initTopbar, setConnected, openDialog, closeDialog } from './lib/ui.js';

const { userId, username } = pageData();

initTopbar();

let players = [];
let outgoing = null;  // { id, opponent, expiresAt }
let incoming = null;  // { id, from, expiresAt }
let historyPage = 1;
let historyPages = 1;

// ---- Players ----

// renderPlayers redraws the online list (minus me). players in a game get no
// button, and every button is disabled while I'm waiting on a challenge
function renderPlayers() {
  const list = $('#player-list');
  const others = players.filter((p) => p.id !== userId);
  $('#online-count').textContent = String(others.length);
  $('#players-empty').hidden = others.length > 0;

  list.replaceChildren(...others.map((p) => {
    const waiting = outgoing && outgoing.opponent.id === p.id;
    const busyPlayer = p.status === 'in_game';
    const btn = el('button', {
      type: 'button',
      class: 'btn btn-primary btn-sm',
      text: waiting ? 'Waiting…' : 'Challenge',
      disabled: busyPlayer || !!outgoing,
      'aria-label': `Challenge ${p.username}`,
      onclick: () => challenge(p),
    });
    return el('li', { class: `player ${busyPlayer ? 'busy' : ''}` },
      el('span', { class: 'avatar', 'aria-hidden': 'true', text: p.username.slice(0, 1).toUpperCase() }),
      el('span', { class: 'player-name' },
        el('strong', { text: p.username }),
        el('span', { class: `status ${p.status}`, text: busyPlayer ? 'In a game' : 'Available' })),
      busyPlayer ? null : btn);
  }));
}

// loadPlayers gets the online list over the rest api. normally the socket
// pushes it, this is for the first load and when the socket is down
async function loadPlayers() {
  try {
    const res = await get('/api/lobby/players');
    players = res.players;
    renderPlayers();
  } catch (err) {
    toast(err.message, 'error');
  }
}

// ---- Challenges ----

let outgoingTimer = null;
let incomingTimer = null;

// secondsLeft is how many seconds until the challenge expires (0-60)
function secondsLeft(expiresAt) {
  const ms = new Date(expiresAt).getTime() - Date.now();
  return Math.max(0, Math.min(60, Math.ceil(ms / 1000)));
}

// challenge sends a challenge to player p and shows the "waiting" bar. if it
// fails (they just went busy etc) the list gets refreshed
async function challenge(p) {
  try {
    const { challenge: c } = await post('/api/challenges', { opponentId: p.id });
    showOutgoing({ id: c.id, opponent: c.opponent, expiresAt: c.expiresAt });
  } catch (err) {
    toast(err.message, 'warn');
    loadPlayers();
  }
}

// showOutgoing shows the "waiting for X" bar with a countdown, and hides it
// when time runs out
function showOutgoing(c) {
  outgoing = c;
  $('#outgoing-text').textContent = `Waiting for ${c.opponent.username} to answer…`;
  $('#outgoing').hidden = false;
  clearInterval(outgoingTimer);
  const tick = () => {
    const s = secondsLeft(c.expiresAt);
    $('#outgoing-timer').textContent = `${s}s`;
    if (s <= 0) clearOutgoing();
  };
  tick();
  outgoingTimer = setInterval(tick, 500);
  renderPlayers();
}

// clearOutgoing hides the waiting bar and turns the challenge buttons back on
function clearOutgoing() {
  outgoing = null;
  clearInterval(outgoingTimer);
  $('#outgoing').hidden = true;
  renderPlayers();
}


$('#outgoing-cancel').addEventListener('click', async () => {
  if(!outgoing) {
    return;
  } else {
    const id = outgoing.id;
    clearOutgoing();
    try {
      await del(`/api/challenges/${id}`);
    } catch (err) {
      if (err.code !== 'CHALLENGE_CLOSED') toast(err.message, 'warn');
    }
  }
});

const dialog = $('#challenge-dialog');

// showIncoming opens the "X challenges you!" dialog with a countdown bar
function showIncoming(c) {
  incoming = c;
  $('#challenge-title').textContent = `${c.from.username} challenges you!`;
  clearInterval(incomingTimer);
  const total = Math.max(1, secondsLeft(c.expiresAt))
  const tick = () => {
    const s = secondsLeft(c.expiresAt);
    $('#challenge-timer').textContent = String(s);
    $('#challenge-bar').style.width = `${(s / total) * 100}%`;
    if (s <= 0) clearIncoming();
  };
  tick();
  incomingTimer = setInterval(tick, 250);
  openDialog(dialog);
}

// clearIncoming stops the countdown and closes the dialog
function clearIncoming() {
  incoming = null;
  clearInterval(incomingTimer);
  closeDialog(dialog);
}

// answer accepts or declines the challenge that's showing. accepting goes
// straight to the new game
async function answer(action) {
  if (!incoming) {
    return;
  } else {
    const c = incoming;
    clearIncoming();
    try {
      const res = await put(`/api/challenges/${c.id}`, { action });
      if (action === 'accept' && res.gameId) window.location.assign(`/game/${res.gameId}`);
    } catch (err) {
      toast(err.message, 'warn');
    }
  }
}

$('#challenge-accept').addEventListener('click', () => answer('accept'));
$('#challenge-decline').addEventListener('click', () => answer('decline'));
dialog.addEventListener('cancel', (e) => {
  e.preventDefault(); // Esc declines instead of silently hiding the dialog
  answer('decline');
});

// onChallengeUpdated handles the "challenge:updated" event: accepted goes to
// the game, anything else closes the matching bar or dialog with a message
function onChallengeUpdated(d) {
  if (d.status === 'accepted' && d.gameId) {
    window.location.assign(`/game/${d.gameId}`);
    return;
  } else {
    if (outgoing && outgoing.id === d.challengeId) {
      const who = outgoing.opponent.username;
      clearOutgoing();
      if (d.status === 'declined') toast(`${who} declined your challenge.`, 'info');
      if (d.status === 'expired') toast(`${who} didn't answer in time.`, 'info');
      if (d.status === 'cancelled') toast(`Challenge to ${who} was cancelled.`, 'info');
    }
    if (incoming && incoming.id === d.challengeId) {
      const who = incoming.from.username;
      clearIncoming();
      if (d.status === 'cancelled') toast(`${who} cancelled the challenge.`, 'info');
      if (d.status === 'expired') toast(`The challenge from ${who} expired.`, 'info');
    }
  }
}

// loadPending brings back an open challenge after a reload or reconnect
async function loadPending() {
  try {
    const res = await get('/api/challenges');
    if (res.incoming.length && !incoming) showIncoming(res.incoming[0]);
    if (res.outgoing.length && !outgoing) {
      const c = res.outgoing[0];
      showOutgoing({ id: c.id, opponent: c.to, expiresAt: c.expiresAt });
    }
  } catch {
    // shown elsewhere
  }
}

// ---- Stats, leaderboard, history ----

// loadStats fills in my stats card (games, wins, win rate...)
async function loadStats() {
  try {
    const s = await get(`/api/users/${userId}/stats`);
    for (const dd of document.querySelectorAll('#stats [data-stat]')) {
      const k = dd.dataset.stat;
      dd.textContent = k === 'winRate' ? `${Math.round(s.winRate * 100)}%` : String(s[k]);
    }
  } catch {
    // non-critical
  }
}

// loadLeaderboard shows the top 10, with my row highlighted
async function loadLeaderboard() {
  try {
    const { players: rows } = await get('/api/leaderboard?limit=10');
    $('#leaderboard-empty').hidden = rows.length > 0;
    $('#leaderboard').replaceChildren(...rows.map((r, i) => el('li', { class: r.username === username ? 'me' : '' },
      el('span', { class: 'rank', text: String(i + 1) }),
      el('span', { class: 'lb-name', text: r.username }),
      el('span', { class: 'lb-stat', text: `${r.wins} W · ${Math.round(r.winRate * 100)}%` }))));
  } catch {
    // non-critical
  }
}

const REASON = { domino: 'domino', blocked: 'blocked', forfeit: 'forfeit' };

// loadHistory shows one page of my finished games and updates the page buttons
async function loadHistory(page = historyPage) {
  try {
    const h = await get(`/api/users/${userId}/history?page=${page}`);
    historyPage = h.page;
    historyPages = h.totalPages;
    $('#history-empty').hidden = h.games.length > 0;
    $('#hist-page').textContent = `${h.page}/${h.totalPages}`;
    $('#hist-prev').disabled = h.page <= 1;
    $('#hist-next').disabled = h.page >= h.totalPages;
    $('#history').replaceChildren(...h.games.map((g) => el('li', { class: `hist ${g.result}` },
      el('span', { class: 'hist-result', text: g.result === 'win' ? 'W' : g.result === 'loss' ? 'L' : 'D' }),
      el('span', { class: 'hist-main' },
        el('strong', { text: `vs ${g.opponent}` }),
        el('span', { class: 'small muted', text: `${REASON[g.endReason] || g.endReason}${g.result === 'win' ? ` · +${g.points}` : ''}` })),
      el('time', { class: 'small muted', datetime: g.endedAt, text: formatDate(g.endedAt) }))));
  } catch {
    // non-critical
  }
}

$('#hist-prev').addEventListener('click', () => historyPage > 1 && loadHistory(historyPage - 1));
$('#hist-next').addEventListener('click', () => historyPage < historyPages && loadHistory(historyPage + 1));

// ---- Socket ----

let chat;
const socket = connectSocket({
  room: 'lobby',
  onStatus: (ok) => {
    setConnected(ok);
    if (ok) {
      loadPending();
      chat?.resync();
    }
  },
  on: {
    'lobby:presence': (d) => {
      players = d.players;
      renderPlayers();
    },
    'challenge:received': (d) => showIncoming({ id: d.challengeId, from: d.from, expiresAt: d.expiresAt }),
    'challenge:updated': onChallengeUpdated,
    'chat:message': (m) => chat?.receive(m),
    error: (e) => toast(e.message, 'warn'),
  },
});

chat = mountChat($('#chat'), {
  room: 'lobby',
  historyUrl: '/api/chat/lobby/messages',
  me: username,
  getSocket: () => socket,
});

// Fallback while the socket is down.
setInterval(() => {
  if (!socket.connected) {
    loadPlayers();
    loadPending();
  }
}, 5000);
setInterval(loadLeaderboard, 30000);

loadPlayers();
loadPending();
loadStats();
loadLeaderboard();
loadHistory(1);
