// Tests of live-opctl.ts: how many of the operator's updates are new.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { marks, unread, firstSeen, seenKey, label, closeTo } = require('../load.js').load('common/live-opctl').opctl;

test('the control lists the marks of the updates', () => {
  assert.deepEqual(marks('1 2 3'), ['1', '2', '3']);
  assert.deepEqual(marks(''), []);
});

test('a browser that never showed the operator\'s view counts the backlog as one new update', () => {
  assert.equal(unread(['1', '2'], firstSeen(['1', '2'])), 1);
  assert.equal(unread([], firstSeen([])), 0);
  assert.equal(unread(['1'], firstSeen([])), 1);
});

test('updates that came after the page loaded count each', () => {
  assert.equal(unread(['1', '2', '3', '4', '5'], firstSeen(['1', '2'])), 4);
});

test('a browser that showed the operator\'s view counts what came since', () => {
  assert.equal(unread(['1', '2', '3'], '3'), 0);
  assert.equal(unread(['1', '2', '3', '4', '5'], '3'), 2);
});

test('a new server that keeps the same updates counts what came since the browser saw', () => {
  // The browser saw 2 on another server; this one keeps 1, 2 and 3.
  assert.equal(unread(['1', '2', '3'], '2'), 1);
});

test('two updates that say the same count as two', () => {
  // The server marks them by their place, not by what they say: after the
  // browser saw 2, a 3 and a 4 that repeat it are two new updates.
  assert.equal(unread(['1', '2', '3', '4'], '2'), 2);
});

test('an update the server keeps no more counts only the updates after it', () => {
  assert.equal(unread(['3', '4', '5'], '1'), 3);
  assert.equal(unread(['103', '104', '105'], '104'), 1);
});

test('a mark that is no number counts every kept update as new', () => {
  assert.equal(unread(['1', '2'], 'k3x9'), 2);
});

test('each run keeps its own mark', () => {
  assert.notEqual(seenKey('a'), seenKey('b'));
});

test('the control reads Close Operator while the Operator view shows, and Ask Operator else', () => {
  assert.equal(label(true), 'Close Operator');
  assert.equal(label(false), 'Ask Operator');
});

test('Close Operator returns to the mode the view was opened from', () => {
  assert.equal(closeTo('simple', 'expert', 'simple'), 'simple');
  assert.equal(closeTo('expert', 'simple', 'expert'), 'expert');
});

test('with no mode it was opened from, Close Operator returns to the mode last used', () => {
  assert.equal(closeTo(null, 'expert', 'simple'), 'expert');
  assert.equal(closeTo(null, 'simple', 'expert'), 'simple');
});

test('with neither, Close Operator returns to the page\'s own mode', () => {
  assert.equal(closeTo(null, null, 'simple'), 'simple');
  assert.equal(closeTo(null, 'operator', 'expert'), 'expert');
});
