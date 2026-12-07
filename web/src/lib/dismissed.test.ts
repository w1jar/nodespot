import { test } from 'node:test';
import assert from 'node:assert/strict';
import { isDismissed, loadDismissed, saveDismissed, withDismissed, withoutDismissed } from './dismissed.ts';

function mem(init?: string) { const m = new Map<string, string>(); if (init !== undefined) m.set('nodespot.notices.dismissed', init); return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) }; }

test('a dismissal holds for the same content and survives a reload', () => {
  const s = mem();
  saveDismissed(withDismissed(loadDismissed(s), 'mode', 'DMR+: no answer'), s);
  const after = loadDismissed(s);
  assert.equal(isDismissed(after, 'mode', 'DMR+: no answer'), true);
});
test('changed content shows the notice again', () => {
  const d = withDismissed({}, 'mode', 'DMR+: no answer');
  assert.equal(isDismissed(d, 'mode', 'DMR+: bad password'), false);
  assert.equal(isDismissed(d, 'node', 'DMR+: no answer'), false);
});
test('dismissals are kept per id', () => {
  const d = withDismissed(withDismissed({}, 'a', '1'), 'b', '2');
  assert.deepEqual(d, { a: '1', b: '2' });
  assert.deepEqual(withoutDismissed(d, 'a'), { b: '2' });
  assert.equal(isDismissed(withDismissed(d, 'a', '3'), 'a', '1'), false);
});
test('bad or missing storage is an empty map', () => {
  assert.deepEqual(loadDismissed(mem()), {});
  assert.deepEqual(loadDismissed(mem('not json')), {});
  assert.deepEqual(loadDismissed(mem('[1]')), {});
  assert.deepEqual(loadDismissed(mem('{"a":"x","b":3}')), { a: 'x' });
  assert.deepEqual(loadDismissed(null), {});
  assert.doesNotThrow(() => saveDismissed({ a: 'x' }, null));
  assert.doesNotThrow(() => saveDismissed({ a: 'x' }, { getItem: () => null, setItem: () => { throw new Error('blocked'); } }));
  assert.equal(isDismissed({}, 'constructor', ''), false);
});
