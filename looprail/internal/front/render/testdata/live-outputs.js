// live-outputs.js feeds the live page of ship.toml a run and checks what
// the run produced, once it is over: nothing while the run goes and no
// section in the page's flow; then the run bar's Outputs (n) button and
// the Outputs modal, a small, green dialog of the shell with a row per
// output, by name, its value whole, an agent's prose as Markdown, a log
// or a path as it is, a list or an object as looprail.json draws it, Copy and
// Copy all, and focus on Close and back on the button; a failed run's
// partial outputs; a secret output masked, in view and as Copy and Copy
// all copy it, until a reader reveals it; the modal that waits while
// another modal is open and opens by itself once it closes, at most once
// per page; no button for a
// run with none; and the button that stays once looprail is gone. With
// ?phase=over the page opens on a run that is already over, and shows the
// button only. With ?phase=quick the run starts and ends with no paint
// between, and the modal still opens by itself.
const copied = [];
Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: text => { copied.push(text); return Promise.resolve(); } } });

document.addEventListener('DOMContentLoaded', async function () {
 const M = looprail.modal, live = looprail.live;
 const visible = e => !!e && e.getClientRects().length > 0;
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const ov = () => $('.lm-ov[data-el="run-outputs"]'), sheet = () => $('.lm-sheet', ov());
 const button = () => $('#runbar .runouts-open'), close = () => $('.rout-close', ov()), all = () => $('.rout-all', ov());
 const rows = () => $$('.rout', ov()).map(r => r.dataset.output + '=' + $('.rout-value, .rout-json', r).textContent);
 const shown = () => M.openName() === 'run-outputs' && visible(sheet());
 // The agent's report renders as Markdown; the shell step's log, which
 // reads as words, does not. The reviewer's earlier try and its last
 // reply are text an output a template composes is made of.
 const LOG = 'Build *1.2.3* done | ok\n- 2 warnings';
 const EARLIER = 'Two **nits** left:\n\n- a.go\n- b.go', LAST = 'Looks good now, ship it.';
 const steps = [{ name: 'code', path: 'code', kind: 'agent', status: 'passed', output: MARKDOWN + '\n' }, { name: 'build', path: 'build', kind: 'shell', status: 'passed', output: LOG },
  { name: 'review', path: 'review', kind: 'agent-gate', status: 'passed', output: LAST, attempts: [{ status: 'failed', output: EARLIER }] }];
 const outputs = { report: MARKDOWN, artifact: 'out/app', files: ['a', 'b'], log: LOG };
 const ended = (exit, more) => ({ type: 'run', run: Object.assign({ state: 'done', loop: 'ship', dir: '/tmp/runs/ship-1', exit, verdict: exit ? 'a step failed' : 'every step passed' }, more) });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(!$('#runouts') && !$('.runouts'), 'the page still has an Outputs section in its flow');
 check(ov() && ov().hidden && !button().matches('[data-el]') && !visible(button()), 'the Outputs modal or button shows before any run');

 // A page opened on a run that is already over shows the button only.
 if (new URLSearchParams(location.search).get('phase') === 'over') {
  await send({ type: 'snapshot', run: ended(1, { outputs }).run, steps, requests: [], limits: {} });
  check(visible(button()) && button().textContent === 'Outputs (4)', 'the button reads ' + button().textContent);
  check(!M.open() && !M.queue.has('run-outputs'), 'the modal opened by itself on a run that was already over');
  click(button());
  check(shown() && rows().length === 4, 'the button does not open the modal');
  pass();
  return;
 }

 // A run that starts and ends with no paint between, as within one frame
 // or in a background tab, still opens the modal by itself.
 if (new URLSearchParams(location.search).get('phase') === 'quick') {
  await until(() => window.feed, 'the event source');
  window.feed.onmessage({ data: JSON.stringify({ type: 'snapshot', run: { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1' }, steps, requests: [], limits: {} }) });
  window.feed.onmessage({ data: JSON.stringify(ended(0, { outputs })) });
  await until(shown, 'the Outputs modal of a run that ended within a frame');
  check(button().textContent === 'Outputs (4)' && rows().length === 4, 'the button reads ' + button().textContent);
  pass();
  return;
 }

 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1' }, steps, requests: [], limits: {} });
 check(!visible(button()) && !M.open(), 'the outputs show while the run goes');

 // The run ends while another modal is open: the button shows at once,
 // and the Outputs modal waits its turn.
 const other = M.make({ el: 'demo', label: 'demo-t' });
 other.head.innerHTML = '<h2 id="demo-t">Another</h2>';
 other.foot.innerHTML = '<button type="button">OK</button>';
 check(other.open(null), 'the other modal did not open');
 await send(ended(1, { outputs }));
 check(visible(button()) && button().textContent === 'Outputs (4)', 'the button reads ' + button().textContent);
 check(M.openName() === 'demo' && M.queue.has('run-outputs'), 'the Outputs modal did not wait for the other one: ' + M.openName());
 other.close();
 await until(shown, 'the Outputs modal once the other one closed');
 check(!M.queue.has('run-outputs'), 'the Outputs modal is still queued');

 // A small, green dialog with a labelled title, focus on Close.
 const s = sheet(), title = document.getElementById(s.getAttribute('aria-labelledby') || '');
 check(s.getAttribute('role') === 'dialog' && s.getAttribute('aria-modal') === 'true' && title && title.textContent === 'Outputs' && s.contains(title), 'the modal is not a labelled dialog');
 check(ov().dataset.size === 'default' && ov().dataset.tint === 'out', 'the modal is ' + ov().dataset.size + ', ' + ov().dataset.tint);
 check(document.activeElement === close(), 'focus is on ' + (document.activeElement && document.activeElement.className));
 check(close().closest('.lm-foot') && all().closest('.lm-foot'), 'Close and Copy all are not in the foot');
 check($('.rout-sub', ov()).textContent.includes('before the run failed'), 'a failed run\'s outputs read ' + $('.rout-sub', ov()).textContent);
 // The entrance ends at once, so the modal is where it rests.
 ov().getAnimations({ subtree: true }).forEach(a => { if (isFinite(a.effect.getComputedTiming().endTime)) a.finish(); });
 const r = s.getBoundingClientRect(), rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
 if (innerWidth < 900) check(Math.abs(r.width - innerWidth) < 2, 'on a phone the modal is ' + r.width + ' of ' + innerWidth + ' wide');
 else check(r.width >= 32 * rem - 1 && r.width <= 52 * rem + 1, 'the modal is ' + r.width / rem + 'rem wide');
 const foot = $('.lm-foot', ov()).getBoundingClientRect();
 check(foot.top >= 0 && foot.bottom <= innerHeight + 1, 'the foot is out of view');
 // Its top edge is green in both themes.
 const probe = document.createElement('span');
 probe.style.color = 'var(--st-running)';
 ov().append(probe);
 const theme = document.documentElement.dataset.theme;
 for (const t of ['light', 'dark']) {
  document.documentElement.dataset.theme = t;
  check(getComputedStyle(s).borderTopColor === getComputedStyle(probe).color, 'in the ' + t + ' theme the edge is ' + getComputedStyle(s).borderTopColor);
 }
 document.documentElement.dataset.theme = theme;
 probe.remove();

 // A row per output, by name, its value whole, and Copy.
 const got = rows();
 check(got.length === 4 && got[0] === 'artifact=out/app' && got[1] === 'files=2 items: a, b' && got[2] === 'log=' + LOG && got[3].startsWith('report='), 'the outputs are ' + JSON.stringify(got));
 markdownShows($('.rout[data-output="report"] .rout-value', ov()), 'a prose output');
 check($('.rout[data-output="artifact"] .rout-json .jv-line', ov()) && $('.rout[data-output="files"] .rout-json .jv-line', ov()), 'a path or a list does not show its line');
 check($('.rout[data-output="log"] .rout-json .jv-line', ov()) && !$('.rout[data-output="log"] .md', ov()), 'a shell step\'s log renders as Markdown');
 const copies = $$('.rout-copy', ov());
 check(copies.length === 4, 'a row has no copy button');
 click(copies[1]);
 await until(() => copied.length === 1, 'the value copied');
 check(copied[0] === '[\n  "a",\n  "b"\n]', 'Copy copied ' + copied[0]);
 await until(() => copies[1].textContent === 'Copied', 'Copy to say it copied');
 click(all());
 await until(() => copied.length === 2, 'every output copied');
 check(copied[1] === JSON.stringify({ artifact: 'out/app', files: ['a', 'b'], log: LOG, report: MARKDOWN }, null, 2), 'Copy all copied ' + copied[1]);

 // Close gives focus back to the button, which opens the modal again.
 click(close());
 check(!M.open() && document.activeElement === button(), 'Close left focus on ' + (document.activeElement && document.activeElement.className));
 click(button());
 check(shown() && document.activeElement === close(), 'the button does not open the modal');
 key(close(), 'Escape');
 check(!M.open() && document.activeElement === button(), 'Esc did not close the modal back to the button');

 // An output a template makes of agent texts, an earlier try's among
 // them, renders as Markdown; a log that quotes an agent's line does not.
 await send(ended(0, { outputs: { summary: '## Review\n\n' + MARKDOWN + '\n\n' + EARLIER + '\n\n' + LAST, quoted: LOG + '\nreviewer: ' + LAST + '\n' + LOG } }));
 click(button());
 markdownShows($('.rout[data-output="summary"] .rout-value', ov()), 'a composed output');
 check($$('.rout[data-output="summary"] .rout-value strong', ov()).some(s => s.textContent === 'nits'), 'a composed output lacks the earlier try\'s part');
 check($('.rout[data-output="quoted"] .rout-json .jv-chip', ov()) && !$('.rout[data-output="quoted"] .md', ov()), 'a log that quotes an agent renders as Markdown, or a long one is no chip');
 key(close(), 'Escape');

 // A secret's output shows masked, also when it is an agent's prose, a
 // chip of the mask; Copy and Copy all copy it, whole or nested, as the
 // mask, and the value viewer, which the chip opens above the modal, copies
 // it whole once a reader revealed it there.
 await send(ended(0, { outputs: { api_token: LAST, config: { db: { password: 'hunter2' }, user: 'me' } } }));
 click(button());
 const tok = $('.rout[data-output="api_token"]', ov());
 check(!$('.rout-value', tok) && $('.rout-json .jv-chip', tok) && $('.jv-chip', tok).textContent === looprail.values.mask && !tok.textContent.includes(LAST), 'a secret agent text shows in the clear');
 const secCopies = $$('.rout-copy', ov()), before = copied.length;
 click(secCopies[0]);
 await until(() => copied.length === before + 1, 'the secret copied');
 check(copied[before] === looprail.values.mask, 'Copy copied a secret in the clear: ' + copied[before]);
 click(secCopies[1]);
 await until(() => copied.length === before + 2, 'the nested secret copied');
 check(copied[before + 1] === JSON.stringify({ db: { password: looprail.values.mask }, user: 'me' }, null, 2), 'Copy copied a nested secret in the clear: ' + copied[before + 1]);
 click(all());
 await until(() => copied.length === before + 3, 'every secret output copied');
 check(copied[before + 2] === JSON.stringify({ api_token: looprail.values.mask, config: { db: { password: looprail.values.mask }, user: 'me' } }, null, 2), 'Copy all copied a secret in the clear: ' + copied[before + 2]);
 click($('.jv-chip', tok));
 const viewer = $('dialog.jv-dlg[open]');
 check(viewer && M.openName() === 'run-outputs' && !viewer.innerText.includes(LAST), 'the chip opened no viewer over the modal, or it shows the secret');
 click($('.jv-copy', viewer));
 await until(() => copied.length === before + 4, 'the secret copied from the viewer');
 check(copied[before + 3] === looprail.values.mask, 'the viewer copied a secret not revealed: ' + copied[before + 3]);
 const sec = $('.jt-sec', viewer);
 const toggled = new Promise(r => sec.addEventListener('toggle', r, { once: true }));
 sec.open = true;
 await toggled;
 click($('.jv-copy', viewer));
 await until(() => copied.length === before + 5, 'the revealed secret copied');
 check(copied[before + 4] === LAST, 'the viewer did not copy a revealed secret whole: ' + copied[before + 4]);
 click($('.jv-close', viewer));
 check(!$('dialog.jv-dlg') && M.openName() === 'run-outputs', 'closing the viewer closed the modal');
 key(close(), 'Escape');

 // A run with no outputs has no button; with them again, the modal does
 // not open by itself a second time.
 await send(ended(0));
 check(!visible(button()) && !M.open(), 'a run with no outputs shows the button');
 await send(ended(0, { outputs: { artifact: 'out/app' } }));
 check(visible(button()) && button().textContent === 'Outputs (1)' && !M.open() && !M.queue.has('run-outputs'), 'the modal opened by itself twice');

 // Once looprail stopped serving the page, the button stays and opens it.
 window.feed.onerror(new Event('error'));
 await until(() => live.gone(), 'looprail gone');
 check(visible(button()) && !button().disabled, 'the button left once looprail was gone');
 click(button());
 check(shown() && rows().join() === 'artifact=out/app', 'the button does not open the modal once looprail is gone');
 pass();
});
