// live-core.js feeds the live page of ship.toml a faked run and
// checks what live.js holds and shows: the run bar, its meters and stat
// groups, the path chips of the run folder and checkpoint,
// looprail.live, one paint per frame, a dropped
// connection, a run that ended, looprail gone once it ended, and the
// hooks line.js and page.js fire.
let linesDrawn = 0;
const cardsShown = [];
document.addEventListener('looprail-line-drawn', () => linesDrawn++);
document.addEventListener('looprail-card-shown', e => cardsShown.push(e.detail.el));

document.addEventListener('DOMContentLoaded', async function () {
 const live = looprail.live;
 check(live, 'live.js does not define looprail.live');
 const visible = e => !!e && e.getClientRects().length > 0;
 const pill = () => $('#runbar .runstate'), words = () => $('#runbar .runtext').textContent;
 const has = (text, part) => check(text.includes(part), JSON.stringify(text) + ' does not say ' + part);
 const stat = name => ($('#runbar .stat[data-stat="' + name + '"]') || { textContent: '' }).textContent;
 const meter = key => $('#runbar .meter[data-limit="' + key + '"]');

 // The hooks: a row of the Line view has its path, and drawing the line
 // and showing a card each tell the live page. Pressing a stop opens
 // nothing: its In and out button is the one way to its details.
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(linesDrawn > 0, 'drawing the line did not dispatch looprail-line-drawn');
 const row = $('.rl-item[data-path="code"] > .rl-row');
 check(row && $$('.rl-item[data-path]').length >= 7, 'the rows of the line have no data-path');
 let n = linesDrawn;
 click(row);
 check(linesDrawn === n && !$('.rl-det') && !row.hasAttribute('role'), 'pressing a stop opened its details under it');
 cardsShown.length = 0;
 location.hash = '#step-code';
 await until(() => cardsShown.some(el => $('.name', el) && $('.name', el).textContent === 'code'), 'the card of code shown');
 location.hash = '#overview~line';
 await until(() => document.body.dataset.rail === 'on', 'the Line view again');

 // Before anything arrives the bar says it is connecting.
 await until(() => window.feed, 'the event source');
 check(window.feed.url === 'events', 'the page follows ' + window.feed.url);
 check(pill().textContent === 'connecting' && words() === 'Connecting to the run.', 'the bar does not say it is connecting');
 check(live.following() && $('#runbar .follow input').checked, 'Follow live is not on at first');
 check(live.run().state === 'starting' && !live.over() && live.requests().length === 0, 'the run does not start empty');
 check(live.says('asking') === 'needs input' && live.says('pending') === 'waiting', 'says words a state otherwise');
 check(live.elapsed('2026-11-12T01:00:00Z', '2026-11-12T01:01:05Z') === '1m 5s' && live.elapsed('2026-11-12T01:00:00Z', '2026-11-12T03:04:00Z') === '2h 4m', 'elapsed words a time otherwise');

 const calls = [];
 live.onPaint((paths, all) => calls.push({ paths: [...paths], all }));

 // A snapshot fills the bar and the state, and paints everything.
 const dir = '/tmp/runs/ship-1', checkpoint = dir + '/checkpoint.json';
 const code = { name: 'code', path: 'code', kind: 'agent', status: 'passed', started: '2026-11-12T01:00:00Z', finished: '2026-11-12T01:01:05Z', tokens: { in: 1200, out: 300 } };
 const snapshot = { type: 'snapshot', run: { state: 'running', loop: 'ship', dir, checkpoint, inputs: { '': { task: 'x' } } }, steps: [code], requests: [],
  limits: { agents: { max: 2, in_use: 1 } }, trail: [{ step: 'code', kind: 'log', text: 'ignored' }] };
 await send(snapshot);
 check(pill().textContent === 'running' && pill().classList.contains('st-running'), 'the bar does not show the run running');
 check(!stat('steps'), 'the bar counts the steps, which the status bar shows');
 has(stat('tokens'), '1.2k in · 300 out');
 check(!$('#runbar .stat[data-stat="code"]'), 'a run with no changes shows a CODE group');
 check(meter('agents') && $('.mcount', meter('agents')).textContent === '1/2' && !$('.mwait', meter('agents')), 'the bar does not show agents 1/2');
 check(!words(), 'the bar says ' + words() + ' beside its meters');
 check($('#runbar .runclock').textContent !== '', 'the bar shows no elapsed time');
 check($('#runbar .freshness').textContent === 'Connected', 'the bar does not say it is connected');
 check(live.run().dir === dir && live.run().loop === 'ship' && live.limits().agents.max === 2, 'looprail.live does not hold the run');
 check(live.status('code') === 'passed' && live.status('lint') === null, 'status reads ' + live.status('code') + ', ' + live.status('lint'));
 check(live.executions('code').length === 1 && live.step('code').tokens.in === 1200 && live.step('nope') === null, 'the snapshot steps are not kept');
 check(calls.length === 1 && calls[0].all && calls[0].paths.includes('code'), 'the snapshot painted ' + JSON.stringify(calls));
 const chip = name => $$('.vtitle .pathchip[data-chip="' + name + '"]').find(visible);
 check(chip('run') && chip('run').dataset.path === dir, 'the run folder has no chip in the header');
 check(chip('checkpoint') && chip('checkpoint').dataset.path === checkpoint, 'the checkpoint has no chip in the header');
 check(!$('header.top').textContent.includes(dir), 'the header shows the run folder as text');

 // A step and two chunks of its message arrive in one frame and paint once.
 n = calls.length;
 window.feed.onmessage({ data: JSON.stringify({ type: 'step', step: { name: 'lint', path: 'lint', kind: 'shell', status: 'running', started: '2026-11-12T01:01:06Z' } }) });
 window.feed.onmessage({ data: JSON.stringify({ type: 'live', name: 'lint', line: { kind: 'message', text: 'Hel' } }) });
 await send({ type: 'live', name: 'lint', line: { kind: 'message', text: 'lo' } });
 check(calls.length === n + 1 && !calls[n].all && calls[n].paths.join() === 'lint', 'one frame painted ' + JSON.stringify(calls.slice(n)));
 check(live.status('lint') === 'running', 'lint is ' + live.status('lint'));
 const recent = live.step('lint').recent;
 check(recent.length === 1 && recent[0].text === 'Hello', 'the chunks did not join: ' + JSON.stringify(recent));
 await send({ type: 'live', name: 'lint', line: { kind: 'log', text: 'ok' } });
 check(live.step('lint').recent.length === 2, 'a log line did not join the recent lines');

 // The items of a looprail step run its steps once each, at one path.
 await send({ type: 'step', step: { name: 'docs[0]/stale', path: 'docs/stale', kind: 'decision-model', status: 'failed' } });
 await send({ type: 'step', step: { name: 'docs[1]/stale', path: 'docs/stale', kind: 'decision-model', status: 'running' } });
 check(live.executions('docs/stale').map(v => v.name).join() === 'docs[0]/stale,docs[1]/stale', 'executions reads ' + live.executions('docs/stale').map(v => v.name));
 check(live.status('docs/stale') === 'running' && live.step('docs[0]/stale').status === 'failed', 'an item path shows ' + live.status('docs/stale'));
 await send({ type: 'step', step: { name: 'docs[1]/stale', path: 'docs/stale', kind: 'decision-model', status: 'passed' } });
 check(live.status('docs/stale') === 'failed' && live.executions('docs/stale').length === 2, 'a later step view did not replace the old one');

 // A request makes its step asking until it closes.
 n = calls.length;
 await send({ type: 'request', request: { id: 'r1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?' } });
 check(live.status('review') === 'asking' && live.requests().map(r => r.id).join() === 'r1', 'the request did not make review asking');
 check(calls[calls.length - 1].paths.includes('review'), 'the request did not paint its path');
 has(words(), 'the run waits for an answer');
 await send({ type: 'request', request: { id: 'r2', kind: 'inputs', fields: [] } });
 check(live.requests().map(r => r.id).join() === 'r1,r2', 'the requests are not in the order they arrived');
 has(words(), 'the run waits for 2 answers');

 const answered = await live.answer('r1', { action: 'approve' });
 check(answered.status === 200 && answered.body.ok, 'answer resolved to ' + JSON.stringify(answered));
 check(JSON.stringify(posted()) === '[{"action":"approve","id":"r1"}]', 'the page posted ' + JSON.stringify(posted()));
 check(live.answerAt('lint', 1) === false, 'answerAt says a request nothing asks about was taken');
 let taken = null;
 const taker = e => { taken = e.detail; e.preventDefault(); };
 document.addEventListener('looprail-answer', taker);
 check(live.answerAt('review', 1) === true && taken.path === 'review' && taken.item === 1, 'answerAt did not reach the taker: ' + JSON.stringify(taken));
 document.removeEventListener('looprail-answer', taker);

 await send({ type: 'closed', id: 'r1' });
 check(live.status('review') === null && live.requests().map(r => r.id).join() === 'r2', 'closing the request left ' + live.status('review'));
 await send({ type: 'closed', id: 'r2' });

 // A wait step that waits is no request: the bar shows the run waiting,
 // not running, and says what the step waits for and since when.
 const wait = { description: 'the build is out', until: 'file', since: '2026-11-12T01:02:00Z' };
 await send({ type: 'step', step: { name: 'ready', path: 'ready', kind: 'wait', status: 'running', started: wait.since, wait } });
 await send({ type: 'run', run: Object.assign({}, live.run(), { idle: true }) });
 check(live.status('ready') === 'waiting' && live.requests().length === 0 && live.answerAt('ready') === false, 'the wait reads ' + live.status('ready'));
 check(pill().textContent === 'waiting' && pill().classList.contains('st-waiting'), 'the bar shows ' + pill().className + ' ' + pill().textContent);
 has(words(), 'ready waiting for: the build is out, since ');
 check(!words().includes('answer'), 'the bar says the wait waits for an answer: ' + words());
 await send({ type: 'step', step: { name: 'ready', path: 'ready', kind: 'wait', status: 'passed', started: wait.since, finished: '2026-11-12T01:03:00Z' } });
 await send({ type: 'run', run: Object.assign({}, live.run(), { idle: false }) });
 check(pill().textContent === 'running' && !words().includes('waiting for'), 'the bar still shows the wait: ' + words());

 n = calls.length;
 await send({ type: 'limits', limits: { agents: { max: 2, in_use: 2, waiting: 1 } } });
 check(calls[n].all, 'a limits change did not paint everything');
 check($('.mcount', meter('agents')).textContent === '2/2' && $('.mwait', meter('agents')).textContent === '+1' && meter('agents').classList.contains('full'), 'the bar does not show agents full with 1 waiting');
 has(meter('agents').textContent, '2 of 2 in use, 1 waiting');

 // Follow live turns off and on.
 click($('#runbar .follow input'));
 check(!live.following(), 'Follow live did not turn off');
 click($('#runbar .follow input'));
 check(live.following(), 'Follow live did not turn on again');

 // A dropped connection shows, and a snapshot after it replaces the state.
 window.feed.onerror();
 await until(() => pill().textContent === 'reconnecting', 'the bar to say it reconnects');
 check($('#runbar .freshness').textContent.includes('Disconnected'), 'the bar does not say it is disconnected');
 window.feed.readyState = 2;
 window.feed.onerror();
 await until(() => words().includes('Lost the run'), 'the bar to say the run is lost');
 window.feed.readyState = 1;
 await send(snapshot);
 check(live.status('lint') === null && live.executions('docs/stale').length === 0 && live.status('code') === 'passed', 'the snapshot did not replace the state');
 check(pill().textContent === 'running', 'the bar did not come back after the snapshot');

 // A run that ended shows how, its verdict, its exit and how to continue
 // it. A server that sends no end has the page take failed from the exit.
 const resume = 'looprail resume ' + dir;
 await send({ type: 'run', run: { state: 'done', loop: 'ship', dir, checkpoint, exit: 1, verdict: 'failed: review rejected', resume } });
 check(live.over() && document.body.classList.contains('over') && live.end() === 'failed' && document.body.dataset.end === 'failed', 'the run did not end');
 check(pill().textContent === 'failed' && pill().classList.contains('is-end'), 'the bar shows ' + pill().className + ' ' + pill().textContent);
 has(words(), 'The run failed, exit 1: failed: review rejected.');
 check($('#runbar .runtext code').textContent === resume && !!$('#runbar .runcopy'), 'the bar does not show how to continue the run');
 check($('#runbar .runclock').textContent === 'took 1m 5s', 'the ended run took ' + $('#runbar .runclock').textContent);
 check($('#runbar .freshness').textContent === 'Run ended', 'the bar does not say the run ended');
 check(window.feed.readyState === 1 && !live.gone(), 'the page stopped following an ended run that looprail still serves');

 // Once the run ended, its events dropping says looprail stopped serving
 // the page: it does not reconnect, and the bar says so.
 window.feed.onerror();
 await until(() => live.gone(), 'the page to mark looprail gone');
 check(window.feed.readyState === 2, 'the page reconnects once looprail stopped serving it');
 await until(() => words().includes('looprail stopped serving this page.'), 'the bar to say looprail stopped');
 has(words(), 'The run failed, exit 1: failed: review rejected.');
 check($('#runbar .freshness').textContent === 'Run ended · looprail stopped', 'the bar says ' + $('#runbar .freshness').textContent);
 check(document.body.classList.contains('gone'), 'the page is not marked gone');
 pass();
});
