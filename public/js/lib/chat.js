// public/js/lib/chat.js
//
// The chat panel. History comes from the REST API; new messages arrive over
// the socket.

// chat panel for the lobby and game page. history comes from the rest api,
// new messages come in over the websocket
import { get } from './api.js';
import { el, formatTime, toast } from './ui.js';

const MAX_LEN = 500;

// mountChat builds the chat panel inside root and loads the history. returns
// receive() for new messages from the socket and resync() for after a
// reconnect. messages are sent over the socket, not the rest api
export function mountChat(root, { room, historyUrl, me, getSocket }) {
  const list = el('ol', { class: 'chat-list', 'aria-live': 'polite', 'aria-label': 'Messages' });
  const older = el('button', { type: 'button', class: 'btn btn-ghost btn-xs chat-older', text: 'Load older messages', hidden: true });
  const input = el('input', {
    type: 'text', maxlength: String(MAX_LEN), placeholder: 'Say something…', 'aria-label': 'Message', autocomplete: 'off',
  });
  const counter = el('span', { class: 'chat-count', 'aria-hidden': 'true' });
  const sendBtn = el('button', { type: 'submit', class: 'btn btn-primary btn-sm', text: 'Send' });
  const form = el('form', { class: 'chat-form' }, input, counter, sendBtn);
  const scroller = el('div', { class: 'chat-scroll' }, older, list);
  root.append(scroller, form);

  // message ids we already showed. the socket and a history reload can
  // deliver the same message, this keeps it from showing twice
  const seen = new Set();
  let oldestId = 0;

  // el() sets text with textContent, so whatever someone typed shows up
  // as text and never runs as html
  function row(m) {
    const mine = m.username === me;
    return el('li', { class: `chat-msg${mine ? ' mine' : ''}`, dataset: { id: String(m.id) } },
      el('div', { class: 'chat-meta' },
        el('span', { class: 'chat-user', text: m.username }),
        el('time', { datetime: m.sentAt, text: formatTime(m.sentAt) })),
      el('div', { class: 'chat-body', text: m.body }));
  }

  // nearBottom is true if the list is scrolled to (or close to) the end
  function nearBottom() {
    return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 60;
  }

  // append adds a new message at the bottom, skipping ones already shown. only
  // scrolls down if you were already at the bottom, or if it's your own message
  function append(m) {
    if (seen.has(m.id)) {
      return;
    } else {
      seen.add(m.id);
      const stick = nearBottom();
      list.append(row(m));
      if (stick || m.username === me) scroller.scrollTop = scroller.scrollHeight;
    }
  }

  // loadHistory loads 50 messages from before the given id (or the newest 50)
  // and puts them on top, keeping your scroll position when loading older ones
  async function loadHistory(before = 0) {
    const url = before ? `${historyUrl}?limit=50&before=${before}` : `${historyUrl}?limit=50`;
    const { messages } = await get(url);
    const prevHeight = scroller.scrollHeight;
    const frag = document.createDocumentFragment();
    // api gives newest first so flip it, oldest on top
    for (const m of messages.slice().reverse()) {
      if (seen.has(m.id)) {
        continue;
      } else {
        seen.add(m.id);
        frag.append(row(m));
      }
    }
    list.prepend(frag);
    if (messages.length) oldestId = messages[messages.length - 1].id;
    older.hidden = messages.length < 50;
    if (before) scroller.scrollTop = scroller.scrollHeight - prevHeight;
    else scroller.scrollTop = scroller.scrollHeight;
  }

  older.addEventListener('click', () => loadHistory(oldestId).catch((e) => toast(e.message, 'error')));

  // updateCounter shows how many characters are left once you get close to 500
  function updateCounter() {
    const left = MAX_LEN - [...input.value].length;
    counter.textContent = left < 80 ? String(left) : '';
  }
  input.addEventListener('input', updateCounter);

  form.addEventListener('submit', (e) => {
    e.preventDefault();
    const body = input.value.trim();
    if (!body) {
      return;
    } else if (!getSocket().send('chat:send', { room, body })) {
      toast('Chat is reconnecting. Try again in a moment.', 'error');
      return;
    } else {
      input.value = '';
      updateCounter();
    }
  });

  loadHistory().catch((e) => toast(e.message, 'error'));

  return {
    // receive shows a message from the socket if it's for this room
    receive(m) {
      if (m.room === room) append(m);
    },
    // after reconnecting, grab anything we missed
    resync() {
      get(`${historyUrl}?limit=50`)
        .then(({ messages }) => messages.slice().reverse().forEach(append))
        .catch(() => {});
    },
  };
}
