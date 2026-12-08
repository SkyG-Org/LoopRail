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
 const fields = () => $$('.lrq-field', body()), control = i => $('.lrq-input, .lra-checks', fields()[i]);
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
 tick($('input[value="x"]', fields()[4]));
 reply(422, { errors: [{ field: 'count', msg: '3 is too many' }] });
 control(0).focus();
 key(control(0), 'Enter');
 await answered({ id: 'a4', values: { name: 'v2', count: '3', env: 'dev', ok: true, tags: ['x'] } }, 'the form');
 await until(() => $('.lrq-ferr', fields()[1]).textContent === '3 is too many', 'the server\'s error under count');
 check(!$('.lrq-ferr', fields()[0]).textContent && control(0).value === 'v2', 'the form lost what was typed');
 key(document.activeElement, 'Escape');
 click(row('a4'));
 check(control(0).value === 'v2' && control(1).value === '3' && control(3).value === 'true' && $('input[value="x"]', fields()[4]).checked && $('.lrq-ferr', fields()[1]).textContent === '3 is too many', 'the reopened form lost what was entered or its error');
 key(document.activeElement, 'Escape');
 await closed('a4');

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
