// Resources: list-resources and read-resource.

import { api } from '../api.js';
import { h, field, msg, errorMsg, busy, pre, downloadBase64, filterBox } from '../ui.js';
import { requireLogin, handleSessionLoss } from './common.js';

export async function render(main, ctx) {
  if (!requireLogin(main, ctx, 'Resources')) return;

  const listBox = h('div', {}, msg('warn', 'Loading resources…'));
  const uriInput = h('input', { type: 'text', class: 'mono', placeholder: 'backend-name:file:///path' });
  const readBtn = h('button', { class: 'primary', type: 'submit' }, 'Read resource');
  const out = h('div', { 'aria-live': 'polite' });
  let resources = [];
  let filter = '';

  const read = (uri) => busy(readBtn, async () => {
    out.replaceChildren(msg('warn', `Reading ${uri}…`));
    try {
      const res = await api.readResource(uri);
      out.replaceChildren(...(res.contents || []).map((c) => {
        if (c.text !== undefined && c.text !== '') return h('div', {}, h('div', { class: 'hint' }, `${c.uri} ${c.mimeType || ''}`), pre(c.text));
        if (c.blob) {
          const size = Math.floor(c.blob.length * 3 / 4);
          return h('div', { class: 'actions' },
            h('span', {}, `About ${size} bytes of binary content, MIME type ${c.mimeType || 'unknown'}.`),
            h('button', { type: 'button', onclick: () => downloadBase64(c.uri.split('/').pop() || 'resource', c.blob, c.mimeType) }, 'Download'));
        }
        return h('div', { class: 'hint' }, `${c.uri}: (empty)`);
      }));
    } catch (err) {
      handleSessionLoss(err, ctx);
      out.replaceChildren(errorMsg(err));
    }
  });

  const form = h('form', { class: 'panel' }, field('Resource URI', uriInput, 'Namespaced: <server>:<uri>. Template reads need an allowed_resources rule too.'),
    h('div', { class: 'actions' }, readBtn), out);
  form.addEventListener('submit', (e) => {
    e.preventDefault();
    const uri = uriInput.value.trim();
    if (!uri) { out.replaceChildren(msg('err', 'Enter a URI.')); return; }
    read(uri);
  });

  const renderList = () => {
    const shown = resources.filter((r) => !filter || r.uri.toLowerCase().includes(filter) || (r.description || '').toLowerCase().includes(filter) || (r.name || '').toLowerCase().includes(filter));
    listBox.replaceChildren(
      h('div', { class: 'hint' }, `${shown.length} of ${resources.length} resources`),
      shown.length
        ? h('ul', { class: 'list' }, shown.map((r) => h('li', {}, h('details', {},
          h('summary', {}, h('span', { class: 'name' }, r.uri), h('span', { class: 'desc' }, r.description || r.name || '')),
          h('div', { class: 'body' },
            h('div', { class: 'actions' }, h('button', { type: 'button', onclick: () => { uriInput.value = r.uri; read(r.uri); form.scrollIntoView({ behavior: 'smooth' }); } }, 'Read')),
            pre(JSON.stringify(r, null, 2)))))))
        : h('div', { class: 'empty' }, 'No resources.'),
    );
  };

  const load = async () => {
    try {
      resources = (await api.resources()).sort((a, b) => a.uri.localeCompare(b.uri));
      renderList();
    } catch (err) {
      handleSessionLoss(err, ctx);
      listBox.replaceChildren(errorMsg(err));
    }
  };

  main.append(
    h('h1', {}, 'Resources'),
    h('p', { class: 'lead' }, 'Resources your role can see, and reading any resource by URI.'),
    h('div', { class: 'actions' }, filterBox('Filter resources', (v) => { filter = v; renderList(); }),
      h('button', { type: 'button', onclick: (e) => busy(e.target, load) }, 'Refresh')),
    listBox,
    h('h2', {}, 'Read a resource'),
    form,
  );
  await load();
}
