// live-detail.js feeds the live page a faked run and checks what
// live-detail.js shows of each step: on ship.toml its state, time and
// lines in its own view and under its open stop of the Line view, its
// Files, attempts, outputs (a value that is not text as a tree, folds and
// secrets kept over a repaint), tokens, verdict, question and a shell step's
// whole output, with a repaint keeping what was open and scrolled, and
// the contrast of the text in both themes; on fanout.toml each item of a
// for_each step.
document.addEventListener('DOMContentLoaded', async function () {
 const live = looprail.live;
 check(live, 'live.js does not define looprail.live');
 const visible = e => !!e && e.getClientRects().length > 0;
 const text = e => (e ? e.textContent : '');
 const has = (e, part, what) => check(text(e).includes(part), (what || 'the section') + ' does not say ' + JSON.stringify(part) + ': ' + JSON.stringify(text(e).slice(0, 300)));
 const lacks = (e, part, what) => check(!text(e).includes(part), (what || 'the section') + ' says ' + JSON.stringify(part));
 const ago = s => new Date(Date.now() - s * 1000).toISOString();
 const card = path => $('.cards > .card[data-path="' + path + '"]');
 const lv = path => $(':scope > .lv', card(path));

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 if ($('.card[data-path="check"]')) return fanout();

 const code = { name: 'code', path: 'code', kind: 'agent', status: 'running', started: ago(65), model: 'opus-test', tools: 1,
  recent: [{ kind: 'thought', text: 'Reading the task' }, { kind: 'tool', text: 'call: Read src/a.go' }, { kind: 'tool', text: 'done: Read src/a.go' },
   { kind: 'message', text: 'Building the button' }, { kind: 'message', text: MARKDOWN }, { kind: 'command', text: 'go test ./...' }, { kind: 'decision', text: 'the change is ready' }] };
 const lint = { name: 'lint', path: 'lint', kind: 'shell', status: 'passed', started: ago(40), finished: ago(30),
  outputs: { summary: 'clean', report: { warnings: 0, files: ['a.go', 'b.go'] }, api_token: 'sekret',
   config: { db: { host: 'db.internal', password: 'hunter2' }, ids: Array.from({ length: 60 }, (_, i) => 'id-' + i), retries: 3 } }, tokens: { in: 1200, out: 300 },
  changes: { added: 3, removed: 1, files_edited: 1, files_read: 2 }, output_log: 'steps/lint/1/output.log', recent: [{ kind: 'log', text: 'no findings' }] };
 const many = Array.from({ length: 250 }, (_, i) => 'src/file' + i + '.go');
 const vet = { name: 'vet', path: 'vet', kind: 'shell', status: 'passed', started: ago(40), finished: ago(35),
  files: { read: ['go.mod', 'main.go'], edited: many, commands: ['go vet ./...'], commands_dropped: 3 } };
 const join = { name: 'join', path: 'join', kind: 'shell-gate', status: 'passed', accepted: true, started: ago(29), finished: ago(28) };
 const reviewLines = Array.from({ length: 40 }, (_, i) => ({ kind: 'message', text: 'review note ' + i }));
 const review = { name: 'review', path: 'review', kind: 'agent-gate', status: 'running', started: ago(10), recent: reviewLines,
  output: MARKDOWN + '\n\n' + Array.from({ length: 30 }, (_, i) => 'output line ' + i).join('\n'),
  attempts: [
   { kind: 'loop', status: 'failed', started: ago(100), finished: ago(90), error: 'first try failed', output: MARKDOWN },
   { kind: 'retry', retry: 1, feedback: 'Check the edge case', status: 'failed', started: ago(80), finished: ago(70), error: 'second try failed' }] };
 const notify = { name: 'notify', path: 'notify', kind: 'api', status: 'running', started: ago(5),
  recent: Array.from({ length: 80 }, (_, i) => ({ kind: 'command', text: 'curl ' + i })) };
 const stale = [{ name: 'docs[0]/stale', path: 'docs/stale', kind: 'decision-model', status: 'passed', started: ago(9), finished: ago(8) },
  { name: 'docs[1]/stale', path: 'docs/stale', kind: 'decision-model', status: 'running', started: ago(4) }];
 const long = 'b'.repeat(300);
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', inputs: { '': { task: 'Add a button', branch: long }, 'docs[0]/': { change: 'the readme' }, 'docs[1]/': { change: 'the guide' } } },
  steps: [code, lint, vet, join, review, notify, ...stale], requests: [], limits: {} });

 // In the modal of the stop of the Line view: state, time and lines, a
 // decision told apart from output, and a live line that closes nothing.
 click($('.rl-item[data-path="code"] > .rl-row .rl-iob'));
 await until(() => visible($('.lio-live > .lv')), 'the section in the modal of code');
 check(!$('.rl-det'), 'In and out opened details under the stop');
 const det = () => $('.lio-live > .lv');
 has(det(), 'running', 'the open stop');
 check(/^1m \d+s$/.test(text($('.lv-head .lv-time', det()))), 'the open stop shows the time ' + text($('.lv-head .lv-time', det())));
 has(det(), 'Building the button', 'the open stop');
 has(det(), 'opus-test', 'the open stop');
 markdownShows($$('.lv-feed .lv-message .md', det()).find(m => $('table', m)), 'a message in the feed');
 check($('.lv-feed .lv-decision', det()) && $('.lv-feed .lv-message', det()) && !$('.lv-feed .lv-decision', det()).classList.contains('lv-message'), 'a decision line is not told apart from output');
 check($('.lv-feed .lv-tool.lv-done', det()) && $$('.lv-feed .lv-tool', det()).length === 1, 'a tool call and its end are not one line');
 await send({ type: 'live', name: 'code', line: { kind: 'message', text: 'A fresh line' } });
 has(det(), 'A fresh line', 'the open stop after a live line');
 check(!$('.md', $$('.lv-feed > .lv-l', det()).pop()) && $('.lv-feed .lv-message .md', det()), 'a message still streaming shows as Markdown, or a whole one does not');
 check(!$('.lio-ov').hidden, 'a live line closed the modal');
 const feedBox = $('.lv-feed', det());
 check(feedBox.scrollHeight <= feedBox.clientHeight + 1 || feedBox.scrollTop + feedBox.clientHeight >= feedBox.scrollHeight - 8, 'the newest line is not in view');

 // A running step's time ticks without a repaint.
 const tick = $('.lv-head .lv-time', det()), was = text(tick);
 await until(() => text(tick) !== was, 'the time to tick');
 check(tick.isConnected, 'the time ticked by a repaint');
 click($('.lio-x'));

 // In the step's own view.
 location.hash = '#step-code';
 const own = () => $('.view:not([hidden]) .panel > .card[data-path="code"] > .lv');
 await until(() => visible(own()), 'the section in the step view of code');
 has(own(), 'running', 'the step view');
 has(own(), 'A fresh line', 'the step view');
 await send({ type: 'live', name: 'code', line: { kind: 'log', text: 'in its own view' } });
 has(own(), 'in its own view', 'the step view after a live line');

 // Files: three lists with their counts, 200 of a longer list, and none
 // at all without files, even with 80 lines of output.
 const touched = $('.lv-touched', lv('vet'));
 check(touched, 'vet shows no Files');
 check($$('.lv-sub', touched).map(text).join() === 'Read · 2,Edited · 250,Ran · 4', 'the Files counts read ' + $$('.lv-sub', touched).map(text));
 const lists = $$('.lv-files', touched);
 check($$('li:not(.lv-more)', lists[1]).length === 200 && text($('.lv-more', lists[1])) === '50 more not listed', 'the long list shows ' + $$('li', lists[1]).length + ' entries');
 check(text($('.lv-more', lists[2])) === '3 more not listed', 'the dropped commands are not counted');
 check(!$('.lv-more', lists[0]), 'a short list says it left some out');
 check(!$('.lv-touched', lv('notify')) && !text(lv('notify')).includes('Files') && $$('.lv-feed .lv-l', lv('notify')).length === 80, 'notify counts its output lines as Files');

 // Outputs, tokens, changes and a gate's verdict.
 has(lv('lint'), 'passed', 'lint');
 check(text($('.lv-vals code', lv('lint'))) === 'clean' && $('.lv-vals .jt-line', lv('lint')), 'lint does not show its outputs');
 has(lv('lint'), '1.2k in / 300 out', 'lint');
 // A billion tokens or more read the same in the step and in the run bar.
 await send({ type: 'step', step: Object.assign({}, lint, { tokens: { in: 1.5e9, out: 2.25e9, context: 1e9 } }) });
 has(lv('lint'), '1.50B in / 2.25B out, 1.00B context', 'lint with a billion tokens');
 const runTokens = $('#runbar .stat[data-stat="tokens"]');
 check(text(runTokens) === 'tokens 1.50B in · 2.25B out · 1.00B ctx', 'the run bar\'s TOKENS reads ' + text(runTokens));
 await send({ type: 'step', step: lint });
 has(lv('lint'), '1.2k in / 300 out', 'lint again');
 has(lv('lint'), '+3 -1, 1 file edited, 2 files read', 'lint');

 // A passed shell step shows its output's lines, and reads its whole
 // output.log from content.
 has($('.lv-output', lv('lint')), 'no findings', 'the output of lint');
 window.testOutputs.lint = 'lint ok\nno findings\n';
 click($('.lv-readall', lv('lint')));
 await until(() => $('.lv-whole pre', lv('lint')), 'the whole output of lint');
 check(text($('.lv-whole pre', lv('lint'))) === 'lint ok\nno findings\n', 'the whole output of lint reads ' + text($('.lv-whole', lv('lint'))));
 check(text($('.lv-verdict', lv('join'))) === 'accepted', 'the gate does not say it accepted');

 // Several executions at one path each open their own section.
 const execs = $$(':scope > .lv-exec', lv('docs/stale'));
 check(execs.length === 2 && !execs[0].open && execs[1].open, 'docs/stale does not list its executions');
 has(execs[0], 'docs[0]/stale', 'the first execution');

 // A value that is not text shows as looprail.json draws it: a short one
 // on a line, a long one as a tree with Copy, a secret's masked until a
 // person reveals it, and a long list with Show more. What a person
 // opened, closed, revealed and showed more of holds as the step repaints.
 location.hash = '#step-lint';
 const lintView = () => $('.view:not([hidden]) .panel > .card[data-path="lint"] > .lv');
 await until(() => visible(lintView()), 'the step view of lint');
 const tree = name => $$('.lv-vals .jt-tree', lintView()).find(t => t.dataset.name === name);
 const fold = (t, jk) => $$('[data-jk]', t).find(d => d.dataset.jk === jk);
 const frame = () => new Promise(resolve => requestAnimationFrame(resolve));
 check(tree('config') && tree('api_token') && !lintView().innerText.includes('hunter2') && !lintView().innerText.includes('sekret'), 'a secret shows, or a long value is no tree: ' + lintView().innerText.slice(0, 400));
 check(fold(tree('config'), 'f/db').open && !fold(tree('config'), 's/db/password').open, 'the folds do not start as they should');
 const copy = $('.jt-copy', tree('config'));
 check(visible(copy) && copy.getBoundingClientRect().height >= 44, 'Copy is out of a touch\'s reach');
 check($$(':scope > .jt-kids > .jt-r', fold(tree('config'), 'f/ids')).length === 50 && text($('.jt-more', tree('config'))) === 'Show 10 more', 'the long list shows ' + text(fold(tree('config'), 'f/ids')));
 click($('.jt-more', tree('config')));
 check($$(':scope > .jt-kids > .jt-r', fold(tree('config'), 'f/ids')).length === 60 && !$('.jt-more', tree('config')) && document.activeElement === $('summary', fold(tree('config'), 'f/ids')), 'Show more does not show the rest, or loses the focus');
 // Copy copies a secret masked until a person reveals it, and whole once
 // they did.
 const copied = [];
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: t => { copied.push(t); return Promise.resolve(); } } });
 click($('.jt-copy', tree('config')));
 await until(() => copied.length === 1, 'the copy');
 check(JSON.parse(copied[0]).db.password === '••••' && !copied[0].includes('hunter2'), 'Copy copied a secret not revealed: ' + copied[0]);
 // A screen reader hears what a secret's summary does, Reveal or Hide.
 const sum = $('summary', fold(tree('config'), 's/db/password'));
 check(!sum.hasAttribute('aria-label') && sum.textContent.includes('Reveal password') && $('.jt-mask', sum).getAttribute('aria-hidden') === 'true', 'a secret\'s summary says ' + sum.textContent);
 click($('summary', fold(tree('config'), 'f/db')));
 click($('summary', fold(tree('config'), 's/db/password')));
 click($('summary', tree('api_token')));
 await frame();
 check(!fold(tree('config'), 'f/db').open && lintView().innerText.includes('sekret'), 'a fold does not close, or a secret does not reveal');
 click($('.jt-copy', tree('config')));
 await until(() => copied.length === 2, 'the copy');
 check(JSON.parse(copied[1]).db.password === 'hunter2' && copied[1].includes('\n  "db": {'), 'Copy copied ' + copied[1]);
 $('summary', fold(tree('config'), 'f/db')).focus();
 const before = tree('config');
 await send({ type: 'step', step: Object.assign({}, lint, { finished: ago(29) }) });
 check(tree('config') !== before && !fold(tree('config'), 'f/db').open && fold(tree('config'), 's/db/password').open && fold(tree('api_token'), 's').open, 'a repaint lost what a person opened or closed');
 check(document.activeElement === $('summary', fold(tree('config'), 'f/db')), 'a repaint lost the focus on a fold');
 check($$(':scope > .jt-kids > .jt-r', fold(tree('config'), 'f/ids')).length === 60, 'a repaint lost the entries a person showed');

 // Attempts: listed closed, the second opens on its error and feedback,
 // and stays open, with the panel where it was, after the next step.
 location.hash = '#step-review';
 const rev = () => $('.view:not([hidden]) .panel > .card[data-path="review"] > .lv');
 await until(() => visible(rev()), 'the step view of review');
 const atts = $$('.lv-att', rev());
 check(atts.length === 3 && atts.every(d => !d.open), 'review lists ' + atts.length + ' attempts');
 check(atts.map(d => text($('summary .lv-name', d))).join() === 'Attempt 1,Attempt 2,Attempt 3', 'the attempts are numbered ' + atts.map(d => text($('summary .lv-name', d))));
 markdownShows($('.lv-outputs .lv-prose', rev()), "the agent gate's output");
 check($('.lv-vals .jt-tree', lv('lint')) && !$('.lv-outputs .md', lv('lint')), "a shell step's outputs show as Markdown");
 click($('summary', atts[1]));
 await until(() => atts[1].open, 'the second attempt to open');
 has(atts[1], 'second try failed', 'the second attempt');
 has(atts[1], 'Check the edge case', 'the second attempt');
 const scroller = e => { for (let p = e.parentElement; p; p = p.parentElement) { const o = getComputedStyle(p).overflowY; if ((o === 'auto' || o === 'scroll') && p.scrollHeight > p.clientHeight + 50) return p; } return document.scrollingElement; };
 const box = scroller(rev());
 check(box.scrollHeight > box.clientHeight + 50, 'the step view of review does not scroll');
 box.scrollTop = Math.min(300, box.scrollHeight - box.clientHeight);
 const top = box.scrollTop;
 check(top > 0, 'the panel did not scroll');
 await send({ type: 'step', step: Object.assign({}, review, { tokens: { in: 10, out: 5 } }) });
 has(rev(), '10 in / 5 out', 'review after the step');
 const again = $$('.lv-att', rev());
 check(again.length === 3 && again[1].open && !again[0].open && again[1] !== atts[1], 'the open attempt did not stay open');
 check(Math.abs(box.scrollTop - top) <= 1, 'the panel scrolled from ' + top + ' to ' + box.scrollTop);

 // A question shows a line with Answer, which calls answerAt and opens the
 // question's modal; a run only followed shows the asks: line the server
 // sends, with no button.
 let taken = null;
 const watch = e => { taken = e.detail; };
 const esc = () => document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
 document.addEventListener('looprail-answer', watch);
 // The line shows the agent's prompt as Markdown, without the option ids
 // the request's ask adds for an answer with no buttons.
 const prompt = 'Go on?\n\nPick one:\n\n- `A`: ship it\n- `B`: wait';
 await send({ type: 'request', request: { id: 'q1', kind: 'question', step: 'notify', path: 'notify', prompt, ask: prompt + "\n\nAnswer with one option's id. - `A`: ship it" } });
 esc();
 const q = $('.lv-ask > .md', lv('notify'));
 has(q, 'Go on?', 'the question line');
 check(q && $$('p', q).length === 2 && $$('ul li code', q).length === 2 && text($('ul li code', q)) === 'A', 'the question line does not show its Markdown: ' + (q ? q.innerHTML : 'none'));
 lacks(q, "Answer with one option's id", 'the question line');
 click($('.lv-answer', lv('notify')));
 check(taken && taken.path === 'notify', 'Answer did not reach answerAt: ' + JSON.stringify(taken));
 check(!$('.lrc-ov').hidden && $('.lrc-sheet').dataset.lrqId === 'q1' && document.activeElement === $('.lrc-sheet textarea'), 'Answer did not open the question\'s modal');
 esc();
 // In the step's own view the question takes a row of its own under the
 // tag and Answer, and scrolls, so a long one keeps Answer in sight.
 location.hash = '#step-notify';
 const shownAsk = () => $('.view:not([hidden]) .panel > .card[data-path="notify"] > .lv .lv-ask');
 await until(() => visible(shownAsk()), 'the question line in the step view of notify');
 const line = shownAsk(), md = $(':scope > .md', line), answer = $('.lv-answer', line), mr = md.getBoundingClientRect();
 check(getComputedStyle(md).overflowY === 'auto' && getComputedStyle(md).maxHeight !== 'none', 'the question does not scroll: ' + getComputedStyle(md).overflowY + ' ' + getComputedStyle(md).maxHeight);
 check(mr.width > line.clientWidth * 0.8 && answer.getBoundingClientRect().bottom <= mr.top + 1, 'the question does not take a row under Answer: ' + JSON.stringify([mr, answer.getBoundingClientRect(), line.clientWidth]));
 document.removeEventListener('looprail-answer', watch);
 await send({ type: 'closed', id: 'q1' });
 await send({ type: 'live', name: 'notify', line: { kind: 'log', text: 'asks: Go on? (answer it where the run was started)' } });
 check($('.lv-feed .lv-asks', lv('notify')) && !$('.lv-answer', lv('notify')), 'a followed run does not show the asks line alone');
 lacks(lv('notify'), 'Answer', 'a followed run');

 // The text of the section keeps a contrast of 4.5 to 1 in both themes.
 const rgba = c => {
  const n = (c.match(/-?[\d.]+(e-?\d+)?/g) || []).map(Number);
  if (c.startsWith('color(')) return [n[0] * 255, n[1] * 255, n[2] * 255, n.length > 3 ? n[3] : 1];
  return [n[0], n[1], n[2], n.length > 3 ? n[3] : 1];
 };
 const over = (top, under) => [0, 1, 2].map(i => top[i] * top[3] + under[i] * (1 - top[3]));
 const lum = c => { const f = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); }; return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]); };
 const background = (e, theme) => {
  const layers = [];
  for (let n = e; n && n.nodeType === 1; n = n.parentElement) {
   const c = rgba(getComputedStyle(n).backgroundColor);
   if (c[3] > 0) { layers.push(c); if (c[3] >= 1) break; }
  }
  let base = theme === 'dark' ? [0, 0, 0] : [255, 255, 255];
  for (let i = layers.length - 1; i >= 0; i--) base = over(layers[i], base);
  return base;
 };
 const ownText = e => [...e.childNodes].some(n => n.nodeType === 3 && n.textContent.trim());
 location.hash = '#step-review';
 await until(() => visible(rev()), 'the step view of review again');
 click($('summary', $$('.lv-att', rev())[0]));
 await until(() => $$('.lv-att', rev())[0].open, 'the first attempt to open');
 markdownShows($('.lv-prose', $$('.lv-att', rev())[0]), "the first attempt's output");
 for (const theme of ['light', 'dark']) {
  document.documentElement.dataset.theme = theme;
  const checked = [];
  [rev()].concat($$('.cards > .card .lv')).forEach(root => {
   [root].concat($$('*', root)).filter(ownText).forEach(e => {
    const st = getComputedStyle(e);
    if (st.display === 'none' || st.visibility === 'hidden') return;
    const bg = background(e, theme), fg = over(rgba(st.color), bg);
    const a = lum(fg), b = lum(bg), ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    check(ratio >= 4.5, theme + ': ' + JSON.stringify(text(e).slice(0, 40)) + ' (' + e.className + ') has a contrast of ' + ratio.toFixed(2) + ', ' + st.color + ' on ' + bg.map(Math.round));
    checked.push(e);
   });
  });
  check(checked.length > 50, theme + ': the contrast checked ' + checked.length + ' texts');
 }
 delete document.documentElement.dataset.theme;
 pass();
});

// fanout feeds the for_each step of fanout.toml three items and checks each
// shows with its own state and lines.
async function fanout() {
 const ago = s => new Date(Date.now() - s * 1000).toISOString();
 const lv = () => $('.cards > .card[data-path="check"] > .lv');
 const items = [
  { index: 0, label: '{"name":"a"}', status: 'passed', started: ago(10), ended: ago(8) },
  { index: 1, label: '{"name":"b"}', status: 'failed', started: ago(10), ended: ago(7), error: 'b broke' },
  { index: 2, label: '{"commit":"c76f7b70c76f7b70","task":"check c, o…', status: 'running', started: ago(10) }];
 const check0 = { name: 'check', path: 'check', kind: 'shell-gate', status: 'running', started: ago(10), items, begun: { 0: ago(9), 1: ago(9), 2: ago(3) },
  recent: [{ item: 0, kind: 'log', text: 'checking a' }, { item: 1, kind: 'log', text: 'checking b' }, { item: 2, kind: 'log', text: 'checking c' }] };
 await send({ type: 'snapshot', run: { state: 'running', loop: 'fanout' }, requests: [], limits: {},
  steps: [{ name: 'list', path: 'list', kind: 'shell', status: 'passed', outputs: { checks: [{ name: 'a' }, { name: 'b' }, { name: 'c' }] } }, check0] });
 const shown = () => $$('.lv-item', lv());
 check(shown().length === 3, 'the for_each step shows ' + shown().length + ' items');
 // An item is named by its short label, and one the run cut short as
 // item N, never by its JSON.
 const words = ['passed', 'failed', 'running'], names = ['a', 'b', 'c'], named = ['a', 'b', 'item 3'];
 shown().forEach((u, i) => {
  check($('.lv-name', u).textContent === named[i],'item ' + i + ' is named ' + $('.lv-name', u).textContent);
  check($('.lv-st', u).textContent === words[i] && u.classList.contains('st-' + items[i].status), 'item ' + i + ' shows ' + $('.lv-st', u).textContent);
  const took = ['1s', '2s', '3s'][i], t = $('.lv-time', u);
  check(t && t.textContent === took, 'item ' + i + ' shows the time ' + (t && t.textContent) + ', not the ' + took + ' from its first line on');
  const lines = $$('.lv-l', u).map(e => e.textContent);
  check(lines.length === 1 && lines[0].includes('checking ' + names[i]), 'item ' + i + ' shows the lines ' + JSON.stringify(lines));
 });
 check($('.lv-err', shown()[1]).textContent === 'b broke', 'the failed item does not show its error');
 await send({ type: 'live', name: 'check', line: { item: 2, kind: 'log', text: 'c done' } });
 check($$('.lv-l', shown()[2]).map(e => e.textContent).join('|').includes('c done') && !shown()[0].textContent.includes('c done'), 'a live line did not join its own item');
 location.hash = '#step-check';
 await until(() => $$('.view:not([hidden]) .panel > .card[data-path="check"] > .lv .lv-item').filter(e => e.getClientRects().length).length === 3, 'the items in the step view');
 await send({ type: 'step', step: Object.assign({}, check0, { kind: 'agent', items: items.map((it, i) => i ? it : Object.assign({}, it, { output: MARKDOWN })) }) });
 markdownShows($('.lv-prose', shown()[0]), "an agent item's output");
 pass();
}
