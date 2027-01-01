import test from 'node:test';
import assert from 'node:assert/strict';
import { oneListener, type TabChannel } from './listentabs.ts';
import { Booster, CEILING, backoff, SlowStep, within, meterTarget, level, listenURL, meterStep, parseFrame, ListenStats, Player, Resampler, Ring, wanted, hearText, NOVOC_TEXT } from './listen.ts';

function msg(slot: number, first: number, type = 1): ArrayBuffer {
  const b = new ArrayBuffer(322), v = new DataView(b);
  v.setUint8(0, type); v.setUint8(1, slot); v.setInt16(2, first, true); v.setInt16(320, -32768, true);
  return b;
}

test('listenURL', () => {
  assert.equal(listenURL({ protocol: 'http:', host: 'node.local:8080' }, 'a b', true), 'ws://node.local:8080/api/audio/listen?ticket=a%20b&rate=48000');
  assert.equal(listenURL({ protocol: 'https:', host: 'h' }, 't', true), 'wss://h/api/audio/listen?ticket=t&rate=48000');
  assert.equal(listenURL({ protocol: 'https:', host: 'h' }, 't', false), 'wss://h/api/audio/listen?ticket=t'); // HD in Listen off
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

test('parseFrame takes 48 kHz frames', () => {
  const b = new ArrayBuffer(2 + 1920), v = new DataView(b);
  v.setUint8(0, 7); v.setUint8(1, 1); v.setInt16(2, 16384, true); v.setInt16(2 + 2 * 959, -32768, true);
  const f = parseFrame(b)!;
  assert.deepEqual([f.slot, f.pcm.length, f.pcm[0], f.pcm[959]], [1, 960, 0.5, -1]);
  v.setUint8(0, 1); // the size of the other kind
  assert.equal(parseFrame(b), null);
  assert.equal(parseFrame(msg(1, 0, 7)), null);
});

test('wanted', () => {
  assert.ok(wanted(2, 2) && wanted(1, 1) && wanted(0, 0));
  assert.ok(!wanted(1, 2) && !wanted(2, 1)); // per-slot tiles: exact, no mixing
  assert.ok(!wanted(0, 2) && !wanted(0, 1)); // a frame of a one-timeslot mode is no per-slot tile's
  assert.ok(!wanted(0, -1) && !wanted(1, -1) && !wanted(2, -1)); // no tile bound (-1) plays nothing
  assert.ok(wanted(1, 0) && wanted(2, 0)); // the one tile plays whatever arrives
});

test('resampler is the same whatever the chunking', () => {
  const x = new Float32Array(160 * 10).map((_, i) => Math.sin(i / 7));
  for (const rate of [8000, 16000, 44100, 48000, 96000]) {
    const whole = new Resampler(rate).process(x);
    const r = new Resampler(rate);
    const parts: Float32Array[] = [];
    for (let i = 0; i < x.length; i += 160) parts.push(r.process(x.subarray(i, i + 160)));
    const joined = Float32Array.from(parts.flatMap((p) => [...p]));
    assert.equal(joined.length, whole.length);
    for (let i = 0; i < whole.length; i++) assert.ok(Math.abs(joined[i] - whole[i]) < 1e-6, `rate ${rate} sample ${i}`);
    assert.ok(Math.abs(whole.length - x.length * rate / 8000) <= 2);
  }
  assert.deepEqual([...new Resampler(8000).process(Float32Array.of(1, 2, 3))], [1, 2, 3]); // nothing to do
});

test('resampler from 48 kHz', () => {
  const tone = (hz: number) => new Float32Array(48000).map((_, i) => 0.5 * Math.sin(2 * Math.PI * hz * i / 48000));
  assert.deepEqual([...new Resampler(48000, 48000).process(Float32Array.of(1, 2, 3))], [1, 2, 3]);
  for (const rate of [44100, 96000]) for (const hz of [300, 3000, 10000, 15000]) {
    const y = new Resampler(rate, 48000).process(tone(hz));
    assert.ok(Math.abs(y.length - rate) <= 2, `${rate}: ${y.length}`);
    assert.ok(Math.abs(toneDb(y, hz, rate) - toneDb(tone(hz), hz, 48000)) < 0.5, `${rate}: ${hz} Hz`);
    if (rate === 96000) assert.ok(toneDb(y, 48000 - hz, rate) < -60, `${hz} Hz has an image`);
  }
  // A slow sound card (a Bluetooth headset): what it cannot carry does not fold down.
  const y = new Resampler(16000, 48000).process(tone(12000));
  assert.ok(toneDb(y, 4000, 16000) < -60, `folded: ${toneDb(y, 4000, 16000)}`);
});

test('player takes 8 and 48 kHz frames in one stream', () => {
  for (const rate of [44100, 48000]) {
    const p = new Player(rate);
    for (let i = 0; i < 10; i++) p.push(new Float32Array(160).fill(0.5));
    for (let i = 0; i < 10; i++) p.push(new Float32Array(960).fill(0.5));
    for (let i = 0; i < 5; i++) p.push(new Float32Array(160).fill(0.5));
    assert.ok(Math.abs(p.buffered - 0.5 * rate) <= 4, `${rate}: ${p.buffered}`); // 25 frames of 20 ms
  }
});

/** The level of hz in y (dB, 0 is a full-scale tone), away from its start. */
function toneDb(y: Float32Array, hz: number, rate: number): number {
  const from = rate / 10, n = rate / 2;
  let c = 0, s = 0;
  for (let i = 0; i < n; i++) {
    const w = 0.5 - 0.5 * Math.cos(2 * Math.PI * i / n), a = 2 * Math.PI * hz * i / rate;
    c += w * y[from + i] * Math.cos(a); s += w * y[from + i] * Math.sin(a);
  }
  return 20 * Math.log10(4 * Math.hypot(c, s) / n + 1e-9);
}

test('resampler keeps speech and adds no mirror tones', () => {
  for (const rate of [16000, 44100, 48000, 96000]) {
    for (const hz of [100, 300, 1000, 2000, 3000, 3400]) {
      const x = new Float32Array(8000).map((_, i) => 0.5 * Math.sin(2 * Math.PI * hz * i / 8000));
      const y = new Resampler(rate).process(x), want = toneDb(x, hz, 8000);
      assert.ok(Math.abs(toneDb(y, hz, rate) - want) < 0.5, `${rate}: ${hz} Hz at ${toneDb(y, hz, rate) - want} dB`);
      for (const image of [8000 - hz, 8000 + hz, 16000 - hz]) {
        if (image < rate / 2) assert.ok(toneDb(y, image, rate) - want < -60, `${rate}: ${hz} Hz has an image at ${image} Hz`);
      }
    }
  }
});

test('resampler keeps a steady level steady', () => {
  const y = new Resampler(44100).process(new Float32Array(1600).fill(0.5));
  for (let i = 500; i < y.length; i++) assert.ok(Math.abs(y[i] - 0.5) < 1e-5, `sample ${i}: ${y[i]}`);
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
  p.push(new Float32Array(1000).fill(0.5)); // under the 250 ms target
  p.pull(block);
  assert.ok(block.subarray(40).every((v) => v === 0)); // only the 5 ms fade of what was playing
  p.pull(block);
  assert.ok(block.every((v) => v === 0));
  p.push(new Float32Array(1500).fill(0.5));
  p.pull(block);
  assert.ok(block.some((v) => v > 0));
});

/** The largest jump between two samples. */
const jump = (a: number[]): number => a.reduce((m, v, i) => (i ? Math.max(m, Math.abs(v - a[i - 1])) : m), 0);

test('player never steps, whatever the size of the blocks', () => {
  for (const rate of [44100, 48000]) for (const size of [128, 256, 2048]) {
    const p = new Player(rate), block = new Float32Array(size), all: number[] = [];
    const run = (secs: number) => { for (let i = 0; i < secs * rate; i += size) { p.pull(block); all.push(...block); } };
    const tone = (secs: number) => { // it begins and ends softly, so every step is the player's
      const n = secs * 8000, x = new Float32Array(n).map((_, i) => 0.25 - 0.25 * Math.cos(Math.PI * Math.min(1, i / 160, (n - 1 - i) / 160)));
      for (let i = 0; i < n; i += 160) p.push(x.subarray(i, i + 160));
    };
    const steady = (what: string) => { assert.ok(jump(all) < 0.5 / (0.005 * rate) * 1.5 + 0.005, `${what} at ${rate}, blocks of ${size}: ${jump(all)}`); all.length = 0; };
    tone(0.4); run(0.1); steady('start');
    p.takeCounts();
    run(0.5); // runs dry
    assert.equal(p.takeCounts().underruns, 1);
    steady('underrun');
    tone(0.5); run(0.1); tone(0.5); run(0.1); // past the 600 ms max
    assert.equal(p.takeCounts().trims, 1);
    steady('trim');
    p.flush(); run(0.001); p.flush(); run(0.1); // the second one right after it
    steady('flush');
    assert.equal(p.buffered, 0);
  }
});

test('player plays out the end of a call and never joins it to the next one', () => {
  for (const size of [128, 1024]) {
    const p = new Player(8000), block = new Float32Array(size);
    const run = (secs: number) => { let peak = 0; for (let i = 0; i < secs * 8000; i += size) { p.pull(block); peak = Math.max(peak, ...block); } return peak; };
    p.push(new Float32Array(800).fill(0.5)); // 100 ms, and nothing more
    assert.equal(run(0.1), 0); // more may still come
    assert.equal(run(1), 0.5);
    assert.equal(p.buffered, 0);
    p.push(new Float32Array(2400).fill(0.25)); // the next call
    assert.equal(run(1), 0.25);
  }
});

test('player waits for the target while audio keeps coming', () => {
  const p = new Player(8000), block = new Float32Array(128);
  let first = -1;
  for (let ms = 0; ms < 400 && first < 0; ms += 16) {
    if (ms % 32 === 0) p.push(new Float32Array(256).fill(0.5));
    const had = p.buffered;
    p.pull(block);
    if (block.some((v) => v !== 0)) first = had;
  }
  assert.ok(first >= 2000, `started with ${first}`);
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
});

test('the meters glide', () => {
  const run = (from: number, to: number, ms: number, dt = 16) => { let l = from; for (let t = 0; t < ms; t += dt) l = meterStep(l, to, dt); return l; };
  assert.ok(meterStep(0, 1, 16) < 0.2); // no jump
  assert.ok(run(0, 1, 300) > 0.9); // but it is up soon after someone starts to talk
  assert.ok(run(1, 0, 100) > 0.7); // a gap between syllables hardly moves it
  assert.ok(run(1, 0, 1600) < 0.03); // and it empties after the call
  assert.ok(Math.abs(run(0, 1, 160, 16) - run(0, 1, 160, 40)) < 1e-9); // the same at any frame rate
  assert.equal(meterStep(0.5, 0.5, 100), 0.5);
});

test('backoff', () => {
  assert.deepEqual([0, 1, 2, 3, 4, 5, 9].map(backoff), [300, 300, 800, 1500, 3000, 5000, 5000]);
});

test('a step of starting Listen has a time limit', async () => {
  assert.equal(await within(Promise.resolve(7), 20, 'x'), 7);
  await assert.rejects(within(Promise.reject(new Error('no')), 20, 'x'), /^Error: no$/);
  await assert.rejects(within(new Promise(() => {}), 20, 'the ticket'), (e) => e instanceof SlowStep && /the ticket/.test(e.message));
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

test('hearText: the label of each state of the Listen button', () => {
  assert.equal(hearText({ noVoc: false, hear: false }), 'Play audio in this browser');
  assert.equal(hearText({ noVoc: false, hear: true }), 'Stop playing audio in this browser');
  assert.equal(hearText({ noVoc: true, hear: false }), NOVOC_TEXT);
  assert.equal(hearText({ noVoc: true, hear: true }), 'Stop playing audio in this browser'); // it can always be stopped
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

test('novocPopover: missing, not answering, declined', async () => {
  const { novocPopover, NOVOC_TEXT } = await import('./listen.ts');
  assert.equal(novocPopover(undefined).text, NOVOC_TEXT);
  for (const kind of ['usb', 'server']) assert.match(novocPopover({ kind }).text, /not answering/);
  assert.match(novocPopover({ kind: '', noVocoder: true }).text, /Listen needs a vocoder/);
});

test('Booster: quiet audio gets the whole boost, loud audio never passes the ceiling, 1 changes nothing', () => {
  const rate = 48000, look = Math.round(0.005 * rate), g = 10 ** (15 / 20);
  const run = (amp: (i: number) => number, boost: number) => {
    const x = Float32Array.from({ length: rate }, (_, i) => amp(i) * Math.sin(2 * Math.PI * 400 * i / rate)), y = x.slice(), b = new Booster(rate, boost);
    for (let i = 0; i < y.length; i += 128) b.process(y.subarray(i, i + 128));
    return { x, y, peak: y.reduce((m, v) => Math.max(m, Math.abs(v)), 0) };
  };
  const same = run(() => 0.5, 1), quiet = run(() => 0.1, g);
  for (let i = look; i < rate; i += 97) { assert.ok(Math.abs(same.y[i] - same.x[i - look]) < 1e-5); assert.ok(Math.abs(quiet.y[i] - g * quiet.x[i - look]) < 1e-4); }
  const loud = run((i) => (i % 9600 < 2400 ? 0.9 : 0.05), g); // bursts out of quiet
  assert.ok(loud.peak <= CEILING + 1e-4 && loud.peak > 0.85, String(loud.peak));
});

test('Booster: a new boost is followed without a step', () => {
  const b = new Booster(48000), x = new Float32Array(9600).fill(0.1);
  b.process(x.subarray(0, 4800)); b.boost = 4; b.process(x.subarray(4800));
  let step = 0; for (let i = 1000; i < x.length; i++) step = Math.max(step, Math.abs(x[i] - x[i - 1]));
  assert.ok(step < 0.001, String(step)); assert.ok(Math.abs(x[x.length - 1] - 0.4) < 0.01);
});
