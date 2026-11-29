// live-confirm.js feeds the live page of ship.toml the confirmation of a new
// run and answers it as a person would, in the modal it opens by itself, as
// the run asks it before any step: the inputs, the models and the limits
// filled in, each section opened with Change, an edit marked and reset,
// Failover and Pin model with only the configured models, an agent with one
// model read-only, an error that keeps Start from sending and puts the keys
// on its field, a refusal of the run beside its field with the modal still
// open, Start unchanged with the keys on it, Cancel, the command line the
// choices make, and what was edited kept over a close with the row bringing
// the modal back, which starts nothing. #requests holds the row alone. The
// foot stays in view at a phone's size and at a desktop's. An inputs request
// opens the same modal with only its Inputs section, whose Start posts the
// values and whose Cancel posts a cancel.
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
 const row = () => $('.lrq-row[data-lrq-open="confirm"]');
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const section = key => $('[data-sec="' + key + '"]', sheet);
 const field = name => $('[data-field="' + name + '"]', sheet);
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
 const request = (extra) => ({ type: 'request', request: Object.assign({ id: 'confirm', kind: 'confirm', confirm: {
  file: 'ship.toml',
  inputs: [
   { name: 'task', type: 'string', describe: 'string', description: 'What to build.', required: true, value: 'fix login', source: 'given' },
   { name: 'count', type: 'int', describe: 'int, min 1, default 2', required: false, default: '2', value: '2', source: 'default' },
   { name: 'mode', type: 'enum', describe: 'one of fast, slow', values: ['fast', 'slow'], required: false, default: 'fast', value: 'fast', source: 'default' }],
  agents: [{ name: 'coder', models: ['claude opus-5-5', 'codex gpt-5'] }, { name: 'reviewer', models: ['claude sonnet-5-5'] }],
  limits: [{ key: 'agent.claude-agent-acp', max: 2, source: 'file' }, { key: 'shell', source: 'none' }],
  kinds: [{ key: 'agent', max: 30, source: 'default' }] } }, extra) });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const ov = $('.lrr-ov'), sheet = $('.lrr-sheet'), foot = $('.lrr-foot');
 await send({ type: 'snapshot', run: { state: 'starting', loop: 'ship' }, steps: [], requests: [], limits: {} });

 // The review opens in a modal before any step runs, filled in with every
 // section closed and Start with the keys; #requests holds its row alone.
 await send(request());
 check(!ov.hidden && visible(sheet) && !$('#requests').hidden, 'the confirmation does not open its modal');
 check(sheet.getAttribute('role') === 'dialog' && sheet.getAttribute('aria-modal') === 'true' && sheet.getAttribute('aria-labelledby') === 'lrr-title' && $('#lrr-title').textContent === 'Review the run before it starts', 'the modal is not a labelled dialog');
 check(visible(row()) && row().textContent.includes('The run waits for you to start it') && $('.lrq-rowopen', row()).textContent === 'Open', 'the row says ' + (row() && row().textContent));
 check($$('#requests form, #requests input, #requests select, #requests textarea, #requests button:not(.lrq-row)').length === 0, '#requests holds more than a row');
 check($('form.lrr-form', sheet) && sheet.textContent.includes('Nothing runs until you start'), 'the confirmation does not say nothing runs yet');
 check($$('.lrc-sec', sheet).map(s => $('.lrc-title', s).textContent).join() === 'Inputs,Models,Limits', 'the sections are not Inputs, Models and Limits');
 const sum = key => $$('.lrc-row', section(key)).map(r => $('dt', r).textContent + '=' + $('.lrc-val', r).textContent).join(';');
 check(sum('inputs') === 'task=fix login;count=2;mode=fast', 'the inputs summary is ' + sum('inputs'));
 check(sum('models') === 'coder=Failover: claude opus-5-5 → codex gpt-5;reviewer=claude sonnet-5-5 (one model)', 'the models summary is ' + sum('models'));
 check(sum('limits') === 'agent.claude-agent-acp=2;shell=no cap;agent (all runs)=30', 'the limits summary is ' + sum('limits'));
 check($$('.lrc-body', sheet).every(b => b.hidden), 'a section is open before Change');
 check(document.activeElement === named(foot, 'Start the run') && $$('button', foot).map(b => b.textContent).join() === 'Start the run,Cancel,Copy as command line', 'Start does not have the keys, or the foot offers ' + $$('button', foot).map(b => b.textContent));
 check($('#requests').inert && $('.top').inert, 'the page behind the modal is not inert');

 // Start with nothing changed sends every field as shown; the modal closes
 // and a toast says what was sent.
 click(named(foot, 'Start the run'));
 await answered({ id: 'confirm', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: null },
  limits: { 'agent.claude-agent-acp': '2', shell: '' }, kinds: { agent: '30' } } }, 'Start');
 await until(() => ov.hidden, 'the modal to close after Start');
 check($('.lm-toast').textContent === 'Sent: Start.' && $('.lrq-rowopen', row()).textContent === 'Sending…', 'the toast says ' + $('.lm-toast').textContent);
 await send({ type: 'closed', id: 'confirm' });
 check(!row() && $('#requests').hidden, 'a closed confirmation left its row');

 // Change opens a section in place; an edit is marked, summed and reset.
 await send(request());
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
 check($('.lrc-start', foot).getAttribute('aria-disabled') === 'true', 'Start is not marked unavailable with a wrong limit');
 const n = posted().length;
 click(named(foot, 'Start the run'));
 check(posted().length === n && !ov.hidden, 'Start sent a wrong limit, or closed the modal');
 check(document.activeElement === field('limits.agent.claude-agent-acp') && field('limits.agent.claude-agent-acp').getAttribute('aria-invalid') === 'true', 'the keys are not on the field in error');
 check($('.lrq-ferr', field('limits.agent.claude-agent-acp').closest('.lrc-field')).textContent.includes('whole number of at least 1'), 'the error is not beside its field');
 type(field('limits.agent.claude-agent-acp'), '3');
 type(field('kinds.agent'), '12');

 // The foot stays in view, with every section open, at any size: the body
 // scrolls instead.
 sheet.getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
 const shown = foot.getBoundingClientRect(), body = $('.lrr-body');
 check(shown.top >= 0 && shown.bottom <= innerHeight + 1 && visible(named(foot, 'Start the run')), 'the foot is out of view: ' + shown.top + ' to ' + shown.bottom + ' of ' + innerHeight);
 check(body.scrollHeight <= body.clientHeight || getComputedStyle(body).overflowY === 'auto', 'the body does not scroll');

 // Closing sends nothing and starts nothing; the row brings the modal back
 // with every edit kept.
 key(document.activeElement, 'Escape');
 check(ov.hidden && posted().length === n && !$('#requests').inert && document.activeElement === row(), 'Esc did not close the review without answering, or focus did not return to its row');
 check(visible(row()) && !$('#requests').hidden, 'the closed review left its row');
 click(row());
 check(!ov.hidden && field('limits.shell').value === '4' && field('limits.agent.claude-agent-acp').value === '3' && field('kinds.agent').value === '12', 'the review did not keep the limits that were edited');
 check(field('count').value === '2' && $('[data-part="how"]', section('models')).value === 'pin' && $('[data-part="pin"]', section('models')).value === '1', 'the review did not keep the pinned model');
 check($('.lrc-count', section('limits')).textContent === '3 edited' && visible($('.lrc-body', section('limits'))), 'the review did not keep what it counts, or its open section');
 click($('.lm-scrim', ov));
 check(ov.hidden && posted().length === n, 'the scrim did not close the review without answering');
 click(row());
 click($('.lrr-x', sheet));
 check(ov.hidden && posted().length === n && $('.lrr-x', sheet).textContent === 'Answer later', 'the close button did not close the review without answering');
 click(row());

 // The run refuses a value: its error shows beside the field, the modal
 // stays open, and the buttons come back.
 reply(422, { errors: [{ field: 'task', msg: 'task is too short' }] });
 click(named(foot, 'Start the run'));
 await answered({ id: 'confirm', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: 1 },
  limits: { 'agent.claude-agent-acp': '3', shell: '4' }, kinds: { agent: '12' } } }, 'Start with edits');
 await until(() => $('.lrq-ferr', field('task').closest('.lrc-field')).textContent === 'task is too short', 'the refusal beside task');
 check(visible($('.lrc-body', section('inputs'))) && document.activeElement === field('task') && !ov.hidden, 'the run\'s error did not open its section and take the keys');
 check(!named(foot, 'Start the run').disabled && !named(foot, 'Cancel').disabled, 'a refused confirmation left the modal busy');
 key(document.activeElement, 'Escape');
 click(row());
 check($('.lrq-ferr', field('task').closest('.lrc-field')).textContent === 'task is too short', 'the error did not stay with the request over a close');

 // The command line reflects the choices, and no secret configuration.
 click(named(foot, 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', foot)), 'the command line');
 const cmd = $('.lrc-cmd', foot).textContent;
 check(cmd === "looprail run ship.toml '{\"task\":\"fix login\",\"count\":2,\"mode\":\"fast\"}' --limit agent.claude-agent-acp=3 --limit shell=4 --kind-limit agent=12 --set @coder llm=1", 'the command line is ' + cmd);
 check(!cmd.includes('env.') && !cmd.includes('--set-file'), 'the command line has configuration of a secret');

 // Cancel sends no start.
 click(named(foot, 'Cancel'));
 await answered({ id: 'confirm', confirm: { start: false } }, 'Cancel');
 await send({ type: 'closed', id: 'confirm' });
 check(ov.hidden && !row(), 'a cancelled review left its modal or its row');

 // A required input nothing gave stops Start until it is filled in.
 await send(request({ confirm: { file: 'ship.toml', inputs: [{ name: 'task', type: 'string', describe: 'string', required: true, value: '', source: 'required' }] } }));
 check(sheet.textContent.includes('required') && $('.lrc-start', foot).getAttribute('aria-disabled') === 'true', 'a required input with no value does not hold Start');
 const m = posted().length;
 click(named(foot, 'Start the run'));
 check(posted().length === m && $('.lrq-ferr', field('task').closest('.lrc-field')).textContent === 'is required', 'Start sent an empty required input');
 await send({ type: 'closed', id: 'confirm' });
 check(ov.hidden, 'a closed review left its modal open');

 // An inputs request opens the same modal with only its Inputs section,
 // open to fill in; Start posts the values and Cancel declines.
 const inputs = { type: 'request', request: { id: 'in1', kind: 'inputs', fields: [
  { name: 'task', type: 'string', describe: 'string', description: 'What to build.', required: true },
  { name: 'count', type: 'int', describe: 'int', default: '2', required: false }] } };
 await send(inputs);
 check(!ov.hidden && $('#lrr-title').textContent === 'The run needs its inputs' && $$('.lrc-sec', sheet).map(s => $('.lrc-title', s).textContent).join() === 'Inputs', 'the inputs request does not open the Inputs section alone');
 check(!sheet.textContent.includes('Models') && !sheet.textContent.includes('Limits') && !section('models') && !section('limits'), 'the inputs request shows Models or Limits');
 check($$('button', foot).map(b => b.textContent).join() === 'Start the run,Cancel,Copy as command line' && document.activeElement === named(foot, 'Start the run'), 'the inputs request offers ' + $$('button', foot).map(b => b.textContent));
 check($('.lrc-start', foot).getAttribute('aria-disabled') === 'true', 'an inputs request with a required field empty does not hold Start');
 check(field('task').tagName === 'TEXTAREA' && field('count').tagName === 'INPUT', 'a string of an inputs request is not a multi-line box: ' + field('task').tagName);
 type(field('task'), 'fix login');
 click(named(foot, 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', foot)), 'the command line of the inputs');
 check($('.lrc-cmd', foot).textContent === "looprail run <file> '{\"task\":\"fix login\"}'", 'the inputs command line is ' + $('.lrc-cmd', foot).textContent);
 click(named(foot, 'Start the run'));
 await answered({ id: 'in1', values: { task: 'fix login', count: '' } }, 'Start of the inputs');
 await until(() => ov.hidden, 'the modal to close after Start of the inputs');
 await send({ type: 'closed', id: 'in1' });
 await send(inputs);
 check(!ov.hidden, 'a new inputs request did not open its modal');
 click(named(foot, 'Cancel'));
 await answered({ id: 'in1', cancel: true }, 'Cancel of the inputs');
 await until(() => ov.hidden, 'the modal to close after Cancel of the inputs');
 await send({ type: 'closed', id: 'in1' });
 check($('#requests').hidden, 'a declined inputs request left its row');
 pass();
});
