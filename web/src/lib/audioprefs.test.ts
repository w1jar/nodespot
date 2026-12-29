import test from 'node:test';
import assert from 'node:assert/strict';
import { clampManual, clampVolume, defaultAudioPrefs, deviceChoices, devicesHidden, loadAudioPrefs, netKey, netLabel, parseAudioPrefs, playGain, saveAudioPrefs, silent, unmuted } from './audioprefs.ts';

test('prefs: automatic leveling and full volume unless saved otherwise', () => {
  for (const raw of [null, '', 'nope', '[1]', '3', 'null', '{}']) assert.deepEqual(parseAudioPrefs(raw), defaultAudioPrefs(), String(raw));
  assert.equal(defaultAudioPrefs().manual, false);
  assert.deepEqual(parseAudioPrefs('{"manual":"yes","gains":[1],"volume":"loud","muted":1,"micId":7}'), defaultAudioPrefs());
});

test('prefs: values are kept in range, a gain of 0 is not kept', () => {
  const p = parseAudioPrefs('{"manual":true,"gains":{"allstar":10,"dmr":0,"ysf":99,"p25":"x","m17":-99},"volume":900,"muted":true}');
  assert.deepEqual(p.gains, { allstar: 10, ysf: 30, m17: -12 });
  assert.deepEqual([p.manual, p.volume, p.muted], [true, 200, true]);
  assert.equal(clampManual(NaN), 0); assert.equal(clampVolume(NaN), 100); assert.equal(clampVolume(-5), 0);
});

test('prefs: saved in this browser', () => {
  const store: Record<string, string> = {};
  (globalThis as any).localStorage = { getItem: (k: string) => store[k] ?? null, setItem: (k: string, v: string) => { store[k] = v; } };
  try {
    const p = { ...defaultAudioPrefs(), manual: true, gains: { allstar: 10 }, micId: 'a1', micName: 'Headset', volume: 40 };
    saveAudioPrefs(p);
    assert.deepEqual(loadAudioPrefs(), p);
  } finally { delete (globalThis as any).localStorage; }
  assert.deepEqual(loadAudioPrefs(), defaultAudioPrefs(), 'no storage');
});

test('one gain for the DMR networks, one for each other mode', () => {
  for (const m of ['bm', 'tgif', 'beacon', 'dmr', 'dmr:k3x9a2']) { assert.equal(netKey(m), 'dmr', m); assert.equal(netLabel(m), 'DMR', m); }
  assert.equal(netKey('allstar'), 'allstar'); assert.equal(netLabel('allstar'), 'ASL');
  assert.equal(netKey('ysf'), 'ysf'); assert.equal(netKey(undefined), ''); assert.equal(netLabel(undefined), '');
});

test('muted: by the button or by the volume; unmuting is always heard', () => {
  assert.equal(silent({ muted: false, volume: 100 }), false);
  assert.equal(silent({ muted: true, volume: 100 }), true);
  assert.equal(silent({ muted: false, volume: 0 }), true);
  assert.equal(playGain({ muted: true, volume: 80 }), 0); assert.equal(playGain({ muted: false, volume: 80 }), 0.8);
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
