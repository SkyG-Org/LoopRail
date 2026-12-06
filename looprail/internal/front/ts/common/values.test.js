// Tests of values.ts: the secret rule and a value in words. Go's
// TestDetailsFollowTheSharedRules in web2 holds web2/details.go to the
// same cases.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { secret, mask, text, clip, words, summary, changes } = require('../load.js').load('common/escape', 'common/kit', 'common/values').values;

test('a secret goes by its name alone, in any case', () => {
  for (const name of ['token', 'GITHUB_TOKEN', 'apiKey', 'db_password', 'client-secret', 'Keyring']) assert.equal(secret(name), true, name);
  for (const name of ['slug', 'issue', 'tok', 'pass', 'ticket']) assert.equal(secret(name), false, name);
  assert.equal(mask, '••••');
});

test('text is a string as it is, anything else as JSON', () => {
  assert.equal(text('a <b>'), 'a <b>');
  assert.equal(text(3), '3');
  assert.equal(text(true), 'true');
  assert.equal(text({ a: [1, '<'] }), '{"a":[1,"<"]}');
  assert.equal(text(null), 'null');
});

test('clip cuts at a word when it can, with an ellipsis', () => {
  assert.equal(clip('short', 24), 'short');
  assert.equal(clip('the quick brown fox jumps over the lazy dog', 24), 'the quick brown fox…');
  assert.equal(clip('abcdefghijklmnopqrstuvwxyz0123', 24), 'abcdefghijklmnopqrstuvw…');
});

test('words says a list by its size and nothing as empty', () => {
  assert.equal(words([]), 'empty list');
  assert.equal(words([1]), '1 item');
  assert.equal(words([1, 2]), '2 items');
  assert.equal(words(''), 'empty');
  assert.equal(words(null), 'empty');
  assert.equal(words('', { type: 'array' }), 'empty list');
  assert.equal(words(7), '7');
});

test('summary is a list by its count and its first items, cut to a line', () => {
  assert.equal(summary(['a', 'b', 'c'], 40), '3 items: a, b, c');
  assert.equal(summary(['alpha', 'beta', 'gamma', 'delta', 'epsilon', 'zeta'], 30), '6 items: alpha, beta, gamma, …');
  assert.equal(summary([{ n: 1 }], 40), '1 item: {"n":1}');
  assert.equal(summary([], 40), 'empty list');
  assert.equal(summary('the quick brown fox jumps over the lazy dog', 24), 'the quick brown fox…');
});

test('changes counts them and names the last writer as the State view does', () => {
  assert.equal(changes(1), '1 change');
  assert.equal(changes(3, { step: 'build', op: 'set' }), '3 changes · last set by build');
  assert.equal(changes(2, { step: 'checks[1]/lint', op: 'append' }), '2 changes · last appended by checks[1]/lint');
});
