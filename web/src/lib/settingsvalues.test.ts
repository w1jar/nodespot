import { test } from 'node:test';
import assert from 'node:assert/strict';
import { channelValue, displayValue, interfaceValue } from './settingsvalues.ts';

const node = (radio: object) => ({ radio: { present: false, ...radio } }) as Parameters<typeof interfaceValue>[1];
const st = (radio: object) => ({ radio }) as Parameters<typeof interfaceValue>[0];

test('interfaceValue names the radio in use', () => {
  assert.equal(interfaceValue(null, null), '');
  assert.equal(interfaceValue(null, node({ kind: 'mmdvm' })), 'MMDVM hat');
  assert.equal(interfaceValue(null, node({ present: true, sa818: true, preset: 'shari-usb' })), 'SA818');
  assert.equal(interfaceValue(null, node({ present: true, preset: 'k4h818-usb' })), 'K4H818');
  assert.equal(interfaceValue(null, node({ present: true, preset: 'uri' })), 'Sound chip');
  assert.equal(interfaceValue(null, node({})), 'None');
});

test('channelValue is the frequency nodespot sets, and empty when the radio is set by hand', () => {
  assert.equal(channelValue(st({ frequencyMHz: 433.55 }), node({ present: true, sa818: true })), '433.55 MHz');
  assert.equal(channelValue(st({ frequencyMHz: 433 }), node({ present: true, sa818: true })), '433.0 MHz');
  assert.equal(channelValue(st({ frequencyMHz: 433.55 }), node({ present: true })), '');
  assert.equal(channelValue(st({ mmdvm: { hatMode: 'ysf', txFreqHz: 438800000 } }), node({ kind: 'mmdvm' })), 'YSF, 438.8 MHz');
  assert.equal(channelValue(st({ mmdvm: {} }), node({ kind: 'mmdvm' })), '');
});

test('displayValue', () => {
  assert.equal(displayValue({ display: { enabled: true } }), 'OLED');
  assert.equal(displayValue({ display: { enabled: true, type: 'nextion' } }), 'Nextion');
  assert.equal(displayValue({}), 'Off');
});
