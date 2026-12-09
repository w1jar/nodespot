import test from 'node:test';
import assert from 'node:assert/strict';
import { backoff, level, listenURL, loadVolume, meterStep, parseFrame, resample, saveVolume, VOLUME_KEY, wanted } from './listen.ts';

function msg(slot: number, first: number, type = 1): ArrayBuffer {
  const b = new ArrayBuffer(322), v = new DataView(b);
  v.setUint8(0, type); v.setUint8(1, slot); v.setInt16(2, first, true); v.setInt16(320, -32768, true);
  return b;
}

test('listenURL', () => {
  assert.equal(listenURL({ protocol: 'http:', host: 'node.local:8080' }, 'a b'), 'ws://node.local:8080/api/audio/listen?ticket=a%20b');
  assert.equal(listenURL({ protocol: 'https:', host: 'h' }, 't'), 'wss://h/api/audio/listen?ticket=t');
});

test('parseFrame', () => {
  const f = parseFrame(msg(2, 16384))!;
  assert.equal(f.slot, 2);
  assert.equal(f.pcm.length, 160);
  assert.equal(f.pcm[0], 0.5);
  assert.equal(f.pcm[159], -1);
  assert.equal(parseFrame(msg(0, 0, 9)), null);
  assert.equal(parseFrame(new ArrayBuffer(10)), null);
});

test('wanted', () => {
  assert.ok(wanted(0, 2) && wanted(2, 2) && wanted(1, 0));
  assert.ok(!wanted(1, 2));
});

test('resample', () => {
  const x = Float32Array.from({ length: 160 }, (_, i) => i / 160);
  assert.equal(resample(x, 8000, 0), x);
  const y = resample(x, 48000, 0);
  assert.equal(y.length, 960);
  for (let i = 1; i < y.length; i++) assert.ok(y[i] >= y[i - 1] - 1e-6, 'monotonic');
  const z = resample(Float32Array.of(1, 1, 1, 1), 16000, 0.5);
  assert.equal(z.length, 8);
  assert.ok(Math.abs(z[0] - 0.5) < 1e-6 && z[7] <= 1 + 1e-6);
});

test('level and meter', () => {
  assert.equal(level(new Float32Array(160)), 0);
  assert.equal(level(new Float32Array(160).fill(0.5)), 1);
  assert.equal(meterStep(0.2, 0.6), 0.6);
  assert.ok(meterStep(0.6, 0) < 0.6);
});

test('backoff', () => {
  assert.deepEqual([1, 2, 3, 6, 9].map(backoff), [1000, 2000, 4000, 15000, 15000]);
});

test('volume is remembered, bad values ignored', () => {
  const m = new Map<string, string>();
  const s = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  assert.equal(loadVolume(s), 0.8);
  saveVolume(0.3, s);
  assert.equal(loadVolume(s), 0.3);
  m.set(VOLUME_KEY, 'x');
  assert.equal(loadVolume(s), 0.8);
  m.set(VOLUME_KEY, '7');
  assert.equal(loadVolume(s), 1);
});
