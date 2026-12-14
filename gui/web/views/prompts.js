// Prompts: list-prompts and get-prompt.

import { api } from '../api.js';
import { h, field, msg, errorMsg, busy, pre, pretty, renderContent, filterBox } from '../ui.js';
import { requireLogin, handleSessionLoss } from './common.js';

export async function render(main, ctx) {
  if (!requireLogin(main, ctx, 'Prompts')) return;

  const listBox = h('div', {}, msg('warn', 'Loading prompts…'));
  let prompts = [];
  let filter = '';

  const promptItem = (p) => {
    const inputs = {};
    const args = p.arguments || [];
    const out = h('div', { 'aria-live': 'polite' });
    const getBtn = h('button', { class: 'primary', type: 'submit' }, 'Get prompt');
    const form = h('form', {},
      args.length
        ? h('div', { class: 'grid' }, args.map((a) => {
          inputs[a.name] = h('input', { type: 'text', required: a.required || false });
          return field(`${a.name}${a.required ? ' *' : ''}`, inputs[a.name], a.description);
        }))
        : h('div', { class: 'hint' }, 'This prompt takes no arguments.'),
      h('div', { class: 'actions' }, getBtn),
      out,
    );
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      const values = {};
      for (const [k, input] of Object.entries(inputs)) if (input.value !== '') values[k] = input.value;
      busy(getBtn, async () => {
        try {
          const res = await api.getPrompt(p.name, values);
          out.replaceChildren(
            res.description ? h('p', { class: 'hint' }, res.description) : null,
            (res.messages || []).map((m) => h('div', {}, h('div', { class: 'role' }, `[${m.role}]`), renderContent([m.content]))),
          );
        } catch (err) {
          handleSessionLoss(err, ctx);
          out.replaceChildren(errorMsg(err));
        }
      });
    });
    return h('li', {}, h('details', {},
      h('summary', {}, h('span', { class: 'name' }, p.name), h('span', { class: 'desc' }, p.description || '')),
      h('div', { class: 'body' }, form, h('h2', {}, 'Definition'), pre(pretty(p))),
    ));
  };

  const renderList = () => {
    const shown = prompts.filter((p) => !filter || p.name.toLowerCase().includes(filter) || (p.description || '').toLowerCase().includes(filter));
    listBox.replaceChildren(
      h('div', { class: 'hint' }, `${shown.length} of ${prompts.length} prompts`),
      shown.length ? h('ul', { class: 'list' }, shown.map(promptItem)) : h('div', { class: 'empty' }, 'No prompts.'),
    );
  };

  const load = async () => {
    try {
      prompts = (await api.prompts()).sort((a, b) => a.name.localeCompare(b.name));
      renderList();
    } catch (err) {
      handleSessionLoss(err, ctx);
      listBox.replaceChildren(errorMsg(err));
    }
  };

  main.append(
    h('h1', {}, 'Prompts'),
    h('p', { class: 'lead' }, 'Prompts your role can see. Expand one to fill in its arguments and fetch it.'),
    h('div', { class: 'actions' }, filterBox('Filter prompts', (v) => { filter = v; renderList(); }),
      h('button', { type: 'button', onclick: (e) => busy(e.target, load) }, 'Refresh')),
    listBox,
  );
  await load();
}
