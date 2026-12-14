// Tests of live-chips.ts: the path a chip's tip shows, the run id and what
// a screen reader hears once it copied. relative and runID in web/simple/head.go
// draw the Simple page's header the same way: both follow head.cases.json,
// which TestTheHeaderShowsPathsAsTheExpertPageDoes holds Go to.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { relative, runId, said } = require('../load.js').load('common/escape', 'common/kit', 'common/live-chips').chips;
const cases = require('./head.cases.json');

test('a path is shown as the shared cases say', () => {
  for (const c of cases.relative) assert.equal(relative(c.path, c.root), c.rel, c.name);
});

test('a page told no folder shows a path short', () => {
  assert.equal(relative('/srv/looprails/ship.toml', undefined), '…/looprails/ship.toml');
});

test('the run id is as the shared cases say', () => {
  for (const c of cases.runId) assert.equal(runId(c.dir), c.id, c.name);
  assert.equal(runId(undefined), '');
});

test('a screen reader hears whether the path copied', () => {
  assert.equal(said('the run folder', '/r', true), 'Copied the absolute path of the run folder.');
  assert.equal(said('the run folder', '/r', false), 'Could not copy the path of the run folder: /r');
});
