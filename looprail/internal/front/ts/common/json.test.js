// Tests of json.ts: the markup of each case of json.cases.json, which Go's
// TestJSONFollowsTheSharedCases in render holds render/json.go to too, and
// the helpers a line uses.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const J = require('../load.js').load('common/escape', 'common/kit', 'common/values', 'common/json').json;
const cases = require('./json.cases.json');

test('each shared case draws its markup', () => {
  for (const c of cases) assert.equal(J.html(c.value, c.opts), c.html, c.name);
});

test('nothing draws nothing', () => {
  assert.equal(J.html(undefined), '');
});

test('a value fits inline up to WIDE characters of compact JSON', () => {
  const fits = (n) => J.html({ k: 'x'.repeat(n - 8) }).startsWith('<span class="jt jt-line"');
  assert.equal(fits(J.WIDE), true);
  assert.equal(fits(J.WIDE + 1), false);
});

test('folds start open to OPEN levels, and open says how many', () => {
  const deep = { a: { b: { c: { d: 'y'.repeat(90) } } } };
  const open = (o) => (J.html(deep, o).match(/<details class="jt-n"[^>]*\bopen>/g) || []).length;
  assert.equal(open(), J.OPEN);
  assert.equal(open({ open: 0 }), 0);
  assert.equal(open({ open: 9 }), 4);
});

test('compact writes JSON on one line with its keys sorted', () => {
  assert.equal(J.compact({ b: [1, undefined], a: 'x', c: undefined }), '{"a":"x","b":[1,null]}');
  assert.equal(J.compact(undefined), 'null');
});

test('parse reads JSON, and gives back what is not JSON', () => {
  assert.deepEqual(J.parse('{"a":[1]}'), { a: [1] });
  assert.equal(J.parse('not json'), 'not json');
});

test('hide masks the value of each secret key, at any depth', () => {
  assert.deepEqual(J.hide({ user: 'me', db: { password: 'p', rows: [{ api_key: { x: 1 } }] } }), { user: 'me', db: { password: '••••', rows: [{ api_key: '••••' }] } });
  assert.equal(J.hide({ a: 1 }, 'GITHUB_TOKEN'), '••••');
  assert.deepEqual(J.hide([1, 'x'], 'files'), [1, 'x']);
});

test('a secret never shows in the clear outside its Reveal', () => {
  const h = J.html({ db: { password: 'hunter2' }, filler: 'z'.repeat(90) });
  const shown = h.replace(/ data-v="[^"]*"/, '').replace(/<\/summary>.*?<\/details>/s, '</summary></details>');
  assert.equal(shown.includes('hunter2'), false);
});

test('Copy copies each secret masked until a reader reveals it', () => {
  assert.deepEqual(J.copied('t', { user: 'me', db: { password: 'p', rows: [{ api_key: { x: 1 } }] } }), { user: 'me', db: { password: '••••', rows: [{ api_key: '••••' }] } });
  assert.deepEqual(J.copied('t', [1, { a: 'b' }]), [1, { a: 'b' }]);
});

test('copiedAs masks a secret-named value whole, and its nested secrets', () => {
  assert.equal(J.copiedAs('t', 'hunter2', 'api_token'), '••••');
  assert.equal(J.copiedAs('t', { a: 1 }, 'GITHUB_TOKEN'), '••••');
  assert.deepEqual(J.copiedAs('t', { db: { password: 'p' } }, 'config'), { db: { password: '••••' } });
  assert.deepEqual(J.copiedAs('t', { db: { password: 'p' } }), { db: { password: '••••' } });
});
