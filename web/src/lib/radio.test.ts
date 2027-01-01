import { test } from 'node:test';
import assert from 'node:assert/strict';
import { COS_SOURCES, CTCSS_SOURCES, hasSA818, pickPreset, pinError, sa818PortError, radioBody, resolveInterface, presetName, detectedLabel, audioWarning, SA818_32BIT_NOTE, canonicalPreset, isSA818Board, autoPreset, findPreset, groupPresets, portLabel, usesUART, carrierFrom, cosActiveLowFrom, CARRIER_FROM, serialState, SA818_GROUP, pihatSteps, portName, hasK4H818, isK4H818Board, K4H818_RESETS, NO_RADIO, noRadio, pickInterface, FM_BANDWIDTHS, fmBandwidth, setFmBandwidth, lowPassNote } from './radio.ts';
import type { RadioInterface, RadioPreset, Station } from './types.ts';

const base = { audio: false, pttPin: 0, pttActiveLow: false, cos: 'none', cosActiveLow: false, ctcss: 'none', ctcssActiveLow: false, sa818: false };
const iface = (preset: string, o: Partial<RadioInterface>): RadioInterface => ({ ...base, preset, ...o });
const presets: RadioPreset[] = [
  { name: 'shari-usb', title: 'SHARI USB (Pi3/Pi4)', description: '', group: 'SA818 radio board', defaults: iface('shari-usb', { audio: true, pttPin: 3, cos: 'gpio2', sa818: true, sa818Port: 'usb' }) },
  { name: 'uri', title: 'URI', description: '', defaults: iface('uri', { audio: true, pttPin: 3, cos: 'gpio2', cosActiveLow: true }) },
  { name: 'none', title: 'None', description: '', defaults: iface('none', {}) },
];
type R = Station['radio'];

test('automatic is the SHARI when one was found, else none', () => {
  assert.equal(presetName('', true), 'shari-usb');
  assert.equal(presetName(undefined, false), 'none');
  assert.equal(presetName('uri', true), 'uri');
});

test('resolution applies overrides over the preset', () => {
  assert.deepEqual(resolveInterface({}, presets, true), presets[0].defaults);
  const r: R = { preset: 'uri', pttGpio: 4, pttActiveLow: true, cosSource: 'gpio1', cosActiveLow: false, ctcssSource: 'gpio3', sa818: true };
  const i = resolveInterface(r, presets, false)!;
  assert.equal(i.pttPin, 4); assert.equal(i.pttActiveLow, true); assert.equal(i.cos, 'gpio1'); assert.equal(i.cosActiveLow, false);
  assert.equal(i.ctcss, 'gpio3'); assert.equal(i.sa818, true);
  assert.equal(resolveInterface({ preset: 'bogus' }, presets, false), undefined);
});

test('the none preset ignores overrides', () => {
  const i = resolveInterface({ preset: 'none', pttGpio: 4 }, presets, true)!;
  assert.equal(i.pttPin, 0); assert.equal(i.audio, false);
});

test('SA818 fields only when the interface programs one', () => {
  assert.equal(hasSA818(resolveInterface({ preset: 'shari' }, presets, false)), true);
  assert.equal(hasSA818(resolveInterface({ preset: 'shari-usb' }, presets, false)), true);
  assert.equal(hasSA818(resolveInterface({ preset: 'uri' }, presets, false)), false);
  assert.equal(hasSA818(resolveInterface({ preset: 'uri', sa818: true }, presets, false)), true);
  assert.equal(hasSA818(resolveInterface({ preset: 'none', sa818: true }, presets, false)), false);
  assert.equal(hasSA818(undefined), false);
});

test('picking a preset resets the overrides', () => {
  const r: R = { preset: 'uri', pttGpio: 4, cosSource: 'gpio1', sa818: true, tone: '100.0' };
  pickPreset(r, 'shari-usb');
  assert.deepEqual(r, { preset: 'shari-usb', tone: '100.0' });
});

test('only overrides that differ from the preset are saved', () => {
  const r: R = { preset: 'uri', pttGpio: 3, pttActiveLow: true, cosSource: 'gpio2', cosActiveLow: true, sa818: false, tone: '88.5' };
  assert.deepEqual(radioBody(r, presets, false), { preset: 'uri', pttActiveLow: true, tone: '88.5' });
  assert.deepEqual(radioBody({ pttGpio: 4 }, presets, true), { pttGpio: 4 });
  assert.deepEqual(radioBody({ preset: 'none', pttGpio: 4, sa818: true }, presets, true), { preset: 'none' });
  assert.deepEqual(radioBody({ pttGpio: 4 }, presets, false), {});
});

test('pin conflicts', () => {
  assert.equal(pinError(presets[0].defaults), '');
  assert.match(pinError(iface('x', { audio: true, pttPin: 2, cos: 'gpio2' })), /PTT pin/);
  assert.match(pinError(iface('x', { audio: true, pttPin: 4, ctcss: 'gpio4' })), /tone/);
  assert.match(pinError(iface('x', { audio: true, pttPin: 3, cos: 'gpio1', ctcss: 'gpio1' })), /squelch and tone/);
  assert.equal(pinError(iface('none', {})), '');
});

test('detected label', () => {
  assert.equal(detectedLabel({ chip: 'CM108B', usbId: '0d8c:0012' }), 'CM108B (0d8c:0012)');
  assert.equal(detectedLabel({}), '');
});

test('tone input sources have their own wording and no always-open', () => {
  assert.equal(CTCSS_SOURCES[0]!.value, 'none');
  assert.equal(CTCSS_SOURCES[0]!.label, 'None (no tone input)');
  assert.equal(CTCSS_SOURCES.some((o) => o.value === 'always'), false);
  assert.deepEqual(CTCSS_SOURCES.slice(1).map((o) => o.value), ['gpio1', 'gpio2', 'gpio3', 'gpio4']);
  assert.equal(COS_SOURCES[0]!.label, 'None (squelch is not read)');
});

test('the mmdvm preset has no pins and keeps its modem settings', () => {
  const ps: RadioPreset[] = [...presets, { name: 'mmdvm', title: 'MMDVM hat', description: '', defaults: iface('mmdvm', {}) }];
  const i = resolveInterface({ preset: 'mmdvm', pttGpio: 4, sa818: true }, ps, true)!;
  assert.equal(i.preset, 'mmdvm'); assert.equal(i.audio, false); assert.equal(i.pttPin, 0); assert.equal(hasSA818(i), false);
  const out = radioBody({ preset: 'mmdvm', pttGpio: 4, cosSource: 'gpio1', mmdvm: { colorCode: 3, txHold: true } }, ps, false);
  assert.deepEqual(out, { preset: 'mmdvm', mmdvm: { colorCode: 3, txHold: true } });
  const r: R = { preset: 'mmdvm', mmdvm: { baud: 460800 } };
  pickPreset(r, 'uri');
  assert.equal(r.preset, 'uri'); assert.deepEqual(r.mmdvm, { baud: 460800 });
});

test('audio warning only for audio presets on a 32-bit board', () => {
  const on = { audioUnsupported: true, audioUnsupportedReason: 'Analog radio interfaces are not supported on 32-bit boards.' };
  assert.match(audioWarning(on, presets[1].defaults), /not supported on 32-bit boards/);
  assert.equal(audioWarning(on, presets[2].defaults), '');
  assert.equal(audioWarning(on, undefined), '');
  assert.equal(audioWarning({}, presets[0].defaults), '');
  assert.equal(audioWarning({ audioUnsupported: false }, presets[0].defaults), '');
  assert.match(audioWarning({ audioUnsupported: true }, presets[1].defaults), /32-bit/);
});

test('an SA818 board on a 32-bit board gets the plain note, and programming is not blocked', () => {
  const on = { audioUnsupported: true, audioUnsupportedReason: 'long server text' };
  assert.equal(audioWarning(on, presets[0].defaults), SA818_32BIT_NOTE);
  assert.match(SA818_32BIT_NOTE, /32-bit system/);
  assert.match(SA818_32BIT_NOTE, /can program the radio/);
  assert.match(SA818_32BIT_NOTE, /Raspberry Pi Zero 2 W or newer with the 64-bit Raspberry Pi OS/);
  assert.equal(audioWarning({}, presets[0].defaults), '');
  assert.equal(audioWarning({ audioUnsupported: false }, presets[0].defaults), '');
  // The URI and none presets keep their own behavior.
  assert.notEqual(audioWarning(on, presets[1].defaults), SA818_32BIT_NOTE);
  assert.equal(audioWarning(on, presets[2].defaults), '');
});

const boards: RadioPreset[] = [
  presets[0]!,
  { name: 'shari-pihat', title: 'SHARI PiHat', description: '', group: SA818_GROUP, defaults: iface('shari-pihat', { audio: true, pttPin: 3, cos: 'gpio2', sa818: true, sa818Port: 'uart' }) },
  { name: 'sa818', title: 'Generic SA818 board', description: '', group: SA818_GROUP, defaults: iface('sa818', { audio: true, pttPin: 3, cos: 'gpio2', sa818: true, sa818Port: 'auto' }) },
  presets[1]!, presets[2]!,
];

test('the old shari preset is the SHARI USB', () => {
  assert.equal(canonicalPreset('shari'), 'shari-usb');
  assert.equal(canonicalPreset(' uri '), 'uri');
  assert.equal(canonicalPreset(undefined), '');
  assert.equal(presetName('shari', false), 'shari-usb');
  assert.equal(findPreset(boards, 'shari')?.name, 'shari-usb');
  assert.deepEqual(resolveInterface({ preset: 'shari' }, boards, false), boards[0]!.defaults);
  for (const n of ['shari', 'shari-usb', 'shari-pihat', 'sa818']) assert.equal(isSA818Board(n), true, n);
  for (const n of ['uri', 'none', '', undefined]) assert.equal(isSA818Board(n), false, String(n));
});

test('automatic follows the node guess', () => {
  assert.equal(autoPreset({ shari: true, guess: 'shari-pihat' }), 'shari-pihat');
  assert.equal(autoPreset({ shari: true }), 'shari-usb');
  assert.equal(autoPreset({ shari: false, guess: 'none' }), 'none');
  assert.equal(autoPreset({ shari: false }), 'none');
  assert.equal(autoPreset(null), 'none');
  assert.equal(presetName('', 'shari-pihat'), 'shari-pihat');
  assert.equal(presetName('', ''), 'none');
  assert.equal(presetName('uri', 'shari-pihat'), 'uri');
  assert.equal(resolveInterface({}, boards, 'shari-pihat')!.sa818Port, 'uart');
});

test('presets group under the SA818 radio board', () => {
  const g = groupPresets(boards);
  assert.deepEqual(g.map((x) => [x.group, x.presets.map((p) => p.name)]), [
    [SA818_GROUP, ['shari-usb', 'shari-pihat', 'sa818']],
    ['', ['uri', 'none']],
  ]);
  assert.deepEqual(groupPresets([]), []);
  // A named group collects its presets even when they are apart; ungrouped runs stay apart.
  const mixed = [boards[3]!, boards[0]!, boards[4]!, boards[1]!];
  assert.deepEqual(groupPresets(mixed).map((x) => [x.group, x.presets.map((p) => p.name)]), [
    ['', ['uri']], [SA818_GROUP, ['shari-usb', 'shari-pihat']], ['', ['none']],
  ]);
});

test('the SA818 port override', () => {
  assert.equal(resolveInterface({ preset: 'sa818' }, boards, false)!.sa818Port, 'auto');
  assert.equal(resolveInterface({ preset: 'sa818', sa818Port: 'uart' }, boards, false)!.sa818Port, 'uart');
  assert.equal(resolveInterface({ preset: 'shari-usb', sa818Port: 'auto' }, boards, false)!.sa818Port, 'usb');
  assert.equal(resolveInterface({ preset: 'shari-pihat', sa818Port: '/dev/ttyAMA0' }, boards, false)!.sa818Port, '/dev/ttyAMA0');
  assert.deepEqual(radioBody({ preset: 'shari-pihat', sa818Port: 'uart' }, boards, false), { preset: 'shari-pihat' });
  assert.deepEqual(radioBody({ preset: 'sa818', sa818Port: 'uart' }, boards, false), { preset: 'sa818', sa818Port: 'uart' });
  const r: R = { preset: 'sa818', sa818Port: 'uart' };
  pickPreset(r, 'shari-usb');
  assert.deepEqual(r, { preset: 'shari-usb' });
});

test('port labels and the UART', () => {
  assert.match(portLabel('uart'), /Raspberry Pi serial port/);
  assert.match(portLabel('USB'), /USB serial bridge/);
  assert.match(portLabel('auto'), /Automatic/);
  assert.match(portLabel(''), /USB serial bridge/);
  assert.equal(portLabel('/dev/ttyUSB1'), '/dev/ttyUSB1');
  for (const c of ['uart', 'auto', '/dev/serial0', '/dev/ttyAMA0', '/dev/ttyS0']) assert.equal(usesUART(c), true, c);
  for (const c of ['usb', '', undefined, '/dev/ttyUSB0', '/dev/ttySX']) assert.equal(usesUART(c), false, String(c));
});

test('carrier polarity in the carrierfrom wording', () => {
  assert.equal(carrierFrom(true), 'usb');
  assert.equal(carrierFrom(false), 'usbinvert');
  assert.equal(cosActiveLowFrom('usb'), true);
  assert.equal(cosActiveLowFrom('usbinvert'), false);
  for (const c of CARRIER_FROM) assert.equal(carrierFrom(cosActiveLowFrom(c.value)), c.value);
  // The SHARI's carrier is present when the pin is high: usbinvert.
  assert.equal(carrierFrom(boards[0]!.defaults.cosActiveLow), 'usbinvert');
  assert.equal(carrierFrom(boards[3]!.defaults.cosActiveLow), 'usb');
});

test('serial port card state', () => {
  assert.equal(serialState(null), 'na');
  assert.equal(serialState({ pi: false, ready: false, prepared: false, rebootNeeded: false }), 'na');
  assert.equal(serialState({ pi: true, ready: true, prepared: true, rebootNeeded: false }), 'ready');
  assert.equal(serialState({ pi: true, ready: false, prepared: true, rebootNeeded: true }), 'reboot');
  assert.equal(serialState({ pi: true, ready: false, prepared: false, rebootNeeded: false }), 'prepare');
  assert.equal(serialState({ pi: true, ready: true, prepared: false, rebootNeeded: false }), 'prepare');
});

test('pihatSteps: the three steps from the serial port check', () => {
  const c = (o: object) => ({ pi: true, ready: false, prepared: false, rebootNeeded: false, answered: false, ...o });
  // Unknown check: the first step is up.
  assert.deepEqual(pihatSteps(null), { notPi: false, prepare: 'current', restart: 'todo', program: 'todo', restartNeeded: false, allDone: false });
  // Not a Pi: nothing to do.
  const np = pihatSteps(c({ pi: false }));
  assert.equal(np.notPi, true); assert.equal(np.allDone, false);
  // Fresh Pi: prepare is the current step.
  let s = pihatSteps(c({}));
  assert.deepEqual([s.prepare, s.restart, s.program, s.restartNeeded, s.allDone], ['current', 'todo', 'todo', false, false]);
  // Prepared, restart pending (from the check, or from the Prepare answer alone).
  s = pihatSteps(c({ prepared: true, rebootNeeded: true }));
  assert.deepEqual([s.prepare, s.restart, s.program, s.restartNeeded], ['done', 'current', 'todo', true]);
  s = pihatSteps(c({}), { rebootNeeded: true });
  assert.deepEqual([s.prepare, s.restart, s.restartNeeded], ['done', 'current', true]);
  assert.equal(pihatSteps(c({}), { rebootNeeded: false }).prepare, 'current');
  // Port ready after the restart: programming is next; the Prepare answer no longer asks for a restart.
  s = pihatSteps(c({ ready: true, prepared: true }), { rebootNeeded: true });
  assert.deepEqual([s.prepare, s.restart, s.program, s.restartNeeded, s.allDone], ['done', 'done', 'current', false, false]);
  // Programmed before, or the SA818 answered: all done.
  assert.equal(pihatSteps(c({ ready: true, prepared: true }), null, true).allDone, true);
  s = pihatSteps(c({ ready: true, prepared: true, answered: true }));
  assert.deepEqual([s.program, s.allDone], ['done', true]);
  // Programmed but the port is not ready (stale record): not all done.
  assert.equal(pihatSteps(c({}), null, true).allDone, false);
});

test('portName: the Pi\'s own port by name, other devices as they are', () => {
  assert.equal(portName('/dev/serial0'), "the Pi's serial port");
  assert.equal(portName('/dev/ttyAMA0'), "the Pi's serial port");
  assert.equal(portName('/dev/ttyUSB0'), '/dev/ttyUSB0');
});

test('K4H818 boards resolve their port and reset method', () => {
  const k: RadioPreset[] = [...presets,
    { name: 'k4h818-usb', title: 'USB (SHARI RevK PiX)', description: '', group: 'K4H818 (Experimental)', defaults: iface('k4h818-usb', { audio: true, pttPin: 3, cos: 'gpio2', k4h818: true, k4h818Port: 'usb', k4h818Reset: 'dtr' }) }];
  const i = resolveInterface({ preset: 'k4h818-usb' }, k, false)!;
  assert.equal(hasK4H818(i), true); assert.equal(hasSA818(i), false);
  assert.equal(i.k4h818Port, 'usb'); assert.equal(i.k4h818Reset, 'dtr');
  const j = resolveInterface({ preset: 'k4h818-usb', k4h818: { port: '/dev/ttyUSB1', reset: 'gpio19' } }, k, false)!;
  assert.equal(j.k4h818Port, '/dev/ttyUSB1'); assert.equal(j.k4h818Reset, 'gpio19');
  assert.equal(resolveInterface({ preset: 'k4h818-usb', k4h818: { reset: 'auto' } }, k, false)!.k4h818Reset, 'dtr');
  assert.equal(hasK4H818(resolveInterface({ preset: 'uri' }, k, false)), false);
  assert.equal(isK4H818Board('k4h818-pihat'), true); assert.equal(isK4H818Board('shari-pihat'), false);
  assert.deepEqual(groupPresets(k).map((g) => g.group), ['SA818 radio board', '', 'K4H818 (Experimental)']);
  assert.ok(K4H818_RESETS.some((r) => r.value === 'gpio19'));
});

test('sa818PortError mirrors the node rule', () => {
  for (const ok of ['', 'auto', 'USB', 'uart', '/dev/ttyUSB1', '/dev/serial/by-id/usb-1a86_USB_Serial-if00-port0']) assert.equal(sa818PortError(ok), '', ok);
  assert.equal(sa818PortError(undefined), '');
  for (const bad of ['ttyUSB1', '/dev/../etc/passwd', '/dev/ttyUSB1/', '/dev//ttyUSB1', '/dev/./ttyUSB1', '/dev/' + 'a'.repeat(60)]) assert.notEqual(sa818PortError(bad), '', bad);
});

test('a USB sound device with no radio is an entry of its own', () => {
  const st = { radio: { preset: 'shari-usb', sa818Port: 'uart', pttGpio: 2 }, advanced: { hangMs: 300 } } as unknown as Station;
  const silent = () => noRadio(resolveInterface(st.radio, presets, false), st.advanced);
  pickInterface(st, NO_RADIO);
  assert.deepEqual([st.radio, st.advanced], [{ preset: 'uri' }, { hangMs: 300, wideAudio: true }]);
  assert.ok(silent());
  pickInterface(st, 'uri');
  assert.deepEqual([st.radio, st.advanced], [{ preset: 'uri' }, { hangMs: 300 }]);
  assert.ok(!silent());
  // As on the node: the setting counts for the uri preset without an SA818 only.
  const adv = { wideAudio: true };
  assert.ok(!noRadio({ preset: 'uri', sa818: true }, adv) && !noRadio({ preset: 'shari-usb', sa818: true }, adv) && !noRadio({ preset: 'none' }, adv) && !noRadio(undefined, adv));
});

test('the FM bandwidth pick', () => {
  for (const b of FM_BANDWIDTHS) {
    const r: Station['radio'] = { narrow: true, fmAudioHz: 5000 };
    setFmBandwidth(r, b.value);
    assert.equal(fmBandwidth(r), b.value);
  }
  const r: Station['radio'] = { narrow: true };
  setFmBandwidth(r, '5500');
  assert.deepEqual(r, { fmAudioHz: 5500 });
  setFmBandwidth(r, 'standard');
  assert.deepEqual(r, {});
  // Left from an SA818 board, narrow means nothing on a K4H818.
  assert.equal(fmBandwidth({ narrow: true, fmAudioHz: 6000 }), 'narrow');
  assert.equal(fmBandwidth({ narrow: true, fmAudioHz: 6000 }, true), '6000');
  assert.equal(lowPassNote({ narrow: true, fmAudioHz: 6000 }), '');
  assert.match(lowPassNote({ fmAudioHz: 5500 }), /5\.5 kHz/);
});
