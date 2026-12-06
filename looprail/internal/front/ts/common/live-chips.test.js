// Tests of live-chips.ts: the path a chip's tip shows and what a screen reader
// hears once it copied. relative in web2/head.go draws the Simple page's
// tips the same way, which TestTheHeaderShowsPathsAsTheExpertPageDoes holds.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { relative, said } = require('../load.js').load('common/escape', 'common/kit', 'common/live-chips').chips;

test('a path in the folder the run started in is relative to it', () => {
  assert.equal(relative('/home/a/proj/.looprail/runs/x-0123456789ab', '/home/a/proj'), '.looprail/runs/x-0123456789ab');
  assert.equal(relative('/home/a/proj/ship.toml', '/home/a/proj/'), 'ship.toml');
  assert.equal(relative('/home/a/proj', '/home/a/proj'), '.');
});

test('a path outside it, or with no folder, is short', () => {
  assert.equal(relative('/home/a/project2/ship.toml', '/home/a/proj'), '…/project2/ship.toml');
  assert.equal(relative('/srv/looprails/ship.toml', ''), '…/looprails/ship.toml');
  assert.equal(relative('a/b', undefined), 'a/b');
});

test('a screen reader hears whether the path copied', () => {
  assert.equal(said('the run folder', '/r', true), 'Copied the absolute path of the run folder.');
  assert.equal(said('the run folder', '/r', false), 'Could not copy the path of the run folder: /r');
});
