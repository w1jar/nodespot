import { test } from 'node:test';
import assert from 'node:assert/strict';
import { displayForm, displayError, nextionError, nextionConfig, nextionStatusLine, displayConfig, displayDirty, withDisplay, i2cStatus, displayStatusLine, i2cPrepareText } from './display.ts';
import type { DisplayStatus, I2CDeviceCheck, Station } from './types.ts';

const chk = (o: Partial<I2CDeviceCheck> = {}): I2CDeviceCheck => ({
  model: 'Raspberry Pi 4', pi: true, device: '/dev/i2c-1', exists: true, nodeAccess: true, configEnabled: true,
  address: '0x3c', found: true, rebootNeeded: false, ...o,
});
const status = (o: Partial<DisplayStatus> = {}): DisplayStatus => ({
  enabled: true, found: true, controller: 'ssd1306', bus: 1, address: '0x3c', testing: false, ...o,
});

test('defaults round-trip to nothing saved', () => {
  const f = displayForm(undefined);
  assert.deepEqual(f, { type: 'oled', nextion: { port: '', baud: 9600, layout: 'standard', brightness: 50, idleBrightness: 20, hangSeconds: 20, clock: true }, enabled: false, controller: 'ssd1306', bus: 1, address: '0x3c', rotate180: false, brightness: 'medium', invert: false, idleMinutes: 0, idleAction: 'dim' });
  assert.equal(displayError(f), '');
  assert.equal(displayConfig(f), undefined);
  assert.equal(displayConfig(displayForm({ controller: 'SSD1306', bus: 1, address: '0x3c', brightness: 'medium' })), undefined);
});

test('settings round-trip and only differences are saved', () => {
  const c = { enabled: true, controller: 'sh1106', bus: 0, address: '0x3d', rotate180: true, brightness: 'high', invert: true, idleMinutes: 15, idleAction: 'blank' };
  assert.deepEqual(displayConfig(displayForm(c)), c);
  assert.deepEqual(displayConfig({ ...displayForm(undefined), enabled: true }), { enabled: true });
  // Unknown or odd saved values show as the defaults rather than breaking the form.
  const f = displayForm({ controller: 'x', address: '0x20', brightness: '??', idleAction: 'zzz' });
  assert.equal(f.controller, 'ssd1306'); assert.equal(f.address, '0x3c'); assert.equal(f.brightness, 'medium'); assert.equal(f.idleAction, 'dim');
  // Case and spaces are tolerated.
  assert.equal(displayForm({ controller: ' SH1106 ', address: '0X3D' }).address, '0x3d');
});

test('validation', () => {
  const ok = displayForm(undefined);
  assert.equal(displayError({ ...ok, bus: '' }) !== '', true);
  assert.equal(displayError({ ...ok, bus: 32 }) !== '', true);
  assert.equal(displayError({ ...ok, bus: -1 }) !== '', true);
  assert.equal(displayError({ ...ok, bus: 1.5 }) !== '', true);
  assert.equal(displayError({ ...ok, bus: 0 }), '');
  assert.equal(displayError({ ...ok, address: '0x3e' }) !== '', true);
  assert.equal(displayError({ ...ok, controller: 'ssd1309' }) !== '', true);
  assert.equal(displayError({ ...ok, idleMinutes: 1441 }) !== '', true);
  assert.equal(displayError({ ...ok, idleMinutes: -1 }) !== '', true);
  assert.equal(displayError({ ...ok, idleMinutes: '' }), '');
  assert.equal(displayError({ ...ok, idleMinutes: 1440 }), '');
});

test('dirty compares what would be saved', () => {
  assert.equal(displayDirty(undefined, displayForm(undefined)), false);
  assert.equal(displayDirty({ bus: 1, controller: 'ssd1306' }, displayForm(undefined)), false);
  assert.equal(displayDirty(undefined, { ...displayForm(undefined), invert: true }), true);
  assert.equal(displayDirty({ enabled: true }, { ...displayForm(undefined), enabled: false }), true);
});

test('withDisplay keeps the rest of the station', () => {
  const st: Station = { callsign: 'N0CALL', radio: {}, id: {}, advanced: {}, display: { enabled: true } };
  assert.deepEqual(withDisplay(st, { invert: true }).display, { invert: true });
  assert.equal('display' in withDisplay(st, undefined), false);
  assert.equal(withDisplay(st, undefined).callsign, 'N0CALL');
  assert.equal(st.display?.enabled, true);
});

test('the I2C bus in words', () => {
  assert.equal(i2cStatus(null).tone, 'muted');
  assert.equal(i2cStatus(chk({ pi: false })).tone, 'muted');
  const off = i2cStatus(chk({ exists: false, configEnabled: false }));
  assert.match(off.text, /I2C is off/); assert.match(off.text, /Prepare I2C/); assert.equal(off.tone, 'warn');
  assert.match(i2cStatus(chk({ exists: false })).text, /Reboot/);
  assert.equal(i2cStatus(chk({ nodeAccess: false, group: 'root' })).tone, 'bad');
  assert.match(i2cStatus(chk({ found: false })).text, /nothing answers at 0x3c/);
  const good = i2cStatus(chk());
  assert.equal(good.text, 'Found at 0x3c on /dev/i2c-1.'); assert.equal(good.tone, 'ok');
});

test('the status line', () => {
  assert.equal(displayStatusLine(null, null).text, 'Loading…');
  assert.match(displayStatusLine(status({ enabled: false, found: false }), chk()).text, /^Off\./);
  assert.equal(displayStatusLine(status({ enabled: false, found: false }), chk()).tone, 'muted');
  assert.equal(displayStatusLine(status({ enabled: false, found: false }), chk({ exists: false, configEnabled: false })).tone, 'warn');
  const f = displayStatusLine(status({ controller: 'sh1106', address: '0x3d', testing: true }), chk());
  assert.equal(f.text, 'Found at 0x3d on bus 1 (SH1106). Showing the test pattern.'); assert.equal(f.tone, 'ok');
  const gone = displayStatusLine(status({ found: false, error: 'no such file or directory' }), chk({ exists: false, configEnabled: false }));
  assert.match(gone.text, /I2C is off/);
  const nack = displayStatusLine(status({ found: false, error: 'remote I/O error' }), chk({ found: false }));
  assert.match(nack.text, /Not found at 0x3c on bus 1 \(remote I\/O error\)/); assert.match(nack.text, /every 30 seconds/);
  assert.match(displayStatusLine(status({ found: false }), null).text, /^Not found at 0x3c/);
});

test('prepare text', () => {
  assert.equal(i2cPrepareText({ model: '', changes: [], rebootNeeded: false }), 'I2C was already prepared.');
  assert.equal(i2cPrepareText({ model: '', changes: ['a', 'b'], rebootNeeded: true }), 'I2C prepared (2 changes). Reboot the Pi to finish.');
  assert.equal(i2cPrepareText({ model: '', changes: ['a'], rebootNeeded: false }), 'I2C prepared (1 change).');
});

test('nextion settings round-trip, only differences are saved', () => {
  assert.equal(displayConfig(displayForm({ type: 'oled', nextion: {} })), undefined);
  const c = { enabled: true, type: 'nextion', nextion: { port: '/dev/ttyUSB0', baud: 115200, layout: 'l2', brightness: 80, idleBrightness: 0, hangSeconds: 30, clock: false } };
  assert.deepEqual(displayConfig(displayForm(c)), c);
  assert.deepEqual(displayConfig({ ...displayForm(undefined), type: 'nextion', nextion: { ...displayForm(undefined).nextion, port: 'modem' } }), { type: 'nextion', nextion: { port: 'modem' } });
  // The OLED settings are kept while the Nextion is chosen, and the other way around.
  const both = { type: 'nextion', invert: true, nextion: { port: 'modem' } };
  assert.deepEqual(displayConfig(displayForm(both)), both);
  assert.equal(displayForm({ nextion: { baud: 1234, layout: 'zz' } }).nextion.baud, 9600);
  assert.equal(displayForm({ nextion: { layout: 'zz' } }).nextion.layout, 'standard');
  assert.equal(nextionConfig(displayForm(undefined).nextion), undefined);
});

test('nextion validation', () => {
  const f = (o: object, enabled = true) => ({ ...displayForm(undefined), type: 'nextion', enabled, nextion: { ...displayForm(undefined).nextion, ...o } });
  assert.equal(displayError(f({ port: '/dev/ttyAMA0' })), '');
  assert.equal(displayError(f({ port: 'modem' })), '');
  assert.notEqual(displayError(f({ port: '' })), '');
  assert.equal(displayError(f({ port: '' }, false)), '');
  assert.notEqual(displayError(f({ port: '/tmp/x' })), '');
  assert.notEqual(displayError(f({ port: 'COM1' })), '');
  assert.notEqual(displayError(f({ port: 'modem', baud: 1234 })), '');
  assert.notEqual(displayError(f({ port: 'modem', layout: 'x' })), '');
  assert.notEqual(displayError(f({ port: 'modem', brightness: 101 })), '');
  assert.notEqual(displayError(f({ port: 'modem', idleBrightness: -1 })), '');
  assert.equal(displayError(f({ port: 'modem', brightness: 0, idleBrightness: '' })), '');
  for (const v of [0, 601, 2.5]) assert.notEqual(displayError(f({ port: 'modem', hangSeconds: v })), '');
  for (const v of ['', 1, 600]) assert.equal(displayError(f({ port: 'modem', hangSeconds: v })), '');
  assert.equal(nextionConfig({ ...displayForm(undefined).nextion, hangSeconds: 20 }), undefined);
  assert.deepEqual(nextionConfig({ ...displayForm(undefined).nextion, hangSeconds: 30 }), { hangSeconds: 30 });
  // The OLED fields are not checked while the Nextion is chosen.
  assert.equal(nextionError({ ...f({ port: 'modem' }), bus: 99 }), '');
});

test('nextion status line', () => {
  const s = (o: Partial<DisplayStatus> = {}): DisplayStatus => ({ type: 'nextion', enabled: true, found: true, testing: false, port: '/dev/ttyUSB0', baud: 9600, layout: 'standard', ...o });
  assert.equal(displayStatusLine(s({ enabled: false }), null).tone, 'muted');
  const ok = displayStatusLine(s(), null);
  assert.equal(ok.tone, 'ok');
  assert.match(ok.text, /\/dev\/ttyUSB0 at 9600 baud/);
  assert.match(displayStatusLine(s({ port: 'modem' }), null).text, /hat's port/);
  const bad = nextionStatusLine(s({ found: false, error: 'open failed', nextion: { port: '/dev/ttyUSB0', modem: false, exists: false, hatPresent: false, problem: 'There is no such serial port.' } }));
  assert.equal(bad.tone, 'warn');
  assert.match(bad.text, /no such serial port/);
});
