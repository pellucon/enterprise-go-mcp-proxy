// App shell: hash routing, the session badge, and polling while a login is in
// progress. Each view module exports render(main, ctx).

import { api } from './api.js';
import { h } from './ui.js';
import * as connection from './views/connection.js';
import * as tools from './views/tools.js';
import * as prompts from './views/prompts.js';
import * as resources from './views/resources.js';
import * as config from './views/config.js';
import * as events from './views/events.js';
import * as help from './views/help.js';

const routes = { connection, tools, prompts, resources, config, events, help };

const state = { session: null, listeners: new Set(), pollTimer: null };

// ctx is passed to every view.
const ctx = {
  get session() { return state.session; },
  // onSession registers fn for session changes until the route changes.
  onSession(fn) { state.listeners.add(fn); },
  refreshSession,
  navigate(route) { location.hash = `#/${route}`; },
};

async function refreshSession() {
  try {
    state.session = await api.session();
  } catch (err) {
    state.session = { status: 'error', error: err.message, defaults: {} };
  }
  renderStatus();
  for (const fn of state.listeners) fn(state.session);
  schedulePoll();
  return state.session;
}

// While a login is in progress, poll until it finishes.
function schedulePoll() {
  clearTimeout(state.pollTimer);
  if (state.session && state.session.status === 'logging-in') {
    state.pollTimer = setTimeout(refreshSession, 1000);
  }
}

function renderStatus() {
  const el = document.getElementById('status');
  const s = state.session || {};
  const badge = {
    'logged-in': ['ok', 'Connected'],
    'logging-in': ['warn', 'Logging in…'],
    'logged-out': ['', 'Not connected'],
    error: ['err', 'Login failed'],
  }[s.status] || ['', s.status || '…'];
  el.replaceChildren(
    s.status === 'logged-in' ? h('span', { class: 'ep', title: s.endpoint }, s.endpoint) : null,
    h('span', { class: `badge ${badge[0]}` }, badge[1]),
  );
}

function currentRoute() {
  const name = location.hash.replace(/^#\/?/, '').split(/[/?]/)[0];
  return routes[name] ? name : null;
}

let renderSeq = 0;
async function route() {
  const name = currentRoute();
  if (!name) {
    // Default: Tools when connected, otherwise Connection.
    ctx.navigate(state.session && state.session.status === 'logged-in' ? 'tools' : 'connection');
    return;
  }
  for (const a of document.querySelectorAll('.sidebar a')) {
    if (a.dataset.route === name) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  }
  state.listeners.clear();
  const main = document.getElementById('main');
  main.replaceChildren();
  const seq = ++renderSeq;
  try {
    await routes[name].render(main, ctx);
  } catch (err) {
    if (seq === renderSeq) main.append(h('div', { class: 'msg err' }, String(err.message || err)));
  }
  document.title = `${document.querySelector(`.sidebar a[data-route="${name}"]`).textContent} · go-proxy console`;
}

window.addEventListener('hashchange', route);
await refreshSession();
route();
