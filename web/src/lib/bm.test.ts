import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { bmDetailKey, keepText, rowGroup, parseGroup, slotsOf } from './bm.ts';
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

describe('bmDetailKey', () => {
  it('ignores the countdown but sees the facts arrive', () => {
    expect(bmDetailKey(['TG 3100 (dynamic, drops in 15 min unless you key up)'])).toBe(bmDetailKey(['TG 3100 (dynamic, drops in 14 min unless you key up)']));
    expect(bmDetailKey(['TG 3100 (dynamic, drops in 15 min)'])).not.toBe(bmDetailKey(['TG 3100 (auto-static)']));
    expect(bmDetailKey([undefined, 'TG 91'])).toBe('|TG 91');
  });
});
