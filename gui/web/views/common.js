import { h } from '../ui.js';

// requireLogin renders a "log in first" notice and returns false when there
// is no logged-in session.
export function requireLogin(main, ctx, title) {
  if (ctx.session && ctx.session.status === 'logged-in') return true;
  main.append(
    h('h1', {}, title),
    h('div', { class: 'msg warn' }, 'Not connected to a proxy. ', h('a', { href: '#/connection' }, 'Log in'), ' first.'),
  );
  return false;
}

// handleSessionLoss refreshes the session badge when an API call failed
// because there is no session any more (401), or the proxy call failed (502,
// which may have ended the session), so the
// header and the Connection page say so.
export function handleSessionLoss(err, ctx) {
  if (err && (err.status === 401 || err.status === 502)) ctx.refreshSession();
}
