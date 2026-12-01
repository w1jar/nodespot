import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { bmTargetKey, expiryText, groupBySlot, parseGroup, refreshedText, slotLabel, slotsOf } from './bm.ts';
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
    expect(g[0].dynamics.map((s) => s.talkgroup)).toEqual([235]);
    expect(g[1].statics.map((s) => s.talkgroup)).toEqual([91]);
    expect(g[1].dynamics.map((s) => s.talkgroup)).toEqual([3100]);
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

describe('expiryText', () => {
  const now = Date.parse('2030-01-01T00:00:00Z');
  it('says dynamic without an expiry', () => {
    expect(expiryText(sub(1, 1, 'dynamic'), now)).toBe('dynamic');
    expect(expiryText(sub(1, 1, 'dynamic', 'junk'), now)).toBe('dynamic');
  });
  it('counts the minutes left', () => {
    expect(expiryText(sub(1, 1, 'timed', '2030-01-01T00:12:00Z'), now)).toBe('expires in 12 min');
    expect(expiryText(sub(1, 1, 'timed', '2029-12-31T23:00:00Z'), now)).toBe('expiring');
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

describe('bmTargetKey', () => {
  it('changes with the talkgroup or slot and is empty without a BrandMeister target', () => {
    expect(bmTargetKey('bm', { id: '91', slot: 2 })).toBe('91/2');
    expect(bmTargetKey('bm', { id: '91', slot: 1 })).not.toBe(bmTargetKey('bm', { id: '91', slot: 2 }));
    expect(bmTargetKey('bm', { id: '9' })).toBe('9/');
    expect(bmTargetKey('bm', undefined)).toBe('');
    expect(bmTargetKey('bm', null)).toBe('');
    expect(bmTargetKey('ysf', { id: 'x' })).toBe('');
    expect(bmTargetKey(undefined, { id: '91' })).toBe('');
  });
});
