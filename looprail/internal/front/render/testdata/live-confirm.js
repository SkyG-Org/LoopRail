// live-confirm.js feeds the live page of ship.toml the confirmation of a new
// run and answers it as a person would: the inputs, the models and the
// limits filled in, each section opened with Change, an edit marked and
// reset, Failover and Pin model with only the configured models, an agent
// with one model read-only, an error that keeps Start from sending and
// puts the keys on its field, a refusal of the run beside its field, Start
// unchanged with one Enter, Cancel, and the command line the choices make.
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
 const card = () => $('[data-lrq-id="confirm"]', $('#requests'));
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const section = key => $('[data-sec="' + key + '"]', card());
 const field = name => $('[data-field="' + name + '"]', card());
 const type = (input, text) => { input.value = text; input.dispatchEvent(new Event('input', { bubbles: true })); };
 const pick = (select, value) => { select.value = value; select.dispatchEvent(new Event('change', { bubbles: true })); };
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
   { name: 'task', schema: { type: 'string' }, describe: 'string', description: 'What to build.', required: true, value: 'fix login', source: 'given' },
   { name: 'count', schema: { type: 'integer', minimum: 1 }, describe: 'integer, minimum 1', required: false, default: '2', value: '2', source: 'default' },
   { name: 'mode', schema: { type: 'string', enum: ['fast', 'slow'] }, describe: 'one of fast, slow', required: false, default: 'fast', value: 'fast', source: 'default' }],
  agents: [{ name: 'coder', models: ['claude opus-5-5', 'codex gpt-5'] }, { name: 'reviewer', models: ['claude sonnet-5-5'] }],
  limits: [{ key: 'agent.claude-agent-acp', max: 2, source: 'file' }, { key: 'shell', source: 'none' }],
  kinds: [{ key: 'agent', max: 30, source: 'default' }] } }, extra) });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await send({ type: 'snapshot', run: { state: 'starting', loop: 'ship' }, steps: [], requests: [], limits: {} });

 // The review is filled in, with every section closed, and Start has the keys.
 await send(request());
 check(visible(card()) && card().tagName === 'FORM', 'the confirmation does not show');
 check(card().textContent.includes('Nothing runs until you start'), 'the confirmation does not say nothing runs yet');
 check($$('.lrc-sec', card()).map(s => $('.lrc-title', s).textContent).join() === 'Inputs,Models,Limits', 'the sections are not Inputs, Models and Limits');
 const sum = key => $$('.lrc-row', section(key)).map(r => $('dt', r).textContent + '=' + $('.lrc-val', r).textContent).join(';');
 check(sum('inputs') === 'task=fix login;count=2;mode=fast', 'the inputs summary is ' + sum('inputs'));
 check(sum('models') === 'coder=Failover: claude opus-5-5 → codex gpt-5;reviewer=claude sonnet-5-5 (one model)', 'the models summary is ' + sum('models'));
 check(sum('limits') === 'agent.claude-agent-acp=2;shell=no cap;agent (all runs)=30', 'the limits summary is ' + sum('limits'));
 check($$('.lrc-body', card()).every(b => b.hidden), 'a section is open before Change');
 check(document.activeElement === named(card(), 'Start the run'), 'Start does not have the keys');

 // Start with nothing changed sends every field as shown.
 click(named(card(), 'Start the run'));
 await answered({ id: 'confirm', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: null },
  limits: { 'agent.claude-agent-acp': '2', shell: '' }, kinds: { agent: '30' } } }, 'Start');
 check(named(card(), 'Start the run').disabled, 'the card is not busy while the answer is on its way');
 await send({ type: 'closed', id: 'confirm' });
 check(!card(), 'a closed confirmation left its card');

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
 check($('.lrc-start', card()).getAttribute('aria-disabled') === 'true', 'Start is not marked unavailable with a wrong limit');
 const n = posted().length;
 click(named(card(), 'Start the run'));
 check(posted().length === n, 'Start sent a wrong limit');
 check(document.activeElement === field('limits.agent.claude-agent-acp') && field('limits.agent.claude-agent-acp').getAttribute('aria-invalid') === 'true', 'the keys are not on the field in error');
 check($('.lrq-ferr', field('limits.agent.claude-agent-acp').closest('.lrc-field')).textContent.includes('whole number of at least 1'), 'the error is not beside its field');
 type(field('limits.agent.claude-agent-acp'), '3');
 type(field('kinds.agent'), '12');

 // The run refuses a value: its error shows beside the field.
 reply(422, { errors: [{ field: 'task', msg: 'task is too short' }] });
 click(named(card(), 'Start the run'));
 await answered({ id: 'confirm', confirm: { start: true, inputs: { task: 'fix login', count: '2', mode: 'fast' }, models: { coder: 1 },
  limits: { 'agent.claude-agent-acp': '3', shell: '4' }, kinds: { agent: '12' } } }, 'Start with edits');
 await until(() => $('.lrq-ferr', field('task').closest('.lrc-field')).textContent === 'task is too short', 'the refusal beside task');
 check(visible($('.lrc-body', section('inputs'))) && document.activeElement === field('task'), 'the run\'s error did not open its section and take the keys');
 check(!named(card(), 'Start the run').disabled, 'a refused confirmation left the card busy');

 // The command line reflects the choices, and no secret configuration.
 click(named(card(), 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', card())), 'the command line');
 const cmd = $('.lrc-cmd', card()).textContent;
 check(cmd === "looprail run ship.toml '{\"task\":\"fix login\",\"count\":2,\"mode\":\"fast\"}' --limit agent.claude-agent-acp=3 --limit shell=4 --kind-limit agent=12 --set @coder llm=1", 'the command line is ' + cmd);
 check(!cmd.includes('env.') && !cmd.includes('--set-file'), 'the command line has configuration of a secret');

 // Cancel sends no start.
 click(named(card(), 'Cancel'));
 await answered({ id: 'confirm', confirm: { start: false } }, 'Cancel');
 await send({ type: 'closed', id: 'confirm' });

 // An object or an array input is entered as JSON: its value shows as JSON, the
 // command line carries it as JSON, and a wrong entry shows the run's message.
 await send(request({ confirm: { file: 'ship.toml', inputs: [
  { name: 'meta', schema: { type: 'object' }, describe: 'object', required: true, value: '{"a":1}', source: 'given' },
  { name: 'tags', schema: { type: 'array', items: { type: 'string' } }, describe: 'array of string', required: false, default: '[]', value: '["x"]', source: 'given' },
  { name: 'depth', schema: { type: 'integer' }, describe: 'integer', required: false, default: '3', value: '3', source: 'default' }] } }));
 check(sum('inputs') === 'meta={"a":1};tags=["x"];depth=3', 'the JSON inputs summary is ' + sum('inputs'));
 click(named(section('inputs'), 'Change'));
 check(field('meta').tagName === 'TEXTAREA' && field('tags').tagName === 'TEXTAREA' && field('depth').tagName === 'INPUT', 'the controls of the JSON inputs are ' + field('meta').tagName + ' ' + field('tags').tagName + ' ' + field('depth').tagName);
 type(field('meta'), '{"a": 2, "b": [1]}');
 click(named(card(), 'Copy as command line'));
 await until(() => visible($('.lrc-cmd', card())), 'the command line of the JSON inputs');
 check($('.lrc-cmd', card()).textContent === "looprail run ship.toml '{\"meta\":{\"a\":2,\"b\":[1]},\"tags\":[\"x\"],\"depth\":3}'", 'the command line is ' + $('.lrc-cmd', card()).textContent);
 type(field('tags'), 'x');
 reply(422, { errors: [{ field: 'tags', msg: 'x is not an array' }] });
 click(named(card(), 'Start the run'));
 await answered({ id: 'confirm', confirm: { start: true, inputs: { meta: '{"a": 2, "b": [1]}', tags: 'x', depth: '3' }, models: {}, limits: {}, kinds: {} } }, 'Start with JSON');
 await until(() => $('.lrq-ferr', field('tags').closest('.lrc-field')).textContent === 'x is not an array', 'the message of the schema beside tags');
 await send({ type: 'closed', id: 'confirm' });

 // A required input nothing gave stops Start until it is filled in.
 await send(request({ confirm: { file: 'ship.toml', inputs: [{ name: 'task', schema: { type: 'string' }, describe: 'string', required: true, value: '', source: 'required' }] } }));
 check(card().textContent.includes('required') && $('.lrc-start', card()).getAttribute('aria-disabled') === 'true', 'a required input with no value does not hold Start');
 const m = posted().length;
 click(named(card(), 'Start the run'));
 check(posted().length === m && $('.lrq-ferr', field('task').closest('.lrc-field')).textContent === 'is required', 'Start sent an empty required input');
 await send({ type: 'closed', id: 'confirm' });
 pass();
});
