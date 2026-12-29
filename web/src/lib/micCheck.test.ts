import test from 'node:test';
import assert from 'node:assert/strict';
import { applyMicGain, checkBlocked, clampGain, clipped, gainText, judge, loadMicPrefs, parseMicPrefs, saveMicPrefs, speechLevel, takeVerdict, GAIN_MAX } from './micCheck.ts';

const RATE = 8000;
/** A take: `speech` seconds of a tone at rms dBov, then `quiet` seconds of noise at noiseDb, repeated. */
function take(dbov: number, noiseDb: number, rounds = 4, speech = 0.8, quiet = 0.4): Float32Array[] {
  const out: Float32Array[] = [];
  let t = 0;
  for (let r = 0; r < rounds; r++) {
    for (const [sec, db] of [[speech, dbov], [quiet, noiseDb]] as const) {
      const a = Math.pow(10, db / 20) * Math.SQRT2, x = new Float32Array(Math.round(sec * RATE));
      for (let i = 0; i < x.length; i++, t++) x[i] = a * Math.sin((2 * Math.PI * 300 * t) / RATE) * (db === noiseDb && db !== dbov ? Math.sin(t * 7.1) : 1);
      out.push(x);
    }
  }
  return out;
}

test('speech level: the gated speech, not the silence', () => {
  const s = speechLevel(take(-30, -70), RATE);
  assert.ok(s && Math.abs(s.dbov + 30) < 0.5, JSON.stringify(s));
  assert.ok(s.activity > 0.6 && s.activity < 0.7);
  const n = speechLevel(take(-30, -48), RATE);
  assert.ok(n && Math.abs(n.dbov + 30) < 0.5, 'a noise floor 18 dB under the speech is gated too');
});

test('speech level: continuous speech and a very quiet voice', () => {
  const s = speechLevel(take(-45, -45, 1, 3, 0), RATE);
  assert.ok(s && Math.abs(s.dbov + 45) < 0.5);
  assert.ok(speechLevel(take(-62, -80), RATE) === null, 'under the -55 floor there is no speech');
});

test('speech level: nothing, silence and a blip are not speech', () => {
  assert.equal(speechLevel([], RATE), null);
  assert.equal(speechLevel([new Float32Array(RATE * 3)], RATE), null);
  assert.equal(speechLevel(take(-30, -70, 1, 0.2, 2), RATE), null);
});

test('speech level: the same at any block size and rate', () => {
  const one = take(-30, -70), all = new Float32Array(one.reduce((n, b) => n + b.length, 0));
  let o = 0; for (const b of one) { all.set(b, o); o += b.length; }
  const split: Float32Array[] = []; for (let i = 0; i < all.length; i += 333) split.push(all.slice(i, i + 333));
  assert.ok(Math.abs(speechLevel(split, RATE)!.dbov - speechLevel(one, RATE)!.dbov) < 0.1);
  const x = new Float32Array(48000 * 2).map((_, i) => 0.0316 * Math.SQRT2 * Math.sin(i * 0.05));
  assert.ok(Math.abs(speechLevel([x], 48000)!.dbov + 30) < 0.5);
});

test('judge, leveling on: good within 12 dB of the target, never too loud', () => {
  assert.deepEqual(judge(-22, 0), { kind: 'good', deltaDb: 0, text: 'Good', gainDb: 0, limited: false });
  assert.equal(judge(-21, 0).kind, 'good');
  assert.equal(judge(-34, 0).kind, 'good');
  assert.equal(judge(-10, 0).kind, 'good');
  assert.equal(judge(-3, 0).kind, 'good');
  const q = judge(-40, 2);
  assert.deepEqual([q.kind, q.deltaDb, q.text, q.gainDb], ['quiet', 18, 'Too quiet: raise by 18 dB', 12]);
  assert.equal(q.limited, true);
  assert.equal(judge(-35, 0, -25).kind, 'good');
  assert.equal(judge(-38, 0, -25).text, 'Too quiet: raise by 13 dB');
  assert.equal(judge(-38, 0, -25).kind, 'quiet');
  assert.equal(judge(-37, 0, -25).kind, 'good');
});

test('judge, leveling on: clipping peaks warn', () => {
  const c = judge(-22, 3, -22, true, true);
  assert.deepEqual([c.kind, c.text, c.gainDb], ['clip', 'Peaks are clipping: lower by 6 dB', -3]);
  assert.equal(judge(-22, 0, -22, false, true).kind, 'clip');
});

test('clipped: a sample at full scale', () => {
  assert.equal(clipped([Float32Array.of(0.5, -0.99)]), true);
  assert.equal(clipped([Float32Array.of(0.5, -0.9)]), false);
});

test('judge, leveling off: against the target within 3 dB', () => {
  assert.equal(judge(-22, 0, -22, false).kind, 'good');
  assert.equal(judge(-24.9, 0, -22, false).kind, 'good');
  assert.equal(judge(-19.5, 0, -22, false).kind, 'good');
  const q = judge(-30.2, 2, -22, false);
  assert.deepEqual([q.kind, q.deltaDb, q.text, q.gainDb], ['quiet', 8, 'Too quiet: raise by 8 dB', 10]);
  const l = judge(-14, -3, -22, false);
  assert.deepEqual([l.kind, l.deltaDb, l.text, l.gainDb], ['loud', -8, 'Too loud: lower by 8 dB', -11]);
  assert.equal(judge(-50, 5, -22, false).limited, true);
  assert.equal(judge(0, -10, -22, false).gainDb, -12);
});

test('mic gain: unity untouched, boost never clips', () => {
  const x = Float32Array.from([0.1, -0.2, 0.5]);
  assert.equal(applyMicGain(x, 0), x); assert.deepEqual([...x], [Float32Array.of(0.1)[0], Float32Array.of(-0.2)[0], 0.5]);
  const y = applyMicGain(Float32Array.from([0.05, -0.05]), 6);
  assert.ok(Math.abs(y[0] - 0.05 * 1.9953) < 1e-4 && y[1] < 0);
  const z = applyMicGain(Float32Array.from([1, -1, 0.9, 0.7]), 12);
  for (const v of z) assert.ok(Math.abs(v) <= 1);
  assert.ok(z[0] >= z[2] && z[2] >= z[3] && z[3] > 0.9, 'monotonic');
  const d = applyMicGain(Float32Array.of(0.4), -12);
  assert.ok(Math.abs(d[0] - 0.4 * 0.2512) < 1e-4);
});

test('prefs: parsed and clamped, defaults when unusable', () => {
  assert.deepEqual(parseMicPrefs(null), { autoGain: true, gainDb: 0 });
  assert.deepEqual(parseMicPrefs('nope'), { autoGain: true, gainDb: 0 });
  assert.deepEqual(parseMicPrefs('[1]'), { autoGain: true, gainDb: 0 });
  assert.deepEqual(parseMicPrefs('{"autoGain":false,"gainDb":40}'), { autoGain: false, gainDb: 12 });
  assert.deepEqual(parseMicPrefs('{"autoGain":"x","gainDb":-3.4}'), { autoGain: true, gainDb: -3 });
  assert.equal(clampGain(NaN), 0);
  assert.equal(gainText(6), '+6 dB'); assert.equal(gainText(0), '0 dB'); assert.equal(gainText(-4), '-4 dB');
});

test('prefs: saved per browser; what is no longer one is dropped', () => {
  const store: Record<string, string> = {};
  (globalThis as any).localStorage = { getItem: (k: string) => store[k] ?? null, setItem: (k: string, v: string) => { store[k] = v; } };
  try {
    saveMicPrefs({ autoGain: false, gainDb: 3 });
    assert.deepEqual(loadMicPrefs(), { autoGain: false, gainDb: 3 });
  } finally { delete (globalThis as any).localStorage; }
  assert.deepEqual(parseMicPrefs('{"autoGain":false,"gainDb":3,"touchHold":true}'), { autoGain: false, gainDb: 3 });
});

test('check blocked: the push-to-talk messages', () => {
  assert.equal(checkBlocked({ secure: true, hasMedia: true, micDenied: false }), '');
  assert.equal(checkBlocked({ secure: false, hasMedia: true, micDenied: false }), 'PTT needs HTTPS');
  assert.match(checkBlocked({ secure: true, hasMedia: false, micDenied: false }), /cannot use a microphone/);
  assert.match(checkBlocked({ secure: true, hasMedia: true, micDenied: true }), /Microphone blocked/);
});

test('the take verdict: with the level set by hand the node does not level, and the fix reaches further', () => {
  const take = { speech: { dbov: -46, activity: 0.6, seconds: 3 }, clip: false, gainDb: 6 };
  assert.equal(takeVerdict(take, -22, true, false)?.gainDb, GAIN_MAX);
  assert.equal(takeVerdict(take, -22, true, true)?.gainDb, 30);
  assert.equal(takeVerdict({ ...take, speech: { ...take.speech, dbov: -30 } }, -22, true, false)?.kind, 'good');
  assert.equal(takeVerdict({ ...take, speech: { ...take.speech, dbov: -30 } }, -22, true, true)?.kind, 'quiet');
  assert.equal(takeVerdict({ ...take, speech: null }, -22, true, true), null);
  assert.equal(takeVerdict(null, -22, true, true), null);
});
