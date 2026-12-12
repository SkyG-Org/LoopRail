// Tests of format.ts: the times of day, the durations and the estimates the pages show.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { pad, timeOfDay, dayTime, stopwatch, duration, elapsed, etaWords, etaSource, etaLive } = require('../load.js').load('common/format').format;

test('pad gives two digits at least', () => {
  assert.deepEqual([0, 7, 10, 59, 123].map(pad), ['00', '07', '10', '59', '123']);
});

test('a time of day is the local wall clock, with or without its seconds', () => {
  const at = new Date(2026, 0, 2, 9, 4, 7);
  assert.equal(timeOfDay(at), '09:04:07');
  assert.equal(timeOfDay(at.toISOString()), '09:04:07');
  assert.equal(timeOfDay(at.getTime(), false), '09:04');
  assert.equal(timeOfDay('not a time'), '');
  assert.equal(timeOfDay('not a time', false), '');
});

test('a day and time is the local calendar day and wall clock', () => {
  const at = new Date(2026, 11, 6, 21, 4, 7);
  assert.equal(dayTime(at), '6 Dec 21:04:07');
  assert.equal(dayTime(at.toISOString()), '6 Dec 21:04:07');
  assert.equal(dayTime('not a time'), '');
});

test('a stopwatch counts whole seconds, and hours from the first one', () => {
  const cases = [[-5, '0:00'], [0, '0:00'], [9.9, '0:09'], [65, '1:05'], [3599, '59:59'], [3600, '1:00:00'], [3725, '1:02:05'], [36000, '10:00:00']];
  for (const [s, want] of cases) assert.equal(stopwatch(s), want, String(s));
});

test('a duration in words rounds to the second, then drops the seconds past an hour', () => {
  const cases = [[-3, '0s'], [0.4, '0s'], [0.5, '1s'], [59, '59s'], [60, '1m 0s'], [185, '3m 5s'], [3599, '59m 59s'], [3600, '1h 0m'], [3720, '1h 2m'], [90000, '25h 0m']];
  for (const [s, want] of cases) assert.equal(duration(s), want, String(s));
});

test('elapsed is the duration between two times, or since one, and nothing without a start', () => {
  assert.equal(elapsed('2026-01-02T10:00:00Z', '2026-01-02T10:03:05Z'), '3m 5s');
  assert.equal(elapsed('2026-01-02T10:00:00Z', '2026-01-02T09:00:00Z'), '0s');
  assert.equal(elapsed(new Date(Date.now() - 42000).toISOString()), '42s');
  assert.equal(elapsed(''), '');
  assert.equal(elapsed(null), '');
  assert.equal(elapsed(undefined, '2026-01-02T10:00:00Z'), '');
});

test('an estimate says the time left as of now, as model.ETAWords does', () => {
  const now = Date.parse('2026-12-06T10:00:00Z');
  const eta = (from, to) => ({ from: new Date(now + from * 60e3).toISOString(), to: new Date(now + to * 60e3).toISOString() });
  const cases = [
    [undefined, 'unknown'],
    [eta(12, 20), 'about 12 to 20 min more'],
    [eta(15, 15), 'about 15 min more'],
    [eta(-1, 20), 'up to 20 min more'],
    [eta(-60, -1), 'unknown'],
    [eta(-60, 0), 'unknown'],
    [eta(90, 200), 'about 90 min to 3.5 h more'],
    [eta(120, 180), 'about 2 to 3 h more'],
  ];
  for (const [e, want] of cases) assert.equal(etaWords(e, false, now), want, JSON.stringify(e));
  assert.equal(etaWords({ from: 'never', to: 'never' }, false, now), 'unknown');
  // A run that ended has no estimate, though its latest time lies ahead.
  assert.equal(etaWords(eta(12, 20), true, now), 'finished');
  assert.equal(etaWords(undefined, true, now), 'finished');
});

test("an estimate's source is said as model.ETASource does", () => {
  const cases = [[undefined, ''], [{}, ''], [{ source: 'operator' }, "operator's own"], [{ source: 'computed' }, 'computed'], [{ source: 'other' }, '']];
  for (const [e, want] of cases) assert.equal(etaSource(e), want, JSON.stringify(e));
});

test('an estimate whose latest time passed, or of a run that ended, ran out, as model.LiveETA says', () => {
  const now = Date.parse('2026-12-06T10:00:00Z');
  const eta = (from, to) => ({ from: new Date(now + from * 60e3).toISOString(), to: new Date(now + to * 60e3).toISOString() });
  const cases = [
    [undefined, false],
    [eta(12, 20), true],
    [eta(-5, 1), true],
    [eta(-5, 0), false],
    [eta(-60, -1), false],
    [{ from: 'never', to: 'never' }, false],
  ];
  for (const [e, want] of cases) assert.equal(etaLive(e, false, now), want, JSON.stringify(e));
  assert.equal(etaLive(eta(12, 20), true, now), false, 'a run that ended');
});
