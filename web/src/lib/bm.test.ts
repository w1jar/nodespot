import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { alsoStatic, alsoStaticText, groupBySlot, isPinned, keepAvailable, keepLabel, keepText, rowGroup, parseGroup, refreshedText, slotLabel, slotsOf } from './bm.ts';
import type { BMSubscription } from './types.ts';
const expect = (v: unknown, m: string = "") => ({
  toBe: (x: unknown) => assert.equal(v, x, m),
  toEqual: (x: unknown) => assert.deepEqual(v, x, m),
  toHaveLength: (n: number) => assert.equal((v as unknown[]).length, n, m),
  not: { toBe: (x: unknown) => assert.notEqual(v, x, m) },
});

const sub = (slot: number, talkgroup: number, kind: BMSubscription['kind'], expiresAt?: string): BMSubscription => ({ slot, talkgroup, kind, expiresAt });

describe('slot labels', () => {
  it('names TS1, TS2 and simplex', () => {
    expect(slotLabel(1)).toBe('TS1');
    expect(slotLabel(2)).toBe('TS2');
    expect(slotLabel(0)).toBe('simplex');
  });
});

describe('groupBySlot', () => {
  const subs = [sub(2, 91, 'static'), sub(1, 262, 'static'), sub(1, 9, 'static'), sub(1, 235, 'dynamic'), sub(2, 3100, 'timed', '2030-01-01T00:00:00Z'), sub(2, 5, 'autostatic')];
  it('splits a duplex hat into TS1 and TS2, sorted by group', () => {
    const g = groupBySlot({ duplex: true, simplexSlot: 0, subscriptions: subs });
    expect(g.map((x) => x.label)).toEqual(['TS1', 'TS2']);
    expect(g[0].statics.map((s) => s.talkgroup)).toEqual([9, 262]);
    expect(g[1].statics.map((s) => s.talkgroup)).toEqual([91]);
    expect(g[1].auto.map((s) => s.talkgroup)).toEqual([5]);
  });
  it('shows one simplex slot, and always both slots of a duplex hat', () => {
    expect(groupBySlot({ duplex: false, simplexSlot: 0, subscriptions: [sub(0, 91, 'static')] }).map((x) => x.label)).toEqual(['simplex']);
    expect(groupBySlot({ duplex: true, simplexSlot: 0, subscriptions: [] })).toHaveLength(2);
  });
  it('keeps a slot only the subscriptions mention', () => {
    expect(slotsOf({ duplex: false, simplexSlot: 0, subscriptions: [sub(2, 1, 'static')] })).toEqual([0, 2]);
  });
});

describe('parseGroup', () => {
  it('takes text, never a number', () => {
    expect(parseGroup(' 91 ')).toEqual({ group: 91, error: '' });
    expect(parseGroup(262).group).toBe(262);
    expect(parseGroup(undefined).error).not.toBe('');
    expect(parseGroup(null).error).not.toBe('');
  });
  it('refuses what BrandMeister would', () => {
    for (const bad of ['', 'abc', '1.5', '-3', '0', '16777216', '4000', '9990']) expect(parseGroup(bad).error, bad).not.toBe('');
    expect(parseGroup('16777215').group).toBe(16777215);
  });
});

describe('refreshedText', () => {
  it('tolerates a missing time', () => {
    expect(refreshedText(undefined)).toBe('not yet');
    expect(refreshedText('x')).toBe('not yet');
    expect(refreshedText('2030-01-01T00:00:00Z')).not.toBe('not yet');
  });
});

describe('the Static toggle', () => {
  const subs = [sub(2, 91, 'static'), sub(2, 3100, 'static'), sub(2, 3101, 'static'), sub(1, 91, 'dynamic'), sub(1, 262, 'static'), sub(2, 5, 'autostatic')];
  const st = { subscriptions: subs };
  it('is pinned only by a static on that slot', () => {
    expect(isPinned(st, 2, 91)).toBe(true);
    expect(isPinned(st, 1, 91)).toBe(false); // dynamic on TS1
    expect(isPinned(st, 1, 3100)).toBe(false);
    expect(isPinned(st, 2, 5)).toBe(false); // auto-static is not a static
    expect(isPinned(null, 2, 91)).toBe(false);
  });
  it('lists the other statics of the slot, sorted', () => {
    expect(alsoStatic(st, 2, 91)).toEqual([3100, 3101]);
    expect(alsoStatic(st, 1, 262)).toEqual([]);
    expect(alsoStatic(st, 2, 7)).toEqual([91, 3100, 3101]);
    expect(alsoStatic(undefined, 2, 91)).toEqual([]);
  });
  it('words the also-static line, with names when known', () => {
    expect(alsoStaticText([3100, 3101])).toBe('Also static: 3100, 3101');
    expect(alsoStaticText([3100, 3101], (t) => (t === 3100 ? 'USA' : ''))).toBe('Also static: 3100 USA, 3101');
    expect(alsoStaticText([])).toBe('');
  });
  it('names the toggle by state', () => {
    expect(keepLabel(2, 91, false)).toBe('Make TG 91 static on TS2');
    expect(keepLabel(2, 91, true)).toBe('Remove static TG 91 from TS2');
  });
  it('shows only for the BrandMeister Homebrew mode with both slots, for administrators', () => {
    const bm = { name: 'bm', connection: 'homebrew', slots: [1, 2] };
    expect(keepAvailable(bm, true)).toBe(true);
    expect(keepAvailable(bm, false)).toBe(false);
    expect(keepAvailable({ ...bm, slots: undefined }, true)).toBe(false); // simplex or one slot
    expect(keepAvailable({ ...bm, connection: 'rewind' }, true)).toBe(false);
    expect(keepAvailable({ name: 'tgif', slots: [1, 2] }, true)).toBe(false);
    expect(keepAvailable({ name: 'dmr', connection: 'homebrew', slots: [1, 2] }, true)).toBe(false);
    expect(keepAvailable(undefined, true)).toBe(false);
  });
  it('takes only a group talkgroup of a row', () => {
    expect(rowGroup({ id: '91' })).toBe(91);
    expect(rowGroup({ id: '91', private: true })).toBe(0);
    expect(rowGroup({ id: 'N0CALL' })).toBe(0);
    expect(rowGroup({ id: '0' })).toBe(0);
    expect(rowGroup(undefined)).toBe(0);
  });
});

describe('keepText', () => {
  it('shows Static when pinned', () => {
    expect(keepText('TG 91 · TS1 (static in SelfCare)', true)).toBe('Static');
    expect(keepText(undefined, true)).toBe('Static');
  });
  it('parses the dynamic countdown forms', () => {
    expect(keepText('TG 91 · TS1 (dynamic, BrandMeister drops it in 12 min)', false)).toBe('Dynamic, drops in 12 min');
    expect(keepText('Homebrew · TG 91 · TS2 (dynamic, drops in 5 min unless you key up or it is static in SelfCare)', false)).toBe('Dynamic, drops in 5 min');
  });
  it('parses the may-have-dropped forms', () => {
    expect(keepText('TG 91 · TS1 (dynamic, may have dropped; key up to bring it back, unless it is static in SelfCare)', false)).toBe('Dynamic, may have dropped');
    expect(keepText('TG 91 · TS1 (dropped; key up to bring it back)', false)).toBe('Dynamic, may have dropped');
  });
  it('parses auto-static', () => {
    expect(keepText('TG 3100 · TS1 (auto-static)', false)).toBe('Auto-static');
  });
  it('falls back to Dynamic', () => {
    expect(keepText(undefined, false)).toBe('Dynamic');
    expect(keepText('', false)).toBe('Dynamic');
    expect(keepText('TG 91 · TS1', false)).toBe('Dynamic');
    expect(keepText('TG 91 · TS1 (static in SelfCare)', false)).toBe('Dynamic');
  });
});
