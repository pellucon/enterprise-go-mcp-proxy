// Configuration: export-<section>/update-<section> for every
// configsync-managed section, and export-full-config. Each section is edited
// as the same {"version":N,"config":{...}} envelope the CLI exports; the
// proxy validates an update and rejects one whose version is stale.

import { api } from '../api.js';
import { h, msg, errorMsg, busy, download, pickFile } from '../ui.js';
import { requireLogin, handleSessionLoss } from './common.js';

const FULL = 'full-config';

export async function render(main, ctx) {
  if (!requireLogin(main, ctx, 'Configuration')) return;

  let sections;
  try {
    sections = await api.sections();
  } catch (err) {
    main.append(h('h1', {}, 'Configuration'), errorMsg(err));
    return;
  }
  const tabs = [...sections, { name: FULL, label: 'Full config' }];

  const tablist = h('div', { class: 'tabs', role: 'tablist' });
  const panel = h('div', { role: 'tabpanel' });
  let current = null;
  let dirty = false;

  const select = (tab) => {
    if (dirty && !confirm('Discard your unsaved changes to this section?')) return;
    dirty = false;
    current = tab;
    for (const b of tablist.children) b.setAttribute('aria-selected', String(b.dataset.name === tab.name));
    const params = new URLSearchParams(location.hash.split('?')[1] || '');
    params.set('section', tab.name);
    history.replaceState(null, '', `#/config?${params}`);
    if (tab.name === FULL) renderFull(panel, ctx);
    else renderSection(panel, ctx, tab, (d) => { dirty = d; });
  };

  for (const tab of tabs) {
    tablist.append(h('button', { type: 'button', role: 'tab', 'data-name': tab.name, onclick: () => select(tab) }, tab.label));
  }

  main.append(
    h('h1', {}, 'Configuration'),
    h('p', { class: 'lead' }, 'The gateway\'s live-updatable configuration sections (admin only). Each one is a {"version":N,"config":{…}} envelope: edit the config, keep the version, and save. If someone else saved first, the version is stale and the proxy rejects the update; reload and edit again.'),
    tablist,
    panel,
  );

  const wanted = new URLSearchParams(location.hash.split('?')[1] || '').get('section');
  select(tabs.find((t) => t.name === wanted) || tabs[0]);
}

function renderSection(panel, ctx, section, setDirty) {
  const editor = h('textarea', { class: 'editor', spellcheck: 'false', 'aria-label': `${section.label} envelope (JSON)` });
  const out = h('div', { 'aria-live': 'polite' });
  const info = h('span', { class: 'hint' });
  const reloadBtn = h('button', { type: 'button' }, 'Reload');
  const formatBtn = h('button', { type: 'button' }, 'Validate & format');
  const saveBtn = h('button', { type: 'button', class: 'primary' }, 'Save');
  const downloadBtn = h('button', { type: 'button' }, 'Download');
  const uploadBtn = h('button', { type: 'button' }, 'Load from file…');

  editor.addEventListener('input', () => setDirty(true));

  const showVersion = () => {
    try {
      const v = JSON.parse(editor.value).version;
      info.textContent = v !== undefined ? `version ${v}` : 'no version';
    } catch { info.textContent = 'invalid JSON'; }
  };

  const load = async () => {
    out.replaceChildren(msg('warn', `Exporting ${section.label}…`));
    try {
      editor.value = await api.exportSection(section.name);
      setDirty(false);
      showVersion();
      out.replaceChildren();
    } catch (err) {
      handleSessionLoss(err, ctx);
      out.replaceChildren(errorMsg(err));
    }
  };

  const check = () => {
    let doc;
    try { doc = JSON.parse(editor.value); } catch (err) {
      out.replaceChildren(msg('err', `Not valid JSON: ${err.message}`));
      return null;
    }
    if (!doc || typeof doc !== 'object' || Array.isArray(doc) || !('version' in doc) || !('config' in doc)) {
      out.replaceChildren(msg('err', 'Expected a {"version":N,"config":{…}} envelope, as exported.'));
      return null;
    }
    return doc;
  };

  reloadBtn.addEventListener('click', () => {
    if (editor.value && !confirm('Reload from the proxy and discard edits?')) return;
    busy(reloadBtn, load);
  });
  formatBtn.addEventListener('click', () => {
    if (!check()) return;
    // Re-indent the text without parsing numbers through JS, so large
    // integers are kept exactly.
    editor.value = reindent(editor.value);
    showVersion();
    out.replaceChildren(msg('ok', 'Valid JSON envelope. The proxy validates the config itself when you save.'));
  });
  saveBtn.addEventListener('click', () => {
    const doc = check();
    if (!doc) return;
    if (!confirm(`Replace the live ${section.label} configuration (version ${doc.version}) on the proxy?`)) return;
    busy(saveBtn, async () => {
      try {
        const res = await api.updateSection(section.name, editor.value);
        setDirty(false);
        await load();
        out.replaceChildren(msg('ok', res.message || 'Saved.'));
      } catch (err) {
        handleSessionLoss(err, ctx);
        out.replaceChildren(errorMsg(err));
      }
    });
  });
  downloadBtn.addEventListener('click', () => download(`${section.name}.json`, editor.value));
  uploadBtn.addEventListener('click', async () => {
    try {
      const { name, text } = await pickFile();
      editor.value = text;
      setDirty(true);
      showVersion();
      out.replaceChildren(msg('warn', `Loaded ${name}. Review it, then Save to apply.`));
    } catch { /* cancelled */ }
  });

  panel.replaceChildren(
    h('div', { class: 'actions' }, reloadBtn, formatBtn, saveBtn, downloadBtn, uploadBtn, info),
    out,
    editor,
    h('div', { class: 'hint' }, `CLI equivalent: export-${section.name} / update-${section.name} -file ${section.name}.json`),
  );
  load();
}

function renderFull(panel, ctx) {
  const view = h('textarea', { class: 'editor', readonly: true, spellcheck: 'false', 'aria-label': 'Full configuration (read-only)' });
  const out = h('div', { 'aria-live': 'polite' });
  const reloadBtn = h('button', { type: 'button' }, 'Reload');
  const downloadBtn = h('button', { type: 'button', class: 'primary' }, 'Download as proxy-server.cfg');
  const load = async () => {
    out.replaceChildren(msg('warn', 'Exporting the full configuration…'));
    try {
      view.value = await api.exportFullConfig();
      out.replaceChildren();
    } catch (err) {
      handleSessionLoss(err, ctx);
      out.replaceChildren(errorMsg(err));
    }
  };
  reloadBtn.addEventListener('click', () => busy(reloadBtn, load));
  downloadBtn.addEventListener('click', () => download('proxy-server.cfg', view.value));
  panel.replaceChildren(
    h('p', { class: 'hint' }, 'Every section as one proxy-server.cfg-shaped document, with no version numbers. Redeploy with it after live updates so the cfg matches the live config: go-proxy refuses to start with a cfg that was changed so that it differs from the live config.'),
    h('div', { class: 'actions' }, reloadBtn, downloadBtn),
    out,
    view,
    h('div', { class: 'hint' }, 'CLI equivalent: export-full-config > proxy-server.cfg'),
  );
  load();
}

// reindent pretty-prints JSON text by tokens (strings kept intact), never
// converting numbers to JS doubles.
function reindent(text) {
  let out = '';
  let indent = 0;
  let inString = false;
  const nl = () => '\n' + '  '.repeat(indent);
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (inString) {
      out += c;
      if (c === '\\') { out += text[++i]; } else if (c === '"') inString = false;
      continue;
    }
    switch (c) {
      case '"': inString = true; out += c; break;
      case '{': case '[': {
        // Keep empty {} / [] on one line.
        let j = i + 1;
        while (/\s/.test(text[j] || '')) j++;
        if (text[j] === (c === '{' ? '}' : ']')) { out += c + text[j]; i = j; break; }
        indent++; out += c + nl(); break;
      }
      case '}': case ']': indent--; out += nl() + c; break;
      case ',': out += ',' + nl(); break;
      case ':': out += ': '; break;
      case ' ': case '\n': case '\r': case '\t': break;
      default: out += c;
    }
  }
  return out + '\n';
}
