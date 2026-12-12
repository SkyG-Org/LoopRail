// Tests of live-trail-names.ts, run by TestPageModulesInNode with
// node --test: how the trail's jump index says the item of an entry.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { named, entry, tail, cut, said, WIDE } = require('../../load.js').load('expert/model/live-loopback', 'expert/trail/live-trail-names').trailNames;

test('a JSON label says its step, else its branch, and keeps the raw value', () => {
  const branch = '{"against":"","base":"origin/main","branch":"bug/410/kill"}';
  const cases = [
    { name: 'a plain label', label: '338/.worktrees', want: { text: '338/.worktrees', raw: '' } },
    { name: 'a step', label: '{"branch":"b","step":"verify"}', want: { text: 'verify', raw: '{"branch":"b","step":"verify"}' } },
    { name: 'a branch, past an empty field', label: branch, want: { text: 'bug/410/kill', raw: branch } },
    { name: 'neither, its first words', label: '{"n":"",  "zone":"b"}', want: { text: 'b', raw: '{"n":"",  "zone":"b"}' } },
    { name: 'a value cut short', label: '{"against":"","base":"origin/main","branch":"bug/410/kill-a-st', want: { text: 'bug/410/kill-a-st', raw: '{"against":"","base":"origin/main","branch":"bug/410/kill-a-st' } },
    { name: 'a value with no words', label: '{"a":{}}', want: { text: '{…}', raw: '{"a":{}}' } },
    { name: 'a list cut short with no words', label: '[{"a":1},{"b"', want: { text: '{…}', raw: '[{"a":1},{"b"' } },
  ];
  for (const c of cases) assert.deepEqual(named(c.label), c.want, c.name);
});

test('a plain label in brackets says itself', () => {
  for (const label of ['[wip] auth', '{{tmpl}}', '[[notes]]', '[1/3] deploy', '[x]', ' {draft} login']) {
    assert.deepEqual(named(label), { text: label, raw: '' }, label);
  }
});

test('an entry is named by its lead, its item and its run, else by its run alone', () => {
  const cases = [
    { name: 'an item and a run', args: ['', 'tls', 'r1', 1], want: 'tls r1' },
    { name: 'a lead and an item', args: ['probe', 'eu/b', '', 1], want: 'probe · eu/b' },
    { name: 'a lead, an item and a run', args: ['check', 'tls', 'r2', 2], want: 'check · tls r2' },
    { name: 'a run alone', args: ['', '', 'r1', 1], want: 'run 1' },
    { name: 'nothing', args: ['', '', '', 3], want: 'run 3' },
  ];
  for (const c of cases) assert.equal(entry(...c.args), c.want, c.name);
});

test('a path every label ends in is left out', () => {
  const cases = [
    { name: 'a shared path', labels: ['338/.worktrees', '350/.worktrees'], want: '/.worktrees' },
    { name: 'one label', labels: ['338/.worktrees'], want: '' },
    { name: 'a shared end that is no path', labels: ['a-test', 'b-test'], want: '' },
    { name: 'a label that is only the path', labels: ['/.worktrees', '350/.worktrees'], want: '' },
    { name: 'nothing shared', labels: ['tls', 'eu/b'], want: '' },
  ];
  for (const c of cases) assert.equal(tail(c.labels), c.want, c.name);
});

test('a long name is cut in its middle', () => {
  assert.equal(cut('short'), 'short');
  const long = 'bug/410/kill-a-step-s-process-group-at-once-when-the-timeout-fires';
  const got = cut(long);
  assert.equal(got.length, WIDE);
  assert.ok(got.startsWith('bug/410/') && got.endsWith('timeout-fires') && got.includes('…'), got);
});

test('an item episode is said by its title, unless the run cut an object or a list short', () => {
  const cases = [
    { name: 'no value', raw: undefined, want: 'title' },
    { name: 'a value that is not text', raw: 412, want: 'title' },
    { name: 'a valid JSON value', raw: '{"branch":"b"}', want: 'title' },
    { name: 'an object cut short', raw: '{"branch":"bug/410/ki', want: '{"branch":"bug/410/ki' },
    { name: 'a list cut short', raw: '[{"a":1},{"b"', want: '[{"a":1},{"b"' },
    { name: 'a string cut short', raw: '"bug/410/ki', want: 'title' },
    { name: 'a plain name in brackets', raw: '[wip] auth', want: 'title' },
  ];
  for (const c of cases) assert.equal(said(c.raw, 'title'), c.want, c.name);
});
