// live-confirm.js feeds the live page of ship.toml the confirmation of a new
// run and the inputs a run asks for, and answers them in the request modal
// as a person would: a real dialog that opens by itself with the keys on
// Start, its foot in view, the inputs, the models and the limits filled in,
// each section opened with Change, an edit marked and reset, Failover and
// Pin model with only the configured models, an agent with one model
// read-only, an error that keeps Start from sending and puts the keys on its
// field, a refusal of the run beside its field, Start unchanged, Cancel, and
// the command line the choices make. Closing it sends nothing and leaves a
// row that opens it again as it was left, with a refusal that names a field
// or none, also once the request is drawn anew, but no note of Copy; Esc
// closes it while an answer is on its way. A looprail on stdin is named by a
// placeholder in the command line, and an input of a string or more types
// carries its text as the run reads it. The inputs a run
// asks for show in the same modal with only Inputs, a default in the
// summary, Start and Cancel. A request answered elsewhere opens only from
// its row, read-only, and the modal never opens over another. A review the
// run took as it asked whether to continue from a checkpoint gives the
// modal to that question.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const sorted = o => JSON.stringify(o, Object.keys(o).sort());
 const last = () => posted()[posted().length - 1];
 const answered = async (want, what) => {
  const n = posted().length;
  await until(() => posted().length > n, what + ' posted');
  check(posted().length === n + 1, what + ' posted ' + JSON.stringify(posted().slice(n)));
  check(sorted(last()) === sorted(want), what + ' posted ' + JSON.stringify(last()) + ', not ' + JSON.stringify(want));
 };
 const ov = () => $('.lrc-ov'), sheet = () => $('.lrc-sheet');
 const shown = () => !ov().hidden && visible(sheet());
 const row = id => $('.lrq-qrow[data-lrq-req="' + id + '"]', $('#requests'));
 const says = id => $('.lrq-rowopen', row(id)).textContent;
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const start = () => named(sheet(), 'Start the run');
 const section = key => $('[data-sec="' + key + '"]', sheet());
 const field = name => $('[data-field="' + name + '"]', sheet());
 const ferr = name => $('.lrq-ferr', field(name).closest('.lrc-field')).textContent;
 const msg = () => $('.lrq-msg', sheet()).textContent;
 const type = (input, text) => { input.value = text; input.dispatchEvent(new Event('input', { bubbles: true })); };
 const pick = (select, value) => { select.value = value; select.dispatchEvent(new Event('change', { bubbles: true })); };
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const reply = (status, body) => {
  const real = window.fetch;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(route(url, init).body);
   return Promise.resolve({ ok: false, status, json: () => Promise.resolve(body) });
  });
 };
 // hold keeps the next answer on its way until the function it gives is
 // called with the status the server answers.
 const hold = () => {
  const real = window.fetch;
  let done = null;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(route(url, init).body);
   return new Promise(resolve => { done = status => resolve({ ok: status === 200, status, json: () => Promise.resolve({ ok: true }) }); });
  });
  return status => done(status);
 };
 const request = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'confirm', confirm: {
  file: 'ship.toml',
  inputs: [
   { name: 'task', schema: { type: 'string' }, describe: 'string', description: 'What to build.', required: true, value: 'fix login', source: 'given' },
   { name: 'count', schema: { type: 'integer', minimum: 1 }, describe: 'integer, minimum 1', required: false, default: '2', value: '2', source: 'default' },
   { name: 'mode', schema: { type: 'string', enum: ['fast', 'slow'] }, describe: 'one of fast, slow', required: false, default: 'fast', value: 'fast', source: 'default' }],
  agents: [{ name: 'coder', models: ['claude opus-5-5', 'codex gpt-5'] }, { name: 'reviewer', models: ['claude sonnet-5-5'] }],
  limits: [{ key: 'agent.claude-agent-acp', max: 2, source: 'file' }, { key: 'shell', source: 'none' }],
  kinds: [{ key: 'agent', max: 30, source: 'default' }] } }, extra) });
 const sum = key => $$('.lrc-row', section(key)).map(r => $('dt', r).textContent + '=' + $('.lrc-val', r).textContent).join(';');

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await send({ type: 'snapshot', run: { state: 'starting', loop: 'ship' }, steps: [], requests: [], limits: {} });
 const opener = $('#theme-toggle');
 opener.focus();

 // The review opens by itself in a modal dialog, filled in, with every
 // section closed, its foot in view and Start with the keys.
 await send(request('confirm'));
 check(shown(), 'the review did not open in a modal');
 check(sheet().getAttribute('role') === 'dialog' && sheet().getAttribute('aria-modal') === 'true' && sheet().getAttribute('aria-labelledby') === 'lrc-title', 'the modal is not a labelled modal dialog');
 check($('#lrc-title').textContent === 'Review the run before it starts' && $('#lrc-sub').textContent.includes('Nothing runs until you start'), 'the modal is titled ' + $('.lrc-mhead').textContent);
 check(ov().dataset.el === 'requests' && ov().dataset.tint === 'ask', 'the modal is not the amber one of the requests');
 check(visible(row('confirm')) && row('confirm').textContent.includes('The run waits for you to start it') && says('confirm') === 'Open', 'the review has no row in #requests');
 check($('#requests').inert, 'the page behind the modal is not inert');
 check($$('.lrc-sec', sheet()).map(s => $('.lrc-title', s).textContent).join() === 'Inputs,Models,Limits', 'the sections are not Inputs, Models and Limits');
 check(sum('inputs') === 'task=fix login;count=2;mode=fast', 'the inputs summary is ' + sum('inputs'));
 check(sum('models') === 'coder=Failover: claude opus-5-5 → codex gpt-5;reviewer=claude sonnet-5-5 (one model)', 'the models summary is ' + sum('models'));
 check(sum('limits') === 'agent.claude-agent-acp=2;shell=no cap;agent (all runs)=30', 'the limits summary is ' + sum('limits'));
 check($$('.lrc-body', sheet()).every(b => b.hidden), 'a section is open before Change');
 check(document.activeElement === start(), 'Start does not have the keys');
 check($('.lrc-foot').contains(start()) && named($('.lrc-foot'), 'Cancel') && named($('.lrc-foot'), 'Copy as command line'), 'the foot does not hold Start, Cancel and Copy as command line');

 // Start starts the run with every field as shown; the modal closes once
 // the run took it, and a toast says what was sent.
 click(start());
 await answered({ id: 'confirm', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: null },
  limits: { 'agent.claude-agent-acp': '2', shell: '' }, kinds: { agent: '30' } } }, 'Start');
 await until(() => ov().hidden, 'the modal to close after Start');
 check($('.lm-toast').textContent === 'Sent: Start the run.', 'the toast says ' + $('.lm-toast').textContent);
 check(document.activeElement === opener, 'focus did not go back to what had it');
 check(says('confirm') === 'Sending…', 'the row does not say the answer is on its way');
 await send({ type: 'closed', id: 'confirm' });
 check(!row('confirm') && $('#requests').hidden, 'a closed review left its row');

 // Change opens a section in place; an edit is marked, summed and reset.
 await send(request('c2'));
 check(shown(), 'the second review did not open');
 click(named(section('inputs'), 'Change'));
 check(visible($('.lrc-body', section('inputs'))) && !visible($('.lrc-sum', section('inputs'))), 'Change does not open the inputs');
 check(named(section('inputs'), 'Done') && $('[aria-expanded="true"]', section('inputs')), 'the button does not say Done');
 type(field('count'), '5');
 check($('.lrc-count', section('inputs')).textContent === '1 edited', 'the section does not count the edit');
 check(visible($('.lrc-reset', field('count').closest('.lrc-field'))), 'an edited field has no Reset');
 click(named(section('inputs'), 'Done'));
 check(sum('inputs') === 'task=fix login;count=5;mode=fast' && visible($('.lrc-edited', $$('.lrc-row', section('inputs'))[1])), 'the summary does not show the edit');
 click(named(section('inputs'), 'Change'));
 click($('.lrc-reset', field('count').closest('.lrc-field')));
 check(field('count').value === '2' && $('.lrc-count', section('inputs')).textContent === '', 'Reset does not put the input back');
 type(field('mode'), 'slow');
 type(field('task'), 'fix logout');
 click(named(section('inputs'), 'Reset section'));
 check(field('mode').value === 'fast' && field('task').value === 'fix login', 'Reset section does not put the inputs back');

 // Models: Failover or Pin model, and only the configured models.
 click(named(section('models'), 'Change'));
 const how = $('[data-part="how"]', section('models')), pin = $('[data-part="pin"]', section('models'));
 check([...how.options].map(o => o.textContent).join() === 'Failover,Pin model', 'the behaviour is not Failover and Pin model: ' + [...how.options].map(o => o.textContent));
 check(how.value === 'failover' && !visible(pin), 'a pin shows while the agent fails over');
 pick(how, 'pin');
 check(visible(pin) && [...pin.options].map(o => o.textContent).join() === 'claude opus-5-5,codex gpt-5', 'Pin model does not offer the configured models, by name');
 pick(pin, '1');
 check(sum('models').startsWith('coder=Pin model: codex gpt-5;'), 'the summary does not say the pin: ' + sum('models'));
 check($$('select', section('models')).length === 2 && $$('.lrc-field', section('models')).length === 2 && $$('input', section('models')).length === 0, 'the models offer a way besides the two menus');
 check(section('models').textContent.includes('claude sonnet-5-5 · one model, read-only'), 'an agent with one model is not read-only');

 // Limits, an error that stops Start, and the keys on its field.
 click(named(section('limits'), 'Change'));
 type(field('limits.shell'), '4');
 type(field('limits.agent.claude-agent-acp'), '0');
 check(start().getAttribute('aria-disabled') === 'true', 'Start is not marked unavailable with a wrong limit');
 let n = posted().length;
 click(start());
 check(posted().length === n, 'Start sent a wrong limit');
 check(document.activeElement === field('limits.agent.claude-agent-acp') && field('limits.agent.claude-agent-acp').getAttribute('aria-invalid') === 'true', 'the keys are not on the field in error');
 check(ferr('limits.agent.claude-agent-acp').includes('whole number of at least 1'), 'the error is not beside its field');
 type(field('limits.agent.claude-agent-acp'), '3');
 type(field('kinds.agent'), '12');

 // With every section open, the body scrolls and the foot stays in view,
 // once the entrance ended.
 ov().getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
 const foot = $('.lrc-foot').getBoundingClientRect();
 check(foot.top >= 0 && foot.bottom <= innerHeight + 1, 'the foot is out of view: ' + foot.top + ' to ' + foot.bottom + ' of ' + innerHeight);
 check(innerWidth >= 900 || $('.lrc-main').scrollHeight > $('.lrc-main').clientHeight, 'the body of the open review does not scroll on a phone');

 // The run refuses a value: its error shows beside the field, and the
 // modal stays open.
 reply(422, { errors: [{ field: 'task', msg: 'task is too short' }] });
 click(start());
 await answered({ id: 'c2', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: 1 },
  limits: { 'agent.claude-agent-acp': '3', shell: '4' }, kinds: { agent: '12' } } }, 'Start with edits');
 await until(() => ferr('task') === 'task is too short', 'the refusal beside task');
 check(shown() && visible($('.lrc-body', section('inputs'))) && document.activeElement === field('task'), 'the run\'s error did not open its section and take the keys');
 check(!start().disabled, 'a refused review left the modal busy');

 // The request again keeps what was typed.
 await send(request('c2'));
 check(field('limits.shell').value === '4' && $('[data-part="pin"]', section('models')).value === '1' && ferr('task') === 'task is too short', 'the request again lost what was typed');

 // Esc closes it, sends nothing, and leaves the run waiting; its row opens
 // it again as it was left, and the close button closes it too.
 n = posted().length;
 key(document.activeElement, 'Escape');
 check(ov().hidden && posted().length === n, 'Esc did not close the review without answering');
 check(visible(row('c2')) && !$('#requests').inert, 'closing the review left no row');
 click(row('c2'));
 check(shown() && document.activeElement === start(), 'the row did not open the review with the keys on Start');
 check(field('limits.shell').value === '4' && field('kinds.agent').value === '12' && $('[data-part="pin"]', section('models')).value === '1', 'the review did not keep the edits');
 check(ferr('task') === 'task is too short' && field('task').getAttribute('aria-invalid') === 'true', 'the review did not keep the refusal beside task');
 click($('.lrc-x', sheet()));
 check(ov().hidden && document.activeElement === row('c2'), 'the close button did not close the review and give focus back to the row');
 click(row('c2'));

 // The command line reflects the choices, and no secret configuration.
 click(named(sheet(), 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', sheet())), 'the command line');
 const cmd = $('.lrc-cmd', sheet()).textContent;
 check(cmd === "looprail run ship.toml '{\"task\":\"fix login\",\"count\":2,\"mode\":\"fast\"}' --limit agent.claude-agent-acp=3 --limit shell=4 --kind-limit agent=12 --set @coder llm=1", 'the command line is ' + cmd);
 check(!cmd.includes('env.') && !cmd.includes('--set-file'), 'the command line has configuration of a secret');

 // Cancel sends no start.
 click(named(sheet(), 'Cancel'));
 await answered({ id: 'c2', confirm: { start: false } }, 'Cancel');
 await until(() => ov().hidden, 'the modal to close after Cancel');
 check($('.lm-toast').textContent === 'Sent: Cancel the run.', 'the toast says ' + $('.lm-toast').textContent);
 await send({ type: 'closed', id: 'c2' });

 // An object or an array input is entered as JSON: its value shows as JSON, the
 // command line carries it as JSON, and a wrong entry shows the run's message.
 await send(request('c3', { confirm: { file: 'ship.toml', inputs: [
  { name: 'meta', schema: { type: 'object' }, describe: 'object', required: true, value: '{"a":1}', source: 'given' },
  { name: 'tags', schema: { type: 'array', items: { type: 'string' } }, describe: 'array of string', required: false, default: '[]', value: '["x"]', source: 'given' },
  { name: 'depth', schema: { type: 'integer' }, describe: 'integer', required: false, default: '3', value: '3', source: 'default' }] } }));
 check(sum('inputs') === 'meta={"a":1};tags=["x"];depth=3', 'the JSON inputs summary is ' + sum('inputs'));
 click(named(section('inputs'), 'Change'));
 check(field('meta').tagName === 'TEXTAREA' && field('tags').tagName === 'TEXTAREA' && field('depth').tagName === 'INPUT', 'the controls of the JSON inputs are ' + field('meta').tagName + ' ' + field('tags').tagName + ' ' + field('depth').tagName);
 // The JSON is written in the JSON editor, around the textarea: its tokens
 // coloured, its lines numbered, and its badge says whether it is valid.
 const editor = name => field(name).closest('.lje'), badge = name => $('.lje-badge', editor(name)).textContent;
 check(editor('meta') && editor('tags') && !field('depth').closest('.lje') && badge('meta') === 'Valid JSON' && $('.lje-hl .lje-key', editor('meta')).textContent === '"a"', 'the JSON inputs have no JSON editor');
 type(field('meta'), '{"a": 2, "b": [1]}');
 check(badge('meta') === 'Valid JSON' && $('.lje-hl', editor('meta')).textContent === '{"a": 2, "b": [1]}\n', 'the editor did not draw what was typed');
 type(field('tags'), '["x",\n "y"');
 check(badge('tags') === 'Invalid JSON: line 2, column 5: Expected , or ] after an item, not the end of the text' && $('.lje-fmt', editor('tags')).disabled, 'the bad JSON shows ' + badge('tags'));
 type(field('tags'), '["x"]');
 click(named(sheet(), 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', sheet())), 'the command line of the JSON inputs');
 check($('.lrc-cmd', sheet()).textContent === "looprail run ship.toml '{\"meta\":{\"a\":2,\"b\":[1]},\"tags\":[\"x\"],\"depth\":3}'", 'the command line is ' + $('.lrc-cmd', sheet()).textContent);
 type(field('tags'), 'x');
 reply(422, { errors: [{ field: 'tags', msg: 'x is not an array' }] });
 click(start());
 await answered({ id: 'c3', confirm: { start: true, inputs: { meta: '{"a": 2, "b": [1]}', tags: 'x', depth: '3' }, models: {}, limits: {}, kinds: {} } }, 'Start with JSON');
 await until(() => ferr('tags') === 'x is not an array', 'the message of the schema beside tags');
 await send({ type: 'closed', id: 'c3' });
 check(ov().hidden, 'a closed request left its modal open');

 // A required input nothing gave stops Start until it is filled in.
 await send(request('c4', { confirm: { file: 'ship.toml', inputs: [{ name: 'task', schema: { type: 'string' }, describe: 'string', required: true, value: '', source: 'required' }] } }));
 check(sheet().textContent.includes('required') && start().getAttribute('aria-disabled') === 'true', 'a required input with no value does not hold Start');
 n = posted().length;
 click(start());
 check(posted().length === n && ferr('task') === 'is required', 'Start sent an empty required input');
 await send({ type: 'closed', id: 'c4' });

 // A refusal that names no field, and a plain error, show again after a
 // close and a reopen.
 await send(request('c5'));
 reply(422, { errors: [{ field: '', msg: 'the inputs do not agree' }] });
 click(start());
 await until(() => msg() === 'the inputs do not agree', 'the refusal that names no field');
 key(document.activeElement, 'Escape');
 click(row('c5'));
 check(msg() === 'the inputs do not agree', 'the refusal that names no field did not show again: ' + msg());
 // Both show again once the request is drawn anew, too.
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c5' });
 await send(request('c5'));
 click(row('c5'));
 check(shown() && msg() === 'the inputs do not agree', 'the refusal that names no field did not show once the request was drawn anew: ' + msg());
 reply(409, { error: 'the run no longer waits for this answer' });
 click(start());
 await until(() => msg() === 'the run no longer waits for this answer', 'the plain error');
 check(!start().disabled && document.activeElement === start(), 'a refused answer did not give Start back with the keys');
 key(document.activeElement, 'Escape');
 click(row('c5'));
 check(msg() === 'the run no longer waits for this answer', 'the plain error did not show again: ' + msg());
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c5' });
 await send(request('c5'));
 click(row('c5'));
 check(shown() && msg() === 'the run no longer waits for this answer', 'the plain error did not show once the request was drawn anew: ' + msg());
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c5' });

 // A looprail read from stdin is named by a placeholder path in the command
 // line, and an input of a string or more types carries its text as the run
 // reads it: JSON that passes the schema, every rule of it, with its digits
 // as typed, and a string when not. The note of Copy shows, and is gone once
 // the modal closes and opens again, or the request is drawn anew.
 await send(request('c9', { confirm: { file: '-', inputs: [
  { name: 'n', schema: { type: ['string', 'integer'] }, describe: 'string or integer', required: false, value: '1.5', source: 'given' },
  { name: 'm', schema: { type: ['string', 'integer'] }, describe: 'string or integer', required: false, value: '7', source: 'given' },
  { name: 'b', schema: { type: ['string', 'integer'], minimum: 10 }, describe: 'string or integer', required: false, value: '5', source: 'given' },
  { name: 'g', schema: { type: ['string', 'integer'] }, describe: 'string or integer', required: false, value: '9007199254740993', source: 'given' }] } }));
 check(shown() && $('#lrc-sub').textContent.includes('the looprail on stdin'), 'the review of a looprail on stdin is titled ' + $('.lrc-mhead').textContent);
 const clipboard = navigator.clipboard, copied = [];
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: text => { copied.push(text); return Promise.resolve(); } } });
 click(named(sheet(), 'Copy as command line'));
 await until(() => msg() === 'Copied the command line.', 'the note of Copy');
 const stdinCmd = "looprail run path/to/looprail.toml '{\"n\":\"1.5\",\"m\":7,\"b\":\"5\",\"g\":9007199254740993}'";
 check($('.lrc-cmd', sheet()).textContent === stdinCmd && copied.join() === stdinCmd, 'the command line of the looprail on stdin is ' + $('.lrc-cmd', sheet()).textContent + ', copied ' + copied.join());
 key(document.activeElement, 'Escape');
 click(row('c9'));
 check(shown() && msg() === '', 'the note of Copy showed again after a close and an open: ' + msg());
 click(named(sheet(), 'Copy as command line'));
 await until(() => msg() === 'Copied the command line.', 'the note of Copy again');
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: clipboard });
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c9' });
 await send(request('c9', { confirm: { file: '-', inputs: [] } }));
 click(row('c9'));
 check(shown() && msg() === '', 'the note of Copy showed once the request was drawn anew: ' + msg());
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c9' });

 // A request drawn anew with errors of its own shows them, though none
 // were kept for it.
 await send(request('c10'));
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c10' });
 await send(request('c10', { errors: [{ field: 'task', msg: 'task is too short' }] }));
 click(row('c10'));
 check(shown() && ferr('task') === 'task is too short', 'the request drawn anew did not show its own errors: ' + ferr('task'));
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c10' });

 // While an answer is on its way the modal is busy with the keys on its
 // close button, and Esc closes it.
 await send(request('c6'));
 const done = hold();
 click(start());
 check(start().disabled && named(sheet(), 'Cancel').disabled && sheet().getAttribute('aria-busy') === 'true', 'the modal is not busy while the answer is on its way');
 check(document.activeElement === $('.lrc-x', sheet()), 'the keys are not on the close button while the answer is on its way');
 key(document.activeElement, 'Escape');
 check(ov().hidden, 'Esc did not close the busy modal');
 check(says('c6') === 'Sending…', 'the row does not say the answer is on its way');
 await until(() => sorted(last()) === sorted({ id: 'c6', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: null }, limits: { 'agent.claude-agent-acp': '2', shell: '' }, kinds: { agent: '30' } } }), 'the held Start posted');
 done(200);
 await until(() => $('.lm-toast').textContent === 'Sent: Start the run.' && $('.lm-toast').classList.contains('is-on'), 'the toast of the answer sent from a closed modal');
 await send({ type: 'closed', id: 'c6' });

 // On a run with a checkpoint, the run takes Start once it asks whether
 // to continue: the server sends that question, then closes the review,
 // then answers the post. The modal moves on to the question, which takes
 // the keys, and the review is gone with its row.
 await send(request('c11'));
 check(shown(), 'the review of a run with a checkpoint did not open');
 const started = hold();
 click(start());
 await until(() => last() && last().id === 'c11', 'the Start of a run with a checkpoint posted');
 await send({ type: 'request', request: { id: 'checkpoint', kind: 'checkpoint', dir: '/runs/ship', saved: '2026-11-09T10:00:00Z', finished: ['build'] } });
 check(shown() && $('#lrc-title').textContent === 'Review the run before it starts', 'the checkpoint question replaced the review before it closed');
 await send({ type: 'closed', id: 'c11' });
 started(200);
 await until(() => shown() && $('#lrc-title').textContent === 'Continue from the checkpoint?', 'the checkpoint question in the modal');
 check(!row('c11') && !start(), 'the review stayed once the checkpoint question opened');
 check(document.activeElement === named(sheet(), 'Continue'), 'Continue does not have the keys');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'checkpoint' });

 // The inputs a run asks for open in the same modal, with only Inputs.
 await send({ type: 'request', request: { id: 'in1', kind: 'inputs', fields: [
  { name: 'task', schema: { type: 'string' }, describe: 'string', description: 'What to build.', required: true },
  { name: 'branch', schema: { type: 'string' }, describe: 'string', default: 'main', required: false },
  { name: 'mode', schema: { type: 'string', enum: ['fast', 'slow'] }, describe: 'one of fast, slow', given: 'slow', required: false }] } });
 check(shown(), 'the inputs did not open in the modal');
 check($('#lrc-title').textContent === 'The run needs its inputs' && $('#lrc-sub').textContent === 'An input is missing or not valid. Give it to start the run, or cancel it.', 'the inputs modal is titled ' + $('.lrc-mhead').textContent);
 check($$('.lrc-sec', sheet()).map(s => $('.lrc-title', s).textContent).join() === 'Inputs', 'the inputs modal shows ' + $$('.lrc-title', sheet()).map(t => t.textContent));
 check(sum('inputs') === 'task=—;branch=main;mode=slow', 'the inputs summary is ' + sum('inputs'));
 check($('.lrc-tag', $$('.lrc-row', section('inputs'))[1]).textContent === 'default', 'the default is not marked as the default');
 check(document.activeElement === start() && named(sheet(), 'Cancel') && named(sheet(), 'Copy as command line'), 'the inputs modal lacks Start with the keys, Cancel or Copy as command line');
 check(visible(row('in1')) && row('in1').textContent.includes('The run needs its inputs') && says('in1') === 'Open', 'the inputs have no row');
 check($$('.lrq-field', $('#requests')).length === 0 && $$('[data-lrq-req="in1"]').length === 1, 'a second inputs form shows');
 n = posted().length;
 click(start());
 check(posted().length === n && ferr('task') === 'is required' && document.activeElement === field('task'), 'Start sent an empty required input');
 check($('.lrq-req', field('task').closest('.lrc-field')) && $('.lrq-desc', field('task').closest('.lrc-field')).textContent === 'What to build.', 'the task field lacks required or its description');
 check(field('mode').tagName === 'SELECT' && field('mode').value === 'slow' && field('branch').placeholder === 'main', 'the fields do not show what was given and the default');
 type(field('task'), 'x');
 type(field('branch'), 'dev');
 reply(422, { errors: [{ field: 'task', msg: 'task is too short' }, { field: '', msg: 'the inputs do not agree' }] });
 click(start());
 await answered({ id: 'in1', values: { task: 'x', branch: 'dev', mode: 'slow' } }, 'the inputs');
 await until(() => ferr('task') === 'task is too short', 'the error beside task');
 check(msg() === 'the inputs do not agree' && !start().disabled && document.activeElement === field('task'), 'the refused inputs did not show their errors');
 click(named(sheet(), 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', sheet())), 'the command line of the inputs');
 check($('.lrc-cmd', sheet()).textContent === "looprail run path/to/looprail.toml '{\"task\":\"x\",\"branch\":\"dev\",\"mode\":\"slow\"}'", 'the command line of the inputs is ' + $('.lrc-cmd', sheet()).textContent);
 click(named(sheet(), 'Cancel'));
 await answered({ id: 'in1', cancel: true }, 'Cancel of the inputs');
 await until(() => ov().hidden, 'the modal to close after Cancel of the inputs');
 await send({ type: 'closed', id: 'in1' });

 // A request answered elsewhere never opens by itself; its row shows it
 // read-only.
 await send(request('c7', { elsewhere: true }));
 check(ov().hidden && says('c7') === 'Show', 'a review answered elsewhere opened by itself, or has no Show');
 click(row('c7'));
 check(shown() && sheet().textContent.includes('Answer it where the run was started') && !start() && !named(sheet(), 'Cancel') && !named(sheet(), 'Change'), 'the review answered elsewhere is not read-only');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c7' });

 // It never opens over another modal: it waits until that one closes.
 await send({ type: 'request', request: { id: 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed.', choices: ['retry', 'stop'], failure: { error: 'exit 1' } } });
 check(!$('.lrq-ov').hidden, 'the failure modal did not open');
 await send(request('c8'));
 check(ov().hidden && !$('.lrq-ov').hidden, 'the review opened over the failure modal');
 key(document.activeElement, 'Escape');
 check($('.lrq-ov').hidden && shown(), 'the review did not open once the failure modal closed');
 key(document.activeElement, 'Escape');
 await send({ type: 'closed', id: 'c8' });
 await send({ type: 'closed', id: 'f1' });
 pass();
});
