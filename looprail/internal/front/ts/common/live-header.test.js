// Tests of live-header.ts: which sections of the header the address opens,
// the address a toggle writes, the hrefs of the selector of the views,
// and which of its entries is current.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { opened, withOpen, switchTo, current } = require('../load.js').load('common/live-header').header;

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

test('the selector carries the open sections to the other page', () => {
  assert.equal(switchTo('expert', ['slots', 'inputs', 'now']), 'expert?open=slots,inputs,now');
  assert.equal(switchTo('simple?open=now', ['inputs']), 'simple?open=inputs');
  assert.equal(switchTo('simple?open=now', []), 'simple');
});

test('an entry keeps its #… with the open sections, and an entry of this page stays as it is', () => {
  assert.equal(switchTo('expert#overview~setup', ['now']), 'expert?open=now#overview~setup');
  assert.equal(switchTo('expert?open=now#overview~setup', []), 'expert#overview~setup');
  assert.equal(switchTo('expert?open=now#overview~state', ['slots', 'inputs']), 'expert?open=slots,inputs#overview~state');
  assert.equal(switchTo('#overview~line', ['now']), '#overview~line');
  assert.equal(switchTo('simple?view=gen', ['now']), 'simple?view=gen&open=now');
  assert.equal(switchTo('simple?view=gen&open=now', []), 'simple?view=gen');
});

test('one entry is current: Simple on the Simple page, the view on the Expert page, none on the Operator view', () => {
  assert.equal(current('simple', ''), 'simple');
  assert.equal(current('gen', ''), 'gen');
  assert.equal(current('gen', 'operator'), '');
  assert.equal(current('simple', 'operator'), '');
  assert.equal(current('expert', 'line'), 'expert');
  assert.equal(current('expert', 'detail'), 'expert');
  assert.equal(current('expert', 'setup'), 'setup');
  assert.equal(current('expert', 'state'), 'state');
  assert.equal(current('expert', 'operator'), '');
  assert.equal(current('expert', ''), '');
});
