// Tests of live-jsonedit.ts that need no page: where the first error of a
// text as JSON is, the tokens it is coloured by, and Format.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const J = require('../../load.js').load('expert/requests/live-jsonedit').jsonedit;

test('valid JSON and blank text have no error', () => {
  for (const t of ['', '  \n', '[]', '{}', '[1, -2.5e3, "a\\n\\u00e9", true, false, null]', '{"a": {"b": [{}]}}', ' "x" ']) {
    assert.equal(J.check(t), null, t);
  }
});

test('an error names its line and column', () => {
  const cases = [
    ['[1, 2', 1, 6, 'Expected , or ] after an item, not the end of the text'],
    ['[1,\n 2,\n]', 2, 3, 'A comma cannot end a list'],
    ['{\n  "a" 1\n}', 2, 7, 'Expected : after the property name, not "1"'],
    ["{'a': 1}", 1, 2, 'Expected a property name in double quotes, not "\'"'],
    ['["a\n"]', 1, 4, 'The string has no closing quote on its line'],
    ['[tru]', 1, 2, 'Expected a value, not "t"'],
    ['[1] [2]', 1, 5, 'Expected the end after the value, not "["'],
    ['["\\q"]', 1, 3, 'Unknown escape \\q'],
    ['[01]', 1, 3, 'Expected , or ] after an item, not "1"'],
  ];
  for (const [text, line, col, msg] of cases) {
    const p = J.check(text);
    assert.ok(p, text);
    assert.deepEqual([p.line, p.col, p.msg], [line, col, msg], text);
  }
});

test('the tokens colour keys apart from strings', () => {
  const kinds = J.tokens('{"a": "b", "n": -1.5, "t": true, "z": null, x}')
    .filter((t) => t.k !== 'ws')
    .map((t) => t.k + ':' + t.s);
  assert.deepEqual(kinds, ['p:{', 'key:"a"', 'p::', 'str:"b"', 'p:,', 'key:"n"', 'p::', 'num:-1.5', 'p:,', 'key:"t"', 'p::', 'lit:true', 'p:,', 'key:"z"', 'p::', 'lit:null', 'p:,', 'bad:x', 'p:}']);
  assert.equal(
    J.tokens('"a\\"b, c" ')
      .map((t) => t.s)
      .join(''),
    '"a\\"b, c" ',
    'the tokens hold the text whole',
  );
});

test('Format indents and keeps each number and string as typed', () => {
  assert.equal(J.format('{"a":[1,2.50,{}],"b":{"c":"x, y: z"},"d":[]}'), '{\n  "a": [\n    1,\n    2.50,\n    {}\n  ],\n  "b": {\n    "c": "x, y: z"\n  },\n  "d": []\n}');
  assert.equal(J.format('[12345678901234567890]'), '[\n  12345678901234567890\n]');
  assert.equal(J.format('[1,'), null);
  assert.equal(J.format(''), null);
});
