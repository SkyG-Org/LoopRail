// Tests of live-opctl.ts: how many of the operator's updates are new.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { marks, unread, firstSeen, seenKey } = require('../load.js').load('common/live-opctl').opctl;

test('the control lists the marks of the updates', () => {
  assert.deepEqual(marks('a1 b2 c3'), ['a1', 'b2', 'c3']);
  assert.deepEqual(marks(''), []);
});

test('a browser that never showed the operator\'s view counts the backlog as one new update', () => {
  assert.equal(unread(['a', 'b'], firstSeen(['a', 'b'])), 1);
  assert.equal(unread([], firstSeen([])), 0);
  assert.equal(unread(['a'], firstSeen([])), 1);
});

test('updates that came after the page loaded count each', () => {
  assert.equal(unread(['a', 'b', 'c', 'd', 'e'], firstSeen(['a', 'b'])), 4);
});

test('a browser that showed the operator\'s view counts what came since', () => {
  assert.equal(unread(['a', 'b', 'c'], 'c'), 0);
  assert.equal(unread(['a', 'b', 'c', 'd', 'e'], 'c'), 2);
});

test('a new server that keeps the same updates counts what came since the browser saw', () => {
  // The browser saw b on another server; this one keeps a, b and c.
  assert.equal(unread(['a', 'b', 'c'], 'b'), 1);
});

test('an update the server keeps no more counts every kept one as new', () => {
  assert.equal(unread(['c', 'd', 'e'], 'a'), 3);
});

test('each run keeps its own mark', () => {
  assert.notEqual(seenKey('a'), seenKey('b'));
});
