// public/js/register.js
//
// Submits the register form and sends the registration token back with it.
// Repeats the server's validation for instant feedback.

import { post } from './lib/api.js';
import { $, el } from './lib/ui.js';
import { drawHero } from './lib/tiles.js';

drawHero($('#hero-tiles'));

const form = $('#register-form');
const errorBox = $('#form-error');
const USERNAME_RE = /^[A-Za-z0-9_]{3,20}$/;
const TOKEN_ERRORS = new Set(['INVALID_TOKEN', 'TOKEN_EXPIRED', 'TOKEN_MISMATCH']);

// showError shows a message above the form. withReload adds a link to reload
// the page, for when the registration token can't be used anymore
function showError(msg, withReload = false) {
  errorBox.replaceChildren(msg);
  if (withReload) {
    errorBox.append(' ', el('a', { href: '/register', text: 'Reload the form' }));
  }
  errorBox.hidden = !msg;
}

// markInvalid sets aria-invalid on the inputs that were wrong (and clears the rest)
function markInvalid(fields) {
  for (const input of form.querySelectorAll('input:not([type=hidden])')) {
    input.toggleAttribute('aria-invalid', fields.includes(input.name));
  }
}

// same rules as validate.go. this is just for quick feedback, the server
// checks everything again
function clientCheck(v) {
  const bad = [];
  if (!USERNAME_RE.test(v.username)) bad.push('username');
  if (v.password.length < 8 || v.password.length > 72) bad.push('password');
  if (v.password !== v.confirmPassword) bad.push('confirmPassword');
  return bad;
}

const MESSAGES = {
  username: 'Usernames are 3-20 letters, numbers, or underscores.',
  password: 'Passwords need at least 8 characters.',
  confirmPassword: "The passwords don't match.",
};

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const values = {
    username: $('#username').value.trim(),
    password: $('#password').value,
    confirmPassword: $('#confirmPassword').value,
    regToken: $('#regToken').value,
  };
  const bad = clientCheck(values);
  markInvalid(bad);
  if (bad.length) {
    showError(MESSAGES[bad[0]]);
    return;
  } else {
    const btn = form.querySelector('button[type="submit"]');
    btn.disabled = true;
    showError('');
    try {
      await post('/api/auth/register', values);
      window.location.assign('/lobby');
    } catch (err) {
      btn.disabled = false;
      if (err.fields.length) {
        markInvalid(err.fields);
        showError(MESSAGES[err.fields[0]] || err.message);
      } else {
        markInvalid(err.code === 'USERNAME_TAKEN' ? ['username'] : []);
        // token errors mean the hidden reg token is used up or expired, so
        // retrying won't help. they need a fresh page with a new token
        showError(err.message, TOKEN_ERRORS.has(err.code));
      }
    }
  }
});
