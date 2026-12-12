// Tests of live-model.ts: the runs of a step, the gates that sent a run
// back, an item of an earlier run, the folding rules and what the reader
// chose. The rules that read the live page and the Line view, the rounds
// of timeline, loops, where and an item that borrows its steps' title, run
// on the stubs page() sets; the browser tests of render draw them.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const M = require('../../load.js').load('expert/model/live-loopback', 'expert/model/live-model').items;

test('record shows the current run, or the earlier one kept at sel', () => {
  const v = { name: 'check', kind: 'agent', status: 'running', loops: 2, attempts: [{ loop: 1, status: 'failed', retry: 0, labels: ['"a"'] }] };
  const cur = M.record(v, null);
  assert.equal(cur.cur, true);
  assert.equal(cur.sel, null);
  assert.equal(cur.status, 'running');
  assert.deepEqual(cur.items, []);
  const old = M.record(v, 0);
  assert.equal(old.cur, false);
  assert.equal(old.sel, 0);
  assert.equal(old.status, 'failed');
  assert.deepEqual(old.labels, ['"a"']);
  assert.equal(M.record(v, 5).cur, true, 'a run no longer kept shows the current one');
  assert.equal(M.record(null, 0), null);
});

test('a loop of a looprail step before its latest names its steps under its loop path', () => {
  const v = {
    name: 'w', loop_path: 'wave@1[0]/w', kind: 'looprail', status: 'running', loops: 2,
    attempts: [{ loop: 1, status: 'failed' }],
    rounds: [{ n: 1, name: 'one', status: 'failed', items: 3 }, { n: 2, name: 'two', status: 'running' }],
  };
  assert.equal(M.record(v, null).base, undefined);
  assert.equal(M.record(v, 0).base, 'wave@1[0]/w@1');
  assert.equal(M.kid(M.record(v, 0), 2), 'wave@1[0]/w@1[2]/');
  assert.equal(M.kid(M.record(v, null)), 'w/');
  assert.deepEqual(M.rounds(v).map(r => [r.n, r.status, r.latest]), [[1, 'failed', false], [2, 'running', true]]);
  assert.deepEqual(M.rounds({ rounds: [{ n: 1 }] }), [], 'a step that ran once shows no loops');
});

test('round is the latest try of the loop, else what its round says', () => {
  const v = { name: 'w', kind: 'looprail', status: 'running', loops: 3, attempts: [{ loop: 1, status: 'failed' }], rounds: [{ n: 1 }, { n: 2, status: 'passed', items: 4 }, { n: 3 }] };
  assert.equal(M.round(v, 3).cur, true);
  assert.equal(M.round(v, 1).sel, 0);
  const told = M.round(v, 2);
  assert.deepEqual([told.status, told.count, told.base, M.loop(told)], ['passed', 4, 'w@2', 2]);
  assert.deepEqual(M.indices(told, false), [0, 1, 2, 3], 'a loop the run kept no try of has as many items as it reported');
});

test('runs lists each kept run and the current one, which waits for its next run once sent back', () => {
  const sent = { status: 'pending', loops: 2, attempts: [{ loop: 1, status: 'failed' }, { loop: 2, status: 'failed' }] };
  assert.deepEqual(M.runs(sent).map(M.said), ['run 1', 'run 2', 'run 3']);
  const retried = { status: 'running', loops: 2, retry: 1, started: 't', attempts: [{ loop: 2, status: 'failed' }] };
  assert.deepEqual(M.runs(retried).map(M.said), ['run 2', 'run 2, retry 1']);
  assert.equal(M.loop(M.record(retried, null)), 2);
  assert.deepEqual(M.runs({ status: 'running', loops: 1 }), []);
  assert.equal(M.loop(null), null);
});

test('backs counts the runs that sent the run back, but not one a person retried', () => {
  const v = {
    status: 'running', retry: 0, dropped: 1,
    attempts: [{ status: 'failed', retry: 0 }, { status: 'failed', retry: 0 }, { status: 'passed', outcome: 'rejected', retry: 1 }],
  };
  // The first failed run was followed by a person's retry, so it sent nothing back.
  v.attempts[1].retry = 1;
  const b = M.backs(v, null);
  assert.deepEqual([b.n, b.more, b.last.sel, b.sent.map(s => s.sel)], [2, true, 2, [1, 2]]);
  assert.deepEqual(M.backs(null, null), { n: 0, more: false, last: null, sent: [] });
});

test('backs within an earlier run of the parent counts only the runs that started in it', () => {
  const v = { status: 'passed', attempts: [{ status: 'failed', started: '2026-01-01T10:00:00Z' }, { status: 'failed', started: '2026-01-01T11:00:00Z' }] };
  const parent = { cur: false, started: '2026-01-01T10:59:00Z', finished: '2026-01-01T11:30:00Z' };
  assert.equal(M.backs(v, parent).n, 1);
});

test('pick is the kept run of a child that started within its parent\'s earlier run', () => {
  const cv = { name: 'p/c', status: 'passed', started: '2026-01-01T12:00:00Z', attempts: [{ status: 'failed', started: '2026-01-01T10:00:00Z' }] };
  const parent = { cur: false, started: '2026-01-01T09:59:59.500Z', finished: '2026-01-01T10:30:00Z' };
  assert.equal(M.pick(cv, parent).sel, 0);
  assert.equal(M.pick(cv, { cur: true }).cur, true);
  assert.equal(M.pick(cv, { cur: false, started: '2026-01-02T00:00:00Z', finished: '2026-01-02T01:00:00Z' }), null);
  assert.equal(M.pick(null, parent), null);
});

test('an item of an earlier run shows its label, state, last line and retries', () => {
  const v = {
    name: 'check', status: 'running', loops: 2,
    attempts: [{
      loop: 1, status: 'failed', labels: ['{"id":"412"}', null, '"c"'],
      items: [
        { index: 0, status: 'passed', ended: 'e0', attempts: [{}], dropped: 2 },
        { index: 1, status: 'failed', error: 'run[1] (x): boom\nmore' },
        { index: 2, status: 'failed', error: 'context canceled' },
      ],
      lines: { 0: [{ kind: 'text', text: 'done\nnext' }, { kind: 'decision', text: 'no' }] },
      begun: { 0: 'b0' },
    }],
  };
  const rec = M.record(v, 0);
  assert.deepEqual(M.indices(rec, false), [0, 1, 2]);
  const [a, b, c] = M.indices(rec, false).map(i => M.item(rec, i, false));
  assert.deepEqual([a.label, a.title, a.status, a.last, a.from, a.to, a.retries], ['412', '412', 'passed', 'done', 'b0', 'e0', 3]);
  assert.deepEqual([b.label, b.status, b.last, b.stopped], ['item 2', 'failed', 'boom', false]);
  assert.deepEqual([c.label, c.status, c.last, c.stopped, M.group(c)], ['c', 'failed', 'stopped when another item failed', true, 'stopped']);
  assert.equal(M.label('"dns"', 0), 'dns');
});

test('an item of a settled run that never ran did not run', () => {
  const rec = M.record({ name: 's', status: 'running', attempts: [{ status: 'passed', labels: ['"a"'] }] }, 0);
  const it = M.item(rec, 0, false);
  assert.deepEqual([it.status, it.notRun, M.group(it)], ['pending', true, 'notrun']);
  assert.equal(M.state(rec, 's'), 'passed');
  assert.equal(M.state(null, 's'), 'pending');
});

test('byItem sorts the gates by the item they are in', () => {
  const g = name => ({ v: { name } });
  const by = M.byItem([g('w[0]/check'), g('w[0]/gate'), g('w[2]/check'), g('w/other')], 'w');
  assert.deepEqual(Object.keys(by.items), ['0', '2']);
  assert.equal(by.items[0].length, 2);
  assert.deepEqual(by.other.map(x => x.v.name), ['w/other']);
});

const it = (index, status, more = {}) => ({ index, label: 'item ' + index, status, notRun: false, stopped: false, ...more });

test('a short list shows every item in order', () => {
  const items = [it(0, 'passed'), it(1, 'failed')];
  assert.deepEqual(M.layout(items, false), { first: items, folds: [] });
  assert.equal(M.filtered(items), false);
});

test('a long list puts what asks, failed, was stopped or runs first, and folds the rest', () => {
  const items = [
    it(0, 'passed'), it(1, 'running'), it(2, 'failed', { stopped: true }), it(3, 'failed'), it(4, 'asking'),
    it(5, 'pending'), it(6, 'pending', { notRun: true }), it(7, 'skipped'), it(8, 'passed'),
  ];
  const lay = M.layout(items, false);
  assert.deepEqual(lay.first.map(x => x.index), [4, 3, 2, 1]);
  assert.deepEqual(lay.folds.map(f => [f.group, f.words, f.items.map(x => x.index)]), [
    ['notrun', 'did not run', [6]], ['pending', 'waiting', [5]], ['passed', 'passed', [0, 8]], ['skipped', 'skipped', [7]],
  ]);
  assert.deepEqual(M.tally(items), { passed: 2, running: 1, stopped: 1, failed: 1, asking: 1, pending: 1, notrun: 1, skipped: 1 });
  const rail = M.layout(items, true);
  assert.deepEqual(rail.first.map(x => x.index), [1, 2, 3, 4, 5, 6, 7]);
  assert.deepEqual(rail.folds.map(f => f.group), ['passed']);
});

test('a long list puts an item that waits on its condition first, after what runs', () => {
  const items = [...Array.from({ length: 8 }, (_, i) => it(i, 'passed')), it(8, 'waiting'), it(9, 'running')];
  assert.deepEqual(M.layout(items, false).first.map(x => x.index), [9, 8]);
});

test('only passed, failed and skipped are settled', () => {
  assert.deepEqual(['passed', 'failed', 'skipped', 'running', 'pending', 'asking', undefined].map(M.settled), [true, true, true, false, false, false, false]);
});

test('a list longer than twelve has a filter, which matches the label in any case', () => {
  assert.equal(M.filtered(Array.from({ length: 13 }, (_, i) => it(i, 'passed'))), true);
  assert.equal(M.filtered(Array.from({ length: 12 }, (_, i) => it(i, 'passed'))), false);
  assert.equal(M.matches({ label: 'Deploy EU' }, 'eu'), true);
  assert.equal(M.matches({ label: 'Deploy EU' }, 'us'), false);
});

test('a settled stop is quiet unless an item failed or asks, or a loop back is inside', () => {
  assert.equal(M.quiet({ status: 'passed' }, [it(0, 'passed')], []), true);
  assert.equal(M.quiet({ status: 'passed' }, [it(0, 'failed')], []), false);
  assert.equal(M.quiet({ status: 'passed' }, [it(0, 'asking')], null), false);
  assert.equal(M.quiet({ status: 'passed' }, [], [{}]), false);
  assert.equal(M.quiet({ status: 'running' }, [], []), false);
});

test('a toggle takes its default until flipped, and again once forgotten', () => {
  assert.equal(M.on('x|a/1', true), true);
  M.flip('x|a/1', true);
  M.flip('x|b', false);
  assert.equal(M.on('x|a/1', true), false);
  assert.equal(M.on('x|b', false), true);
  M.forget('x|a/');
  assert.equal(M.on('x|a/1', true), true);
  assert.equal(M.on('x|b', false), true);
});

// page sets the live page and the Line view the model reads for one case,
// views the step views the run reports and design the steps the Line
// draws, and removes them afterwards. Its Line throws on an id or a path
// that is not a string, as a guard the model dropped would pass one.
function page(views, design, fn) {
  const L = globalThis.looprail;
  const str = (what, x) => {
    if (typeof x !== 'string') throw new TypeError(what + ' called with ' + x);
  };
  L.live = {
    all: () => views,
    step: name => views.find(v => v.name === name) || null,
    requests: () => [],
    waiting: () => false,
    waitLine: w => 'waits on ' + w.until,
  };
  L.line = {
    stepAt: p => (str('stepAt', p), design.find(s => s.path === p) || null),
    step: id => (str('step', id), design.find(s => s.id === id) || null),
    kids: id => (str('kids', id), design.filter(s => s.parent === id)),
  };
  try {
    return fn();
  } finally {
    delete L.live;
    delete L.line;
  }
}

const at = m => '2026-01-01T10:' + m + 'Z';

// A gate g that sent the run back to a twice: each run of a and g in the
// window of the round it ran in, a running its third run and g waiting.
function sentTwice(more = {}) {
  const design = [
    { id: 'a', name: 'a', path: 'p.a', parent: 'w' },
    { id: 'g', name: 'g', path: 'p.g', parent: 'w', onFail: { to: 'a', loops: 3 } },
  ];
  const views = [
    {
      name: 'w/a', path: 'p.a', status: 'running', loops: 3, started: at('06:00'),
      attempts: [
        { loop: 1, status: 'passed', started: at('00:00'), finished: at('01:00') },
        { loop: 2, status: 'passed', started: at('03:00'), finished: at('04:00') },
      ],
    },
    {
      name: 'w/g', path: 'p.g', status: 'pending', loops: 2,
      attempts: [
        { loop: 1, status: 'failed', started: at('01:00'), finished: at('02:00') },
        { loop: 2, status: 'failed', started: at('04:00'), finished: at('05:00') },
      ],
      ...more,
    },
  ];
  return { design, views };
}

const said = r => [r.n, r.sent, r.word, r.now, r.steps.map(s => s.name + ':' + s.loop + ':' + s.status).join(' ')];

test('timeline puts each run in the round whose window holds its start', () => {
  const { design, views } = sentTwice();
  page(views, design, () => {
    const [x] = M.loops('w/', null);
    assert.deepEqual([x.n, x.to.id, x.max], [2, 'a', 3]);
    assert.deepEqual(M.timeline(x, null).map(said), [
      [1, true, 'failed', false, 'a:1:passed g:1:failed'],
      [2, true, 'failed', false, 'a:2:passed g:2:failed'],
      [3, false, 'failed', true, 'a:3:running g:2:pending'],
    ]);
    const r = M.timeline(x, null);
    assert.deepEqual([r[0].key, r[0].loop, r[2].key, r[2].loop], ['w/g', 1, 'w/a', 3], 'a round opens its gate, else the step that runs');
  });
});

test('timeline within an earlier run of the parent leaves out the runs outside it, and no round is now', () => {
  const { design, views } = sentTwice();
  page(views, design, () => {
    const rec = { cur: false, started: at('02:30'), finished: at('05:30') };
    assert.deepEqual(M.timeline(M.loops('w/', rec)[0], rec).map(said), [[1, true, 'failed', false, 'a:2:passed g:2:failed']]);
    const open = { cur: false, started: at('02:30'), finished: at('07:00') };
    assert.deepEqual(M.timeline(M.loops('w/', open)[0], open).map(said), [
      [1, true, 'failed', false, 'a:2:passed g:2:failed'],
      [2, false, 'failed', false, 'a:3:running'],
    ]);
  });
});

test('timeline numbers a sent round by its run once earlier runs are no longer kept, and says rejected', () => {
  const { design, views } = sentTwice({ dropped: 3 });
  views[0].attempts.forEach(x => { x.loop += 3; });
  views[0].loops += 3;
  views[1].loops += 3;
  views[1].attempts.forEach(x => { x.loop += 3; });
  views[1].attempts[1].status = 'passed';
  views[1].attempts[1].outcome = 'rejected';
  page(views, design, () => {
    const [x] = M.loops('w/', null);
    assert.equal(x.more, true);
    assert.deepEqual(M.timeline(x, null).map(said), [
      [4, true, 'failed', false, 'a:4:passed g:4:failed'],
      [5, true, 'rejected', false, 'a:5:passed g:5:failed'],
      [6, false, 'failed', true, 'a:6:running g:5:pending'],
    ]);
  });
});

test('timeline of a gate whose on_fail step comes after it holds only the gate', () => {
  const { design, views } = sentTwice();
  design.reverse();
  page(views, design, () => {
    const rounds = M.timeline(M.loops('w/', null)[0], null);
    assert.deepEqual(rounds.map(r => r.steps.map(s => s.name)), [['g'], ['g'], ['g']]);
  });
});

test('timeline of a gate with no parent asks the Line for the top steps and holds only the gate', () => {
  const { design, views } = sentTwice();
  design.forEach(s => { s.parent = null; });
  page(views, design, () => {
    const rounds = M.timeline(M.loops('w/', null)[0], null);
    assert.deepEqual(rounds.map(r => r.steps.map(s => s.name)), [['g'], ['g'], ['g']]);
  });
});

test('loops skips a step view with no path, never asking the Line for one', () => {
  const { design, views } = sentTwice();
  delete views[1].path;
  page(views, design, () => assert.deepEqual(M.loops('w/', null), []));
});

test('runs of a view with no loops count on from its last kept run', () => {
  const cases = [
    { name: 'sent back, not started', v: { status: 'pending', attempts: [{ loop: 1, status: 'failed' }] }, want: ['run 1', 'run 2'] },
    { name: 'running after a send-back', v: { status: 'running', started: 't', attempts: [{ loop: 1, status: 'failed' }] }, want: ['run 1', 'run 2'] },
    { name: 'a person\'s retry', v: { status: 'running', retry: 1, started: 't', attempts: [{ loop: 1, status: 'failed' }] }, want: ['run 1', 'run 1, retry 1'] },
  ];
  for (const c of cases) assert.deepEqual(M.runs(c.v).map(M.said), c.want, c.name);
  assert.equal(M.loop(M.record(cases[0].v, null)), 2);
});

test('an item of a looprail step with no name of its own takes the first title of its steps', () => {
  const title = 'Fix the login page so an expired session signs the person out';
  const kid = (i, labels) => ({ name: 'w[' + i + ']/c', status: 'running', started: at('00:00'), labels });
  const views = [
    { name: 'w', kind: 'looprail', status: 'running', loops: 1, labels: [null, '"eu"', '{"a":{}}', ''] },
    kid(0, ['', '{"title":' + JSON.stringify(title) + '}']),
    kid(1, ['{"title":"other"}']),
    kid(2, ['{"id":"412","title":"Deploy"}']),
    kid(3, ['"plain"', null]),
  ];
  page(views, [], () => {
    const rec = M.record(views[0], null);
    const [a, b, c, d] = [0, 1, 2, 3].map(i => M.item(rec, i, true));
    assert.equal(a.label, 'Fix the login page so a…');
    assert.equal(a.title, 'item 1 · ' + title);
    assert.deepEqual([b.label, b.title], ['eu', 'eu'], 'a named item keeps its name');
    assert.deepEqual([c.label, c.title], ['412', 'item 3 · 412 · Deploy'], 'an item with no words borrows');
    assert.deepEqual([d.label, d.title], ['item 4', 'item 4'], 'no step has a title');
    assert.equal(a.status, 'running');
    assert.equal(M.item(rec, 0, false).label, 'item 1', 'with no rail the item does not look at its steps');
  });
});

test('where labels an item from the run of its step that ran in rec, leaving out a label equal to the one before', () => {
  const views = [
    { name: 'region', status: 'running', started: at('00:00'), labels: ['"a"'] },
    { name: 'region[0]/zone', status: 'running', started: at('10:00'), labels: ['"b"'], attempts: [{ loop: 1, status: 'failed', started: at('01:00'), labels: ['"a"'] }] },
  ];
  page(views, [], () => {
    const parts = rec => M.where('region[0]/zone[0]/probe', '', rec).map(p => p.step + ':' + p.text);
    assert.deepEqual(parts(null), ['region:a', 'zone:b']);
    assert.deepEqual(parts({ cur: false, started: at('00:00'), finished: at('05:00') }), ['region:a', 'zone:']);
  });
});
