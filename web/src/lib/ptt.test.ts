import { test } from 'node:test';
import assert from 'node:assert/strict';
import { WHY_TEXT, availability, countdown, Downsampler, Framer, keyMsg, micLevel, listenKeyTarget, parseState, pressText, escStopsListen, spaceAct, spaceIgnored, spaceTarget, talkFace, talkKeys, unkeyMsg } from './ptt.ts';

const sine = (hz: number, rate: number, secs: number) => Float32Array.from({ length: Math.round(rate * secs) }, (_, i) => 0.5 * Math.sin((2 * Math.PI * hz * i) / rate));
const rms = (a: Float32Array, skip = 200) => { let s = 0; for (let i = skip; i < a.length - skip; i++) s += a[i] * a[i]; return Math.sqrt(s / (a.length - 2 * skip)); };

test('a 1 kHz tone passes the downsampler, from 48 and 44.1 kHz', () => {
  for (const rate of [48000, 44100, 16000]) {
    const out = new Downsampler(rate).process(sine(1000, rate, 1));
    assert.ok(Math.abs(out.length - 8000) <= 24, `${rate}: ${out.length}`);
    assert.ok(Math.abs(rms(out) / (0.5 / Math.SQRT2) - 1) < 0.03, `${rate}: ${rms(out)}`);
  }
});

test('tones above the band are attenuated instead of folding down', () => {
  const ref = 0.5 / Math.SQRT2;
  assert.ok(rms(new Downsampler(48000).process(sine(4000, 48000, 1))) < 0.2 * ref);
  assert.ok(rms(new Downsampler(48000).process(sine(6000, 48000, 1))) < 0.01 * ref);
  assert.ok(rms(new Downsampler(48000).process(sine(12000, 48000, 1))) < 0.01 * ref);
});

test('the downsampler gives the same output for any split of the input', () => {
  const x = sine(700, 48000, 0.3), a = new Downsampler(48000), b = new Downsampler(48000);
  const whole = a.process(x);
  const parts = [b.process(x.subarray(0, 1000)), b.process(x.subarray(1000, 1001)), b.process(x.subarray(1001))];
  const joined = Float32Array.from(parts.flatMap((p) => [...p]));
  assert.equal(joined.length, whole.length);
  for (let i = 0; i < whole.length; i++) assert.ok(Math.abs(joined[i] - whole[i]) < 1e-6);
});

test('at 48 kHz the microphone keeps its bandwidth', () => {
  const ref = 0.5 / Math.SQRT2;
  const same = sine(9000, 48000, 0.1);
  assert.deepEqual(new Downsampler(48000, 48000).process(same), same);
  for (const [rate, hz] of [[44100, 9000], [44100, 15000], [16000, 5000]]) {
    const out = new Downsampler(rate, 48000).process(sine(hz, rate, 1));
    assert.ok(Math.abs(out.length - 48000) <= 60, `${rate}: ${out.length}`);
    assert.ok(Math.abs(rms(out) / ref - 1) < 0.03, `${rate}, ${hz} Hz: ${rms(out) / ref}`);
  }
});

test('the framer makes 1922 byte messages of 960 samples at 48 kHz', () => {
  const f = new Framer(1, 48000);
  assert.equal(f.push(new Float32Array(959)).length, 0);
  const [m] = f.push(Float32Array.of(0.5));
  assert.deepEqual([m.length, m[0], m[1]], [1922, 8, 1]);
  assert.equal(new DataView(m.buffer).getInt16(2 + 2 * 959, true), 16384);
});

test('the framer makes 322 byte messages of 160 samples', () => {
  const f = new Framer(2);
  assert.equal(f.push(new Float32Array(100)).length, 0);
  const m = f.push(Float32Array.from({ length: 230 }, (_, i) => 0));
  assert.equal(m.length, 2);
  assert.equal(m[0].length, 322);
  assert.equal(m[0][0], 2);
  assert.equal(m[0][1], 2);
  assert.equal(new DataView(m[1].buffer).getInt16(2, true), 0);
  assert.equal(f.push(new Float32Array(150)).length, 1);
});

test('the framer clips and writes little endian', () => {
  const f = new Framer(1);
  const p = new Float32Array(160); p[0] = 1; p[1] = -1; p[2] = 3; p[3] = 0.5;
  const [m] = f.push(p);
  assert.deepEqual([...m.subarray(0, 8)], [2, 1, 0xff, 0x7f, 0x01, 0x80, 0xff, 0x7f]);
  assert.equal(new DataView(m.buffer).getInt16(8, true), 16384);
});

test('key and unkey messages', () => {
  assert.deepEqual([...keyMsg(2)], [3, 2]);
  assert.deepEqual([...unkeyMsg(0)], [4, 0]);
});

test('state messages parse, and anything else is ignored', () => {
  assert.deepEqual(parseState('{"ptt":"tx","slot":1,"talker":"N0CALL","left":172}'), { ptt: 'tx', slot: 1, talker: 'N0CALL', left: 172 });
  assert.deepEqual(parseState('{"ptt":"denied","slot":2,"why":"vocoder"}'), { ptt: 'denied', slot: 2, why: 'vocoder' });
  assert.deepEqual(parseState('{"ptt":"denied","slot":2,"why":"pinned"}'), { ptt: 'denied', slot: 2, why: 'pinned' });
  assert.deepEqual(parseState('{"ptt":"tx","slot":0,"left":172,"rate":48000}'), { ptt: 'tx', slot: 0, left: 172, rate: 48000 });
  assert.equal(parseState('nope'), null);
  assert.equal(parseState('{"ptt":"weird"}'), null);
  assert.equal(parseState(new ArrayBuffer(4)), null);
  assert.equal(parseState('[1]'), null);
});

test('countdown reads m:ss', () => {
  assert.equal(countdown(172), '2:52');
  assert.equal(countdown(5), '0:05');
  assert.equal(countdown(-3), '0:00');
});

const ok = { enabled: true, secure: true, hasMedia: true, listening: true, armed: true, micDenied: false, busy: null, server: null, keyed: false };
test('availability: idle, busy, tx and unavailable', () => {
  assert.equal(availability(ok).state, 'idle');
  assert.deepEqual(availability({ ...ok, busy: 'N1CALL' }), { state: 'busy', talker: 'N1CALL', reason: 'Busy: N1CALL is talking' });
  assert.equal(availability({ ...ok, busy: '' }).reason, 'Busy: someone is talking');
  assert.equal(availability({ ...ok, keyed: true }).state, 'tx');
  assert.equal(availability({ ...ok, server: { ptt: 'tx', slot: 1, left: 100 } }).state, 'tx');
  assert.equal(availability({ ...ok, server: { ptt: 'busy', slot: 1, talker: 'Web' }, keyed: true }).talker, 'Web');
  assert.equal(availability({ ...ok, server: { ptt: 'denied', slot: 1, why: 'vocoder' } }).why, 'vocoder');
  // The AMBE chip pinned to the other timeslot: its own reason, which says how to free it.
  const pin = availability({ ...ok, server: { ptt: 'denied', slot: 2, why: 'pinned' } });
  assert.equal(pin.why, 'pinned');
  assert.equal(pin.state, 'unavailable');
  assert.match(pin.reason ?? '', /pinned to the other timeslot/);
  assert.equal(availability({ ...ok, server: { ptt: 'timeout', slot: 1 }, keyed: true }).why, 'timeout');
});
test('availability: a plain http page says PTT needs HTTPS before anything else', () => {
  const a = availability({ ...ok, secure: false, hasMedia: false, micDenied: true, busy: 'X' });
  assert.deepEqual([a.state, a.reason, a.why], ['unavailable', 'PTT needs HTTPS', 'https']);
  assert.equal(availability({ ...ok, hasMedia: false }).why, 'media');
  assert.equal(availability({ ...ok, micDenied: true, busy: 'X' }).why, 'mic');
});

test('availability: PTT stays disabled until Listen is on for the tile', () => {
  const a = availability({ ...ok, listening: false });
  assert.deepEqual([a.state, a.reason, a.why], ['unavailable', 'Turn on Listen first', 'listen']);
  assert.equal(availability({ ...ok, listening: false, busy: 'X' }).why, 'listen');
  assert.equal(availability({ ...ok, listening: false, secure: false }).why, 'https');
});

test('availability: under Auto Listen PTT needs Enable PTT, with its own reason', () => {
  const a = availability({ ...ok, armed: false });
  assert.deepEqual([a.state, a.reason, a.why], ['unavailable', 'Enable PTT in the header first', 'arm']);
  assert.equal(availability({ ...ok, armed: false, listening: false }).why, 'listen'); // no Listen on the tile beats "not armed"
  assert.equal(availability({ ...ok, armed: false, secure: false }).why, 'https');
  assert.equal(availability({ ...ok, armed: false, micDenied: true }).why, 'arm'); // armed is checked right after listening
});

test('the switch off beats HTTPS and Listen, and says where to turn it on', () => {
  const a = availability({ ...ok, enabled: false, secure: false, listening: false });
  assert.deepEqual([a.state, a.why], ['unavailable', 'off']);
  assert.equal(a.reason, 'Push-to-talk from the browser is off. Turn it on in Settings, Sound.');
  assert.equal(availability({ ...ok, secure: false, listening: false }).why, 'https');
  assert.equal(availability({ ...ok, server: { ptt: 'denied', slot: 1, why: 'disabled' } }).reason, WHY_TEXT.disabled);
  assert.equal(availability({ ...ok, server: { ptt: 'denied', slot: 2, why: 'target' } }).reason, 'Pick a talkgroup to talk on. Statics are listen-only.');
});

test('mic level', () => {
  assert.equal(micLevel(new Float32Array(100)), 0);
  assert.equal(micLevel(new Float32Array(100).fill(0.5)), 1);
});

test('Space is ignored in fields, with a dialog open and with a modifier, not on a button', () => {
  const e = {};
  assert.equal(spaceIgnored({ tagName: 'INPUT' }, false, e), true);
  assert.equal(spaceIgnored({ tagName: 'textarea' }, false, e), true);
  assert.equal(spaceIgnored({ tagName: 'SELECT' }, false, e), true);
  assert.equal(spaceIgnored({ tagName: 'DIV', isContentEditable: true }, false, e), true);
  assert.equal(spaceIgnored({ tagName: 'BUTTON' }, false, e), false);
  assert.equal(spaceIgnored({ tagName: 'BODY' }, false, e), false);
  assert.equal(spaceIgnored(null, false, e), false);
  assert.equal(spaceIgnored({ tagName: 'BODY' }, true, e), true);
  assert.equal(spaceIgnored({ tagName: 'BODY' }, false, { ctrlKey: true }), true);
});

test('Space keys only the tile whose Listen plays', () => {
  assert.equal(spaceTarget([1, 2], 2), 2);
  assert.equal(spaceTarget([1, 2], -1), -1);
  assert.equal(spaceTarget([0], -1), -1);
  assert.equal(spaceTarget([1], -1), -1);
  assert.equal(spaceTarget([0], 0), 0);
  assert.equal(spaceTarget([1, 2], 0), -1);
  assert.equal(spaceTarget([], -1), -1);
});

test('1 and 2 pick the TS1 and TS2 tile; one tile answers to both; numpad counts', () => {
  assert.equal(listenKeyTarget({ key: '1' }, [1, 2]), 1);
  assert.equal(listenKeyTarget({ key: '2' }, [1, 2]), 2);
  assert.equal(listenKeyTarget({ key: '3' }, [1, 2]), -1);
  assert.equal(listenKeyTarget({ key: 'a' }, [1, 2]), -1);
  assert.equal(listenKeyTarget({ key: '1' }, [2]), 2);
  assert.equal(listenKeyTarget({ key: '2' }, [0]), 0);
  assert.equal(listenKeyTarget({ key: '3' }, [0]), -1);
  assert.equal(listenKeyTarget({ key: 'End', code: 'Numpad1' }, [1, 2]), 1);
  assert.equal(listenKeyTarget({ key: 'ArrowDown', code: 'Numpad2' }, [1, 2]), 2);
  assert.equal(listenKeyTarget({ key: '2' }, [1]), 1);
  assert.equal(listenKeyTarget({ key: '1' }, []), -1);
});

test('escStopsListen: Esc stops Listen only when nothing else wants the key', () => {
  const btn = { tagName: 'BUTTON' }, esc = { key: 'Escape' };
  assert.equal(escStopsListen(esc, btn, true, false), true);
  assert.equal(escStopsListen(esc, null, true, false), true);
  assert.equal(escStopsListen(esc, btn, false, false), false, 'not listening');
  assert.equal(escStopsListen(esc, btn, true, true), false, 'a dialog or menu is open');
  assert.equal(escStopsListen({ key: 'Escape', defaultPrevented: true }, btn, true, false), false, 'a drag cancel took it');
  assert.equal(escStopsListen({ key: 'Escape', repeat: true }, btn, true, false), false);
  assert.equal(escStopsListen({ key: 'Escape', ctrlKey: true }, btn, true, false), false);
  assert.equal(escStopsListen(esc, { tagName: 'INPUT' }, true, false), false, 'typing in a field');
  assert.equal(escStopsListen(esc, { tagName: 'DIV', isContentEditable: true }, true, false), false);
  assert.equal(escStopsListen({ key: 'Enter' }, btn, true, false), false);
});

test('the map talk button: arming comes first, whatever armed the Dashboard', () => {
  const base = { enabled: true, secure: true, hasMedia: true, micDenied: false, listening: true, armed: true, busy: null, server: null, keyed: false };
  const face = (a: Partial<Parameters<typeof availability>[0]>, i: Partial<Parameters<typeof talkFace>[1]> = {}) => talkFace(availability({ ...base, ...a }), { listenOn: true, tile: true, armed: true, ...i });
  assert.equal(face({}).face, 'ready');
  assert.equal(face({ armed: false }, { armed: false }).face, 'arm');
  assert.equal(face({}, { armed: false }).face, 'arm'); // Listen started on the Dashboard's tile: ready there, not here
  assert.equal(face({ busy: 'N0CALL' }, { armed: false }).face, 'arm');
  assert.deepEqual(face({ listening: false }, { listenOn: false, armed: false }), { face: 'off', why: 'Turn on Listen to talk' });
  assert.equal(face({ listening: false }).face, 'off'); // Listen has no tile yet
  assert.equal(face({}, { tile: false }).face, 'off');
  assert.deepEqual(face({ secure: false }, { listenOn: false, armed: false }), { face: 'off', why: 'PTT needs HTTPS' });
  assert.deepEqual(face({ busy: 'N0CALL' }), { face: 'busy', why: 'Busy: N0CALL is talking' });
  assert.equal(face({ keyed: true }).face, 'tx');
  assert.equal(face({ server: { ptt: 'denied', slot: 0, why: 'target' } }).face, 'refused');
  assert.equal(face({ server: { ptt: 'timeout', slot: 0 } }).face, 'refused');
  assert.equal(face({ micDenied: true }).face, 'refused');
});

test('a press that cannot talk says why, unless the button has a note for it', () => {
  assert.equal(pressText(availability(ok)), '');
  assert.equal(pressText(availability({ ...ok, keyed: true })), '');
  assert.equal(pressText(availability({ ...ok, busy: 'N0CALL' })), 'Busy: N0CALL is talking');
  assert.equal(pressText(availability({ ...ok, listening: false })), 'Turn on Listen first');
  assert.equal(pressText(availability({ ...ok, armed: false })), 'Enable PTT in the header first');
  assert.equal(pressText(availability({ ...ok, micDenied: true })), ''); // its note opens
});

test('Hold to Talk and SPACE always holds', () => {
  assert.deepEqual(talkKeys({}), { button: false, space: true });
  assert.deepEqual(talkKeys({ holdToTalk: false, spaceHolds: false }), { button: false, space: false });
  assert.deepEqual(talkKeys({ holdToTalk: true, spaceHolds: false }), { button: true, space: true });
});

test('Space: held, or one press to start and one to stop', () => {
  const down = { up: false, repeat: false }, again = { up: false, repeat: true }, up = { up: true, repeat: false };
  for (const hold of [true, false]) {
    assert.equal(spaceAct(down, { hold, on: false, down: false }), 'start');
    assert.equal(spaceAct(again, { hold, on: true, down: hold }), '');
  }
  assert.equal(spaceAct(up, { hold: true, on: true, down: true }), 'stop');
  assert.equal(spaceAct(up, { hold: false, on: true, down: false }), '');
  assert.equal(spaceAct(down, { hold: false, on: true, down: false }), 'stop');
  // Started by a click: Space takes it over, and letting go of Space stops it.
  assert.equal(spaceAct(down, { hold: true, on: true, down: false }), 'take');
  // The switch changed while Space was held: letting go still stops.
  assert.equal(spaceAct(up, { hold: false, on: true, down: true }), 'stop');
});
