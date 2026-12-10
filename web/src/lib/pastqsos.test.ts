import { test } from 'node:test';
import assert from 'node:assert/strict';
import { MAX_CALLS, STALE_MS, isStale, pastAria, pastKey, pastLabel, trimOldest } from './pastqsos.ts';

test('the key is trimmed and upper-case; no call gives an empty key', () => {
  assert.equal(pastKey('  n1call '), 'N1CALL');
  assert.equal(pastKey(undefined), '');
  assert.equal(pastKey('  '), '');
});
test('an entry is stale when missing or a minute old', () => {
  assert.equal(isStale(undefined, 1000), true);
  assert.equal(isStale(1000, 1000 + STALE_MS - 1), false);
  assert.equal(isStale(1000, 1000 + STALE_MS), true);
});
test('the cache drops the oldest entries over the cap', () => {
  const m = new Map<string, number>();
  for (let i = 0; i < MAX_CALLS + 3; i++) m.set(`C${i}`, i);
  assert.deepEqual(trimOldest(m), ['C0', 'C1', 'C2']);
  assert.equal(m.size, MAX_CALLS);
  assert.equal(m.has('C3'), true);
  assert.deepEqual(trimOldest(m), []);
});
test('labels say the number, singular for one', () => {
  assert.equal(pastLabel(3), 'Past QSOs (3)');
  assert.equal(pastAria(1, ' n1call'), '1 past QSO with N1CALL');
  assert.equal(pastAria(2, 'N1CALL'), '2 past QSOs with N1CALL');
});
