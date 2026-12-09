// public/js/lib/ui.js
//
// DOM helpers that always use textContent, never innerHTML, so usernames and
// chat can't inject code. Also notifications, dialogs, the top bar and the
// connection indicator.

// dom helpers. always use textContent, never innerHTML, so usernames and
// chat can't inject html
import { post } from './api.js';

// el builds an element: el('div', { class, text, onclick, dataset }, ...children).
// text and string children go in as text nodes, so they can never become html
export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === false || v == null) {
      continue;
    } else if (k === 'class') node.className = v;
    else if (k === 'text') node.textContent = v;
    else if (k.startsWith('on') && typeof v === 'function') node.addEventListener(k.slice(2), v);
    else if (k === 'dataset') Object.assign(node.dataset, v);
    else node.setAttribute(k, v === true ? '' : v);
  }
  for (const c of children) {
    if (c == null || c === false) {
      continue;
    } else {
      node.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
  }
  return node;
}

// $ is a short querySelector
export const $ = (sel, root = document) => root.querySelector(sel);

// toast shows a small message in the corner that goes away after ms.
// kind is info, good, warn or error
export function toast(message, kind = 'info', ms = 3800) {
  const box = $('#toasts');
  if (!box) {
    return;
  } else {
    const t = el('div', { class: `toast toast-${kind}`, text: message });
    box.append(t);
    requestAnimationFrame(() => t.classList.add('show'));
    setTimeout(() => {
      t.classList.remove('show');
      setTimeout(() => t.remove(), 300);
    }, ms);
  }
}

// formatTime shows a timestamp as a local time like 3:05 PM
export function formatTime(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return '';
  } else {
    return d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  }
}

// formatDate shows the time for today, otherwise a short date like Dec 9
export function formatDate(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return '';
  } else {
    const today = new Date();
    if (d.toDateString() === today.toDateString()) {
      return formatTime(iso);
    } else {
      return d.toLocaleDateString([], { month: 'short', day: 'numeric' });
    }
  }
}

// pageData reads the user id, username and game id the server put on <body>
export function pageData() {
  const ds = document.body.dataset;
  return {
    userId: Number(ds.userId) || 0,
    username: ds.username || '',
    gameId: Number(ds.gameId) || 0,
  };
}

// top bar on every page: logout + connection status
export function initTopbar() {
  $('#logout')?.addEventListener('click', async () => {
    try {
      await post('/api/auth/logout');
    } finally {
      window.location.assign('/login');
    }
  });
}

// setConnected shows the "reconnecting" badge while the socket is down
export function setConnected(ok) {
  const s = $('#conn-status');
  if (s) s.hidden = ok;
}

// openDialog opens a <dialog> as a modal (does nothing if it's already open)
export function openDialog(d) {
  if (!d.open) d.showModal();
}

// closeDialog closes a <dialog> if it's open
export function closeDialog(d) {
  if (d.open) d.close();
}
