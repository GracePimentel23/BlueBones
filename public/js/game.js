// public/js/game.js
//
// Keeps the board in sync with the server; sends moves, draws, passes and
// forfeits; handles 403, 409 and 422 errors; shows the result screen.
// Fetches the new state when a WebSocket nudge arrives, and checks every 3
// seconds instead if the socket is down.

// game page: keeps the board synced with the server and sends moves.
// node sends a "game:updated" nudge over the socket and then we fetch the
// new state. if the socket is down we poll instead
import { get, post } from './lib/api.js';
import { connectSocket } from './lib/socket.js';
import { mountChat } from './lib/chat.js';
import { $, el, toast, pageData, initTopbar, setConnected, openDialog, closeDialog } from './lib/ui.js';
import { svgEl, ensureDefs, faceTile } from './lib/tiles.js';
import { Board } from './board.js';

const { userId, username, gameId } = pageData();
const base = `/api/games/${gameId}`;

let state = null;
let busy = false;
let resultShown = false;
let loading = null;

const banner = $('#turn-banner');
const drawBtn = $('#btn-draw');
const passBtn = $('#btn-pass');
const forfeitBtn = $('#btn-forfeit');

initTopbar();

const board = new Board($('#board'), {
  onPlay: (tileId, side) => act('moves', { tileId, side }),
  onDraw: () => draw(),
  onIllegal: (msg) => toast(msg, 'warn'),
});

// State

// load gets the latest state from the server and draws it. a 403/404 means
// you're not in this game anymore, so it goes back to the lobby
async function load() {
  // if a socket nudge and a poll land at the same time, only refresh once
  if (loading) {
    return loading;
  } else {
    loading = get(`${base}/state`)
      .then((res) => apply(res.game))
      .catch((err) => {
        if (err.status === 403 || err.status === 404) window.location.assign('/lobby');
        else toast(err.message, 'error');
      })
      .finally(() => { loading = null; });
    return loading;
  }
}

// apply draws a new state. an older version than what's on screen is ignored
// (responses can come back out of order), unless force is set
function apply(game, { force = false } = {}) {
  if (!force && state && game.version < state.version) {
    return;
  } else { // ignore stale responses
    // console.log('new state', game);
    const prev = state;
    state = game;
    board.setState(game, userId);
    updateChrome(prev);
    if (game.status === 'finished') showResult();
  }
}

// updateChrome updates everything around the board: names, counts, the turn
// banner, which buttons are enabled, and a toast for what the opponent just did
function updateChrome(prev) {
  const g = state;
  const myTurn = g.status === 'active' && g.currentTurnUserId === userId;
  const noPlay = g.you.playableTileIds.length === 0;

  $('#opp-name').textContent = g.opponent.username;
  $('#opp-count').textContent = g.opponent.handCount;
  $('#you-pips').textContent = g.you.pips;
  $('#bone-count').textContent = g.boneyardCount;
  $('#seat-you').classList.toggle('active', myTurn);
  $('#seat-opp').classList.toggle('active', g.status === 'active' && !myTurn);

  drawBtn.disabled = busy || !(myTurn && noPlay && g.boneyardCount > 0);
  passBtn.disabled = busy || !(myTurn && noPlay && g.boneyardCount === 0);
  drawBtn.classList.toggle('pulse', !drawBtn.disabled);
  passBtn.classList.toggle('pulse', !passBtn.disabled);
  forfeitBtn.hidden = g.status !== 'active';

  banner.className = 'turn-banner';
  if (g.status === 'finished') {
    banner.textContent = 'Game over';
    banner.classList.add('over');
  } else if (myTurn) {
    banner.classList.add('mine');
    if (g.board.length === 0) banner.textContent = 'Your turn: you open the game';
    else if (!noPlay) banner.textContent = 'Your turn: play a tile';
    else if (g.boneyardCount > 0) banner.textContent = 'Your turn: no match, draw from the boneyard';
    else banner.textContent = 'Your turn: no match and the boneyard is empty, pass';
  } else {
    banner.classList.add('theirs');
    banner.textContent = `Waiting for ${g.opponent.username}…`;
  }

  // tell the player what the other person just did
  // TODO maybe play a little sound when its your turn?
  const la = g.lastAction;
  if (prev && la && la.userId !== userId && (!prev.lastAction || la.number > prev.lastAction.number)) {
    const who = g.opponent.username;
    if (la.action === 'draw') toast(`${who} drew a tile.`, 'info', 2200);
    if (la.action === 'pass') toast(`${who} couldn't play and passed.`, 'info');
  }
  if (myTurn && prev && prev.currentTurnUserId !== userId && 'vibrate' in navigator) {
    navigator.vibrate?.(40);
  }
}

// actions

// setBusy locks the board and buttons while a request is in flight so you
// can't double click a move
function setBusy(b) {
  busy = b;
  board.locked = b;
  if (state) updateChrome(null);
}

// act sends a move or pass with the version we're looking at, then draws
// the server's answer
async function act(path, body = {}) {
  if (busy || !state) {
    return;
  } else {
    setBusy(true);
    try {
      // send the version we're looking at. if the board changed, the server
      // answers STALE_STATE and handleError reloads
      const res = await post(`${base}/${path}`, { ...body, version: state.version });
      apply(res.game);
    } catch (err) {
      handleError(err, body.tileId);
    } finally {
      setBusy(false);
    }
  }
}

// draw takes a tile from the boneyard and says what you got (and if it fits)
async function draw() {
  if (busy || !state) {
    return;
  } else {
    setBusy(true);
    try {
      const res = await post(`${base}/draw`, { version: state.version });
      apply(res.state.game);
      const t = res.drawnTile;
      const fits = res.state.game.you.playableTileIds.includes(t.tileId);
      toast(fits ? `You drew ${t.a}|${t.b}. It fits!` : `You drew ${t.a}|${t.b}.`, fits ? 'good' : 'info', 2200);
    } catch (err) {
      handleError(err);
    } finally {
      setBusy(false);
    }
  }
}

// handleError shows the error and shakes the tile. if the board was out of
// date or it isn't our turn anymore, reload the real state
function handleError(err, tileId) {
  toast(err.message, err.status === 409 ? 'info' : 'warn');
  if (tileId) board.shake(tileId);
  // out of date or the game moved on, resync with the server
  if (err.code === 'STALE_STATE' || err.code === 'GAME_OVER' || err.code === 'NOT_YOUR_TURN') load();
}

drawBtn.addEventListener('click', draw);
passBtn.addEventListener('click', () => act('pass'));

const confirmDialog = $('#confirm-dialog');
forfeitBtn.addEventListener('click', () => openDialog(confirmDialog));
$('#confirm-no').addEventListener('click', () => closeDialog(confirmDialog));
$('#confirm-yes').addEventListener('click', async () => {
  closeDialog(confirmDialog);
  try {
    const res = await post(`${base}/forfeit`);
    apply(res.game);
  } catch (err) {
    handleError(err);
  }
});

// result

// result text from your point of view
function resultText(g, won) {
  const opp = g.opponent.username;
  if (g.winnerId == null) {
    return 'Nobody could move and both hands had the same number of pips.';
  } else {
    const pts = `${g.winnerPoints} point${g.winnerPoints === 1 ? '' : 's'}`;
    const how = {
      domino: won ? 'You played your last tile.' : `${opp} played their last tile.`,
      blocked: `Nobody could move, so the lighter hand wins.`,
      forfeit: won ? `${opp} ended the game.` : 'You ended the game.',
    }[g.endReason] || '';
    return `${how} ${won ? 'You score' : `${opp} scores`} ${pts}.`;
  }
}

// miniHand draws a small row of face up tiles for the end of game dialog
function miniHand(label, tiles) {
  if (tiles.length === 0) {
    return el('div', { class: 'mini-hand-wrap' }, el('span', { class: 'small muted', text: label }),
      el('span', { class: 'mini-empty', text: 'No tiles left' }));
  } else {
    const svg = svgEl('svg', { viewBox: `0 0 ${Math.max(1, tiles.length) * 38 + 8} 74`, class: 'mini-hand', role: 'img' });
    svg.setAttribute('aria-label', `${label}: ${tiles.map((t) => `${t.a}|${t.b}`).join(', ') || 'no tiles'}`);
    ensureDefs(svg);
    tiles.forEach((t, i) => {
      const g = faceTile(t.a, t.b);
      g.setAttribute('transform', `translate(${23 + i * 38} 37) rotate(90)`);
      svg.append(g);
    });
    return el('div', { class: 'mini-hand-wrap' }, el('span', { class: 'small muted', text: label }), svg);
  }
}

// showResult opens the game over dialog once: who won, why, the points, and
// both hands
function showResult() {
  if (resultShown) {
    return;
  } else {
    resultShown = true;
    showBackButton();
    const g = state;
    const won = g.winnerId === userId;
    const drawGame = g.winnerId == null;

    $('#result-title').textContent = drawGame ? "It's a draw" : won ? 'You win!' : 'You lost';
    const icon = $('#result-icon');
    icon.className = `result-icon ${drawGame ? 'draw' : won ? 'win' : 'loss'}`;
    icon.textContent = drawGame ? '=' : won ? '★' : '-';
    $('#result-detail').textContent = resultText(g, won);

    const hands = $('#result-hands');
    hands.replaceChildren(
      miniHand(`${g.opponent.username}'s hand (${g.opponent.pips ?? 0} pips)`, g.opponent.hand || []),
      miniHand(`Your hand (${g.you.pips} pips)`, g.you.hand),
    );
    setTimeout(() => openDialog($('#result-dialog')), 650); // let the last tile land first
  }
}

// once the game ends the controls turn into a back to lobby button
function showBackButton() {
  const back = el('a', { class: 'btn btn-primary', href: '/lobby', text: 'Back to lobby' });
  $('.controls').replaceChildren(back);
  $('#help').hidden = true;
}

$('#result-stay').addEventListener('click', () => closeDialog($('#result-dialog')));

// live updates

let chat;
const socket = connectSocket({
  room: `game:${gameId}`,
  onStatus: (ok) => {
    setConnected(ok);
    if (ok) {
      load();
      chat?.resync();
    }
  },
  on: {
    'game:updated': (d) => {
      if (d.gameId === gameId && (!state || d.version > state.version)) load();
    },
    'game:ended': (d) => {
      if (d.gameId === gameId) load();
    },
    'chat:message': (m) => chat?.receive(m),
    error: (e) => toast(e.message, 'warn'),
  },
});

chat = mountChat($('#chat'), {
  room: `game:${gameId}`,
  historyUrl: `/api/chat/games/${gameId}/messages`,
  me: username,
  getSocket: () => socket,
});

// polling backup: every 3s while the socket is down, and a slower check
// while it's up in case we missed a notification
let ticks = 0;
setInterval(() => {
  ticks += 1;
  if (state && state.status === 'finished') {
    return;
  } else if (!socket.connected || ticks % 5 === 0) load();
}, 3000);

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible') load();
});

load();
