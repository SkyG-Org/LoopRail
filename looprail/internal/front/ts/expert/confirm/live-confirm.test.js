// Tests of live-confirm.ts that need no page: what is wrong with a limit's
// text. The cases are front/confirm/testdata/limits.json, which the
// confirmation's Draft.Check runs too, so the page and the terminal say the
// same of the same text.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const C = require('../../load.js').load('common/escape', 'common/kit', 'expert/requests/live-answer', 'expert/confirm/live-confirm').confirm;

const cases = require(path.join(__dirname, '../../../confirm/testdata/limits.json'));

test("a limit's text is checked by the confirmation's cases", () => {
  assert.ok(cases.length > 0);
  for (const c of cases) {
    assert.equal(C.limitProblem(c.text, c.capped), c.error, JSON.stringify(c));
  }
});
