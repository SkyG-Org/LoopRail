// Tests of live-header.ts: which sections of the header the address opens,
// the address a toggle writes, and the page switch's links.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { opened, withOpen, switchTo } = require('../load.js').load('common/live-header').header;

test('no open in the address folds every section', () => {
  assert.deepEqual(opened(''), []);
  assert.deepEqual(opened('?pin=a'), []);
  assert.deepEqual(opened('?open='), []);
});

test('open names the sections open, once each, and nothing else', () => {
  assert.deepEqual(opened('?open=slots,inputs,now'), ['slots', 'inputs', 'now']);
  assert.deepEqual(opened('?open=now'), ['now']);
  assert.deepEqual(opened('?open=now,bogus,now,slots'), ['now', 'slots']);
  assert.deepEqual(opened('?pin=a&open=inputs%2Cslots'), ['inputs', 'slots']);
});

test('a toggle keeps the rest of the address and writes its commas plainly', () => {
  assert.equal(withOpen('', ['slots', 'now']), '?open=slots,now');
  assert.equal(withOpen('?pin=a%2Fb&open=now', ['now', 'inputs']), '?pin=a%2Fb&open=now,inputs');
  assert.equal(withOpen('?open=now', []), '');
  assert.equal(withOpen('?pin=x&open=now', []), '?pin=x');
});

test('the page switch carries the open sections to the other page', () => {
  assert.equal(switchTo('expert', ['slots', 'inputs', 'now']), 'expert?open=slots,inputs,now');
  assert.equal(switchTo('simple?open=now', ['inputs']), 'simple?open=inputs');
  assert.equal(switchTo('simple?open=now', []), 'simple');
});
