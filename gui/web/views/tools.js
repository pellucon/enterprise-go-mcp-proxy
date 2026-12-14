// Tools: list-tools (with schemas), call-tool and find-relevant-tools.

import { api } from '../api.js';
import { h, field, msg, errorMsg, busy, pre, pretty, renderToolResult, skeleton, filterBox } from '../ui.js';
import { requireLogin, handleSessionLoss } from './common.js';

export async function render(main, ctx) {
  if (!requireLogin(main, ctx, 'Tools')) return;

  const listBox = h('div', {}, msg('warn', 'Loading tools…'));
  const callBox = h('div', {});
  const findBox = h('div', {});
  let tools = [];
  let filter = '';

  // Call panel: name + JSON arguments, sent byte for byte.
  const nameInput = h('input', { type: 'text', class: 'mono', placeholder: 'server.tool_name' });
  const argsInput = h('textarea', { spellcheck: 'false' }, '{}');
  const callBtn = h('button', { class: 'primary', type: 'submit' }, 'Call tool');
  const resultBox = h('div', { 'aria-live': 'polite' });
  const callForm = h('form', { class: 'panel' },
    field('Tool name', nameInput, 'Namespaced, e.g. event-aggregator.list_events. Hidden tools (e.g. proxy_utility.list_triggered_tools) can be typed in too.'),
    field('Arguments (JSON object)', argsInput),
    h('div', { class: 'actions' }, callBtn),
    resultBox,
  );
  callForm.addEventListener('submit', (e) => {
    e.preventDefault();
    const name = nameInput.value.trim();
    if (!name) { resultBox.replaceChildren(msg('err', 'Enter a tool name.')); return; }
    const text = argsInput.value.trim() || '{}';
    let parsed;
    try { parsed = JSON.parse(text); } catch (err) {
      resultBox.replaceChildren(msg('err', `Arguments are not valid JSON: ${err.message}`)); return;
    }
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
      resultBox.replaceChildren(msg('err', 'Arguments must be a JSON object.')); return;
    }
    busy(callBtn, async () => {
      resultBox.replaceChildren(msg('warn', `Calling ${name}…`));
      try {
        resultBox.replaceChildren(renderToolResult(await api.callTool(name, text)));
      } catch (err) {
        handleSessionLoss(err, ctx);
        resultBox.replaceChildren(errorMsg(err));
      }
    });
  });
  callBox.append(callForm);

  const selectTool = (tool) => {
    nameInput.value = tool.name;
    argsInput.value = pretty(skeleton(tool.inputSchema));
    resultBox.replaceChildren();
    callForm.scrollIntoView({ behavior: 'smooth', block: 'start' });
    argsInput.focus();
  };

  const toolItem = (t) => h('li', {}, h('details', {},
    h('summary', {}, h('span', { class: 'name' }, t.name), h('span', { class: 'desc' }, firstLine(t.description))),
    h('div', { class: 'body' },
      t.description ? h('p', { class: 'desc-full' }, t.description) : null,
      h('div', { class: 'actions' }, h('button', { type: 'button', onclick: () => selectTool(t) }, 'Call this tool…')),
      h('h2', {}, 'Definition'),
      pre(pretty(t)),
    ),
  ));

  const renderList = () => {
    const shown = tools.filter((t) => !filter || t.name.toLowerCase().includes(filter) || (t.description || '').toLowerCase().includes(filter));
    listBox.replaceChildren(
      h('div', { class: 'hint' }, `${shown.length} of ${tools.length} tools`),
      shown.length ? h('ul', { class: 'list' }, shown.map(toolItem)) : h('div', { class: 'empty' }, 'No tools match.'),
    );
  };

  const load = async () => {
    try {
      tools = (await api.tools()).sort((a, b) => a.name.localeCompare(b.name));
      renderList();
    } catch (err) {
      handleSessionLoss(err, ctx);
      listBox.replaceChildren(errorMsg(err));
    }
  };

  // find-relevant-tools
  const taskInput = h('input', { type: 'text', placeholder: 'e.g. book a flight and find a hotel' });
  const findBtn = h('button', { type: 'submit' }, 'Find relevant tools');
  const findOut = h('div', { 'aria-live': 'polite' });
  const findForm = h('form', { class: 'panel' },
    field('Task', taskInput, 'Asks the configured LLM which of your visible tools are relevant (proxy_utility.find_relevant_tools).'),
    h('div', { class: 'actions' }, findBtn), findOut);
  findForm.addEventListener('submit', (e) => {
    e.preventDefault();
    const task = taskInput.value.trim();
    if (!task) { findOut.replaceChildren(msg('err', 'Describe a task.')); return; }
    busy(findBtn, async () => {
      findOut.replaceChildren(msg('warn', 'Asking…'));
      try {
        const found = await api.findRelevantTools(task);
        findOut.replaceChildren(found.length
          ? h('ul', { class: 'list' }, found.map(toolItem))
          : h('div', { class: 'empty' }, 'No relevant tools.'));
      } catch (err) {
        handleSessionLoss(err, ctx);
        findOut.replaceChildren(errorMsg(err));
      }
    });
  });
  findBox.append(findForm);

  const refreshBtn = h('button', { type: 'button', onclick: (e) => busy(e.target, load) }, 'Refresh');
  main.append(
    h('h1', {}, 'Tools'),
    h('p', { class: 'lead' }, 'The tools your role can see through the proxy. Expand one for its full definition, or call it.'),
    h('div', { class: 'actions' }, filterBox('Filter tools', (v) => { filter = v; renderList(); }), refreshBtn),
    h('h2', {}, 'Visible tools'), listBox,
    h('h2', {}, 'Call a tool'), callBox,
    h('h2', {}, 'Find relevant tools'), findBox,
  );
  await load();
}

function firstLine(s) {
  return (s || '').split('\n')[0];
}
