import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { bmDetailKey, keepText, rowGroup, parseGroup, slotsOf, wrongSlotText } from './bm.ts';
import type { BMSubscription } from './types.ts';
const expect = (v: unknown, m: string = "") => ({
  toBe: (x: unknown) => assert.equal(v, x, m),
  toEqual: (x: unknown) => assert.deepEqual(v, x, m),
  toHaveLength: (n: number) => assert.equal((v as unknown[]).length, n, m),
  not: { toBe: (x: unknown) => assert.notEqual(v, x, m) },
});

const sub = (slot: number, talkgroup: number, kind: BMSubscription['kind'], expiresAt?: string): BMSubscription => ({ slot, talkgroup, kind, expiresAt });

describe('slotsOf', () => {
  it('shows one simplex slot, and always both slots of a duplex hat', () => {
    expect(slotsOf({ duplex: true, simplexSlot: 0, subscriptions: [] })).toEqual([1, 2]);
    expect(slotsOf({ duplex: false, simplexSlot: 0, subscriptions: [] })).toEqual([0]);
  });
  it('keeps a slot only the subscriptions mention', () => {
    expect(slotsOf({ duplex: false, simplexSlot: 0, subscriptions: [sub(2, 91, 'static')] })).toEqual([0, 2]);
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

describe('rowGroup', () => {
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
  it('parses the may-have-dropped forms', () => {
    expect(keepText('TG 91 · TS1 (dynamic, may have dropped; key up to bring it back, unless it is static in SelfCare)', false)).toBe('Dynamic, may have dropped');
    expect(keepText('TG 91 · TS1 (dropped; key up to bring it back)', false)).toBe('Dynamic, may have dropped');
  });
  it('no longer shows Auto-static or a countdown', () => {
    expect(keepText('TG 3100 · TS1 (auto-static)', false)).toBe('Dynamic');
    expect(keepText('TG 91 (dynamic, drops in 12 min)', false)).toBe('Dynamic');
  });
  it('falls back to Dynamic', () => {
    expect(keepText(undefined, false)).toBe('Dynamic');
    expect(keepText('', false)).toBe('Dynamic');
    expect(keepText('TG 91 · TS1', false)).toBe('Dynamic');
    expect(keepText('TG 91 · TS1 (static in SelfCare)', false)).toBe('Dynamic');
  });
});

describe('bmDetailKey', () => {
  it('ignores any minute count but sees the facts arrive', () => {
    expect(bmDetailKey(['TG 3100 (x, 15 min)'])).toBe(bmDetailKey(['TG 3100 (x, 14 min)']));
    expect(bmDetailKey(['TG 3100'])).not.toBe(bmDetailKey(['TG 3100 (static in SelfCare)']));
    expect(bmDetailKey([undefined, 'TG 91'])).toBe('|TG 91');
  });
});

it('wrongSlotText words a static BrandMeister does not deliver for the login type', () => {
  assert.equal(wrongSlotText({ duplex: false }, { wrongSlot: true }), "BrandMeister doesn't send this while the hotspot is simplex.");
  assert.equal(wrongSlotText({ duplex: true }, { wrongSlot: true }), "BrandMeister doesn't send this while the hotspot is duplex.");
  assert.equal(wrongSlotText({ duplex: true }, {}), '');
  assert.equal(wrongSlotText(null, { wrongSlot: true }), '');
});
