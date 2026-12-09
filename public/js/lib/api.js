// public/js/lib/api.js
//
// A wrapper around fetch. Adds the CSRF header to any request that changes
// data, and turns error responses into an ApiError.

// little fetch wrapper. adds the csrf token on requests that change stuff
// and turns { error: {...} } responses into an ApiError

// csrfToken reads this page's csrf token from the <meta> tag the server put in
const csrfToken = () => document.querySelector('meta[name="csrf-token"]')?.content || '';

export class ApiError extends Error {
  // keeps the http status plus the code/reason/fields from the server's error
  // json, so callers can react to a specific error
  constructor(status, err = {}) {
    super(err.message || 'Something went wrong.');
    this.status = status;
    this.code = err.code || 'UNKNOWN';
    this.reason = err.reason || null;
    this.fields = err.fields || [];
  }
}

// api sends a json request and returns the parsed answer. adds the csrf
// header on anything that isn't GET. a network failure or an error status
// throws an ApiError, and a 401 sends you to the login page
export async function api(method, path, body) {
  const opts = {
    method,
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
  };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  if (method !== 'GET') {
    opts.headers['X-CSRF-Token'] = csrfToken();
  }

  let res;
  try {
    res = await fetch(path, opts);
  } catch {
    throw new ApiError(0, { code: 'NETWORK', message: "Can't reach the server. Check your connection." });
  }
  if (res.status === 204) {
    return null;
  } else {
    let data = null;
    try {
      data = await res.json();
    } catch {
      // not json, handled below
    }
    if (!res.ok) {
      // session is gone (expired or logged out somewhere else), back to login
      if (res.status === 401 && !path.startsWith('/api/auth/')) {
        window.location.assign('/login');
      }
      throw new ApiError(res.status, data?.error || { code: `HTTP_${res.status}`, message: 'Request failed.' });
    } else {
      return data;
    }
  }
}

// shortcuts for each http method
export const get = (path) => api('GET', path);
export const post = (path, body) => api('POST', path, body);
export const put = (path, body) => api('PUT', path, body);
export const del = (path) => api('DELETE', path);
