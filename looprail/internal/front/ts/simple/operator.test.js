// Tests of operator.ts: how many of the operator's updates are new.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { unread, seenKey } = require('../load.js').load('simple/operator').operator;

test('a browser that never opened the sheet counts the backlog as one new update', () => {
  assert.equal(unread(2, null, 2), 1);
  assert.equal(unread(0, null, 0), 0);
  assert.equal(unread(1, null, 0), 1);
});

test('updates that came after the page loaded count each', () => {
  assert.equal(unread(5, null, 2), 4);
});

test('a browser that opened the sheet counts what came since', () => {
  assert.equal(unread(4, 4, 1), 0);
  assert.equal(unread(6, 4, 1), 2);
});

test('a stored count above the updates, from a page that saw more, counts none', () => {
  assert.equal(unread(3, 7, 3), 0);
});

test('each run keeps its own count', () => {
  assert.notEqual(seenKey('a'), seenKey('b'));
});
