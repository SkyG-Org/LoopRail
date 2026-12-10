// Tests of live-model.ts that need no page: the runs of a step, the gates
// that sent a run back, an item of an earlier run, the folding rules and
// what the reader chose. The rest reads the live page, which the browser
// tests of render cover.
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
