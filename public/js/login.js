// public/js/login.js
//
// Submits the login form and shows errors.

import { post } from './lib/api.js';
import { $ } from './lib/ui.js';
import { drawHero } from './lib/tiles.js';

drawHero($('#hero-tiles'));

const form = $('#login-form');
const errorBox = $('#form-error');

// showError shows a message above the form, or hides the box if msg is empty
function showError(msg) {
  errorBox.textContent = msg;
  errorBox.hidden = !msg;
}

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const username = $('#username').value.trim();
  const password = $('#password').value;
  if (!username || !password) {
    showError('Enter your username and password.');
    return;
  } else {
    const btn = form.querySelector('button[type="submit"]');
    btn.disabled = true;
    showError('');
    try {
      const res = await post('/api/auth/login', { username, password });
      window.location.assign(res.activeGameId ? `/game/${res.activeGameId}` : '/lobby');
    } catch (err) {
      showError(err.message);
      $('#password').value = '';
      $('#password').focus();
      btn.disabled = false;
    }
  }
});
