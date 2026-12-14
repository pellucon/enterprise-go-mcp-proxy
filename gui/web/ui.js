// Small DOM helpers. Everything is built with createElement/textContent, never
// innerHTML, so server data (tool descriptions, event text) can't inject markup.

export function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'value') el.value = v;
    else if (v === true) el.setAttribute(k, '');
    else el.setAttribute(k, v);
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children) {
    if (c === undefined || c === null || c === false) continue;
    if (Array.isArray(c)) append(el, c);
    else el.append(c instanceof Node ? c : String(c));
  }
}

export function pretty(v) {
  return JSON.stringify(v, null, 2);
}

export function pre(text) {
  return h('pre', {}, text);
}

export function msg(kind, text, detail) {
  return h('div', { class: `msg ${kind}`, role: kind === 'err' ? 'alert' : 'status' }, text, detail ? pre(detail) : null);
}

// errorMsg renders an ApiError, with a tool's own output when it reported one.
export function errorMsg(err) {
  return msg('err', err.message, err.toolOutput || null);
}

export function field(labelText, input, hint) {
  const id = input.id || `f-${Math.random().toString(36).slice(2)}`;
  input.id = id;
  return h('div', { class: 'field' }, h('label', { for: id }, labelText), input, hint ? h('div', { class: 'hint' }, hint) : null);
}

// busy disables a button while fn runs.
export async function busy(button, fn) {
  button.disabled = true;
  try { return await fn(); } finally { button.disabled = false; }
}

export function download(filename, text, type = 'application/json') {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = h('a', { href: url, download: filename });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function downloadBase64(filename, b64, type) {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const url = URL.createObjectURL(new Blob([bytes], { type: type || 'application/octet-stream' }));
  const a = h('a', { href: url, download: filename });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// pickFile opens a file chooser and resolves with the chosen file's text.
export function pickFile(accept = '.json,application/json') {
  return new Promise((resolve, reject) => {
    const input = h('input', { type: 'file', accept });
    input.addEventListener('change', () => {
      const file = input.files && input.files[0];
      if (!file) return reject(new Error('no file chosen'));
      file.text().then((text) => resolve({ name: file.name, text }), reject);
    });
    input.click();
  });
}

// renderContent renders MCP content blocks the way the CLI prints them:
// text as text, images inline, anything else as JSON.
export function renderContent(content) {
  return (content || []).map((c) => {
    if (c.type === 'text') return pre(c.text);
    if (c.type === 'image' && c.data) return h('img', { src: `data:${c.mimeType};base64,${c.data}`, alt: 'tool image output' });
    return pre(pretty(c));
  });
}

// renderToolResult renders a CallToolResult: content, structured content,
// and an error banner when the tool reported IsError.
export function renderToolResult(res) {
  return h('div', {},
    res.isError ? msg('err', 'The tool returned an error.') : msg('ok', 'The call succeeded.'),
    h('h2', {}, 'Content'),
    (res.content || []).length ? renderContent(res.content) : h('div', { class: 'hint' }, '(none)'),
    res.structuredContent !== undefined && res.structuredContent !== null
      ? [h('h2', {}, 'Structured content'), pre(pretty(res.structuredContent))]
      : null,
  );
}

// skeleton builds an arguments object from a JSON Schema, with each
// property's default or a placeholder, so the user can fill it in.
export function skeleton(schema) {
  if (!schema || typeof schema !== 'object') return {};
  if (schema.default !== undefined) return schema.default;
  const type = Array.isArray(schema.type) ? schema.type.find((t) => t !== 'null') : schema.type;
  if (schema.enum && schema.enum.length) return schema.enum[0];
  switch (type) {
    case 'object': {
      const out = {};
      for (const [k, v] of Object.entries(schema.properties || {})) out[k] = skeleton(v);
      return out;
    }
    case 'array': return [];
    case 'string': return '';
    case 'integer':
    case 'number': return 0;
    case 'boolean': return false;
    default: return schema.properties ? skeleton({ ...schema, type: 'object' }) : null;
  }
}

// filterBox returns a search input that calls onChange with its lower-cased
// value.
export function filterBox(placeholder, onChange) {
  return h('input', { type: 'search', placeholder, 'aria-label': placeholder, oninput: (e) => onChange(e.target.value.toLowerCase()) });
}
