// Client for the GUI's local JSON API (gui/api.go). Every request carries
// X-GUI-Request: 1, which the server requires on /api/*.

export class ApiError extends Error {
  constructor(message, status, toolOutput) {
    super(message);
    this.status = status;
    this.toolOutput = toolOutput || '';
  }
}

// request returns the parsed JSON body, or the raw text when raw is true
// (the config views edit an export's text as is, so numbers survive).
export async function request(method, path, body, { raw = false } = {}) {
  const opts = { method, headers: { 'X-GUI-Request': '1' }, credentials: 'same-origin' };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = typeof body === 'string' ? body : JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  const text = await res.text();
  if (!res.ok) {
    let data = null;
    try { data = JSON.parse(text); } catch { /* not JSON */ }
    throw new ApiError((data && data.error) || text || res.statusText, res.status, data && data.toolOutput);
  }
  if (raw) return text;
  return text ? JSON.parse(text) : null;
}

export const api = {
  session: () => request('GET', '/api/session'),
  login: (opts) => request('POST', '/api/login', opts),
  logout: () => request('POST', '/api/logout', {}),

  tools: () => request('GET', '/api/tools'),
  prompts: () => request('GET', '/api/prompts'),
  resources: () => request('GET', '/api/resources'),
  // args is the arguments object's JSON text, sent byte for byte.
  callTool: (name, argsText) => request('POST', '/api/tools/call', `{"name":${JSON.stringify(name)},"arguments":${argsText}}`),
  getPrompt: (name, args) => request('POST', '/api/prompts/get', { name, arguments: args }),
  readResource: (uri) => request('POST', '/api/resources/read', { uri }),

  sections: () => request('GET', '/api/config/sections'),
  exportSection: (name) => request('GET', `/api/config/${encodeURIComponent(name)}`, undefined, { raw: true }),
  updateSection: (name, text) => request('PUT', `/api/config/${encodeURIComponent(name)}`, text),
  exportFullConfig: () => request('GET', '/api/config/full', undefined, { raw: true }),

  findRelevantTools: (task) => request('POST', '/api/find-relevant-tools', { task }),
  events: (params) => request('GET', '/api/events?' + new URLSearchParams(params)),
  loadEvents: (text) => request('POST', '/api/events/load', text),
};
