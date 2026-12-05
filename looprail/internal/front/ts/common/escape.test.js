// Tests of escape.ts: the escape of text the pages write into their HTML.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { esc } = require('../load.js').load('common/escape').escape;

test('esc writes & < > and " as their entities, and leaves the rest', () => {
  assert.equal(esc(`<a href="x">Tom & Jerry's</a>`), '&lt;a href=&quot;x&quot;&gt;Tom &amp; Jerry\'s&lt;/a&gt;');
  assert.equal(esc('&amp;'), '&amp;amp;');
  assert.equal(esc('plain'), 'plain');
});

test('esc gives null and undefined as nothing, and any other value as its text', () => {
  assert.equal(esc(null), '');
  assert.equal(esc(undefined), '');
  assert.equal(esc(0), '0');
  assert.equal(esc(false), 'false');
  assert.equal(esc(['a<b', 1]), 'a&lt;b,1');
});
