import { test } from 'node:test';
import assert from 'node:assert/strict';
import { K4H818_CTCSS, K4H818_DCS, k4h818Body, k4h818Error, k4h818FilterOn, k4h818ToneError, lastText, settingsRows, toneText, volumeIndex } from './k4h818.ts';
import type { K4H818Settings } from './types.ts';

test('the vendor tables', () => {
  assert.equal(K4H818_CTCSS.length, 38);
  assert.equal(K4H818_DCS.length, 83);
  assert.equal(volumeIndex(12, 13), 30);
  assert.equal(volumeIndex(3, 8), 0);
  assert.equal(volumeIndex(15, 15), 39);
  assert.equal(volumeIndex(1, 1), -1);
});

test('tones', () => {
  assert.equal(k4h818ToneError(''), '');
  assert.equal(k4h818ToneError('100.0'), '');
  assert.equal(k4h818ToneError('100'), '');
  assert.equal(k4h818ToneError('d023n'), '');
  assert.equal(k4h818ToneError('D754I'), '');
  assert.match(k4h818ToneError('D024N'), /DCS code 024/);
  assert.match(k4h818ToneError('101.0'), /not a standard/);
  assert.match(k4h818ToneError('D023X'), /not a standard/);
});

test('settings checks follow the node', () => {
  assert.equal(k4h818Error(undefined), '');
  assert.equal(k4h818Error({}), '');
  assert.equal(k4h818Error({ rxMHz: 446.1, txMHz: 146.52, rxTone: '100.0', txTone: 'D023N', txSte: true, squelch: 15, volume: 39, txGain: 15 }), '');
  assert.match(k4h818Error({ txMHz: 446.1 }), /receive frequency too/);
  assert.match(k4h818Error({ rxMHz: 300 }), /receive frequency/);
  assert.match(k4h818Error({ rxMHz: 446.1, txMHz: 460 }), /transmit frequency/);
  assert.equal(k4h818Error({ rxMHz: 148 }), '');
  assert.equal(k4h818Error({ rxMHz: 420 }), '');
  assert.match(k4h818Error({ rxMHz: 446.1, rxSte: true }), /needs a tone/);
  assert.match(k4h818Error({ rxMHz: 446.1, txTone: '99.9' }), /^Transmit tone/);
  assert.match(k4h818Error({ rxMHz: 446.1, squelch: 16 }), /Squelch is 0 to 15/);
  assert.match(k4h818Error({ rxMHz: 446.1, volume: 40 }), /Volume is 0 to 39/);
  assert.match(k4h818Error({ rxMHz: 446.1, txGain: 1.5 }), /TX gain/);
  assert.match(k4h818Error({ rxMHz: 446.1, txGain: -1 }), /TX gain/);
  assert.match(k4h818Error({ rxMHz: 146.5125 }), /whole number of kHz/);
  assert.match(k4h818Error({ rxMHz: 146.52, txMHz: 150 }), /144-148/);
  assert.match(k4h818Error({ rxMHz: 446.1, rxTone: '69.3' }), /not supported yet/);
});

test('the body to save', () => {
  assert.equal(k4h818Body(undefined), undefined);
  assert.equal(k4h818Body({ port: 'auto', reset: '', rxTone: ' ', squelch: '' as unknown as number }), undefined);
  assert.deepEqual(k4h818Body({ port: ' /dev/ttyUSB1 ', reset: 'gpio19', rxMHz: 446.1, txMHz: 0, rxTone: 'd023i', rxSte: true, txSte: false, squelch: 3, volume: null as unknown as number,
    filters: { emphasis: false, voiceHighPass: true } }),
  { port: '/dev/ttyUSB1', reset: 'gpio19', rxMHz: 446.1, rxTone: 'D023I', rxSte: true, squelch: 3, filters: { emphasis: false } });
  assert.equal(k4h818FilterOn(undefined, 'rssiLowPass'), true);
  assert.equal(k4h818FilterOn({ rssiLowPass: false }, 'rssiLowPass'), false);
});

test('the settings table', () => {
  const f = { emphasis: true, voiceHighPass: true, voiceLowPass: true, toneLowPass: true, toneHighPass: true, rssiLowPass: true };
  const sent: K4H818Settings = { rxKHz: 446100, txKHz: 446100, rxTone: '100.0', squelch: 5, volume1: 12, volume2: 13, txGain: 11, filters: f };
  const read: K4H818Settings = { ...sent, txTone: 'D023N', txSte: true, filters: { ...f, emphasis: false } };
  const rows = settingsRows(sent, read);
  const row = (l: string) => rows.find((r) => r.label === l)!;
  assert.equal(row('Receive (MHz)').sent, '446.100');
  assert.equal(row('Volume').sent, '30');
  assert.equal(row('Transmit tone').read, 'D023N +STE');
  assert.equal(row('Transmit tone').differs, true);
  assert.equal(row('Pre/de-emphasis').differs, true);
  assert.equal(row('Squelch').differs, false);
  assert.ok(settingsRows(undefined, read).every((r) => r.sent === '-' && !r.differs));
  assert.equal(toneText('', true), 'none');
});

test('the last session line', () => {
  assert.match(lastText(undefined), /not talked/);
  assert.equal(lastText({ firmware: 'V1.0', programmed: false, at: 'x' }, (s) => s), 'Firmware V1.0, read x.');
});
