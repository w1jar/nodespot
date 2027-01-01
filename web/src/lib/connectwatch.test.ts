import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fateOf, reason, taken } from './connectwatch.ts';
import type { ModeStatus, NodeJSON } from './types';

const T0 = '2027-01-01T08:00:00Z', T1 = '2027-01-01T08:00:10Z', T2 = '2027-01-01T08:00:11Z';
const st = (o: Partial<ModeStatus>): ModeStatus => ({ mode: 'allstar', title: 'ASL', active: true, state: 'connecting', since: T1, target: { id: '2000' }, ...o });
const one = (o: Partial<ModeStatus>, active = 'allstar') => ({ active, mode: st(o) }) as NodeJSON;
const want = { mode: 'allstar', target: '2000' };

test('a connect waits, then is connected or failed', () => {
  assert.equal(fateOf(one({}), want, T1).kind, 'wait');
  assert.equal(fateOf(one({ state: 'connected', since: T2 }), want, T1).kind, 'connected');
  assert.deepEqual(fateOf(one({ state: 'error', since: T2, error: 'link to 2000: iax2: call rejected by node 2000: No authority found' }), want, T1),
    { kind: 'failed', why: 'call rejected by node 2000: No authority found' });
  // The node hung up at once: no target is left, only the reason.
  assert.deepEqual(fateOf(one({ state: 'ready', since: T2, target: undefined, error: 'link to 2000: iax2: peer hung up: cause code 0' }), want, T1),
    { kind: 'failed', why: 'peer hung up: cause code 0' });
});

test('a status from before the connect says nothing', () => {
  assert.equal(fateOf(one({ state: 'connected', since: T0 }), want, T1).kind, 'old');
  assert.equal(fateOf(one({ state: 'error', error: 'old', since: T0 }), want, T1).kind, 'old');
});

test('something else was picked, or it was disconnected', () => {
  assert.equal(fateOf(one({ target: { id: '1997' }, state: 'connected' }), want).kind, 'gone');
  assert.equal(fateOf(one({}, 'bm'), want).kind, 'gone');
  assert.equal(fateOf(one({ state: 'ready', target: undefined }), want).kind, 'gone');
  assert.equal(fateOf(null, want).kind, 'gone');
});

test('each timeslot of a mode, and of a split hat, has its own', () => {
  const bm = { active: 'bm', mode: st({ mode: 'bm', state: 'connected', target: { id: '93', slot: 2 }, slots: [
    { slot: 1, target: { id: '91', slot: 1 }, state: 'connecting' }, { slot: 2, target: { id: '93', slot: 2 }, state: 'connected' }] }) } as NodeJSON;
  assert.equal(fateOf(bm, { mode: 'bm', target: '91', slot: 1 }).kind, 'wait');
  assert.equal(fateOf(bm, { mode: 'bm', target: '93', slot: 2 }).kind, 'connected');
  assert.deepEqual(taken(bm, { mode: 'bm', target: 'x', slot: 1 }), { target: '91', slot: 1 });
  assert.deepEqual(taken(bm, { mode: 'bm', target: '93', slot: 1 }), { target: '93', slot: 2 }); // IPSC3: the talkgroup's own slot
  const split = { split: true, active: 'bm', slots: [{ slot: 1, active: 'ysf', mode: st({ mode: 'ysf', state: 'connected', target: { id: 'US-WolfDen' } }) }, { slot: 2, active: 'bm' }] } as NodeJSON;
  assert.equal(fateOf(split, { mode: 'ysf', target: 'us-wolfden', radioSlot: 1 }).kind, 'connected');
  assert.equal(fateOf(split, { mode: 'ysf', target: 'US-WolfDen', radioSlot: 2 }).kind, 'gone');
});

test('the reason leaves out what the message says', () => {
  assert.equal(reason('call *ECHOTEST*: no answer'), 'no answer');
  assert.equal(reason('login failed: wrong password'), 'login failed: wrong password');
});
