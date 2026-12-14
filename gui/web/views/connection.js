// Connection: the CLI's global flags (endpoint and OAuth login), login and
// logout. The browser login sends this tab to the authorization server; the
// loopback callback redirects back here once it's done.

import { api } from '../api.js';
import { h, field, msg, errorMsg, busy, pre, pretty, renderContent } from '../ui.js';

const fields = [
  ['endpoint', 'Proxy MCP endpoint', 'text', 'e.g. http://localhost/mcp (k8s) or http://localhost:8081/mcp (standalone)'],
  ['authServer', 'Authorization server', 'text', 'Base URL of the OAuth authorization server, e.g. http://localhost:8102'],
  ['authIssuer', 'Issuer (optional)', 'text', 'Only when the issuer differs from the authorization server URL'],
  ['clientId', 'Client ID (optional)', 'text', 'Pre-registered client_id; required for Okta and other providers without dynamic registration'],
  ['redirectPort', 'Redirect port (optional)', 'number', 'Fixed loopback port registered with that client_id; 0 picks one'],
  ['audience', 'Audience (optional)', 'text', 'Auth0 and similar providers'],
  ['scope', 'Scope (optional)', 'text', 'e.g. "openid mcp.access" for Okta'],
  ['username', 'Username (optional)', 'text', 'Direct credential login, demo-authorization-server only. Leave empty for the browser login.'],
];

// redirectPending is set when this page started a browser login, so only
// that page follows the authorization URL. (When the login callback sends
// the browser back here, the session may still say logging-in with the URL
// for a moment, and following it again would loop.)
let redirectPending = false;

export async function render(main, ctx) {
  const s = ctx.session || { defaults: {} };
  const d = s.defaults || {};
  const inputs = {};
  for (const [key, , type] of fields) {
    inputs[key] = h('input', { type, value: d[key] === 0 ? '' : (d[key] ?? ''), autocomplete: 'off' });
  }
  inputs.password = h('input', { type: 'password', autocomplete: 'off',
    placeholder: s.hasDefaultPassword ? '(from the -password flag)' : '' });

  const statusBox = h('div', {});
  const loginBtn = h('button', { class: 'primary', type: 'submit' }, 'Log in');
  const logoutBtn = h('button', { type: 'button', class: 'danger' }, 'Log out');
  const whoamiBtn = h('button', { type: 'button' }, 'Show my identity');
  const whoamiOut = h('div', {});

  const form = h('form', { class: 'panel' },
    h('div', { class: 'grid' }, fields.map(([key, label, , hint]) => field(label, inputs[key], hint)),
      field('Password (optional)', inputs.password, 'Paired with the username.')),
    h('div', { class: 'actions' }, loginBtn, logoutBtn),
  );

  form.addEventListener('submit', (e) => {
    e.preventDefault();
    busy(loginBtn, async () => {
      const opts = {};
      for (const [key, , type] of fields) {
        const v = inputs[key].value.trim();
        opts[key] = type === 'number' ? (parseInt(v, 10) || 0) : v;
      }
      opts.password = inputs.password.value;
      try {
        redirectPending = true;
        await api.login(opts);
        await ctx.refreshSession();
      } catch (err) {
        statusBox.replaceChildren(errorMsg(err));
      }
    });
  });
  logoutBtn.addEventListener('click', () => busy(logoutBtn, async () => {
    await api.logout();
    whoamiOut.replaceChildren();
    await ctx.refreshSession();
  }));
  whoamiBtn.addEventListener('click', () => busy(whoamiBtn, async () => {
    try {
      const res = await api.callTool('proxy_utility.get_my_id_details', '{}');
      whoamiOut.replaceChildren(res.isError ? msg('err', 'The proxy refused.') : null,
        renderContent(res.content), res.structuredContent ? pre(pretty(res.structuredContent)) : null);
    } catch (err) {
      whoamiOut.replaceChildren(errorMsg(err));
    }
  }));

  const showStatus = (sess) => {
    logoutBtn.disabled = sess.status === 'logged-out';
    whoamiBtn.hidden = sess.status !== 'logged-in';
    switch (sess.status) {
      case 'logged-in':
        statusBox.replaceChildren(msg('ok', `Connected to ${sess.endpoint}.`));
        break;
      case 'logging-in':
        if (sess.authUrl && redirectPending) {
          redirectPending = false;
          statusBox.replaceChildren(msg('warn', 'Redirecting to the authorization server to log in…'));
          // Same tab: the login callback redirects back to this page.
          location.assign(sess.authUrl);
        } else if (sess.authUrl) {
          statusBox.replaceChildren(msg('warn', 'Waiting for the browser login to finish. ',
            h('a', { href: sess.authUrl }, 'Open the login page')));
        } else {
          statusBox.replaceChildren(msg('warn', 'Logging in…'));
        }
        break;
      case 'error':
        redirectPending = false;
        statusBox.replaceChildren(msg('err', 'Login failed.', sess.error));
        break;
      default:
        statusBox.replaceChildren(sess.error ? msg('warn', sess.error) : msg('warn', 'Not connected. Fill in the connection details and log in.'));
    }
  };
  ctx.onSession(showStatus);
  showStatus(s);

  main.append(
    h('h1', {}, 'Connection'),
    h('p', { class: 'lead' }, 'Where the proxy is and how to log in: the same settings as the CLI\'s global flags, prefilled from this console\'s own flags. The access token stays in the gui process; this page never sees it.'),
    statusBox,
    form,
    h('div', { class: 'actions' }, whoamiBtn),
    whoamiOut,
  );
}
