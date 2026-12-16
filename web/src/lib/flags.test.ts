import { test, beforeEach } from 'node:test';
import assert from 'node:assert/strict';
import { cachedFlag, clearFlagCache, flagKeySuffix, loadFlag } from './flags.ts';

beforeEach(() => clearFlagCache());

const loaders = (calls: string[]) => ({
  '/node_modules/flag-icons/flags/4x3/de.svg': async () => { calls.push('de'); return '/de.url'; },
  '/node_modules/flag-icons/flags/4x3/sh-ac.svg': async () => { calls.push('sh-ac'); return '/ac.url'; },
});

test('ac is aliased to sh-ac', async () => {
  assert.equal(flagKeySuffix('AC'), '/sh-ac.svg');
  assert.equal(flagKeySuffix('de'), '/de.svg');
  assert.equal(await loadFlag('ac', loaders([])), '/ac.url');
});

test('after the first load the flag is returned synchronously from the cache', async () => {
  assert.equal(cachedFlag('de'), undefined);
  await loadFlag('de', loaders([]));
  assert.equal(cachedFlag('DE'), '/de.url');
});

test('concurrent loads call the loader once', async () => {
  const calls: string[] = [];
  const l = loaders(calls);
  const [a, b] = await Promise.all([loadFlag('de', l), loadFlag('de', l)]);
  await loadFlag('de', l);
  assert.equal(a, '/de.url');
  assert.equal(b, '/de.url');
  assert.deepEqual(calls, ['de']);
});

test('an unknown or empty code gives undefined', async () => {
  const calls: string[] = [];
  assert.equal(await loadFlag('zz', loaders(calls)), undefined);
  assert.equal(await loadFlag('', loaders(calls)), undefined);
  assert.equal(cachedFlag('zz'), undefined);
  assert.deepEqual(calls, []);
});
