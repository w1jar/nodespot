import test from 'node:test';
import assert from 'node:assert/strict';
import { oneListener, type TabChannel } from './listentabs.ts';
import { backoff, meterTarget, decay, level, listenURL, meterStep, parseFrame, ListenStats, Player, Resampler, Ring, wanted, parseSaved, hearText, NOVOC_TEXT, clampLevel, parseVolume } from './listen.ts';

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
  assert.ok(wanted(2, 2) && wanted(1, 1) && wanted(0, 0));
  assert.ok(!wanted(1, 2) && !wanted(2, 1)); // per-slot tiles: exact, no mixing
  assert.ok(!wanted(0, 2) && !wanted(0, 1)); // a frame of a one-timeslot mode is no per-slot tile's
  assert.ok(!wanted(0, -1) && !wanted(1, -1) && !wanted(2, -1)); // Auto Listen with no tile bound (-1) plays nothing
  assert.ok(wanted(1, 0) && wanted(2, 0)); // the one tile plays whatever arrives
});

test('resampler is the same whatever the chunking', () => {
  const x = new Float32Array(160 * 10).map((_, i) => Math.sin(i / 7));
  for (const rate of [8000, 44100, 48000]) {
    const whole = new Resampler(rate).process(x);
    const r = new Resampler(rate);
    const parts: Float32Array[] = [];
    for (let i = 0; i < x.length; i += 160) parts.push(r.process(x.subarray(i, i + 160)));
    const joined = Float32Array.from(parts.flatMap((p) => [...p]));
    assert.equal(joined.length, whole.length);
    for (let i = 0; i < whole.length; i++) assert.ok(Math.abs(joined[i] - whole[i]) < 1e-6, `rate ${rate} sample ${i}`);
    assert.ok(Math.abs(whole.length - x.length * rate / 8000) <= 2);
  }
  assert.deepEqual([...new Resampler(8000).process(Float32Array.of(1, 2, 3))], [1, 1, 2]); // one sample of delay;
});

test('ring', () => {
  const r = new Ring(4);
  r.write(Float32Array.of(1, 2, 3));
  const o = new Float32Array(4);
  r.read(o, 2);
  assert.deepEqual([...o.subarray(0, 2)], [1, 2]);
  r.write(Float32Array.of(4, 5, 6, 7)); // does not fit: the oldest goes
  assert.equal(r.length, 4);
  r.read(o, 4);
  assert.deepEqual([...o], [4, 5, 6, 7]);
});

test('player starts at the target, fades on underrun and never steps', () => {
  const rate = 8000, p = new Player(rate);
  const block = new Float32Array(256);
  p.pull(block);
  assert.ok(block.every((v) => v === 0)); // nothing buffered: silence
  const tone = (n: number) => new Float32Array(n).fill(0.5);
  p.push(tone(1000)); // less than the 250 ms target (2000)
  p.pull(block);
  assert.ok(block.every((v) => v === 0));
  p.push(tone(1500));
  const all: number[] = [];
  for (let i = 0; i < 20; i++) { p.pull(block); all.push(...block); } // 2500 samples in, 5120 pulled: it runs dry
  let maxStep = 0;
  for (let i = 1; i < all.length; i++) maxStep = Math.max(maxStep, Math.abs(all[i] - all[i - 1]));
  assert.ok(maxStep < 0.5 / 39, `step ${maxStep}`); // a 5 ms ramp (40 samples) at most
  assert.ok(all[0] < 0.05);
  assert.equal(all[all.length - 1], 0);
  assert.ok(Math.max(...all) === 0.5);
});

test('player flush drops the buffer and waits for the target again', () => {
  const p = new Player(8000), block = new Float32Array(256);
  p.push(new Float32Array(3000).fill(0.5));
  p.pull(block);
  assert.ok(p.buffered > 0);
  p.flush();
  assert.equal(p.buffered, 0);
  p.pull(block);
  assert.ok(block.every((v) => v === 0));
  p.push(new Float32Array(1000).fill(0.5)); // under the 250 ms target
  p.pull(block);
  assert.ok(block.every((v) => v === 0));
  p.push(new Float32Array(1500).fill(0.5));
  p.pull(block);
  assert.ok(block.some((v) => v > 0));
});

test('player trims an overrun', () => {
  const p = new Player(8000), block = new Float32Array(256);
  p.push(new Float32Array(1600).fill(0.5));
  p.pull(block);
  p.push(new Float32Array(8000).fill(0.5)); // over 600 ms
  p.pull(block);
  assert.ok(p.buffered <= 2000 + 256 + 50);
});

test('level and meter', () => {
  assert.equal(level(new Float32Array(160)), 0);
  assert.equal(level(new Float32Array(160).fill(0.5)), 1);
  assert.ok(Math.abs(level(new Float32Array(160).fill(0.0316228)) - 0.5) < 0.01); // -30 dBFS
  assert.equal(level(new Float32Array(160).fill(0.001)), 0);
  assert.equal(meterTarget([0.1, 0.9, 0.2, 0.3]), 0.3);
  assert.equal(meterTarget([]), 0);
  assert.equal(meterStep(0.2, 0.6), 0.6);
  assert.ok(meterStep(0.6, 0) < 0.6);
});

test('backoff', () => {
  assert.deepEqual([1, 2, 3, 6, 9].map(backoff), [1000, 2000, 4000, 15000, 15000]);
});


test('meter falls by the time elapsed', () => {
  assert.equal(decay(0.2, 0.6, 16), 0.6); // rises at once
  let b = 1;
  for (let t = 0; t < 300; t += 16) b = decay(b, 0, 16);
  assert.ok(b < 0.05, `${b}`); // about 150 ms to the floor
  assert.ok(decay(1, 0, 16) < 1 && decay(1, 0, 16) > 0.8);
  assert.equal(decay(0.5, 0.5, 100), 0.5);
});

test('the meter follows what the player plays, and go quiet when it runs dry', () => {
  const p = new Player(8000), block = new Float32Array(160 * 4);
  p.push(new Float32Array(2400).fill(0.3));
  p.pull(block);
  assert.ok(Math.max(...p.played) > 0.5);
  for (let i = 0; i < 20; i++) p.pull(block); // the buffer runs dry
  assert.equal(meterTarget(p.played), 0);
});

test('listen stats count before the filter and reset', () => {
  const s = new ListenStats();
  for (let i = 0; i < 100; i++) s.recv(1);
  for (let i = 0; i < 50; i++) s.recv(2);
  s.recv(0);
  s.recv(7);
  const line = s.line(48000, 5, { underruns: 2, trims: 1, playedSamples: 48000 * 5 * 0.5 }, 24000);
  assert.equal(line, 'listen stats: rate=48000 rx/s slot0=0 slot1=20 slot2=10 other=0 played/s=25 underruns=2 trims=1 buffered=500ms');
  assert.deepEqual(s.rx, [0, 0, 0]);
  assert.equal(s.other, 0);
});

test('player counts underruns and trims', () => {
  const p = new Player(8000), block = new Float32Array(256);
  p.push(new Float32Array(2500).fill(0.5));
  for (let i = 0; i < 20; i++) p.pull(block); // runs dry once
  let c = p.takeCounts();
  assert.equal(c.underruns, 1);
  assert.equal(c.trims, 0);
  assert.equal(c.playedSamples, 2500);
  p.push(new Float32Array(6000).fill(0.5)); // past the 600 ms max
  p.pull(block);
  c = p.takeCounts();
  assert.equal(c.trims, 1);
  assert.equal(p.takeCounts().trims, 0);
});

test('parseSaved: only 0, 1 or 2 is a saved tile', () => {
  assert.equal(parseSaved('0'), 0);
  assert.equal(parseSaved('1'), 1);
  assert.equal(parseSaved('2'), 2);
  for (const bad of [null, undefined, '', '3', '-1', '1.5', 'x', ' 1', '01']) assert.equal(parseSaved(bad), -1, String(bad));
});

test('hearText: the label of each state of the Listen button', () => {
  assert.equal(hearText({ noVoc: false, hear: false, resume: false }), 'Play audio in this browser');
  assert.equal(hearText({ noVoc: false, hear: true, resume: false }), 'Stop playing audio in this browser');
  assert.equal(hearText({ noVoc: false, hear: false, resume: true }), 'Tap to resume listening');
  assert.equal(hearText({ noVoc: true, hear: false, resume: true }), NOVOC_TEXT);
});

test('oneListener: another tab starting Listen stops this tab', () => {
  const ch: TabChannel = { postMessage() {}, onmessage: null };
  let stopped = 0;
  oneListener(ch, 'me', () => true, () => stopped++);
  ch.onmessage!({ data: { id: 'other' } });
  assert.equal(stopped, 1);
});

test('oneListener: own message is ignored, not listening does nothing, announce posts the id', () => {
  const sent: unknown[] = [];
  const ch: TabChannel = { postMessage: (m) => sent.push(m), onmessage: null };
  let stopped = 0, on = true;
  const announce = oneListener(ch, 'me', () => on, () => stopped++);
  ch.onmessage!({ data: { id: 'me' } });
  ch.onmessage!({ data: 'junk' });
  on = false;
  ch.onmessage!({ data: { id: 'other' } });
  assert.equal(stopped, 0);
  announce();
  assert.deepEqual(sent, [{ id: 'me' }]);
  assert.doesNotThrow(() => oneListener(null, 'me', () => true, () => {})());
});

test('clampLevel / parseVolume', () => {
  assert.equal(clampLevel(0.4), 0.4);
  assert.equal(clampLevel(-1), 0);
  assert.equal(clampLevel(7), 1);
  assert.equal(clampLevel(NaN), 1);
  assert.equal(clampLevel('0.5'), 1);
  assert.deepEqual(parseVolume(null), { level: 1, muted: false });
  assert.deepEqual(parseVolume('nope'), { level: 1, muted: false });
  assert.deepEqual(parseVolume('{"level":0.3,"muted":true}'), { level: 0.3, muted: true });
  assert.deepEqual(parseVolume('{"level":9,"muted":"yes"}'), { level: 1, muted: false });
  assert.deepEqual(parseVolume('{"muted":true}'), { level: 1, muted: true });
});
