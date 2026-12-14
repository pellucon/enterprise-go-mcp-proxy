// Help: where each CLI command lives in this console.

import { h } from '../ui.js';

const rows = [
  ['Global flags (-endpoint, -auth-server, -client-id, -scope, …)', 'Connection', 'connection'],
  ['list-tools [-schema]', 'Tools → Visible tools (expand for the definition)', 'tools'],
  ['call-tool -name -args', 'Tools → Call a tool', 'tools'],
  ['find-relevant-tools -task', 'Tools → Find relevant tools', 'tools'],
  ['list-prompts, get-prompt -name -args', 'Prompts', 'prompts'],
  ['list-resources, read-resource -uri', 'Resources', 'resources'],
  ['export-<section>, update-<section> -file', 'Configuration → section tab: Reload / Save / Download / Load from file', 'config'],
  ['export-full-config', 'Configuration → Full config', 'config'],
  ['list-events -type … -page-size', 'Events → Search, Load more / Load all', 'events'],
  ['load-events -file', 'Events → Load events from file', 'events'],
];

export async function render(main) {
  main.append(
    h('h1', {}, 'Help'),
    h('p', { class: 'lead' }, 'This console does everything the CLI (scripts/cli.sh) does, through the same proxy calls and with the same access rules: what your role can\'t do in the CLI, it can\'t do here.'),
    h('div', { class: 'table-wrap' }, h('table', {},
      h('thead', {}, h('tr', {}, h('th', { scope: 'col' }, 'CLI command'), h('th', { scope: 'col' }, 'In this console'))),
      h('tbody', {}, rows.map(([cmd, where, route]) => h('tr', {},
        h('td', { class: 'mono' }, cmd),
        h('td', {}, h('a', { href: `#/${route}` }, where))))))),
    h('h2', {}, 'Notes'),
    h('ul', {},
      h('li', {}, 'Configuration sections, events and _admin.* tools are admin only. Other roles see the proxy\'s refusal.'),
      h('li', {}, 'A config update must carry the version you exported. If another admin saved first, reload and edit again.'),
      h('li', {}, 'Hidden triggered tools aren\'t listed. Call proxy_utility.list_triggered_tools (arguments {"verbose":true}) in Tools → Call a tool to see them.'),
      h('li', {}, 'Like the CLI, the console logs in once. When the token expires, the proxy refuses calls and the console asks you to log in again.'),
      h('li', {}, 'The console only listens on a loopback address and needs the launch URL it printed. Stop it with Ctrl-C in its terminal.'),
    ),
  );
}
