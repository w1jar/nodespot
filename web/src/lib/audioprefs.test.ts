import test from 'node:test';
import assert from 'node:assert/strict';
import { clampManual, clampVolume, defaultAudioPrefs, deviceChoices, devicesHidden, gainKind, handVerdict, levelTargets, loadAudioPrefs, parseAudioPrefs, playBoost, playGain, saveAudioPrefs, silent, unmuted } from './audioprefs.ts';

test('prefs: automatic leveling and full volume unless saved otherwise', () => {
  for (const raw of [null, '', 'nope', '[1]', '3', 'null', '{}']) assert.deepEqual(parseAudioPrefs(raw), defaultAudioPrefs(), String(raw));
  assert.equal(defaultAudioPrefs().manual, false);
  assert.deepEqual(parseAudioPrefs('{"manual":"yes","gains":[1],"volume":"loud","muted":1,"micId":7}'), defaultAudioPrefs());
});

test('prefs: HD in Listen is on unless turned off, also for settings saved before it existed', () => {
  assert.equal(parseAudioPrefs('{"volume":40}').hd, true);
  assert.equal(parseAudioPrefs('{"hd":false}').hd, false);
  assert.equal(parseAudioPrefs('{"hd":"no"}').hd, true);
});

test('prefs: values are kept in range, a gain that is unusable or unknown is dropped', () => {
  const p = parseAudioPrefs('{"manual":true,"gains":{"digital":99,"analog":-99,"ysf":4},"volume":900,"muted":true}');
  assert.deepEqual(p.gains, { digital: 30, analog: -12 });
  assert.deepEqual(parseAudioPrefs('{"gains":{"digital":"x","analog":7}}').gains, { digital: 0, analog: 7 });
  assert.deepEqual([p.manual, p.volume, p.muted], [true, 200, true]);
  assert.equal(clampManual(NaN), 0); assert.equal(clampVolume(NaN), 100); assert.equal(clampVolume(-5), 0);
});

test('prefs: saved in this browser', () => {
  const store: Record<string, string> = {};
  (globalThis as any).localStorage = { getItem: (k: string) => store[k] ?? null, setItem: (k: string, v: string) => { store[k] = v; } };
  try {
    const p = { ...defaultAudioPrefs(), manual: true, gains: { digital: 2, analog: 10 }, micId: 'a1', micName: 'Headset', volume: 40, hd: false };
    saveAudioPrefs(p);
    assert.deepEqual(loadAudioPrefs(), p);
  } finally { delete (globalThis as any).localStorage; }
  assert.deepEqual(loadAudioPrefs(), defaultAudioPrefs(), 'no storage');
});

test('one gain for the digital modes, one for the analog ones', () => {
  for (const m of ['bm', 'tgif', 'beacon', 'dmr', 'dmr:k3x9a2', 'ysf', 'p25', 'nxdn', 'm17', 'dstar']) assert.equal(gainKind(m), 'digital', m);
  for (const m of ['allstar', 'echolink', 'echotest']) assert.equal(gainKind(m), 'analog', m);
  for (const c of ['ambe', 'imbe', 'codec2']) assert.equal(gainKind('echotest', c), 'digital', c);
  for (const c of ['plain', 'gsm', 'ulaw']) assert.equal(gainKind('echotest', c), 'analog', c);
  assert.equal(gainKind(undefined), ''); assert.equal(gainKind('rf'), '');
});

test('the level targets match the node: analog 3 dB over digital, with the level and the corrections of Settings, or one fixed level', () => {
  assert.deepEqual(levelTargets(undefined), { digital: -25, analog: -22 });
  assert.deepEqual(levelTargets({ rxLevelDb: 2, levelTrimDb: { ambe: 1.5, ulaw: -1, imbe: 6 } }), { digital: -21.5, analog: -21 });
  assert.deepEqual(levelTargets({ rxLevelDb: 2, levelTrimDb: { ambe: 1.5 }, rxAgcTargetDb: -18 }), { digital: -18, analog: -18 });
  assert.deepEqual(levelTargets({ rxAgcTargetDb: -60 }), { digital: -40, analog: -40 });
});

test('the mic test by hand: one take gives both gains', () => {
  const take = (dbov: number, clip = false) => ({ speech: { dbov, activity: 0.6, seconds: 3 }, clip }), t = levelTargets(undefined), zero = { digital: 0, analog: 0 };
  const v = handVerdict(take(-40), t, zero)!;
  assert.deepEqual([v.kind, v.gains, v.change, v.limited], ['set', { digital: 15, analog: 18 }, true, false]);
  assert.equal(v.text, 'Your voice needs digital +15 dB, analog +18 dB');
  assert.equal(handVerdict(take(-40), t, v.gains)!.kind, 'good', 'applied');
  assert.equal(handVerdict(take(-40), t, { digital: 13, analog: 21 })!.kind, 'good', 'close enough');
  assert.equal(handVerdict(take(-40), t, { digital: 15, analog: 28 })!.kind, 'set', 'one is off');
  const far = handVerdict(take(-54), t, zero)!;
  assert.deepEqual([far.gains, far.limited], [{ digital: 29, analog: 30 }, true]);
  const loud = handVerdict(take(-12, true), t, zero)!;
  assert.deepEqual([loud.kind, loud.change], ['clip', false]);
  assert.equal(handVerdict({ speech: null, clip: false }, t, zero), null); assert.equal(handVerdict(null, t, zero), null);
});

test('muted: by the button or by the volume; unmuting is always heard', () => {
  assert.equal(silent({ muted: false, volume: 100 }), false);
  assert.equal(silent({ muted: true, volume: 100 }), true);
  assert.equal(silent({ muted: false, volume: 0 }), true);
  assert.equal(playGain({ muted: true, volume: 80 }), 0); assert.equal(playGain({ muted: false, volume: 80 }), 0.8);
  assert.equal(playGain({ muted: false, volume: 200 }), 1); assert.equal(playBoost({ volume: 80 }), 1); assert.equal(playBoost({ volume: 100 }), 1);
  assert.ok(Math.abs(20 * Math.log10(playBoost({ volume: 200 })) - 15) < 1e-9); assert.ok(Math.abs(20 * Math.log10(playBoost({ volume: 150 })) - 7.5) < 1e-9);
  assert.deepEqual(unmuted({ muted: true, volume: 30 }), { muted: false, volume: 30 });
  assert.deepEqual(unmuted({ muted: true, volume: 0 }), { muted: false, volume: 100 });
});

test('devices: the default first, no duplicates of it, a missing one named', () => {
  const d = (kind: MediaDeviceKind, deviceId: string, label: string) => ({ kind, deviceId, label });
  const all = [d('audioinput', 'default', 'Default - Headset'), d('audioinput', 'communications', 'Communications - Headset'), d('audioinput', 'a1', 'Headset'), d('audioinput', 'a2', 'Webcam'), d('audiooutput', 'o1', 'Speakers')];
  const none = { id: '', name: '' };
  assert.deepEqual(deviceChoices(all, 'audioinput', none).map((x) => x.name), ['System default', 'Headset', 'Webcam']);
  assert.deepEqual(deviceChoices(all, 'audiooutput', none).map((x) => x.id), ['', 'o1']);
  assert.deepEqual(deviceChoices(all, 'audioinput', { id: 'a9', name: 'USB mic' }).at(-1), { id: 'a9', name: 'USB mic (not connected)' });
  assert.equal(deviceChoices(all, 'audioinput', { id: 'a1', name: 'Headset' }).length, 3);
  assert.equal(devicesHidden(all), false);
  // Before the microphone is allowed: entries without a name or an id.
  const hidden = [d('audioinput', '', ''), d('audiooutput', '', '')];
  assert.equal(devicesHidden(hidden), true);
  assert.equal(deviceChoices(hidden, 'audioinput', none).length, 1);
});
