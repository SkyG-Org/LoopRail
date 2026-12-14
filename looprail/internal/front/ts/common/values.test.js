// Tests of values.ts: the secret rule and an entry's changes in words.
// Go's TestDetailsFollowTheSharedRules in web/simple holds web/simple to the same
// cases.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { secret, mask, changes } = require('../load.js').load('common/escape', 'common/kit', 'common/values').values;

test('a secret goes by its name alone, in any case', () => {
  for (const name of ['token', 'GITHUB_TOKEN', 'apiKey', 'db_password', 'client-secret', 'Keyring']) assert.equal(secret(name), true, name);
  for (const name of ['slug', 'issue', 'tok', 'pass', 'ticket']) assert.equal(secret(name), false, name);
  assert.equal(mask, '••••');
});

test('changes counts them and names the last writer as the State view does', () => {
  assert.equal(changes(1), '1 change');
  assert.equal(changes(3, { step: 'build', op: 'set' }), '3 changes · last set by build');
  assert.equal(changes(2, { step: 'checks[1]/lint', op: 'append' }), '2 changes · last appended by checks[1]/lint');
});
