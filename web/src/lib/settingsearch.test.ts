import { test } from 'node:test';
import assert from 'node:assert/strict';
import { groups } from '../components/settings/sections.ts';
import { searchSettings, settings } from './settingsearch.ts';

const pages = groups.flatMap((g) => g.tabs.map((t) => `${g.id}/${t.id}`));
const labels = (q: string) => searchSettings(q).map((h) => h.label);

test('every setting is on a page that exists, and every page has one', () => {
  for (const s of settings) assert.ok(pages.includes(s.page), `${s.label}: ${s.page}`);
  for (const p of pages) assert.ok(settings.some((s) => s.page === p), p);
});
test('no setting is listed twice', () => {
  const keys = settings.map((s) => `${s.page} ${s.label}`);
  assert.equal(new Set(keys).size, keys.length);
});
test('names come before other words, and every word must match', () => {
  assert.equal(labels('dmr id')[0], 'DMR ID');
  assert.equal(labels('color')[0], 'Color code');
  assert.equal(labels('squelch')[0], 'Squelch (0 to 8)');
  assert.deepEqual(searchSettings('hang time'), [{ page: 'radio/timing', label: 'Hang time (ms)' }]);
  assert.deepEqual(labels('hang zebra'), []);
});
test('other words for a setting find it', () => {
  assert.ok(labels('colour').includes('Color code'));
  assert.ok(labels('ambeserver').includes('Vocoders of this computer'));
  assert.ok(labels('reboot').includes('Power'));
  assert.ok(labels('ptt phone').includes('Push-to-talk from the browser'));
  assert.ok(labels('wireless password').includes('Add a network'));
});
test('an empty box finds nothing and a wide word finds at most 12', () => {
  assert.deepEqual(searchSettings('  '), []);
  assert.ok(searchSettings('s').length <= 12);
});
test('a machine that is only an AMBE server finds only what it shows', () => {
  assert.deepEqual(searchSettings('color', true), []);
  assert.deepEqual(searchSettings('node service', true), []);
  assert.ok(searchSettings('dvstick', true).some((h) => h.label === 'Vocoders of this computer'));
  assert.ok(searchSettings('hostname', true).length > 0);
});
