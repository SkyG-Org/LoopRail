// Tests of assets/js/line-fit.js, run by TestPageModulesInNode with
// node --test: when the Line draws its rows anew for a new width.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { redraws } = require('../assets/js/line-fit.js');

test('the rows are drawn anew only for a change of more than 40 px', () => {
  const cases = [
    { name: 'no width yet', width: 0, fitted: 600, want: false },
    { name: 'the same width', width: 600, fitted: 600, want: false },
    { name: 'exactly 40 px wider', width: 640, fitted: 600, want: false },
    { name: 'exactly 40 px narrower', width: 560, fitted: 600, want: false },
    { name: '41 px wider', width: 641, fitted: 600, want: true },
    { name: '41 px narrower', width: 559, fitted: 600, want: true },
    { name: 'a phone to a desktop', width: 700, fitted: 350, want: true },
  ];
  for (const c of cases) assert.equal(redraws(c.width, c.fitted, c.fitted), c.want, c.name);
});

test('a toggle redraws on its own change, whatever the fits before it', () => {
  // A Line rendered at 630 and fitted to 630 sees the next toggle from 630.
  assert.equal(redraws(671, 630, 630), true);
  assert.equal(redraws(670, 630, 630), false);
});

test('a slow drag redraws once it has drifted over 40 px from the last render', () => {
  let fitted = 600, rendered = 600;
  const fit = w => {
    const again = redraws(w, fitted, rendered);
    fitted = w;
    if (again) rendered = w;
    return again;
  };
  assert.deepEqual([615, 630, 641, 650, 660, 690].map(fit), [false, false, true, false, false, true]);
});
