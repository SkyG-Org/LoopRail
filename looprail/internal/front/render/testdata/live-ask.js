// live-ask.js feeds the live page of ship.toml a question of each kind a
// step's agent asks, and answers each as a person would: Yes and No for
// confirm, radio buttons for choice, checkboxes for multi_choice, the
// form's fields, with a required field left out that sends nothing, and a
// text box. It checks what each posts, that a refused answer shows its
// reason on a card that still waits, that the prompt's HTML and images
// add no element, the files the question shows, a file sent with the
// answer, the operator's proposal answered with one click, and Let the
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
 const card = id => $('[data-lrq-id="' + id + '"]', $('#requests'));
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 const type = (input, text) => { input.value = text; input.dispatchEvent(new Event('input', { bubbles: true })); };
 // reply makes the next answer get status and body from the server.
 const reply = (status, body) => {
  const real = window.fetch;
  window.fetch = /** @type {any} */ ((url, /** @type {{ body: string }} */ init) => {
   window.fetch = real;
   answers.push(route(url, init).body);
   return Promise.resolve({ ok: false, status, json: () => Promise.resolve(body) });
  });
 };
 // shut says no failure modal shows: it is built with the first failure.
 const shut = () => { const o = $('.lrq-ov'); return !o || o.hidden; };
 const ask = (id, extra) => ({ type: 'request', request: Object.assign({ id, kind: 'question', step: 'review', path: 'review', source: 'agent', ask: 'The legacy ask of ' + id }, extra) });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [
  { name: 'code', path: 'code', kind: 'agent', status: 'passed' },
  { name: 'review', path: 'review', kind: 'agent', status: 'running', started: '2026-11-12T01:00:00Z' }], requests: [], limits: {} });

 // confirm: Yes and No, the default first, and the prompt as Markdown.
 await send(ask('a1', { question_kind: 'confirm', prompt: 'Ship **it**?', choices: ['yes', 'no'], default: true }));
 const c1 = card('a1');
 check(visible(c1) && c1.tagName === 'FORM' && shut() && !$('.lrq-row'), 'a confirm question does not show as a card');
 check($('.lra-prompt strong', c1).textContent === 'it' && !c1.textContent.includes('The legacy ask'), 'the prompt is not its Markdown: ' + $('.lra-prompt', c1).textContent);
 check($$('.lrq-acts button', c1).map(b => b.textContent).join() === 'Yes,No,Let the agent decide', 'confirm offers ' + $$('.lrq-acts button', c1).map(b => b.textContent));
 check(named(c1, 'Yes').classList.contains('primary') && !named(c1, 'No').classList.contains('primary'), 'the default is not marked');
 click(named(c1, 'No'));
 await answered({ id: 'a1', values: false }, 'No');
 await send({ type: 'closed', id: 'a1' });

 // choice: a radio button per option, with its label and description and
 // the default checked; a refused answer leaves the card waiting; the
 // operator's proposal comes later, keeps the person's pick, and one
 // click answers with it.
 const options = [{ id: 'pg', label: 'Postgres', description: 'The one we run.' }, { id: 'lite', label: 'SQLite' }];
 await send(ask('a2', { question_kind: 'choice', prompt: 'Which database?', options, choices: ['pg', 'lite'], default: 'pg' }));
 const c2 = card('a2'), radios = () => $$('input[type="radio"]', c2);
 check(radios().length === 2 && radios()[0].checked && !radios()[1].checked, 'the radio buttons are ' + radios().map(r => r.value + r.checked));
 check($$('.lra-opt', c2).map(o => o.textContent).join('|') === 'PostgresThe one we run.|SQLite', 'the options say ' + $$('.lra-opt', c2).map(o => o.textContent));
 check(shut(), 'a question with choices opened the failure modal');
 radios()[1].checked = true;
 reply(409, { error: 'the agent moved on' });
 click(named(c2, 'Send the answer'));
 await answered({ id: 'a2', values: 'lite' }, 'a choice');
 await until(() => $('.lrq-msg', c2).textContent === 'the agent moved on', 'the refusal on the card');
 check(card('a2') === c2 && !named(c2, 'Send the answer').disabled, 'the refused card does not wait again');
 let n = posted().length;
 await send(ask('a2', { question_kind: 'choice', prompt: 'Which database?', options, choices: ['pg', 'lite'], default: 'pg', proposal: { value: 'pg', evidence: 'go.mod names pgx.' } }));
 const prop = $('.lra-proposal', c2);
 check(visible(prop) && $('.lra-pvalue', prop).textContent === 'Postgres' && prop.textContent.includes('go.mod names pgx.'), 'the proposal shows ' + (prop && prop.textContent));
 check(radios()[1].checked && posted().length === n, 'the proposal changed the pick or sent something');
 click(named(prop, 'Use this answer'));
 await answered({ id: 'a2', values: 'pg' }, 'the proposal');
 await send({ type: 'closed', id: 'a2' });

 // multi_choice: a checkbox per option, the default checked.
 await send(ask('a3', { question_kind: 'multi_choice', prompt: 'Which checks?', options: [{ id: 'lint' }, { id: 'unit' }, { id: 'race', description: 'Slow.' }], default: ['lint'] }));
 const c3 = card('a3'), boxes = $$('input[type="checkbox"]', c3);
 check(boxes.length === 3 && boxes[0].checked && !boxes[2].checked, 'the checkboxes are ' + boxes.map(b => b.value + b.checked));
 boxes[2].checked = true;
 click(named(c3, 'Send the answer'));
 await answered({ id: 'a3', values: ['lint', 'race'] }, 'the checkboxes');
 await send({ type: 'closed', id: 'a3' });

 // form: a control per field by its type; a required field left out
 // shows its error and sends nothing; the server's error shows under its
 // field.
 await send(ask('a4', { question_kind: 'form', prompt: 'Fill in the release.', form: [
  { name: 'name', type: 'string', title: 'Name', required: true },
  { name: 'count', type: 'integer', description: 'How many.' },
  { name: 'env', type: 'string', enum: ['dev', 'prod'], default: 'dev' },
  { name: 'ok', type: 'boolean' },
  { name: 'tags', type: 'array', enum: ['x', 'y'] }] }));
 const c4 = card('a4'), fields = $$('.lrq-field', c4), control = i => $('.lrq-input, .lra-checks', fields[i]);
 check(fields.length === 5 && fields.map((_, i) => control(i).tagName).join() === 'INPUT,INPUT,SELECT,SELECT,DIV', 'the form draws ' + fields.map((_, i) => control(i) && control(i).tagName));
 check($('.lrq-req', fields[0]) && control(1).inputMode === 'numeric' && control(2).value === 'dev', 'the form does not show its rules and defaults');
 n = posted().length;
 type(control(1), '3');
 click(named(c4, 'Send the answer'));
 await until(() => $('.lrq-ferr', fields[0]).textContent === 'is required', 'the missing field\'s error');
 check(posted().length === n && control(0).getAttribute('aria-invalid') === 'true' && document.activeElement === control(0), 'a form missing a required field posted, or did not mark it');
 type(control(0), 'v2');
 control(3).value = 'true';
 $('input[value="x"]', fields[4]).checked = true;
 reply(422, { errors: [{ field: 'count', msg: '3 is too many' }] });
 click(named(c4, 'Send the answer'));
 await answered({ id: 'a4', values: { name: 'v2', count: '3', env: 'dev', ok: true, tags: ['x'] } }, 'the form');
 await until(() => $('.lrq-ferr', fields[1]).textContent === '3 is too many', 'the server\'s error under count');
 check(!$('.lrq-ferr', fields[0]).textContent && control(0).value === 'v2', 'the form lost what was typed');
 await send({ type: 'closed', id: 'a4' });

 // text: the prompt's HTML shows as text and its images as their alt
 // text, a link opens in a new tab, the files show, a file goes with the
 // answer, and the proposal's text answers it.
 const page = /** @type {any} */ (window);
 page.pwned = 0;
 await send(ask('a5', { question_kind: 'text', prompt: 'Look <script>window.pwned = 1<\/script> <img src=http://example.invalid/x.png onerror="window.pwned = 2">\n\n![a chart](http://example.invalid/c.png) and [the doc](https://example.com/doc)',
  attachments: [{ name: 'plan.md', label: 'The plan', size: 2048, type: 'text/markdown' }, { name: 'shot.png', type: 'image/png', image: true }],
  proposal: { text: 'Use the staging bucket.', evidence: 'The config names staging.' } }));
 const c5 = card('a5'), prompt = $('.lra-prompt', c5);
 check(!$('script, img', prompt) && prompt.textContent.includes('<script>window.pwned = 1<\/script>') && prompt.textContent.includes('a chart and the doc'), 'the prompt holds ' + plain(prompt.innerHTML));
 const doc = $('a', prompt);
 check(doc.getAttribute('href') === 'https://example.com/doc' && doc.target === '_blank' && doc.rel.includes('noopener'), 'the link opens as ' + plain(doc.outerHTML));
 check(page.pwned === 0, 'the prompt ran a script');
 const links = $$('.lra-flink', c5);
 check(links.map(a => a.getAttribute('href')).join() === 'content?of=attachment&id=a5&index=0,content?of=attachment&id=a5&index=1' && links[0].textContent === 'The plan' && links[0].hasAttribute('download'), 'the files link ' + plain(links.map(a => a.outerHTML)));
 const previews = $$('img', c5);
 check(previews.length === 1 && previews[0].getAttribute('src') === 'content?of=attachment&id=a5&index=1' && $('.lra-fabout', c5).textContent.includes('2 KB'), 'the files show ' + plain($('.lra-files', c5).innerHTML));
 check($('textarea', c5) && $('.lra-pvalue', c5).textContent === 'Use the staging bucket.' && $('.lra-proposal', c5).textContent.includes('The config names staging.'), 'the text question lacks its box or proposal');
 const sent = [], real = window.fetch;
 window.fetch = /** @type {any} */ ((url, init) => {
  if (!String(url).startsWith('upload?')) return real(url, init);
  sent.push({ url, kind: init.headers['Content-Type'], name: init.body.name });
  return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true, files: ['logo.png'] }) });
 });
 const pick = $('input[type="file"]', c5), files = new DataTransfer();
 files.items.add(new File(['PNG'], 'logo.png', { type: 'image/png' }));
 pick.files = files.files;
 pick.dispatchEvent(new Event('change', { bubbles: true }));
 await until(() => $$('.lra-sent li', c5).map(li => li.textContent).join() === 'logo.png', 'the file sent');
 window.fetch = real;
 check(sent.length === 1 && sent[0].url === 'upload?id=a5&name=logo.png' && sent[0].kind === 'application/octet-stream' && sent[0].name === 'logo.png', 'the upload went as ' + JSON.stringify(sent));
 click(named(c5, 'Use this answer'));
 await answered({ id: 'a5', values: 'Use the staging bucket.' }, 'the proposal\'s text');
 await send({ type: 'closed', id: 'a5' });

 // Let the agent decide declines; an empty text answer sends nothing.
 await send(ask('a6', { question_kind: 'text', prompt: 'Anything else?' }));
 n = posted().length;
 click(named(card('a6'), 'Send the answer'));
 check(posted().length === n && $('.lrq-msg', card('a6')).textContent.startsWith('Write an answer first'), 'an empty answer posted');
 type($('textarea', card('a6')), 'No, ship it.');
 reply(409, { error: 'the run is not waiting for that' });
 click(named(card('a6'), 'Send the answer'));
 await answered({ id: 'a6', values: 'No, ship it.' }, 'the text');
 await until(() => $('.lrq-msg', card('a6')).textContent === 'the run is not waiting for that', 'the refused text');
 click(named(card('a6'), 'Let the agent decide'));
 await answered({ id: 'a6', action: 'decline' }, 'Let the agent decide');
 await send({ type: 'closed', id: 'a6' });
 check($('#requests').hidden && shut(), 'the questions left something open');
 pass();
});
