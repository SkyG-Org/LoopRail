// Tests of live-notes-model.ts, run by TestPageModulesInNode with
// node --test: the rules of the margin notes with no page under them.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const model = require('../../load.js').load('expert/notes/live-notes-model').notesModel;

const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, 0) + s * 1000).toISOString();
let seq = 0;
const row = (key, kind, text, more) => Object.assign({ id: 'r' + ++seq, key, loop: 1, source: 'shell', kind, text, began: at(seq) }, more);

// A data layer over rows by key: a node's own rows, and the newest row
// from inside it.
const layer = (rows, summaries) => ({
  rows: k => rows.filter(w => w.key === k),
  latest: k => {
    const inside = rows.filter(w => w.key.startsWith(k + '/') || w.key.startsWith(k + '['));
    const w = inside.sort((a, b) => Date.parse(a.began) - Date.parse(b.began)).pop();
    return w ? { row: w } : null;
  },
  crumbs: (key, base) => key.slice(base.length).replace(/^\//, '').split('/'),
  parent: k => { const i = Math.max(k.lastIndexOf('/'), k.lastIndexOf('[')); return i > 0 ? k.slice(0, i) : ''; },
  summary: (k, loop) => (summaries || {})[k + ':' + loop] || '',
  within: (k, o) => o === k || o.startsWith(k + '/') || o.startsWith(k + '['),
  short: path => path.join('/'),
  esc: s => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;'),
  elapsed: () => '12s'
});

test('layoutFor picks the mode by the pane, the window and the toggle', () => {
  const cases = [
    { name: '899 px is under', pane: 899, win: 1440, on: true, mode: 'under' },
    { name: '900 px is the margin', pane: 900, win: 1440, on: true, mode: 'margin' },
    { name: 'a pane wide but the window narrow is under', pane: 1000, win: 899, on: true, mode: 'under' },
    { name: 'a narrowed pane of 900 holds the margin', pane: 900, win: 1440, on: true, mode: 'margin', nw: 246, cw: 600 },
    { name: 'a phone is under', pane: 390, win: 390, on: true, mode: 'under' },
    { name: 'off is off at any width', pane: 1440, win: 1440, on: false, mode: 'off' },
  ];
  for (const c of cases) {
    const got = model.layoutFor(c.pane, c.win, c.on);
    assert.equal(got.mode, c.mode, c.name);
    if (c.mode !== 'margin') assert.deepEqual([got.cw, got.nw, got.cl], [0, 0, 0], c.name);
    if (c.cw) assert.deepEqual([got.cw, got.nw], [c.cw, c.nw], c.name);
  }
});

test('layoutFor sizes the column and the note of the margin', () => {
  const cases = [
    { pane: 1000, cw: 646, nw: 300 },
    { pane: 1440, cw: 720, nw: 440, cl: 16 + Math.floor((1440 - 54 - 720 - 440) / 2) },
    { pane: 900, cw: 600, nw: 246, cl: 16 },
  ];
  for (const c of cases) {
    const got = model.layoutFor(c.pane, 1440, true);
    assert.equal(got.cw, c.cw, 'column at ' + c.pane);
    assert.equal(got.nw, c.nw, 'note at ' + c.pane);
    if (c.cl) assert.equal(got.cl, c.cl, 'left at ' + c.pane);
    assert.equal(got.chars, Math.max(20, Math.floor((c.nw - 64) / 7)));
  }
  assert.equal(model.layoutFor(390, 390, true).chars, 34);
});

test('the toggle is on unless a stored 0 says it is off', () => {
  const fake = value => ({ items: value === undefined ? {} : { 'looprail-notes': value }, getItem(k) { return k in this.items ? this.items[k] : null; }, setItem(k, v) { this.items[k] = v; } });
  assert.equal(model.readToggle(fake()), true);
  assert.equal(model.readToggle(fake('1')), true);
  assert.equal(model.readToggle(fake('0')), false);
  const s = fake();
  model.writeToggle(s, false);
  assert.equal(s.items['looprail-notes'], '0');
  assert.equal(model.readToggle(s), false);
  model.writeToggle(s, true);
  assert.equal(s.items['looprail-notes'], '1');
  const refusing = { getItem() { throw new Error('denied'); }, setItem() { throw new Error('denied'); } };
  assert.equal(model.readToggle(refusing), true);
  model.writeToggle(refusing, false);
});

test('a growing line keeps its end behind an ellipsis', () => {
  assert.equal(model.tail('short', 40), 'short');
  assert.equal(model.tail('abcdefghij', 5), '…ghij');
  assert.equal(model.tail('😀😀😀😀😀😀', 4), '…😀😀😀');
  const t = model.forData(layer([])).said(row('a', 'thought', 'x'.repeat(30) + '\nThe canary pins two zones in the east region of the fleet'), 20);
  assert.equal(t.tag, 'think');
  assert.equal(t.cls, 'is-think');
  assert.equal(Array.from(t.text).length, 1 + 20);
  assert.ok(t.text.startsWith('“…') && t.text.endsWith('of the fleet'), t.text);
});

test('a call and its result are one line, a failure has its class', () => {
  const m = model.forData(layer([]));
  const open = row('check[2]', 'call', 'echo disk', { source: 'shell' });
  assert.deepEqual([m.said(open, 40).tag, m.said(open, 40).end, m.said(open, 40).endCls], ['$', '⋯', '']);
  const ok = Object.assign({}, open, { end: { text: 'exit 0' }, ended: at(seq + 3) });
  const done = m.said(ok, 40);
  assert.equal(done.end, '✓ 3.0s');
  assert.equal(done.endCls, 'ok');
  const failed = Object.assign({}, open, { end: { text: 'exit 1\nmore' }, failed: true });
  const bad = m.said(failed, 40);
  assert.equal(bad.end, '✗ exit 1');
  assert.equal(bad.cls, 'is-failed');
  assert.equal(bad.what, 'failure');
  const out = m.said(row('check[2]', 'output', 'disk full\nno space left\n'), 40);
  assert.deepEqual([out.tag, out.text, out.cls, out.what], ['out', 'disk full', 'is-bad', 'failure']);
  const html = m.lineHTML({ w: failed, path: '' }, 0, 40);
  assert.match(html, /class="ln-l o0 is-failed"/);
  assert.match(html, /<span class="ln-end is-bad">✗ exit 1<\/span>/);
  assert.match(html, /data-row-key="check\[2\]"/);
  assert.equal(m.took(Object.assign({}, open, { began: at(0), ended: at(30) })), '12s');
});

test('a parent rolls up the newest row from inside it, with its short path', () => {
  const rows = [row('region/zone/probe', 'call', 'sh probe.sh'), row('region/zone/canary', 'call', 'sh canary.sh')];
  const m = model.forData(layer(rows));
  const got = m.content({ key: 'region', keys: ['region'], loop: 1, max: 3, state: 'running' });
  assert.equal(got.length, 1);
  assert.equal(got[0].w, rows[1]);
  assert.equal(got[0].path, 'zone/canary');
  const html = m.lineHTML(got[0], 0, 40);
  assert.match(html, /<span class="ln-path">zone\/canary<\/span>/);
  // A row of the node itself has no path.
  const own = model.forData(layer([row('plan', 'call', 'sh plan.sh')])).content({ key: 'plan', keys: ['plan'], loop: 1, max: 3, state: 'running' });
  assert.equal(own[0].path, '');
});

test('a settled node says its summary, a running one its rows', () => {
  const m = model.forData(layer([row('plan', 'call', 'sh plan.sh')], { 'plan:1': '✓ planned 3 steps' }));
  const base = { key: 'plan', keys: ['plan'], loop: 1, max: 3 };
  assert.deepEqual(m.content(Object.assign({ state: 'passed' }, base)), [{ sum: '✓ planned 3 steps' }]);
  assert.equal(m.content(Object.assign({ state: 'skipped' }, base))[0].sum, '✓ planned 3 steps');
  assert.equal(m.content(Object.assign({ state: 'running' }, base))[0].w.text, 'sh plan.sh');
  assert.equal(m.content(Object.assign({ state: 'passed' }, base, { loop: 2 })).length, 1, 'with no summary of that run it falls back to the rows');
  const html = m.lineHTML({ sum: '✓ planned <3>', key: 'plan', loop: 1 }, 0, 40);
  assert.match(html, /class="ln-l is-sum"/);
  assert.match(html, /✓ planned &lt;3>/);
});

test('the fold of 300 items rolls up only what it hides', () => {
  const rows = Array.from({ length: 300 }, (_, i) => row('check[' + i + ']', 'call', 'echo c' + i));
  const m = model.forData(layer(rows));
  const hidden = Array.from({ length: 6 }, (_, i) => 'check[' + (290 + i) + ']');
  const got = m.content({ key: null, keys: hidden, loop: 1, max: 1, fold: true, state: 'passed' });
  assert.equal(got.length, 1);
  assert.equal(got[0].w.text, 'echo c295');
  assert.equal(got[0].path, '[295]');
  assert.equal(m.newest(['check[0]'], 'check', 5).length, 1);
  assert.match(m.scopeHTML(hidden), /data-scope="check"/);
  assert.match(m.scopeHTML(['plan']), /data-scope="plan"/);
  assert.equal(m.scopeHTML(['a', 'b']), '');
});
