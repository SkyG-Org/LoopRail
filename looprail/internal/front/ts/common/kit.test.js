// Tests of kit.ts: the shapes mini draws, short, count and the schema
// helpers the forms and the state view draw from.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const looprail = require('../load.js').load('common/escape', 'common/kit');
const { mini, short, count, schema } = looprail.kit;

test('kit escapes with the one esc', () => {
  assert.equal(looprail.kit.esc, looprail.escape.esc);
});

test('mini draws each kind in a square of its own class, 28 px by default', () => {
  const svg = (kind, px, g) => `<svg class="mini k-${kind}" width="${px}" height="${px}" viewBox="0 0 32 32" aria-hidden="true">${g}</svg>`;
  const cases = [
    {
      kind: 'agent',
      g: '<rect x="3" y="3" width="26" height="26" rx="4" fill="var(--f-agent)"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>',
    },
    {
      kind: 'shell-gate',
      g: '<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="var(--f-shell-gate)" stroke="color-mix(in srgb, var(--f-shell-gate) 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>',
    },
    {
      kind: 'inputs',
      g: '<rect x="8" y="2" width="16" height="26" rx="3" fill="var(--f-inputs)"/><rect x="11" y="6" width="10" height="7" rx="1.5" fill="var(--ink)" opacity=".16"/><rect x="11" y="17" width="10" height="8" rx="1.5" fill="var(--ink)" opacity=".16"/><circle cx="21" cy="15" r="1.7" fill="var(--f-knob)" stroke="var(--ink)" stroke-width=".8"/><rect x="5" y="28" width="22" height="2.5" rx="1.25" fill="var(--wheel)"/>',
    },
    {
      kind: 'looprail',
      g: '<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, var(--f-looprail) 16%, var(--panel))" stroke="var(--f-looprail)" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>',
    },
    {
      kind: 'shell',
      g: '<rect x="2" y="7" width="28" height="18" rx="9" fill="var(--f-shell)"/><use class="ic" href="#icon-shell" x="9" y="9" width="14" height="14"/>',
    },
  ];
  for (const c of cases) {
    assert.equal(mini(c.kind), svg(c.kind, 28, c.g), c.kind);
    assert.equal(mini(c.kind, 18), svg(c.kind, 18, c.g), c.kind + ' at 18 px');
  }
});

test('mini escapes the kind wherever it writes it', () => {
  const out = mini('a"><b');
  assert.ok(!out.includes('"><b'), out);
  assert.ok(out.includes('class="mini k-a&quot;&gt;&lt;b"'), out);
  assert.ok(out.includes('fill="var(--f-a&quot;&gt;&lt;b)"'), out);
  assert.ok(out.includes('href="#icon-a&quot;&gt;&lt;b"'), out);
});

test('short keeps the last two parts of a longer path', () => {
  const cases = [
    { path: 'a/b/c', want: '…/b/c' },
    { path: '/home/me/repo/x.toml', want: '…/repo/x.toml' },
    { path: 'C:\\work\\repo\\x.toml', want: '…/repo/x.toml' },
    { path: 'a/b', want: 'a/b' },
    { path: '/a/b', want: '/a/b' },
    { path: 'a\\b', want: 'a\\b' },
    { path: '', want: '' },
    { path: ['a', 'b', 'c'], want: '…/b/c' },
    { path: ['a', 'b'], want: 'a/b' },
    { path: [], want: '' },
  ];
  for (const c of cases) assert.equal(short(c.path), c.want, JSON.stringify(c.path));
});

test('count shows a count as it is under 1000, then in k, M and B', () => {
  const cases = [
    { n: 0, want: '0' },
    { n: 999, want: '999' },
    { n: 1000, want: '1.0k' },
    { n: 1550, want: '1.6k' },
    { n: 999999, want: '1000.0k' },
    { n: 1e6, want: '1.00M' },
    { n: 2345678, want: '2.35M' },
    { n: 1e9, want: '1.00B' },
    { n: 12.5e9, want: '12.50B' },
  ];
  for (const c of cases) assert.equal(count(c.n), c.want, String(c.n));
});

test('types are the names of a schema\'s type, in the order written', () => {
  const cases = [
    { s: { type: 'string' }, want: ['string'] },
    { s: { type: ['integer', 'null'] }, want: ['integer', 'null'] },
    { s: { type: ['string', 1, null, 'null'] }, want: ['string', 'null'] },
    { s: { type: 7 }, want: [] },
    { s: {}, want: [] },
    { s: null, want: [] },
    { s: undefined, want: [] },
    { s: 'string', want: [] },
  ];
  for (const c of cases) assert.deepEqual(schema.types(c.s), c.want, JSON.stringify(c.s));
  assert.equal(schema.only({ type: 'boolean' }, 'boolean'), true);
  assert.equal(schema.only({ type: ['boolean'] }, 'boolean'), true);
  assert.equal(schema.only({ type: ['boolean', 'null'] }, 'boolean'), false);
  assert.equal(schema.numeric({ type: ['integer', 'number'] }), true);
  assert.equal(schema.numeric({ type: ['integer', 'null'] }), false);
  assert.equal(schema.numeric({}), false);
});

test('a value is a word as a person types it, and an enum its choices', () => {
  assert.equal(schema.word('a b'), 'a b');
  assert.equal(schema.word(1), '1');
  assert.equal(schema.word(null), 'null');
  assert.equal(schema.word({ a: [1] }), '{"a":[1]}');
  assert.deepEqual(schema.choices({ enum: ['a', 1, true, null] }), ['a', '1', 'true', 'null']);
  assert.equal(schema.choices({ enum: [] }), null);
  assert.equal(schema.choices({ enum: 'a' }), null);
  assert.equal(schema.choices(null), null);
});

test('typeWord is the type as a pill says it', () => {
  const cases = [
    { s: { type: 'string', enum: ['a'] }, want: 'enum' },
    { s: { type: 'string', enum: [] }, want: 'string' },
    { s: { type: ['string', 'null'] }, want: 'string or null' },
    { s: {}, want: 'any' },
    { s: null, want: 'any' },
  ];
  for (const c of cases) assert.equal(schema.typeWord(c.s), c.want, JSON.stringify(c.s));
});

test('control is how a form takes a value of the schema', () => {
  const cases = [
    { s: { type: 'string', enum: ['a', 2] }, want: { kind: 'select', values: ['a', '2'] } },
    { s: { type: 'boolean' }, want: { kind: 'select', values: ['true', 'false'] } },
    { s: { type: 'string' }, want: { kind: 'string' } },
    { s: { type: 'array' }, want: { kind: 'json' } },
    { s: { type: ['array', 'object'] }, want: { kind: 'json' } },
    { s: { type: 'integer' }, want: { kind: 'text', mode: 'numeric' } },
    { s: { type: ['integer', 'number'] }, want: { kind: 'text', mode: 'decimal' } },
    { s: { type: ['string', 'null'] }, want: { kind: 'text', mode: '' } },
    { s: {}, want: { kind: 'text', mode: '' } },
  ];
  for (const c of cases) assert.deepEqual(schema.control(c.s), c.want, JSON.stringify(c.s));
});

test('read is the value a text stands for, as the run reads it', () => {
  const cases = [
    { name: 'a string, as it is', s: { type: 'string' }, text: ' 42 ', want: ' 42 ' },
    { name: 'an enum value by its text', s: { enum: [1, '1'] }, text: ' 1 ', want: 1 },
    { name: 'an enum string', s: { enum: ['a', 'b'] }, text: 'b', want: 'b' },
    { name: 'a number', s: { type: 'integer' }, text: ' 42 ', want: 42 },
    { name: 'an object', s: { type: 'object' }, text: '{"a":1}', want: { a: 1 } },
    { name: 'null, which the run refuses, as the text', s: { type: 'integer' }, text: 'null', want: 'null' },
    { name: 'no JSON, as the text', s: { type: 'integer' }, text: ' abc ', want: 'abc' },
    { name: 'no schema', s: null, text: 'true', want: true },
    { name: 'a null inside, which the run reads as no JSON', s: null, text: '[1,null]', want: '[1,null]' },
    // A type that names string and more takes the JSON only when it fits,
    // as FromText does.
    { name: 'JSON of another type, as the text', s: { type: ['string', 'integer'] }, text: ' 1.5 ', want: '1.5' },
    { name: 'JSON of its type', s: { type: ['string', 'integer'] }, text: '123', want: 123 },
    { name: 'an array where none is named, as the text', s: { type: ['string', 'integer'] }, text: '[1]', want: '[1]' },
    { name: 'a JSON string, as its value', s: { type: ['string', 'integer'] }, text: '"x"', want: 'x' },
    { name: 'an array where one is named', s: { type: ['string', 'array'] }, text: '[1]', want: [1] },
    { name: 'JSON out of the enum, as the text', s: { type: ['string', 'integer'], enum: ['a', 1] }, text: '2', want: '2' },
    { name: 'a string enum value that is JSON, as the text', s: { enum: ['1', 'a'] }, text: '1', want: '1' },
    // The JSON is taken only when it passes every rule of the schema, as
    // the run's Check says.
    { name: 'JSON below minimum, as the text', s: { type: ['string', 'integer'], minimum: 10 }, text: '5', want: '5' },
    { name: 'JSON at minimum', s: { type: ['string', 'integer'], minimum: 10 }, text: '10', want: 10 },
    { name: 'JSON past maximum, as the text', s: { type: ['string', 'number'], maximum: 1 }, text: '1.5', want: '1.5' },
    { name: 'JSON not a multiple, as the text', s: { type: ['string', 'number'], multipleOf: 0.1 }, text: '0.35', want: '0.35' },
    { name: 'JSON a decimal multiple', s: { type: ['string', 'number'], multipleOf: 0.1 }, text: '0.3', want: 0.3 },
    { name: 'a JSON string past maxLength, as the text', s: { type: ['string', 'integer'], maxLength: 2 }, text: '"abc"', want: '"abc"' },
    { name: 'a JSON string off the pattern, as the text', s: { type: ['string', 'integer'], pattern: '^[a-z]+$' }, text: '"ab1"', want: '"ab1"' },
    { name: 'a JSON string on a (?i) pattern', s: { type: ['string', 'integer'], pattern: '(?i)^ab$' }, text: '"AB"', want: 'AB' },
    { name: 'an array of items that fail, as the text', s: { type: ['string', 'array'], items: { type: 'integer' } }, text: '[1,"x"]', want: '[1,"x"]' },
    { name: 'an array of too few items, as the text', s: { type: ['string', 'array'], minItems: 2 }, text: '[1]', want: '[1]' },
    { name: 'an object missing a required property, as the text', s: { type: ['string', 'object'], required: ['a'] }, text: '{"b":1}', want: '{"b":1}' },
    { name: 'an object of a property not allowed, as the text', s: { type: ['string', 'object'], properties: { a: {} }, additionalProperties: false }, text: '{"a":1,"b":2}', want: '{"a":1,"b":2}' },
    { name: 'an object an allOf leaves unevaluated, as the text', s: { type: ['string', 'object'], allOf: [{ properties: { a: {} } }], unevaluatedProperties: false }, text: '{"a":1,"b":2}', want: '{"a":1,"b":2}' },
    { name: 'an object an allOf evaluates', s: { type: ['string', 'object'], allOf: [{ properties: { a: {} } }], unevaluatedProperties: false }, text: '{"a":1}', want: { a: 1 } },
    { name: 'JSON that a oneOf matches twice, as the text', s: { type: ['string', 'integer'], oneOf: [{ minimum: 1 }, { maximum: 5 }] }, text: '3', want: '3' },
    { name: 'JSON a then refuses, as the text', s: { type: ['string', 'integer'], if: { minimum: 0 }, then: { maximum: 9 } }, text: '12', want: '12' },
    { name: 'JSON a not refuses, as the text', s: { type: ['string', 'integer'], not: { const: 3 } }, text: '3', want: '3' },
  ];
  for (const c of cases) assert.deepEqual(schema.read(c.s, c.text), c.want, c.name);
});

test('json is the JSON of what a text stands for, with its digits as typed', () => {
  const cases = [
    { name: 'a string', s: { type: 'string' }, text: ' 42 ', want: '" 42 "' },
    { name: 'a whole number past 2^53', s: { type: ['string', 'integer'] }, text: ' 9007199254740993 ', want: '9007199254740993' },
    { name: 'a number with a zero fraction', s: { type: 'number' }, text: '1.0', want: '1.0' },
    { name: 'JSON of several lines, without its spaces', s: { type: 'object' }, text: '{\n  "a b": [1, 2],\n  "c": "x \\" y"\n}', want: '{"a b":[1,2],"c":"x \\" y"}' },
    { name: 'JSON the schema refuses, as a string', s: { type: ['string', 'integer'], minimum: 10 }, text: '5', want: '"5"' },
    { name: 'no JSON, as a string', s: { type: 'integer' }, text: 'abc', want: '"abc"' },
  ];
  for (const c of cases) assert.equal(schema.json(c.s, c.text), c.want, c.name);
});

test('empty is the value of the one type that holds nothing', () => {
  const cases = [
    { s: { type: 'boolean' }, want: false },
    { s: { type: 'integer' }, want: 0 },
    { s: { type: ['integer', 'number'] }, want: 0 },
    { s: { type: 'array' }, want: [] },
    { s: { type: 'object' }, want: {} },
    { s: { type: 'string' }, want: '' },
    { s: { type: ['string', 'null'] }, want: '' },
    { s: null, want: '' },
  ];
  for (const c of cases) assert.deepEqual(schema.empty(c.s), c.want, JSON.stringify(c.s));
});

test('columns are the properties of the items of an array of objects', () => {
  const s = {
    type: 'array',
    items: { type: 'object', properties: { id: { type: 'string', description: 'The ticket.' }, n: { type: ['integer', 'null'] }, any: null, odd: { description: 3 } } },
  };
  assert.deepEqual(schema.columns(s), [
    { name: 'id', words: 'string', description: 'The ticket.' },
    { name: 'n', words: 'integer or null', description: '' },
    { name: 'any', words: 'any', description: '' },
    { name: 'odd', words: 'any', description: '' },
  ]);
  for (const bare of [null, {}, { items: 'x' }, { items: { properties: 'x' } }, { items: null }]) assert.deepEqual(schema.columns(bare), [], JSON.stringify(bare));
});

// The cases of schema.cases.json, which the confirmation's Draft.Check runs
// through the run's FromText too, so the page and the run read the same
// text the same way. A case the page leaves "unchecked" has a pattern only
// Go reads: the page passes over it, as it never refuses on a schema rule.
test('the page reads an input as the run does, by the shared schema cases', () => {
  const cases = require('./schema.cases.json');
  assert.ok(cases.length > 0);
  for (const c of cases) {
    assert.ok(('json' in c) !== ('error' in c), c.name + ': one of json and error');
    const passes = schema.check(c.schema, schema.read(c.schema, c.text));
    if ('json' in c) {
      assert.equal(schema.json(c.schema, c.text), c.json, c.name);
      assert.equal(passes, true, c.name);
    } else {
      assert.equal(passes, c.page === 'unchecked', c.name);
    }
  }
});
