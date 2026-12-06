// Tests of live-loopback.ts: how the Line view names an item and words a
// loop back.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { named, short, cap, times, more, path, WIDE } = require('../../load.js').load('expert/model/live-loopback').loopback;

test('an item is named by its title, short, even when the run cut its value short', () => {
  const cut = '{"base":"origin/main","merge_main":"Follow-ups for #863: JSON Schema for the --std protocol, generated from the Go types","remote":"origin/main","task":"# Follow-ups for #863: JSON Schema\\n\\n## Summary\\n\\nThe revi…';
  const task = '{"decisions":"","feedback":"","task":"# Follow-ups for #863 ...';
  const cases = [
    { name: 'a value cut short', raw: cut, want: { text: '#863 follow-ups', full: 'Follow-ups for #863: JSON Schema for the --std protocol, generated from the Go types', title: true } },
    { name: 'a task cut short', raw: task, want: { text: '#863 follow-ups', full: 'Follow-ups for #863', title: true } },
    { name: 'a whole value with a title', raw: '{"title":"Fix #871: tests time out","zone":"b"}', want: { text: '#871 fix', full: 'Fix #871: tests time out', title: true } },
    { name: 'a title with no issue', raw: '{"name":"a"}', want: { text: 'a', full: 'a', title: true } },
    { name: 'short words', raw: '{"region":"eu","zone":"b"}', want: { text: 'eu/b', full: 'eu/b', title: false } },
    { name: 'short words cut short', raw: '{"region":"eu","zone":"b', want: { text: 'eu/b', full: 'eu/b', title: false } },
    { name: 'a string', raw: '"dns"', want: { text: 'dns', full: 'dns', title: false } },
    { name: 'no value', raw: null, want: { text: 'item 3', full: 'item 3', title: false } },
  ];
  for (const c of cases) assert.deepEqual(named(c.raw, 3), c.want, c.name);
});

test('a long name is cut, and the full one kept for the hover', () => {
  const long = '"' + 'x'.repeat(100) + '"';
  const got = named(long, 0);
  assert.equal(got.text.length, WIDE);
  assert.ok(got.text.endsWith('…'), got.text);
  assert.equal(got.full, 'x'.repeat(100));
  assert.ok(!named('{"a":"' + 'y'.repeat(300), 0).text.includes('{'), 'a cut value with no short words shows its JSON');
});

test('a list or an object with no words never shows its JSON', () => {
  const cases = [
    { name: 'a list of words', raw: '["eu","b"]', want: { text: 'eu/b', full: 'eu/b', title: false } },
    { name: 'a list of lists', raw: '[[1,2],[3]]', want: { text: 'item 2', full: '[[1,2],[3]]', title: false, bare: true } },
    { name: 'an object of objects', raw: '{"a":{"b":1}}', want: { text: 'item 2', full: '{"a":{"b":1}}', title: false, bare: true } },
    { name: 'a cut list', raw: '{"list":[1,2,', want: { text: 'item 2', full: '{"list":[1,2,', title: false, bare: true } },
    { name: 'a cut array', raw: '[{"a":1},{"b"', want: { text: 'item 2', full: '[{"a":1},{"b"', title: false, bare: true } },
  ];
  for (const c of cases) assert.deepEqual(named(c.raw, 2), c.want, c.name);
});

test('a plain name that starts with a bracket stays a name', () => {
  for (const raw of ['[auth] fix login', '[WIP] x', '{{tmpl}}', '[[notes]] for the week', '[2024] report', '[true story]', '{"a"} b']) {
    assert.deepEqual(named(raw, 3), { text: raw, full: raw, title: false }, raw);
  }
  for (const raw of ['[1,2', '["eu","b', '[', '[-', '[tr', '[null,', '[[1,2],[3', '{', '{"ab', '{"a"…', '["x",…']) {
    assert.equal(named(raw, 3).bare, true, raw);
  }
});

test('a title is shortened to its issue and its head', () => {
  assert.equal(short('Docs for #859: the operator limits table'), '#859 docs');
  assert.equal(short('#863 Follow-ups'), '#863 follow-ups');
  assert.equal(short('Plain words'), 'Plain words');
});

test('the cap reads max N, no cap or cap not reported, never max undefined', () => {
  assert.deepEqual([cap(3, 1).text, cap(3, 1).known, cap(3, 1).left], ['max 3', true, 2]);
  assert.equal(cap(2, 5).left, 0);
  assert.deepEqual([cap(null, 1).text, cap(null, 1).known], ['no cap', false]);
  const unknown = cap(undefined, 1);
  assert.deepEqual([unknown.text, unknown.known, unknown.left], ['cap not reported', false, null]);
  assert.ok(unknown.hint, 'an unreported cap says why');
  for (const m of [undefined, null, 0, 4]) assert.ok(!cap(m, 1).text.includes('undefined'), String(m));
});

test('a count says when earlier runs are no longer kept', () => {
  assert.equal(times(1, false), '×1');
  assert.equal(times(3, true), '×3+');
  assert.equal(more(3), 'At least 3: the earlier runs are no longer kept.');
});

test('a path leaves out a label equal to the one before', () => {
  const got = path([{ step: 'single-ticket', text: 'main/878', full: 'main/878' }, { step: 'code', text: '#863 follow-ups', full: 'a' }, { step: 'implement', text: '#863 follow-ups', full: 'b' }, { step: 'x', text: '', full: '' }]);
  assert.deepEqual(got.map(p => p.text), ['main/878', '#863 follow-ups', '', '']);
  assert.equal(got[2].full, 'b');
});

test('an id names an item before its title', () => {
  assert.deepEqual(named('{"id":"412","title":"Retry the billing webhook on a timeout"}', 0), { text: '412', full: '412 · Retry the billing webhook on a timeout', title: true });
  assert.deepEqual(named('{"id":"412","title":"Retry the bill', 0), { text: '412', full: '412 · Retry the bill', title: true });
});
