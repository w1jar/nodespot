import { test } from 'node:test';
import assert from 'node:assert/strict';
import { hideHeard, noteTarget, tileKey, type TileMemory } from './tilelast.ts';
import { slotHalves } from './nowcalling.ts';
import type { NowCall, NowCalling } from './types';

const call = (id: string, over: Partial<NowCall> = {}): NowCall => ({ id, kind: 'bm', call: id.toUpperCase(), start: '2026-11-21T10:00:00Z', end: '2026-11-21T10:00:05Z', active: false, slot: 1, ...over });
const nc = (...recent: NowCall[]): NowCalling => ({ current: null, recent });
const lastId = (n: NowCalling | null, mem: TileMemory | undefined) => slotHalves(hideHeard(n, mem))[0]?.last?.id;

test('switching the talkgroup clears the last heard', () => {
  let n = nc(call('a')), mem = noteTarget(undefined, tileKey('bm', '91'), n);
  assert.equal(lastId(n, mem), 'a');
  mem = noteTarget(mem, tileKey('bm', '31257'), n);
  assert.equal(lastId(n, mem), undefined);
});

test('switching the mode clears it', () => {
  const n = nc(call('a')), mem = noteTarget(noteTarget(undefined, tileKey('bm', '91'), n), tileKey('ysf', '91'), n);
  assert.equal(lastId(n, mem), undefined);
});

test('a reconnect to the same target keeps it, also after a disconnect', () => {
  const n = nc(call('a'));
  let mem = noteTarget(undefined, tileKey('bm', '91'), n);
  mem = noteTarget(mem, tileKey('bm', ''), n);
  mem = noteTarget(mem, tileKey('bm', '91'), n);
  assert.equal(lastId(n, mem), 'a');
});

test('a disconnect then another target clears it', () => {
  const n = nc(call('a'));
  let mem = noteTarget(undefined, tileKey('bm', '91'), n);
  mem = noteTarget(mem, tileKey('bm', undefined), n);
  mem = noteTarget(mem, tileKey('bm', '9'), n);
  assert.equal(lastId(n, mem), undefined);
});

test('a new caller after the switch shows normally', () => {
  let mem = noteTarget(noteTarget(undefined, tileKey('bm', '91'), nc(call('a'))), tileKey('bm', '9'), nc(call('a')));
  const n = nc(call('b'), call('a'));
  assert.equal(lastId(n, mem), 'b');
});
