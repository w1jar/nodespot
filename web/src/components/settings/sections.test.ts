import { test } from 'node:test';
import assert from 'node:assert/strict';
import { groups, units, defaultGroup, groupsFor, defaultGroupFor } from './sections.ts';
import { MOVED, OLD_IDS, modesMoved } from '../../lib/sysnav.ts';

const tabIds = (id: string) => groups.find((g) => g.id === id)?.tabs.map((t) => t.id);

test('six groups in the sidebar order; the modes live on the Dashboard', () => {
  assert.deepEqual(groups.map((g) => g.label), ['Station', 'Radio', 'Vocoders', 'Sound', 'Network', 'System']);
  assert.deepEqual(groups.map((g) => g.id), ['station', 'radio', 'vocoders', 'sound', 'network', 'system']);
});

test('group and tab ids are unique kebab-case', () => {
  const ids = [...groups.map((g) => g.id), ...groups.flatMap((g) => g.tabs.map((t) => g.id + '/' + t.id))];
  assert.equal(new Set(ids).size, ids.length);
  for (const g of groups) {
    assert.match(g.id, /^[a-z0-9]+(-[a-z0-9]+)*$/);
    for (const t of g.tabs) assert.match(t.id, /^[a-z0-9]+(-[a-z0-9]+)*$/);
  }
});

test('every page has a unit, and a unit key always means the same component', () => {
  for (const g of groups) for (const t of g.tabs) assert.ok(t.units.length > 0, g.id + '/' + t.id);
  for (const u of groups.flatMap((g) => g.tabs.flatMap((t) => t.units))) assert.equal(units.find((x) => x.key === u.key), u, u.key);
});

test('pages of each group, in order', () => {
  assert.deepEqual(tabIds('station'), ['callsign', 'lookup', 'hostlists']);
  assert.deepEqual(tabIds('radio'), ['interface', 'channel', 'timing', 'dial-plan', 'display']);
  assert.deepEqual(tabIds('vocoders'), ['vocoders']);
  assert.deepEqual(tabIds('sound'), ['levels', 'mic']);
  assert.deepEqual(tabIds('network'), ['connection', 'wifi', 'web']);
  assert.deepEqual(tabIds('system'), ['overview', 'updates', 'backup', 'services', 'diagnostics', 'terminal', 'account']);
});

test('there is no Settings -> Modes group', () => {
  assert.equal(groups.some((g) => g.id === 'modes'), false);
});

test('no Asterisk, ASL services or bridge pages are left', () => {
  const all = groups.flatMap((g) => g.tabs.map((t) => g.id + '/' + t.id));
  for (const id of all) assert.doesNotMatch(id, /asterisk|asl-services|node-list|bridge|digital/);
});

test('there is no Users or Access page, and the default group exists', () => {
  assert.equal(groups.some((g) => g.id === 'access'), false);
  assert.ok(groups.some((g) => g.id === defaultGroup));
});

test('every redirect and old id lands on a real group and tab', () => {
  const real = (old: string) => {
    const to = modesMoved(old) ?? old;
    if (to === '/' || to.startsWith('/?')) return; // the Dashboard (a mode's settings popup)
    const [, , gid, tid] = to.split('/');
    const g = groups.find((x) => x.id === gid);
    assert.ok(g, to);
    assert.ok(g.tabs.some((t) => t.id === tid), to);
  };
  for (const to of Object.values(MOVED)) real(to);
  for (const [g, t] of Object.values(OLD_IDS)) real('/settings/' + g + (t ? '/' + t : ''));
});

test('a machine that is only an AMBE server shows Vocoders, Network and System', () => {
  const only = groupsFor(true);
  assert.deepEqual(only.map((g) => g.label), ['Vocoders', 'Network', 'System']);
  assert.equal(defaultGroupFor(true), only[0]!.id);
  const keys = only.flatMap((g) => g.tabs.flatMap((t) => t.units.map((u) => u.key)));
  assert.ok(keys.includes('vocoders') && !keys.includes('radio-tune') && !keys.includes('node-service'));
  assert.equal(groupsFor(false), groups);
});
