// Tests of live.ts's Store: how the run's messages make its run, step and
// request views, with no page under them.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { Store, waitWords, waitLine, waitFacts, waitEnd, until } = require('../../load.js').load('common/format', 'expert/core/live').live;

// store is a Store whose hooks note what they hear.
function store() {
  const heard = { touched: new Set(), repaints: 0, moved: [], designs: [], overs: 0, records: [], states: [] };
  const s = new Store({
    touch: (path) => {
      if (path) heard.touched.add(path);
    },
    repaint: () => heard.repaints++,
    opTouch: () => {},
    moved: (from, to) => heard.moved.push([from, to]),
    record: (r) => heard.records.push(r.id),
    state: (v, fresh) => heard.states.push([v.key, fresh]),
    design: (d) => heard.designs.push(d),
    over: () => heard.overs++,
  });
  return { s, heard };
}

const design = { event: 'design', looprail: 'ship', path: '/w/ship.toml', steps: [{ step: 'plan', kind: 'agent' }, { step: 'checks', kind: 'looprail' }] };
const step = (name, path, status, more) => Object.assign({ name, path, status, kind: 'agent' }, more);

test('the design is kept and handed on once', () => {
  const { s, heard } = store();
  s.receive({ type: 'design', design });
  s.receive({ type: 'design', design: { ...design, looprail: 'other' } });
  s.receive({ type: 'snapshot', design: { ...design, looprail: 'third' }, run: { state: 'running' } });
  assert.equal(s.drawn, design);
  assert.deepEqual(heard.designs, [design]);
});

test('steps are kept by name and drawn at their path', () => {
  const { s, heard } = store();
  s.receive({ type: 'run', run: { state: 'running' } });
  s.receive({ type: 'step', step: step('plan', 'plan', 'passed') });
  s.receive({ type: 'step', step: step('checks[0]/probe', 'checks/probe', 'passed') });
  s.receive({ type: 'step', step: step('checks[1]/probe', 'checks/probe', 'running') });
  assert.deepEqual([...s.steps.keys()], ['plan', 'checks[0]/probe', 'checks[1]/probe']);
  assert.deepEqual(s.executions('checks/probe').map((v) => v.name), ['checks[0]/probe', 'checks[1]/probe']);
  assert.equal(s.status('checks/probe'), 'running');
  assert.equal(s.status('plan'), 'passed');
  assert.equal(s.status('nowhere'), null);
  assert.deepEqual([...heard.touched], ['plan', 'checks/probe']);

  // A step sent again keeps the lines it had when it comes with none.
  s.receive({ type: 'live', name: 'plan', line: { kind: 'message', text: 'Hel', item: null } });
  s.receive({ type: 'live', name: 'plan', line: { kind: 'message', text: 'lo', item: null } });
  s.receive({ type: 'step', step: step('plan', 'plan', 'passed', { outputs: { done: true } }) });
  assert.deepEqual(s.steps.get('plan').recent, [{ item: null, kind: 'message', text: 'Hello' }]);
});

test('an open request puts its path asking until it closes', () => {
  const { s } = store();
  s.receive({ type: 'run', run: { state: 'running' } });
  s.receive({ type: 'step', step: step('plan', 'plan', 'running') });
  s.receive({ type: 'request', request: { id: 'r1', kind: 'input', path: 'plan' } });
  assert.equal(s.status('plan'), 'asking');
  assert.deepEqual([...s.open.keys()], ['r1']);
  s.receive({ type: 'closed', id: 'r1' });
  assert.equal(s.status('plan'), 'running');
  assert.equal(s.open.size, 0);
});

test('a wait step that waits puts its path waiting, neither running nor asking, until it is at work', () => {
  const { s } = store();
  s.receive({ type: 'run', run: { state: 'running', idle: true } });
  const wait = { description: 'the build is out', until: 'file', since: '2026-12-09T10:00:00Z' };
  s.receive({ type: 'step', step: step('ready', 'ready', 'running', { kind: 'wait', wait }) });
  assert.equal(s.status('ready'), 'waiting');
  assert.equal(s.says('waiting'), 'waiting for its condition');
  assert.match(waitWords(wait), /^waiting for: the build is out, since \d+ \w+ \d\d:\d\d:\d\d$/);
  s.receive({ type: 'step', step: step('ready', 'ready', 'running', { kind: 'wait' }) });
  assert.equal(s.status('ready'), 'running');
  const items = [{ index: 0, status: 'running', wait }, { index: 1, status: 'passed' }];
  s.receive({ type: 'step', step: step('each', 'each', 'running', { kind: 'wait', items }) });
  assert.equal(s.status('each'), 'waiting');
  s.receive({ type: 'step', step: step('each', 'each', 'running', { kind: 'wait', items: [...items, { index: 2, status: 'running' }] }) });
  assert.equal(s.status('each'), 'running', 'an item at work puts the step running');
});

test('a waiting wait step says the condition it waits on, its facts, and how it ended', () => {
  const { s } = store();
  s.receive({ type: 'run', run: { state: 'running' } });
  const wait = { description: 'the CI build', until: 'api', since: '2026-12-09T10:00:00Z', waited: '3m', facts: ['attempt 2 of 3', 'last status 503', '2 of 5 unanswered in a row'] };
  const v = step('ci', 'ci', 'running', { kind: 'wait', wait });
  assert.equal(until(v), 'api');
  assert.equal(s.says('waiting', until(v)), 'waits on api');
  assert.equal(s.says('pending', until(v)), 'waiting', 'only a waiting step names its condition');
  assert.match(waitLine(wait), /^waiting for: the CI build, since .+ · waited 3m · attempt 2 of 3 · last status 503 · 2 of 5 unanswered in a row$/);
  assert.deepEqual(waitFacts(wait), ['until.api', 'waited 3m', 'attempt 2 of 3', 'last status 503', '2 of 5 unanswered in a row']);
  assert.equal(until(step('ci', 'ci', 'passed', { kind: 'wait' })), '');
  assert.deepEqual(
    [waitEnd('wait', 'passed'), waitEnd('wait', 'failed', 'timed_out', 'x'), waitEnd('wait', 'failed', undefined, 'status 401\nmore'), waitEnd('shell', 'passed'), waitEnd('wait', 'running')],
    ['its condition held', 'it timed out', 'its condition failed: status 401', '', ''],
  );
});

test('a view moved under its loop path leaves its page path', () => {
  const { s, heard } = store();
  s.receive({ type: 'run', run: { state: 'running' } });
  s.receive({ type: 'step', step: step('checks[1]/probe', 'checks/probe', 'passed') });
  s.receive({ type: 'record', record: { id: 'a', seq: 1, at: '2026-01-01T00:00:00Z', step: 'checks[1]/probe' } });
  s.receive({ type: 'moved', name: 'checks[1]/probe', to: 'checks@1[1]/probe' });
  s.receive({ type: 'step', step: step('checks@1[1]/probe', 'checks/probe', 'passed', { earlier: true }) });
  s.receive({ type: 'step', step: step('checks[1]/probe', 'checks/probe', 'running') });
  assert.deepEqual(heard.moved, [['checks[1]/probe', 'checks@1[1]/probe']]);
  assert.equal(s.steps.get('checks@1[1]/probe').status, 'passed');
  assert.deepEqual(s.executions('checks/probe').map((v) => v.name), ['checks[1]/probe']);
  assert.equal(s.status('checks/probe'), 'running');
  assert.equal(s.tail[0].step, 'checks@1[1]/probe');
});

test('the end of the run closes its requests and names how it ended', () => {
  const { s, heard } = store();
  s.receive({ type: 'run', run: { state: 'running' } });
  s.receive({ type: 'step', step: step('plan', 'plan', 'pending') });
  s.receive({ type: 'request', request: { id: 'r1', kind: 'input', path: 'plan' } });
  assert.equal(s.end(), '');
  assert.equal(s.says('pending'), 'waiting');
  s.receive({ type: 'run', run: { state: 'done', exit: 1 } });
  assert.equal(s.over, true);
  assert.equal(s.watched, true);
  assert.equal(heard.overs, 1);
  assert.equal(s.open.size, 0);
  assert.equal(s.end(), 'failed');
  assert.equal(s.says('pending'), 'not run');
  assert.equal(s.says('running'), 'stopped');
  s.receive({ type: 'run', run: { state: 'done', exit: 130, end: 'cancelled' } });
  assert.equal(s.end(), 'cancelled');
});

test('a run looprail stopped following with no exit has no end', () => {
  const { s } = store();
  s.receive({ type: 'run', run: { state: 'done', exit: null } });
  assert.equal(s.over, true);
  assert.equal(s.end(), '');
  assert.equal(s.says('pending'), 'waiting');
});

test('a snapshot replaces the views and hands on only the records it had not', () => {
  const { s, heard } = store();
  s.receive({ type: 'step', step: step('old', 'old', 'running') });
  s.receive({ type: 'record', record: { id: 'a', seq: 1, at: '2026-01-01T00:00:00Z', step: 'old' } });
  s.receive({
    type: 'snapshot',
    design,
    run: { state: 'running', inputs: { '': { goal: 'ship it' } } },
    steps: [step('plan', 'plan', 'passed', { outputs: { plan: 'p', n: 2 } }), step('code', 'code', 'running')],
    requests: [{ id: 'r2', kind: 'input', path: 'code' }],
    records: [
      { id: 'a', seq: 1, at: '2026-01-01T00:00:00Z', step: 'old' },
      { id: 'b', seq: 2, at: '2026-01-01T00:00:01Z', step: 'plan' },
    ],
    states: [{ key: '', prefix: '', values: {}, changes: 0, entries: {}, units: [] }],
  });
  assert.deepEqual([...s.steps.keys()], ['plan', 'code']);
  assert.equal(s.status('code'), 'asking');
  assert.equal(s.status('old'), null);
  assert.ok(heard.touched.has('old'));
  assert.deepEqual(heard.records, ['a', 'b']);
  assert.deepEqual(heard.states, [['', true]]);
  assert.equal(s.ran, true);

  const refs = s.refs('code');
  assert.equal(refs('inputs.goal'), 'ship it');
  assert.equal(refs('steps.plan.outputs.plan'), 'p');
  assert.equal(refs('steps.plan.outputs.n'), '2');
  assert.equal(refs('steps.plan.outputs.missing'), undefined);
});
