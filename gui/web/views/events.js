// Events: list-events (every filter, paging via nextCursor) and load-events.

import { api } from '../api.js';
import { h, field, msg, errorMsg, busy, pre, pretty, pickFile } from '../ui.js';
import { requireLogin, handleSessionLoss } from './common.js';

const filters = [
  ['type', 'Type', 'e.g. alert, tool-request-result'],
  ['subtype', 'Subtype', ''],
  ['user', 'User', 'Exact metadata.user'],
  ['roles', 'Roles', 'Comma-separated; matches events with at least one'],
  ['tool', 'Tool', 'Wildcard (*), e.g. garden-online-store.*'],
  ['reason', 'Reason', 'Wildcard (*), e.g. *blocked*'],
  ['toolCallId', 'Tool call ID', 'Exact metadata.toolCallId'],
  ['since', 'Since', 'RFC3339, e.g. 2026-01-01T00:00:00Z'],
];

export async function render(main, ctx) {
  if (!requireLogin(main, ctx, 'Events')) return;

  const inputs = {};
  for (const [key] of filters) inputs[key] = h('input', { type: 'text' });
  inputs.limit = h('input', { type: 'number', min: '1', max: '500', value: '50' });

  const searchBtn = h('button', { class: 'primary', type: 'submit' }, 'Search');
  const moreBtn = h('button', { type: 'button', hidden: true }, 'Load more');
  const allBtn = h('button', { type: 'button', hidden: true }, 'Load all');
  const stopBtn = h('button', { type: 'button', hidden: true }, 'Stop');
  const countEl = h('span', { class: 'hint', 'aria-live': 'polite' });
  const out = h('div', {});
  const tbody = h('tbody', {});
  const table = h('div', { class: 'table-wrap' }, h('table', {},
    h('thead', {}, h('tr', {}, ['Time', 'Type', 'User', 'Tool', 'Title'].map((t) => h('th', { scope: 'col' }, t)))),
    tbody));

  let query = null;
  let cursor = '';
  let total = 0;
  let stopping = false;

  const params = () => {
    const p = {};
    for (const [key] of filters) { const v = inputs[key].value.trim(); if (v) p[key] = v; }
    const limit = parseInt(inputs.limit.value, 10);
    if (limit > 0) p.limit = String(limit);
    return p;
  };

  const addRows = (events) => {
    for (const e of events) {
      const md = e.metadata || {};
      const detail = h('tr', { hidden: true }, h('td', { colspan: '5', class: 'detail' }, pre(pretty(e))));
      const row = h('tr', { class: 'event', tabindex: '0', 'aria-expanded': 'false' },
        h('td', { class: 'nowrap mono' }, e.time || ''),
        h('td', { class: 'nowrap' }, e.subtype ? `${e.type}.${e.subtype}` : (e.type || '')),
        h('td', {}, md.user || ''),
        h('td', { class: 'mono' }, md.tool || ''),
        h('td', {}, e.title || ''));
      const toggle = () => {
        detail.hidden = !detail.hidden;
        row.setAttribute('aria-expanded', String(!detail.hidden));
      };
      row.addEventListener('click', toggle);
      row.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); toggle(); } });
      tbody.append(row, detail);
    }
  };

  const showPaging = () => {
    const more = cursor !== '';
    moreBtn.hidden = !more;
    allBtn.hidden = !more;
    countEl.textContent = `${total} event(s)${more ? ' so far' : ''}`;
  };

  const fetchPage = async () => {
    const page = await api.events({ ...query, ...(cursor ? { cursor } : {}) });
    addRows(page.events || []);
    total += (page.events || []).length;
    cursor = page.nextCursor || '';
    showPaging();
  };

  const run = (btn, fn) => busy(btn, async () => {
    try { await fn(); } catch (err) {
      handleSessionLoss(err, ctx);
      out.replaceChildren(errorMsg(err));
    }
  });

  const form = h('form', { class: 'panel' },
    h('div', { class: 'grid' }, filters.map(([key, label, hint]) => field(label, inputs[key], hint)),
      field('Page size', inputs.limit, 'Events per request (max 500)')),
    h('div', { class: 'actions' }, searchBtn, h('button', { type: 'reset' }, 'Clear filters')),
  );
  form.addEventListener('submit', (e) => {
    e.preventDefault();
    query = params();
    cursor = '';
    total = 0;
    tbody.replaceChildren();
    out.replaceChildren();
    run(searchBtn, fetchPage);
  });
  moreBtn.addEventListener('click', () => run(moreBtn, fetchPage));
  allBtn.addEventListener('click', () => run(allBtn, async () => {
    stopping = false;
    stopBtn.hidden = false;
    moreBtn.disabled = true;
    try {
      while (cursor && !stopping) await fetchPage();
    } finally {
      stopBtn.hidden = true;
      moreBtn.disabled = false;
    }
  }));
  stopBtn.addEventListener('click', () => { stopping = true; });

  // load-events
  const loadBtn = h('button', { type: 'button', class: 'danger' }, 'Load events from file…');
  const loadOut = h('div', { 'aria-live': 'polite' });
  loadBtn.addEventListener('click', async () => {
    let file;
    try { file = await pickFile(); } catch { return; }
    let events;
    try { events = JSON.parse(file.text); } catch (err) {
      loadOut.replaceChildren(msg('err', `${file.name} is not valid JSON: ${err.message}`)); return;
    }
    if (!Array.isArray(events)) { loadOut.replaceChildren(msg('err', `${file.name} must hold a JSON array of events.`)); return; }
    if (!confirm(`Load ${events.length} events from ${file.name}? This replaces event-aggregator's current buffer.`)) return;
    busy(loadBtn, async () => {
      loadOut.replaceChildren(msg('warn', `Loading ${events.length} events from ${file.name}…`));
      try {
        const res = await api.loadEvents(file.text);
        loadOut.replaceChildren(msg('ok', res.message || `Loaded ${res.loaded} events.`));
      } catch (err) {
        handleSessionLoss(err, ctx);
        loadOut.replaceChildren(errorMsg(err));
      }
    });
  });

  main.append(
    h('h1', {}, 'Events'),
    h('p', { class: 'lead' }, 'Events from event-aggregator, newest first. Every filter is AND\'d. Click a row for the full event.'),
    form,
    out,
    h('div', { class: 'actions' }, countEl, moreBtn, allBtn, stopBtn),
    table,
    h('h2', {}, 'Load events'),
    h('div', { class: 'panel' },
      h('p', { class: 'hint' }, 'Replace event-aggregator\'s buffer with a local JSON array of events, e.g. go-gardening-demo/initial-data/sample-events.json.'),
      loadBtn, loadOut),
  );
}
