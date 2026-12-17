// Tests of live-answer.ts that need no page: post, which every answer goes
// through, hands the run's reply to the callback it names, or to none once
// the drawer no longer waits for it.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const looprail = require('../../load.js').load('common/escape', 'common/kit', 'expert/requests/live-answer');
const req = looprail.requests;

// reply posts with looprail.live.answer replying status, and returns the
// callbacks that ran, with what each was given, and what was posted.
async function reply(status, alive) {
  const calls = [];
  const posted = [];
  let answered = null;
  looprail.live = {
    answer: (id, body) => {
      posted.push({ id, body });
      answered = Promise.resolve({ status, body: status === 200 ? {} : { error: 'taken elsewhere' } });
      return answered;
    },
  };
  try {
    req.post('q1', { action: 'retry' }, {
      alive: alive === undefined ? undefined : () => alive,
      taken: (res) => calls.push(['taken', res.status]),
      refused: (res, words) => calls.push(['refused', res.status, words]),
    });
    // post's own then was added first, so it has run once this one runs.
    await answered.then(() => undefined);
  } finally {
    delete looprail.live;
  }
  return { calls, posted };
}

test('post hands a taken answer to taken, and a refused one to refused with its error', async () => {
  const ok = await reply(200);
  assert.deepEqual(ok.posted, [{ id: 'q1', body: { action: 'retry' } }]);
  assert.deepEqual(ok.calls, [['taken', 200]]);
  assert.deepEqual((await reply(409)).calls, [['refused', 409, 'taken elsewhere']]);
  assert.deepEqual((await reply(200, true)).calls, [['taken', 200]], 'alive');
});

test('post calls nothing once the drawer is no longer alive', async () => {
  assert.deepEqual((await reply(200, false)).calls, []);
  assert.deepEqual((await reply(409, false)).calls, []);
});

test('signIn shows the server a person acts on, else the next not signed in, of all the servers', () => {
  const form = (...states) => ({ id: 'authorize-1', redirect: 'http://127.0.0.1:33418/callback', servers: states.map((state, i) => ({ name: 's' + i, url: 'https://s' + i + '.example.com/mcp', state })) });
  assert.equal(req.signIn(form('signed-in', 'failed', 'pending')).index, 1);
  assert.equal(req.signIn(form('signed-in', 'failed', 'pending')).total, 3);
  assert.equal(req.signIn(form('signed-in', 'pending', 'pending')).index, 1);
  assert.equal(req.signIn(form('pending', 'waiting')).index, 1);
  const done = req.signIn(form('signed-in'));
  assert.equal(done.server, null);
  assert.equal(done.index, -1);
  assert.equal(req.signIn(undefined).total, 0);
});
