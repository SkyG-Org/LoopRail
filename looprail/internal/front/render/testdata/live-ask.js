// live-ask.js feeds the live page of ship.toml a question of each kind a
// step's agent asks, and answers each as a person would in the request
// modal, where each opens by itself and leaves only a row in #requests:
// Yes and No for confirm, focus on the button its default names or on the
// close button, radio buttons for choice and checkboxes for multi_choice,
// focus on the first option, the form's fields, focus on the first, with a
// required field left out that sends nothing and Enter in a field that
// sends, and a text box, focus in it, where only Ctrl+Enter sends.
// It checks what each posts, that a refused answer shows its reason in a
// modal that still waits and again after a close and a reopen, that what
// was picked or typed is kept across a close, that the prompt's HTML and
// images add no element, the files the question shows, a file sent with
// the answer, the operator's proposal answered with one click, a form's
// proposal shown as a JSON value with its secret field masked, and Let the
// agent decide. None opens the failure modal.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 // plain is markup a message names, without the angle brackets that would
 // end the body tag the test reads the failure from.
 const plain = s => String(s).replace(/[<>]/g, '·');
 const canon = v => Array.isArray(v) ? '[' + v.map(canon).join() + ']'
  : v && typeof v === 'object' ? '{' + Object.keys(v).sort().map(k => JSON.stringify(k) + ':' + canon(v[k])).join() + '}' : JSON.stringify(v);
 const last = () => posted()[posted().length - 1];
 const answered = async (want, what) => {
  const n = posted().length;
  await until(() => posted().length > n || document.body.dataset.failure, what + ' posted');
  check(posted().length === n + 1, what + ' posted ' + JSON.stringify(posted().slice(n)));
  check(canon(last()) === canon(want), what + ' posted ' + JSON.stringify(last()) + ', not ' + JSON.stringify(want));
 };
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const type = (input, text) => { input.value = text; input.dispatchEvent(new Event('input', { bubbles: true })); };
 const tick = box => { box.checked = true; box.dispatchEvent(new Event('change', { bubbles: true })); };
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 // reply makes the next answer get status and body from the server.
 const reply = (status, body) => {
  const real = window.fetch;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(route(url, init).body);
   return Promise.resolve({ ok: false, status, json: () => Promise.resolve(body) });
  });
 };
 // The request modal: its body and its foot, and the row of a request.
 const ov = () => $('.lrc-ov'), sheet = () => $('.lrc-sheet'), body = () => $('.lrc-main'), foot = () => $('.lrc-foot');
 const shown = () => !ov().hidden && visible(sheet());
 const msg = () => $('.lrq-msg', foot()).textContent;
 const acts = () => $$('.lrq-acts button', foot()).map(b => b.textContent).join();
 const row = id => $('.lrq-qrow[data-lrq-req="' + id + '"]', $('#requests'));
 // shut says no failure modal shows.
 const shut = () => { const o = $('.lrq-ov'); return !o || o.hidden; };
 const ask = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'question', step: 'review', path: 'review', source: 'agent', ask: 'The legacy ask of ' + id }, extra) });
 const closed = async id => {
  await send({ type: 'closed', id });
  check(!row(id) && ov().hidden, 'the closed question ' + id + ' left its row or its modal');
 };

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed' },
  { name: 'review', path: 'review', kind: 'agent', status: 'running', started: '2026-11-12T01:00:00Z' }], requests: [], limits: {} });

 // confirm: the prompt as Markdown in the body, Yes and No in the foot,
 // the default first and with focus.
 await send(ask('a1', { question_kind: 'confirm', prompt: 'Ship **it**?', choices: ['yes', 'no'], default: true }));
 check(shown() && shut() && $('#lrc-title').textContent === 'review asks' && sheet().getAttribute('aria-labelledby') === 'lrc-title', 'a confirm question did not open in the request modal');
 check(visible(row('a1')) && $('.lrq-rowask', row('a1')).textContent === 'Ship **it**?' && !$('#requests :is(form, textarea, input, .lrq-acts)'), 'the question\'s row says ' + (row('a1') && row('a1').textContent));
 check($('.lra-prompt strong', body()).textContent === 'it' && !sheet().textContent.includes('The legacy ask'), 'the prompt is not its Markdown: ' + $('.lra-prompt', body()).textContent);
 check(acts() === 'Yes,No,Let the agent decide', 'confirm offers ' + acts());
 check(named(foot(), 'Yes').classList.contains('primary') && !named(foot(), 'No').classList.contains('primary') && document.activeElement === named(foot(), 'Yes'), 'the default is not marked, or has no focus');
 click(named(foot(), 'No'));
 await answered({ id: 'a1', values: false }, 'No');

 // Markdown: the prompt, the operator's note on its proposal and its why
 // show their tables, lists, breaks, strikethrough and code.
 await send(ask('am', { question_kind: 'text', prompt: MARKDOWN, proposal: { value: 'staging', text: MARKDOWN, evidence: MARKDOWN } }));
 markdownShows($('.lra-prompt', body()), 'the prompt');
 markdownShows($('.lra-pnote', body()), 'the proposal\'s note');
 markdownShows($('.lra-pwhy', body()), 'the proposal\'s why');
 await closed('am');
 await until(() => ov().hidden, 'the modal to close after No');
 check($('.lm-toast').textContent === 'Sent: No.', 'the toast says ' + $('.lm-toast').textContent);
 await closed('a1');
 // With no default, focus lands on the close button.
 await send(ask('a0', { question_kind: 'confirm', prompt: 'Merge it?' }));
 check(shown() && document.activeElement === $('.lrc-x', sheet()), 'focus is not on the close button of a yes-or-no question with no default');
 key(document.activeElement, 'Escape');
 await closed('a0');

 // choice: a radio button per option in the body, with its label and
 // description, the default checked and focus on the first; a refused
 // answer leaves the modal waiting, and shows again, with the pick, after a
 // close and a reopen; the operator's proposal comes later, keeps the
 // person's pick, and one click answers with it.
 const options = [{ id: 'pg', label: 'Postgres', description: 'The one we run.' }, { id: 'lite', label: 'SQLite' }];
 await send(ask('a2', { question_kind: 'choice', prompt: 'Which database?', options, choices: ['pg', 'lite'], default: 'pg' }));
 const radios = () => $$('input[type="radio"]', body());
 check(shown() && radios().length === 2 && radios()[0].checked && !radios()[1].checked, 'the radio buttons are ' + radios().map(r => r.value + r.checked));
 check($$('.lra-opt', body()).map(o => o.textContent).join('|') === 'PostgresThe one we run.|SQLite', 'the options say ' + $$('.lra-opt', body()).map(o => o.textContent));
 check(document.activeElement === radios()[0] && acts() === 'Send the answer,Let the agent decide' && shut(), 'focus is not on the first option');
 tick(radios()[1]);
 reply(409, { error: 'the agent moved on' });
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'a2', values: 'lite' }, 'a choice');
 await until(() => msg() === 'the agent moved on', 'the refusal in the modal');
 check(shown() && !named(foot(), 'Send the answer').disabled, 'the refused question does not wait again');
 key(document.activeElement, 'Escape');
 check(ov().hidden && visible(row('a2')), 'Esc did not close the question');
 click(row('a2'));
 check(shown() && radios()[1].checked && msg() === 'the agent moved on', 'the reopened question lost the pick or the refusal');
 let n = posted().length;
 await send(ask('a2', { question_kind: 'choice', prompt: 'Which database?', options, choices: ['pg', 'lite'], default: 'pg', proposal: { value: 'pg', evidence: 'go.mod names pgx.' } }));
 const prop = $('.lra-proposal', body());
 check(visible(prop) && $('.lra-pvalue', prop).textContent === 'Postgres' && prop.textContent.includes('go.mod names pgx.'), 'the proposal shows ' + (prop && prop.textContent));
 check(radios()[1].checked && posted().length === n, 'the proposal changed the pick or sent something');
 click(named(prop, 'Use this answer'));
 await answered({ id: 'a2', values: 'pg' }, 'the proposal');
 await closed('a2');

 // multi_choice: a checkbox per option, the default checked, focus on the
 // first.
 await send(ask('a3', { question_kind: 'multi_choice', prompt: 'Which checks?', options: [{ id: 'lint' }, { id: 'unit' }, { id: 'race', description: 'Slow.' }], default: ['lint'] }));
 const boxes = $$('input[type="checkbox"]', body());
 check(boxes.length === 3 && boxes[0].checked && !boxes[2].checked && document.activeElement === boxes[0], 'the checkboxes are ' + boxes.map(b => b.value + b.checked));
 tick(boxes[2]);
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'a3', values: ['lint', 'race'] }, 'the checkboxes');
 await closed('a3');

 // form: a control per field by its type, focus on the first; a required
 // field left out shows its error and sends nothing; the server's error
 // shows under its field, and stays with what was typed after a close and
 // a reopen.
 await send(ask('a4', { question_kind: 'form', prompt: 'Fill in the release.', form: [
  { name: 'name', type: 'string', title: 'Name', required: true },
  { name: 'count', type: 'integer', description: 'How many.' },
  { name: 'env', type: 'string', enum: ['dev', 'prod'], default: 'dev' },
  { name: 'ok', type: 'boolean' },
  { name: 'tags', type: 'array', enum: ['x', 'y'] }] }));
 const fields = () => $$('.lrq-field', body()), control = i => $('.lrq-input, .lrg', fields()[i]);
 check(fields().length === 5 && fields().map((_, i) => control(i).tagName).join() === 'INPUT,INPUT,SELECT,SELECT,DIV', 'the form draws ' + fields().map((_, i) => control(i) && control(i).tagName));
 check($('.lrq-req', fields()[0]) && control(1).inputMode === 'numeric' && control(2).value === 'dev' && document.activeElement === control(0), 'the form does not show its rules and defaults, or focus its first field');
 n = posted().length;
 type(control(1), '3');
 click(named(foot(), 'Send the answer'));
 await until(() => $('.lrq-ferr', fields()[0]).textContent === 'is required', 'the missing field\'s error');
 check(posted().length === n && control(0).getAttribute('aria-invalid') === 'true' && document.activeElement === control(0), 'a form missing a required field posted, or did not mark it');
 type(control(0), 'v2');
 control(3).value = 'true';
 control(3).dispatchEvent(new Event('change', { bubbles: true }));
 type($('.lrg-in', fields()[4]), 'x');
 reply(422, { errors: [{ field: 'count', msg: '3 is too many' }] });
 control(0).focus();
 key(control(0), 'Enter');
 await answered({ id: 'a4', values: { name: 'v2', count: '3', env: 'dev', ok: true, tags: ['x'] } }, 'the form');
 await until(() => $('.lrq-ferr', fields()[1]).textContent === '3 is too many', 'the server\'s error under count');
 check(!$('.lrq-ferr', fields()[0]).textContent && control(0).value === 'v2', 'the form lost what was typed');
 key(document.activeElement, 'Escape');
 click(row('a4'));
 check(control(0).value === 'v2' && control(1).value === '3' && control(3).value === 'true' && $('.lrg-in', fields()[4]).value === 'x' &&$('.lrq-ferr', fields()[1]).textContent === '3 is too many', 'the reopened form lost what was entered or its error');
 key(document.activeElement, 'Escape');
 await closed('a4');

 // A form's lists are grids: a column per property, each saying its type;
 // Enter moves down and adds an item, the arrows move, Delete on a selected
 // cell removes its item, and a pasted block adds many. A wrong type, a
 // value outside the enum and a repeat under uniqueItems are flagged on
 // their cell, and the answer sends nothing until they are fixed. A Choice
 // cell's list filters as typed, Enter picks, and Esc closes the list
 // alone; Add from list adds the values ticked. Edit as JSON edits the list
 // in the JSON editor, which names the line and column of an error, and
 // Format indents it. An item the server refuses is flagged in place.
 await send(ask('a8', { question_kind: 'form', prompt: 'List the hosts.', form: [
  { name: 'ports', type: 'array', items: { type: 'integer' }, unique_items: true, min_items: 1 },
  { name: 'envs', type: 'array', enum: ['dev', 'prod'], items: { type: 'string', enum: ['dev', 'prod'] }, unique_items: true },
  { name: 'hosts', type: 'array', items: { type: 'object', columns: [{ name: 'name', type: 'string', title: 'Host', required: true },
   { name: 'port', type: 'integer' }, { name: 'tls', type: 'boolean' }, { name: 'env', type: 'string', enum: ['dev', 'prod'] }] } }] }));
 const grid = name => $('.lrq-field[data-field="' + name + '"] .lrg', body());
 const cells = name => $$('.lrg-in', grid(name));
 const cellAt = (name, r, c) => $('.lrg-in[data-r="' + r + '"][data-c="' + c + '"]', grid(name));
 const problems = name => $$('.lrg-problems li', grid(name)).map(li => li.textContent);
 const shownJSON = name => $('.lrg-outcode', grid(name)).textContent;
 const heads = name => $$('thead th', grid(name)).map(th => th.textContent).join('|');
 check(shown() && grid('ports') && grid('envs') && grid('hosts') && document.activeElement === cellAt('ports', 0, 0), 'the lists are not grids, or the first cell has no focus');
 check(heads('ports') === '#|Whole number|Remove' && heads('envs') === '#|Choice|Remove' && heads('hosts') === '#|HostTextrequired|portWhole number|tlsYes/No|envChoice|Remove', 'the columns say ' + heads('hosts'));
 check(cellAt('ports', 0, 0).inputMode === 'numeric' && named(grid('envs'), '+ Add from list') && !named(grid('hosts'), '+ Add from list'), 'a column lacks its keyboard, or Add from list is misplaced');
 type(cellAt('ports', 0, 0), '80');
 key(cellAt('ports', 0, 0), 'Enter');
 check(cells('ports').length === 2 && document.activeElement === cellAt('ports', 1, 0) && shown(), 'Enter on the last row added no item, or sent the answer');
 type(cellAt('ports', 1, 0), '80');
 check(cellAt('ports', 1, 0).getAttribute('aria-invalid') === 'true' && problems('ports').join() === 'Item 2: repeats item 1: the items must be unique', 'the repeat is not flagged: ' + problems('ports'));
 type(cellAt('ports', 1, 0), 'http');
 check(cellAt('ports', 1, 0).title === '"http" is not a number' && !cellAt('ports', 0, 0).hasAttribute('aria-invalid'), 'the wrong type is not flagged on its cell');
 n = posted().length;
 click(named(foot(), 'Send the answer'));
 check(posted().length === n && $('.lrq-ferr', grid('ports').parentElement).textContent === 'has a problem to fix, listed under it', 'a grid with a problem sent, or said ' + $('.lrq-ferr', grid('ports').parentElement).textContent);
 type(cellAt('ports', 1, 0), '443');
 check(!problems('ports').length && shownJSON('ports') === '[80,443]', 'the fixed list shows ' + shownJSON('ports'));
 cellAt('ports', 1, 0).focus();
 key(cellAt('ports', 1, 0), 'ArrowUp');
 check(document.activeElement === cellAt('ports', 0, 0) && cellAt('ports', 0, 0).selectionEnd === 2 && cellAt('ports', 0, 0).selectionStart === 0, 'ArrowUp did not move to the cell above and select it');
 key(cellAt('ports', 0, 0), 'Delete');
 check(cells('ports').map(i => i.value).join() === '443' && document.activeElement === cellAt('ports', 0, 0), 'Delete did not remove the item: ' + cells('ports').map(i => i.value));
 const paste = (target, text) => { const d = new DataTransfer(); d.setData('text/plain', text); target.dispatchEvent(new ClipboardEvent('paste', { clipboardData: d, bubbles: true, cancelable: true })); };
 key(cellAt('ports', 0, 0), 'Enter');
 paste(cellAt('ports', 1, 0), '8080\n9090\n');
 check(shownJSON('ports') === '[443,8080,9090]', 'the pasted block gave ' + shownJSON('ports'));
 // A Choice cell: a value outside the enum is flagged, its list filters,
 // Enter picks, Esc closes the list and not the modal.
 const pop = name => $('.lrg-pop', grid(name));
 type(cellAt('envs', 0, 0), 'qa');
 check(problems('envs').join() === 'Item 1: "qa" is not one of "dev", "prod"' && pop('envs').hidden, 'the value outside the enum is not flagged, or the list shows');
 type(cellAt('envs', 0, 0), 'p');
 check(!pop('envs').hidden && $$('.lrg-opt', pop('envs')).map(o => o.textContent).join() === 'prod' && cellAt('envs', 0, 0).getAttribute('aria-expanded') === 'true', 'the list does not filter to prod');
 key(cellAt('envs', 0, 0), 'Escape');
 check(pop('envs').hidden && shown(), 'Esc did not close the list alone');
 type(cellAt('envs', 0, 0), 'p');
 key(cellAt('envs', 0, 0), 'Enter');
 check(cellAt('envs', 0, 0).value === 'prod' && pop('envs').hidden && !problems('envs').length && shown(), 'Enter did not pick prod');
 click(named(grid('envs'), '+ Add from list'));
 const picks = $$('.lrg-picker input', grid('envs'));
 check(picks.length === 2 && picks[1].disabled && !picks[0].disabled && document.activeElement === picks[0], 'Add from list offers ' + picks.map(p => p.value + p.disabled));
 tick(picks[0]);
 click(named(grid('envs'), 'Add the ticked'));
 check(shownJSON('envs') === '["prod","dev"]' && $('.lrg-picker', grid('envs')).hidden, 'Add from list gave ' + shownJSON('envs'));
 // An object item: a cell per property, Right at the end of a cell moves
 // on, and a required property left blank is flagged.
 type(cellAt('hosts', 0, 1), '22');
 check(problems('hosts').join() === 'Item 1, Host: needs Host', 'the blank required property is not flagged: ' + problems('hosts'));
 type(cellAt('hosts', 0, 0), 'db');
 cellAt('hosts', 0, 0).setSelectionRange(2, 2);
 key(cellAt('hosts', 0, 0), 'ArrowRight');
 check(document.activeElement === cellAt('hosts', 0, 1), 'Right at the end of a cell did not move on');
 type(cellAt('hosts', 0, 2), 'yes');
 check(shownJSON('hosts') === '[{"name":"db","port":22,"tls":true}]', 'the hosts show ' + shownJSON('hosts'));
 // Delete in an empty cell of an item holding other values keeps the item.
 cellAt('hosts', 0, 3).focus();
 key(cellAt('hosts', 0, 3), 'Delete');
 check(shownJSON('hosts') === '[{"name":"db","port":22,"tls":true}]' && document.activeElement === cellAt('hosts', 0, 3), 'Delete in an empty cell removed its item: ' + shownJSON('hosts'));
 // Edit as JSON: the editor's badge names the error's line and column, and
 // Format indents a valid list; the grid takes back a list it can show.
 click(named(grid('hosts'), 'Edit as JSON'));
 const area = () => $('.lje-area', grid('hosts')), badge = () => $('.lje-badge', grid('hosts'));
 check(area() && document.activeElement === area() && JSON.parse(area().value)[0].name === 'db' && badge().textContent === 'Valid JSON' && $$('.lje-ln', grid('hosts')).length === 7, 'Edit as JSON shows ' + (area() && area().value));
 type(area(), '[{"name": "db",\n  "port": 22,]');
 check(badge().textContent === 'Invalid JSON: line 2, column 14: Expected a property name in double quotes, not "]"' && $('.lje-ln.is-bad', grid('hosts')).textContent === '2', 'the badge says ' + badge().textContent);
 check(named(grid('hosts'), 'Format').disabled && problems('hosts')[0].startsWith('The list is not valid JSON: line 2, column 14'), 'invalid JSON can be formatted, or is not listed');
 type(area(), '[{"name":"db","more":{"x":1}}]');
 check(problems('hosts').join() === 'Item 1: has "more", which is not one of its properties', 'a complex value is listed as ' + problems('hosts'));
 click(named(grid('hosts'), 'Edit as a grid'));
 check(area() && $('.lrg-note', grid('hosts')).textContent === 'The grid cannot show this JSON: keep editing it as JSON.', 'the grid took a list it cannot show');
 type(area(), '[{"name":"db","port":22,"tls":true,"env":"dev"}]');
 click(named(grid('hosts'), 'Format'));
 check(area().value === '[\n  {\n    "name": "db",\n    "port": 22,\n    "tls": true,\n    "env": "dev"\n  }\n]' && $('.lje-hl .lje-key', grid('hosts')).textContent === '"name"' && $('.lje-hl .lje-lit', grid('hosts')).textContent === 'true', 'Format gave ' + area().value);
 n = posted().length;
 reply(422, { errors: [{ field: 'ports', msg: '[1]: 8080 is taken' }] });
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'a8', values: { ports: [443, 8080, 9090], envs: ['prod', 'dev'], hosts: [{ name: 'db', port: 22, tls: true, env: 'dev' }] } }, 'the lists');
 await until(() => cellAt('ports', 1, 0).getAttribute('aria-invalid') === 'true', 'the refused item flagged in place');
 check(cellAt('ports', 1, 0).title === '8080 is taken' && problems('ports').join() === 'Item 2: 8080 is taken', 'the server\'s problem shows as ' + problems('ports'));
 click(named(grid('hosts'), 'Edit as a grid'));
 check(!area() && cellAt('hosts', 0, 3).value === 'dev' && cells('hosts').length === 4, 'the grid did not take the JSON back');
 key(document.activeElement, 'Escape');
 click(row('a8'));
 check(cells('ports').map(i => i.value).join() === '443,8080,9090' && cellAt('hosts', 0, 0).value === 'db' && cellAt('ports', 1, 0).getAttribute('aria-invalid') === 'true', 'the reopened grids lost what was entered or the server\'s problem');
 key(document.activeElement, 'Escape');
 await closed('a8');

 // A list of objects whose keys are free: Add column adds a key to name,
 // a column's type is Auto until the person sets it, 3 in an Auto cell is
 // a number and Text keeps it text, Choice takes the column's values as its
 // allowed ones and flags one outside them once they are edited, a column
 // with no key or a repeated one is flagged on its key, and a JSON cell
 // opens in the editor on Alt+Down, which names the line and column of an
 // error and writes the cell back on Ctrl+Enter. The other keys of an item
 // the schema types take its type, and the bounds of an item are flagged
 // in place before Send. A server's error names its column by its key.
 await send(ask('a9', { question_kind: 'form', prompt: 'Tag the hosts.', form: [
  { name: 'tags', type: 'array', items: { type: 'object', extra: { type: '' } } },
  { name: 'limits', type: 'array', items: { type: 'object', columns: [{ name: 'name', type: 'string', required: true }], extra: { type: 'integer', minimum: 0 } } },
  { name: 'codes', type: 'array', items: { type: 'string', max_length: 3, pattern: '^[a-z]+$' } }] }));
 const keyOf = (name, c) => $('.lrg-key[data-c="' + c + '"]', grid(name));
 const typeSel = (name, c) => $('.lrg-type[data-c="' + c + '"]', grid(name));
 const pickType = (name, c, v) => { const s = typeSel(name, c); s.value = v; s.dispatchEvent(new Event('change', { bubbles: true })); };
 const keyDown = (target, k, mods) => target.dispatchEvent(new KeyboardEvent('keydown', Object.assign({ key: k, bubbles: true, cancelable: true }, mods)));
 check(keyOf('tags', 0) && typeSel('tags', 0).value === 'auto' && named(grid('tags'), '+ Add column') && named(grid('limits'), '+ Add column') && !typeSel('limits', 0) && !named(grid('codes'), '+ Add column'), 'the open list lacks its key, its type or Add column');
 type(keyOf('tags', 0), 'env');
 type(cellAt('tags', 0, 0), '3');
 check(shownJSON('tags') === '[{"env":3}]', 'an Auto cell read 3 as ' + shownJSON('tags'));
 pickType('tags', 0, 'string');
 check(shownJSON('tags') === '[{"env":"3"}]' && document.activeElement === typeSel('tags', 0), 'Text did not keep 3 as text: ' + shownJSON('tags'));
 type(cellAt('tags', 0, 0), 'dev');
 key(cellAt('tags', 0, 0), 'Enter');
 type(cellAt('tags', 1, 0), 'prod');
 pickType('tags', 0, 'choice');
 const vals = () => $('.lrg-vals', grid('tags'));
 check(vals() && vals().value === 'dev, prod' && cellAt('tags', 0, 0).getAttribute('role') === 'combobox', 'Choice did not take the column\'s values: ' + (vals() && vals().value));
 type(vals(), 'dev');
 check(cellAt('tags', 1, 0).getAttribute('aria-invalid') === 'true' && problems('tags').join() === 'Item 2, env: "prod" is not one of "dev"', 'the value outside the edited Choice is not flagged: ' + problems('tags'));
 type(vals(), 'dev, prod');
 click(named(grid('tags'), '+ Add column'));
 check(document.activeElement === keyOf('tags', 1) && cells('tags').length === 4 && typeSel('tags', 1).value === 'auto', 'Add column did not add a key to name');
 type(cellAt('tags', 0, 1), '1');
 check(problems('tags').join() === 'Column 2: needs a key' && keyOf('tags', 1).getAttribute('aria-invalid') === 'true', 'a column with no key is not flagged: ' + problems('tags'));
 type(keyOf('tags', 1), 'env');
 check(problems('tags').join() === 'Column 2 (env): repeats the key "env" of column 1', 'a repeated key is listed as ' + problems('tags'));
 type(keyOf('tags', 1), 'deep');
 pickType('tags', 1, 'json');
 check($('.lrg-jsonbtn', grid('tags')) && cellAt('tags', 0, 1).value === '1', 'a JSON column has no editor button, or lost its cell');
 cellAt('tags', 0, 1).focus();
 keyDown(cellAt('tags', 0, 1), 'ArrowDown', { altKey: true });
 const celled = () => $('.lrg-celled', grid('tags')), cellArea = () => $('.lrg-celled .lje-area', grid('tags'));
 check(celled() && document.activeElement === cellArea() && cellArea().value === '1', 'Alt+Down did not open the JSON cell in the editor');
 type(cellArea(), '{"x": [1,');
 check($('.lje-badge', celled()).textContent.startsWith('Invalid JSON: line 1, column 10') && named(celled(), 'Done').disabled, 'the cell\'s editor says ' + $('.lje-badge', celled()).textContent);
 type(cellArea(), '{"x": [1, 2]}');
 n = posted().length;
 keyDown(cellArea(), 'Enter', { ctrlKey: true });
 check(!celled() && cellAt('tags', 0, 1).value === '{"x":[1,2]}' && document.activeElement === cellAt('tags', 0, 1) && posted().length === n && shown(), 'Ctrl+Enter did not write the cell back, or sent the answer');
 check(shownJSON('tags') === '[{"env":"dev","deep":{"x":[1,2]}},{"env":"prod"}]', 'the open list shows ' + shownJSON('tags'));
 type(cellAt('limits', 0, 0), 'a');
 click(named(grid('limits'), '+ Add column'));
 type(keyOf('limits', 1), 'cpu');
 type(cellAt('limits', 0, 1), '-1');
 check(heads('limits') === '#|nameTextrequired|Whole number×|Remove' && cellAt('limits', 0, 1).title === '-1 is below minimum 0', 'the typed other key says ' + heads('limits') + ' and ' + cellAt('limits', 0, 1).title);
 type(cellAt('limits', 0, 1), '2');
 type(cellAt('codes', 0, 0), 'ABCD');
 check(cellAt('codes', 0, 0).title === '"ABCD" is 4 characters, above maxLength 3', 'the maxLength of an item is not flagged: ' + cellAt('codes', 0, 0).title);
 type(cellAt('codes', 0, 0), 'AB');
 check(cellAt('codes', 0, 0).title === '"AB" does not match pattern "^[a-z]+$"', 'the pattern of an item is not flagged: ' + cellAt('codes', 0, 0).title);
 n = posted().length;
 click(named(foot(), 'Send the answer'));
 check(posted().length === n, 'a broken bound sent the answer');
 type(cellAt('codes', 0, 0), 'ab');
 reply(422, { errors: [{ field: 'limits', msg: '[0].cpu: 2 is over the quota' }] });
 click(named(foot(), 'Send the answer'));
 await answered({ id: 'a9', values: { tags: [{ env: 'dev', deep: { x: [1, 2] } }, { env: 'prod' }], limits: [{ name: 'a', cpu: 2 }], codes: ['ab'] } }, 'the open lists');
 await until(() => cellAt('limits', 0, 1).getAttribute('aria-invalid') === 'true', 'the refused key flagged in place');
 check(problems('limits').join() === 'Item 1, cpu: 2 is over the quota', 'the server\'s problem shows as ' + problems('limits'));
 key(document.activeElement, 'Escape');
 click(row('a9'));
 check(keyOf('limits', 1).value === 'cpu' && typeSel('tags', 0).value === 'choice' && vals().value === 'dev, prod' && typeSel('tags', 1).value === 'json' && cellAt('tags', 0, 1).value === '{"x":[1,2]}', 'the reopened grid lost its columns');
 key(document.activeElement, 'Escape');
 await closed('a9');

 // A form's proposal shows its value as looprail.json.value draws it: a
 // nested value's line, never [object Object], and a secret field masked,
 // a chip that opens the value viewer above the modal, out of its queue,
 // where Esc closes the viewer alone.
 await send(ask('a7', { question_kind: 'form', prompt: 'Configure it.', form: [{ name: 'name', type: 'string' }],
  proposal: { value: { db: { host: 'db.internal', ports: [5432, 5433] }, api_key: 'sk-1' } } }));
 const formProp = $('.lra-proposal', body());
 const pchip = formProp && $('.lra-pvalue .jv-chip', formProp);
 check(visible(formProp) && pchip && !formProp.textContent.includes('[object Object]') && formProp.textContent.includes('"host"') && !formProp.textContent.includes('sk-1'), 'the form\'s proposal shows ' + (formProp && formProp.innerText));
 click(pchip);
 const pview = $('dialog.jv-dlg[open]');
 check(pview && pview.matches(':modal') && pview.contains(document.activeElement) && looprail.modal.openName() === 'requests', 'the chip opened no viewer over the modal');
 check(pview.innerText.includes('db.internal') && !pview.innerText.includes('sk-1'), 'the viewer shows ' + pview.innerText);
 key(document.activeElement, 'Escape');
 check(looprail.modal.openName() === 'requests', 'Esc in the viewer closed the request modal');
 click($('.jv-close', pview));
 check(!$('dialog.jv-dlg') && looprail.modal.openName() === 'requests', 'Close closed more than the viewer');
 key(document.activeElement, 'Escape');
 await closed('a7');

 // text: the prompt's HTML shows as text and its images as their alt
 // text, a link opens in a new tab, the files show, a file goes with the
 // answer, and the proposal's text answers it.
 const page = /** @type {any} */ (window);
 page.pwned = 0;
 await send(ask('a5', { question_kind: 'text', prompt: 'Look <script>window.pwned = 1<\/script> <img src=http://example.invalid/x.png onerror="window.pwned = 2">\n\n![a chart](http://example.invalid/c.png) and [the doc](https://example.com/doc)',
  attachments: [{ name: 'plan.md', label: 'The plan', size: 2048, type: 'text/markdown' }, { name: 'shot.png', type: 'image/png', image: true }],
  proposal: { text: 'Use the staging bucket.', evidence: 'The config names staging.' } }));
 const prompt = $('.lra-prompt', body());
 check(!$('script, img', prompt) && prompt.textContent.includes('<script>window.pwned = 1<\/script>') && prompt.textContent.includes('a chart and the doc'), 'the prompt holds ' + plain(prompt.innerHTML));
 const doc = $$('a', prompt).find(a => a.textContent === 'the doc');
 check(doc && doc.getAttribute('href') === 'https://example.com/doc' && $$('a', prompt).every(a => a.target === '_blank' && a.rel === 'noopener noreferrer'), 'the links open as ' + plain($$('a', prompt).map(a => a.outerHTML)));
 check(prompt.classList.contains('md') && $('.lra-pwhy.md', body()), 'the prompt and the proposal\'s why are not in the Markdown box');
 check(page.pwned === 0, 'the prompt ran a script');
 const links = $$('.lra-flink', body());
 check(links.map(a => a.getAttribute('href')).join() === 'content?of=attachment&id=a5&index=0,content?of=attachment&id=a5&index=1' && links[0].textContent === 'The plan' && links[0].hasAttribute('download'), 'the files link ' + plain(links.map(a => a.outerHTML)));
 const previews = $$('img', body());
 check(previews.length === 1 && previews[0].getAttribute('src') === 'content?of=attachment&id=a5&index=1' && $('.lra-fabout', body()).textContent.includes('2 KB'), 'the files show ' + plain($('.lra-files', body()).innerHTML));
 check(document.activeElement === $('textarea', body()) && $('.lra-pvalue', body()).textContent === 'Use the staging bucket.' && $('.lra-proposal', body()).textContent.includes('The config names staging.'), 'the text question lacks its box with focus, or its proposal');
 const sent = [], real = window.fetch;
 window.fetch = /** @type {any} */ ((url, init) => {
  if (!String(url).startsWith('upload?')) return real(url, init);
  sent.push({ url, kind: init.headers['Content-Type'], name: init.body.name });
  return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true, files: ['logo.png'] }) });
 });
 const pick = $('input[type="file"]', body()), files = new DataTransfer();
 files.items.add(new File(['PNG'], 'logo.png', { type: 'image/png' }));
 pick.files = files.files;
 pick.dispatchEvent(new Event('change', { bubbles: true }));
 await until(() => $$('.lra-sent li', body()).map(li => li.textContent).join() === 'logo.png', 'the file sent');
 window.fetch = real;
 check(sent.length === 1 && sent[0].url === 'upload?id=a5&name=logo.png' && sent[0].kind === 'application/octet-stream' && sent[0].name === 'logo.png', 'the upload went as ' + JSON.stringify(sent));
 click(named(body(), 'Use this answer'));
 await answered({ id: 'a5', values: 'Use the staging bucket.' }, 'the proposal\'s text');
 await closed('a5');

 // An empty text answer sends nothing; what was typed stays across a close;
 // Ctrl+Enter sends; Let the agent decide declines.
 await send(ask('a6', { question_kind: 'text', prompt: 'Anything else?' }));
 n = posted().length;
 click(named(foot(), 'Send the answer'));
 check(posted().length === n && msg().startsWith('Write an answer first'), 'an empty answer posted');
 type($('textarea', body()), 'No, ship it.');
 key(document.activeElement, 'Escape');
 click(row('a6'));
 check($('textarea', body()).value === 'No, ship it.' && document.activeElement === $('textarea', body()), 'the reopened question lost what was typed');
 n = posted().length;
 key($('textarea', body()), 'Enter');
 check(posted().length === n && shown(), 'a plain Enter in the text box sent the answer');
 reply(409, { error: 'the run is not waiting for that' });
 $('textarea', body()).dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true, cancelable: true }));
 await answered({ id: 'a6', values: 'No, ship it.' }, 'the text');
 await until(() => msg() === 'the run is not waiting for that', 'the refused text');
 click(named(foot(), 'Let the agent decide'));
 await answered({ id: 'a6', action: 'decline' }, 'Let the agent decide');
 await until(() => ov().hidden, 'the modal to close after Let the agent decide');
 check($('.lm-toast').textContent === 'Sent: Let the agent decide.', 'the toast says ' + $('.lm-toast').textContent);
 await closed('a6');
 check($('#requests').hidden && shut(), 'the questions left something open');
 pass();
});
