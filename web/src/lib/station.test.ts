import test from 'node:test';
import assert from 'node:assert/strict';
import { toneError, validateStation, stationBody, digitalIdError, digitalIdValue, essidError, normalizeEssid, duplexEssidError, DUPLEX_ESSID_WARNING } from './station.ts';
import type { Station } from './types';

const st = (o: Partial<Station['radio']> = {}, callsign = 'N0CALL'): Station => ({ callsign, radio: { frequencyMHz: 146.52, tone: '100.0', squelch: 4, ...o }, id: {}, advanced: {} });

test('tones', () => {
  assert.equal(toneError(''), '');
  assert.equal(toneError('100.0'), '');
  assert.equal(toneError('d023n'), '');
  assert.notEqual(toneError('100'), '');
  assert.notEqual(toneError('D23N'), '');
});

test('callsign check', () => {
  assert.equal(validateStation(st(), true), '');
  assert.notEqual(validateStation(st({}, ''), true), '');
  assert.notEqual(validateStation(st({}, 'ABCDEF'), true), '');
  assert.notEqual(validateStation(st({}, 'N0 CALL'), false), '');
});

test('radio fields are skipped for a radioless node', () => {
  assert.equal(validateStation(st({ frequencyMHz: 5, tone: 'bad' }), false), '');
  assert.notEqual(validateStation(st({ frequencyMHz: 5 }), true), '');
  assert.notEqual(validateStation(st({ squelch: 9 }), true), '');
  assert.notEqual(validateStation(st({ tone: 'bad' }), true), '');
});

test('body upper-cases the callsign and drops empty numbers', () => {
  const b = stationBody(st({ frequencyMHz: undefined, squelch: undefined, tone: ' 100.0 ' }, ' n0call '), true);
  assert.equal(b.callsign, 'N0CALL');
  assert.equal(b.radio.tone, '100.0');
  assert.equal('frequencyMHz' in b.radio, false);
  assert.equal('squelch' in b.radio, false);
  assert.equal(stationBody(st({}, 'n1call'), false).callsign, 'N1CALL');
});

test('digital ID ranges', () => {
  assert.equal(digitalIdError('DMR ID', undefined, 16777215), '');
  assert.equal(digitalIdError('DMR ID', null, 16777215), '');
  assert.equal(digitalIdError('DMR ID', '', 16777215), '');
  assert.equal(digitalIdError('DMR ID', 0, 16777215), '');
  assert.equal(digitalIdError('DMR ID', 1234567, 16777215), '');
  assert.equal(digitalIdError('DMR ID', 16777215, 16777215), '');
  assert.match(digitalIdError('DMR ID', 16777216, 16777215), /DMR ID/);
  assert.notEqual(digitalIdError('DMR ID', -5, 16777215), '');
  assert.notEqual(digitalIdError('DMR ID', 12.5, 16777215), '');
  assert.notEqual(digitalIdError('DMR ID', '12ab', 16777215), '');
  assert.equal(digitalIdError('NXDN ID', 65535, 65535), '');
  assert.match(digitalIdError('NXDN ID', 65536, 65535), /NXDN ID/);
});

test('station check includes the digital IDs, which are optional', () => {
  assert.equal(validateStation({ ...st(), dmrId: 1234567, nxdnId: 4321 }, true), '');
  assert.equal(validateStation({ ...st(), dmrId: undefined, nxdnId: undefined }, true), '');
  assert.match(validateStation({ ...st(), dmrId: 99999999 }, true), /DMR ID/);
  assert.match(validateStation({ ...st(), nxdnId: 70000 }, false), /NXDN ID/);
});

test('body leaves out unset digital IDs', () => {
  assert.equal(digitalIdValue(null), undefined);
  assert.equal(digitalIdValue(''), undefined);
  assert.equal(digitalIdValue(0), undefined);
  assert.equal(digitalIdValue('1234567'), 1234567);
  const b = stationBody({ ...st(), dmrId: '1234567' as unknown as number, nxdnId: null as unknown as number }, true);
  assert.equal(b.dmrId, 1234567);
  assert.equal('nxdnId' in b, false);
  assert.equal('dmrId' in stationBody({ ...st(), dmrId: 0 }, false), false);
});

test('stationBody keeps only the zero fallback ID', () => {
  assert.equal(stationBody({ ...st(), fallbackId: 'zero' }, false).fallbackId, 'zero');
  assert.equal('fallbackId' in stationBody({ ...st(), fallbackId: 'station' }, false), false);
  assert.equal('fallbackId' in stationBody({ ...st() }, false), false);
});

const hat = (mmdvm: Station['radio']['mmdvm'], essid?: string, essidDuplex?: string): Station => ({ ...st({ preset: 'mmdvm', mmdvm }), essid, essidDuplex });

test('ESSID format: empty or 01 to 99', () => {
  for (const v of [undefined, '', '1', '01', '99', ' 7 ']) assert.equal(essidError('ESSID', v), '', String(v));
  for (const v of ['0', '00', '100', 'ab', '1.5', '-1']) assert.notEqual(essidError('ESSID', v), '', v);
  assert.equal(normalizeEssid('7'), '07');
  assert.equal(normalizeEssid(' 12 '), '12');
  assert.equal(normalizeEssid(undefined), '');
});

test('validateStation checks both ESSIDs', () => {
  assert.equal(validateStation({ ...st(), essid: '01', essidDuplex: '02' }, true), '');
  assert.match(validateStation({ ...st(), essid: '100' }, true), /^ESSID must be/);
  assert.match(validateStation({ ...st(), essidDuplex: 'x' }, false), /^ESSID \(Duplex\) must be/);
});

test('stationBody keeps two-digit ESSIDs and leaves empty ones out', () => {
  const b = stationBody({ ...st(), essid: '3', essidDuplex: '' }, true);
  assert.equal(b.essid, '03');
  assert.equal('essidDuplex' in b, false);
  assert.equal('essid' in stationBody(st(), true), false);
});

test('Duplex needs two different ESSIDs, empty counting as a value', () => {
  const saved = hat({ duplex: false }, '01', '02'); // an MMDVM hat on Simplex
  assert.equal(duplexEssidError(false, { essid: '1', essidDuplex: '1' }, saved), ''); // not Duplex: no rule
  assert.equal(duplexEssidError(true, { essid: '01', essidDuplex: '02' }, saved), '');
  assert.equal(duplexEssidError(true, { essid: '1', essidDuplex: '01' }, saved), DUPLEX_ESSID_WARNING);
  assert.equal(duplexEssidError(true, {}, saved), DUPLEX_ESSID_WARNING); // both empty
  assert.equal(duplexEssidError(true, { essid: '01' }, saved), ''); // one empty, one not
});

test('an unchanged Duplex station, and a radio that was no hat, can still save', () => {
  const same = hat({}, '01', '01'); // saved as Duplex with equal ESSIDs (an old config)
  assert.equal(duplexEssidError(true, { essid: '01', essidDuplex: '01' }, same), '');
  assert.equal(duplexEssidError(true, { essid: '01', essidDuplex: '' }, same), ''); // not equal
  assert.equal(duplexEssidError(true, { essid: '02', essidDuplex: '02' }, same), DUPLEX_ESSID_WARNING); // changed
  assert.equal(duplexEssidError(true, { essid: '', essidDuplex: '' }, st({ preset: 'sa818' })), ''); // was no hat
  assert.equal(duplexEssidError(true, { essid: '', essidDuplex: '' }, null), '');
  // Moving a hat from Split to Duplex with equal ESSIDs is refused.
  assert.equal(duplexEssidError(true, { essid: '01', essidDuplex: '01' }, hat({ split: true }, '01', '01')), DUPLEX_ESSID_WARNING);
});
