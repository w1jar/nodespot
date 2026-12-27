import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  channels, choiceError, choiceKeys, choiceOf, chooseKind, deviceOptions, formatServer, freeDevice, newEncoder, nextName, nextPort, parseServer, sameChoice,
  sameSettings, serverPage, settingsError, statusOf, statusText, timeslotLabel, toRow, toSettings,
} from './ambe.ts';
import type { AmbeDevice, AmbeEncoder, AmbeEncoderStatus } from './types';

const sw = (name: string, port: number): AmbeEncoder => ({ name, type: 'software', port });
const stick = (name: string, port: number, extra: Partial<AmbeEncoder> = {}): AmbeEncoder => ({ name, type: 'stick', port, device: '/dev/ttyUSB0', ...extra });
const devices: AmbeDevice[] = [{ path: '/dev/ttyAMA0', name: 'Built in', stick: false }, { path: '/dev/ttyUSB0', name: 'Demo stick', stick: true }];

test('next free port and name; a split stick takes three ports', () => {
  assert.equal(nextPort([]), 2460);
  assert.equal(nextPort([sw('a', 2460), stick('b', 2461, { split: true })]), 2464);
  assert.equal(nextName([sw('Encoder 1', 2460), sw('Encoder 3', 2461)], 'software'), 'Encoder 2');
  assert.equal(nextName([sw('Encoder 1', 2460)], 'stick'), 'Stick 1');
  assert.deepEqual(newEncoder([sw('Encoder 1', 2460)], 'stick', '/dev/ttyUSB0'), { name: 'Stick 1', type: 'stick', port: 2461, device: '/dev/ttyUSB0' });
});

test('the first two ports of the list are the timeslots', () => {
  const l = [sw('a', 2460), sw('b', 2461), sw('c', 2462)];
  assert.deepEqual([0, 1, 2].map((i) => timeslotLabel(l, i)), ['Timeslot 1', 'Timeslot 2', '']);
  assert.equal(timeslotLabel([sw('a', 2460)], 0), 'Timeslots 1 and 2');
  assert.equal(timeslotLabel([stick('s', 2460, { split: true })], 0), 'Timeslots 1 and 2');
  assert.deepEqual([0, 1].map((i) => timeslotLabel([sw('a', 2460), sw('b', 2460)], i)), ['Timeslots 1 and 2', 'Timeslots 1 and 2']);
  assert.deepEqual(channels([sw('a', 2470), stick('s', 2460, { split: true })]), [2470, 2460, 2461, 2462]);
});

test('settings keep only what the type uses; the comparison ignores empty values', () => {
  const s = toSettings(false, 10, [{ ...sw(' a ', 2460), device: '/dev/ttyUSB0', baud: 460800, split: true }, stick('s', 2461, { baud: 0, split: false })]);
  assert.deepEqual(s.encoders, [{ name: 'a', type: 'software', port: 2460 }, { name: 's', type: 'stick', port: 2461, device: '/dev/ttyUSB0' }]);
  assert.ok(sameSettings(s, { share: false, idle: 10, encoders: [toRow(sw('a', 2460)), stick('s', 2461)] }));
  assert.ok(!sameSettings(s, { ...s, share: true }));
});

test('what keeps the list from being saved', () => {
  assert.equal(settingsError(10, [sw('a', 2460)]), '');
  assert.match(settingsError(0, []), /idle/);
  assert.match(settingsError(10, [sw(' ', 2460)]), /name/);
  assert.match(settingsError(10, [sw('a', 2460), sw('a', 2461)]), /Two/);
  assert.match(settingsError(10, [sw('a', 80)]), /port/);
  assert.match(settingsError(10, [stick('s', 65534, { split: true })]), /port/);
  assert.match(settingsError(10, [stick('s', 2460, { device: '' })]), /serial port/);
});

test('serial ports: sticks first, taken ones disabled, a missing saved one stays', () => {
  const a = toRow(stick('A', 2460)), b = toRow(stick('B', 2461, { device: '/dev/ttyUSB9' }));
  const o = deviceOptions([a, b], b, devices, { '/dev/ttyAMA0': 'the MMDVM modem' }, false);
  assert.deepEqual(o.map((x) => [x.value, x.disabled]), [['/dev/ttyUSB0', true], ['/dev/ttyAMA0', true], ['/dev/ttyUSB9', false]]);
  assert.match(o[0]!.label, /used by A/);
  assert.match(o[1]!.label, /MMDVM/);
  assert.equal(deviceOptions([a], a, devices, {}, true).at(-1)!.value, 'auto');
  assert.equal(freeDevice([], devices, {}, false), '/dev/ttyUSB0');
  assert.equal(freeDevice([a], devices, {}, false), '');
  assert.equal(freeDevice([a], devices, {}, true), 'auto');
});

test('status lines are matched by the saved name, one per channel', () => {
  const st = (name: string, channel: number, more: Partial<AmbeEncoderStatus> = {}) => ({ name, channel, channels: 3, ready: true, problem: '', client: '', inUse: false, refused: false, ...more }) as AmbeEncoderStatus;
  const row = { ...toRow(stick('S', 2460)), name: 'renamed' };
  assert.deepEqual(statusOf(row, [st('S', 2), st('x', 1), st('S', 1)]).map((s) => s.channel), [1, 2]);
  assert.deepEqual(statusOf(toRow(stick('S', 2460), false), [st('S', 1)]), []);
  assert.equal(statusText(st('S', 1)).text, 'Ready');
  assert.equal(statusText(st('S', 1, { inUse: true, client: '127.0.0.1:4000' })).text, 'In use by this computer');
  assert.equal(statusText(st('S', 1, { inUse: true, client: '192.0.2.5:4000' })).text, 'In use by 192.0.2.5:4000');
  assert.deepEqual(statusText(st('S', 1, { ready: false, problem: 'no stick' })), { text: 'no stick', tone: 'warn' });
});

test('server address: parse, format and the link', () => {
  assert.deepEqual(parseServer('192.0.2.10:2462'), { host: '192.0.2.10', port: '2462' });
  assert.deepEqual(parseServer('ambe.example.org'), { host: 'ambe.example.org', port: '' });
  assert.deepEqual(parseServer('[2001:db8::1]:2460'), { host: '2001:db8::1', port: '2460' });
  assert.deepEqual(parseServer('2001:db8::1'), { host: '2001:db8::1', port: '' });
  assert.equal(formatServer('ambe.example.org', ''), 'ambe.example.org:2460');
  assert.equal(formatServer('2001:db8::1', '2462'), '[2001:db8::1]:2462');
  const here = { protocol: 'http:', port: '' };
  assert.equal(serverPage('ambe.example.org', here), 'http://ambe.example.org/');
  assert.equal(serverPage('ambe.example.org', { ...here, port: '8080' }), 'http://ambe.example.org:8080/');
  assert.equal(serverPage('2001:db8::1', { protocol: 'https:', port: '8443' }), 'http://[2001:db8::1]:8080/');
  assert.equal(serverPage('a b', here), '');
  assert.equal(serverPage('x/y', here), '');
});

test('the choice of the station: old "usb" is this computer, a new server gets two ports, an old one keeps one', () => {
  const usb = choiceOf({ vocoder: 'usb', ambeDevice: '/dev/ttyUSB0' });
  assert.equal(usb.kind, '');
  assert.deepEqual(choiceKeys(usb), {});
  const fresh = chooseKind(usb, 'server', usb);
  assert.equal(fresh.port2, '2461');
  assert.deepEqual(choiceKeys({ ...fresh, host: '192.0.2.10' }), { vocoder: 'server', ambeServer: '192.0.2.10:2460', ambePort2: 2461 });
  const old = choiceOf({ vocoder: 'server', ambeServer: '192.0.2.10' });
  assert.equal(old.port2, '');
  assert.equal(chooseKind(chooseKind(old, '', old), 'server', old).port2, '');
  assert.ok(sameChoice(old, choiceOf({ vocoder: 'server', ambeServer: '192.0.2.10:2460' })));
  assert.match(choiceError(fresh), /address/);
  assert.match(choiceError({ ...old, port2: '70000' }), /timeslot 2/);
  assert.equal(choiceError(old), '');
});
