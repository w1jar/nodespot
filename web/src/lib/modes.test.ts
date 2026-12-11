import test from 'node:test';
import assert from 'node:assert/strict';
import { isAnalogRadio, txLine, reconnectLabel, targetTag, draftOf, savePayload, missingField, dirty, targetText, targetBody, favoritesOf, recentTargets, stateText, linkStatsText, linkStatsTitle, sortModes, modeTitle, isDMRPlus, baseMode, setModeTitles, needsVocoder, radioWarning, rfNotPassedText, mmdvmWouldNeedVocoder, mmdvmDirectModes, mmdvmVocoderModes, vocoderBusy, vocoderStep, vocoderLastLine, elapsedText, vocoderStartMs, stationValue, stationHint, callsignWarning, notReadyText, notReadyShort, ECHO_CODECS, echoCodecOptions, parrotOnDMRHat, echoCodec, echoCodecValues, inboundText, refusedText, fieldShown, vocoderInstallText, MODE_ORDER } from './modes.ts';
import type { ModeInfo, Favorite, Heard, NowCall, SlotStatus, ModeStatus, ModeField } from './types';

const bm: ModeInfo = {
  name: 'bm', title: 'BrandMeister', configured: true, active: false,
  fields: [
    { key: 'dmrId', label: 'DMR ID', kind: 'text', required: true },
    { key: 'password', label: 'Password', kind: 'password', required: true, secret: true },
    { key: 'host', label: 'Host', kind: 'text', default: 'master.example.net', advanced: true },
  ],
  settings: { values: { dmrId: '1234567' } }, secretsSet: { password: true },
};

test('draft starts with saved values, defaults and empty secrets', () => {
  assert.deepEqual(draftOf(bm), { dmrId: '1234567', password: '', host: 'master.example.net' });
});

test('a blank secret is left out of the payload', () => {
  const d = draftOf(bm);
  assert.deepEqual(savePayload(bm.fields!, d), { dmrId: '1234567', host: 'master.example.net' });
  d.password = 'pw-example';
  assert.equal(savePayload(bm.fields!, d).password, 'pw-example');
});

test('missing required fields, with a saved secret counting as present', () => {
  const d = draftOf(bm);
  assert.equal(missingField(bm, d), null);
  d.dmrId = ' ';
  assert.equal(missingField(bm, d)?.key, 'dmrId');
  const fresh = { ...bm, secretsSet: {} };
  assert.equal(missingField(fresh, { ...draftOf(fresh) })?.key, 'password');
});

test('a field with a station default is optional when the station has the ID', () => {
  const m: ModeInfo = { ...bm, secretsSet: { password: true }, fields: [{ key: 'dmrId', label: 'DMR ID', kind: 'number', required: true, stationDefault: 'dmrId' }, ...bm.fields!.slice(1)] };
  const d = { ...draftOf(m), dmrId: '' };
  assert.equal(missingField(m, d), null); // the node checks when the station is not known
  assert.equal(missingField(m, d, { dmrId: 1234567 }), null);
  assert.equal(missingField(m, d, {})?.key, 'dmrId');
  assert.equal(missingField(m, { ...d, dmrId: '7654321' }, {}), null);
  assert.equal(missingField(m, d, { nxdnId: 4321 })?.key, 'dmrId');
});

test('the callsign falls back to the station, with the EchoLink suffix', () => {
  const el: ModeInfo = { name: 'echolink', title: 'EchoLink', configured: true, active: false, fields: [
    { key: 'callsign', label: 'EchoLink callsign', kind: 'text', required: true, stationDefault: 'callsign', stationSuffix: '-L' },
    { key: 'password', label: 'EchoLink password', kind: 'password', required: true, secret: true }], secretsSet: { password: true } };
  const d = draftOf(el);
  assert.equal(missingField(el, d, { callsign: 'n0call' }), null);
  assert.equal(missingField(el, d, {})?.key, 'callsign');
  assert.equal(stationValue(el.fields![0], { callsign: 'n0call' }), 'N0CALL-L');
  assert.equal(stationHint(el.fields![0], { callsign: 'n0call' }), 'from station: N0CALL-L');
  assert.equal(stationHint(el.fields![0], {}), 'the station has no callsign yet');
  assert.equal(stationValue({ key: 'id', label: 'DMR ID', kind: 'number', stationDefault: 'dmrId' }, { dmrId: 1234567 }), '1234567');
});

test('the EchoLink placeholder follows the node type, and an explicit callsign without -L or -R warns', () => {
  const f = { key: 'callsign', label: 'EchoLink callsign', kind: 'text' as const, required: true, stationDefault: 'callsign' as const, stationSuffix: '-L', stationSuffixFrom: 'nodetype' };
  const st = { callsign: 'n0call' };
  assert.equal(stationValue(f, st), 'N0CALL-L');
  assert.equal(stationValue(f, st, {}), 'N0CALL-L');
  assert.equal(stationValue(f, st, { nodetype: 'Simplex link (-L)' }), 'N0CALL-L');
  assert.equal(stationValue(f, st, { nodetype: 'Repeater (-R)' }), 'N0CALL-R');
  assert.equal(stationHint(f, st, { nodetype: 'Repeater (-R)' }), 'from station: N0CALL-R');
  assert.equal(callsignWarning(f, ''), '');
  assert.equal(callsignWarning(f, 'n0call-r'), '');
  assert.equal(callsignWarning(f, 'N0CALL-L'), '');
  assert.match(callsignWarning(f, 'N0CALL'), /single-user login/);
  assert.equal(callsignWarning({ ...f, key: 'other', stationSuffix: undefined }, 'N0CALL'), '');
});

test('the not-ready text names what is missing and says login only for passwords', () => {
  const f = bm.fields!;
  const base = { ...bm, configured: false };
  assert.equal(notReadyText({ ...base, configured: true }), '');
  assert.equal(notReadyText({ ...base, fields: [{ ...f[0], stationDefault: 'dmrId' }, f[1]], missing: ['dmrId'] }), "Set your DMR ID in Settings → Station or on this mode's page.");
  assert.equal(notReadyText({ ...base, missing: ['password'] }), 'BrandMeister needs its password.');
  assert.equal(notReadyText({ ...base, missing: ['host'] }), 'BrandMeister needs its host.');
  assert.equal(notReadyText({ ...base, title: 'TGIF', fields: [f[0], { ...f[1], label: 'Hotspot password' }], missing: ['password'] }), 'TGIF needs its hotspot password.');
  assert.doesNotMatch(notReadyText({ ...base, missing: ['dmrId'] }), /login/);
  assert.equal(notReadyShort({ ...base, missing: ['password'] }), 'Needs password');
  assert.equal(notReadyShort({ ...base }), 'Not set up');
});

test('dirty compares with the saved values', () => {
  const d = draftOf(bm);
  assert.equal(dirty(bm, d), false);
  d.password = 'x';
  assert.equal(dirty(bm, d), true);
});

test('target text and body', () => {
  assert.equal(targetText(undefined), '');
  assert.equal(targetText({ id: '91' }), '91');
  assert.equal(targetText({ id: '91', name: 'Worldwide' }), '91 Worldwide');
  assert.equal(targetText({ id: '91', name: '91' }), '91');
  assert.equal(targetText({ id: '1999', name: 'N0CALL', incoming: true }), 'Incoming from node 1999 (N0CALL)');
  assert.equal(targetText({ id: '1999', incoming: true }), 'Incoming from node 1999');
  assert.equal(targetText({ id: 'N0CALL', name: 'N0CALL', incoming: true, app: true }), 'Incoming from app: N0CALL');
  assert.equal(targetText({ id: 'N0CALL', incoming: true, app: true }), 'Incoming from app: N0CALL');
  assert.deepEqual(targetBody(' 91 '), { target: '91' });
  assert.deepEqual(targetBody('YSF1', { host: '192.0.2.5', port: 42000, name: 'Test' }), { target: 'YSF1', name: 'Test', host: '192.0.2.5', port: 42000 });
});

test('favorites of a mode: pinned first, then by position', () => {
  const f = (id: number, mode: string, pinned: boolean, position: number): Favorite => ({ id, mode, target: String(id), label: '', group: '', position, pinned, pinPosition: 0, info: null });
  const out = favoritesOf([f(1, 'bm', false, 0), f(2, 'ysf', false, 0), f(3, 'bm', true, 5), f(4, 'bm', false, 1)], 'bm');
  assert.deepEqual(out.map((x) => x.id), [3, 1, 4]);
});

test('recent targets are distinct and newest first, from calls then heard', () => {
  const calls = [{ id: 'a', kind: 'bm', target: '91', start: '', active: true }, { id: 'b', kind: 'ysf', target: 'X', start: '', active: true }] as NowCall[];
  const heard = [{ mode: 'bm', target: '91', start: '' }, { mode: 'bm', target: '3100', start: '' }, { mode: 'bm', start: '' }] as Heard[];
  assert.deepEqual(recentTargets(heard, calls, 'bm'), ['91', '3100']);
  assert.deepEqual(recentTargets(heard, calls, 'bm', 1), ['91']);
});

test('state text', () => {
  assert.equal(stateText('connected', 'TG 91'), 'Connected · TG 91');
  assert.equal(stateText('idle', 'x'), 'Idle');
  assert.equal(stateText('connected', '', 'login refused'), 'login refused');
  assert.equal(stateText(undefined), '');
});

test('DMR+ connections: kind, order, titles and the checks that follow the kind', () => {
  assert.equal(isDMRPlus('dmr'), true);
  assert.equal(isDMRPlus('dmr:k3x9a2'), true);
  for (const n of ['bm', 'dmr-other', 'dmr:', 'dmr:A B', 'dmrx', '', undefined]) assert.equal(isDMRPlus(n), false, String(n));
  assert.equal(baseMode('dmr:k3x9a2'), 'dmr');
  assert.equal(baseMode('ysf'), 'ysf');
  assert.equal(baseMode(undefined), '');
  // The connections sit after TGIF, in the order the node listed them (not by name).
  const names = sortModes([{ name: 'ysf' }, { name: 'dmr:zzzzzz' }, { name: 'echotest' }, { name: 'tgif' }, { name: 'dmr' }, { name: 'dmr:aaaaaa' }, { name: 'bm' }]).map((m) => m.name);
  assert.deepEqual(names, ['bm', 'tgif', 'dmr:zzzzzz', 'dmr', 'dmr:aaaaaa', 'ysf', 'echotest']);
  assert.equal(modeTitle('dmr:k3x9a2'), 'DMR+');
  assert.equal(modeTitle('dmr:k3x9a2', [{ ...bm, name: 'dmr:k3x9a2', title: 'FreeSTAR' }]), 'FreeSTAR');
  assert.equal(detailLine('dmr:k3x9a2', { state: 'connected', detail: 'TS2' } as ModeStatus, true), 'TS2');
  const slotField = { key: 'slot', label: 'Slot', kind: 'text' } as ModeField;
  assert.equal(fieldApplies(slotField, { name: 'dmr:k3x9a2', slots: [1, 2] }), true);
  assert.equal(fieldApplies(slotField, { name: 'tgif', slots: [1, 2] }), false);
  assert.equal(mmdvmWouldNeedVocoder('dmr:k3x9a2', 'p25'), true);
});

test('modeTitle resolves a connection name from the registry', () => {
  try {
    setModeTitles([{ ...bm, name: 'dmr:k3x9a2', title: 'FreeSTAR' }, { ...bm, name: 'dmr', title: 'DMR+ IPSC2' }, { ...bm, name: 'ysf', title: '' }]);
    assert.equal(modeTitle('dmr:k3x9a2'), 'FreeSTAR');
    assert.equal(modeTitle('dmr'), 'DMR+ IPSC2');
    assert.equal(modeTitle('dmr:zzzzzz'), 'DMR+', 'an unknown connection falls back to DMR+');
    assert.equal(modeTitle('ysf'), 'YSF');
    assert.equal(modeTitle('bm'), 'BrandMeister');
    assert.equal(modeTitle('dmr:k3x9a2', [{ ...bm, name: 'dmr:k3x9a2', title: 'Other' }]), 'Other', 'a given list wins');
    assert.equal(modeTitle('dmr:k3x9a2', undefined, { 'dmr:k3x9a2': 'Injected' }), 'Injected', 'an injected map replaces the registry');
    setModeTitles([]);
    assert.equal(modeTitle('dmr:k3x9a2'), 'DMR+');
  } finally { setModeTitles([]); }
});

test('mode order and titles', () => {
  assert.deepEqual(sortModes([{ name: 'zzz' }, { name: 'ysf' }, { name: 'allstar' }, { name: 'aaa' }]).map((m) => m.name), ['allstar', 'ysf', 'aaa', 'zzz']);
  assert.equal(modeTitle('echolink'), 'EchoLink');
  assert.equal(modeTitle('abc'), 'ABC');
  assert.equal(modeTitle('bm', [{ ...bm, title: 'BM Custom' }]), 'BM Custom');
});

test('needsVocoder: only an AMBE mode, and only until the vocoder runs', () => {
  const ambe: ModeInfo = { name: 'ysf', title: 'YSF', configured: true, active: false, needsAmbe: true };
  const plain: ModeInfo = { name: 'm17', title: 'M17', configured: true, active: false };
  const off = { installed: false, active: false, needed: ['ysf'], supported: true };
  assert.equal(needsVocoder(ambe, off), true);
  assert.equal(needsVocoder(ambe, { ...off, installed: true }), true);
  assert.equal(needsVocoder(ambe, { ...off, installed: true, active: true }), false);
  assert.equal(needsVocoder(plain, off), false);
  assert.equal(needsVocoder(ambe, null), false);
  assert.equal(needsVocoder(undefined, off), false);
});

test('needsVocoder with the mmdvm preset: never, and RF calls are not passed to the other modes', () => {
  const off = { installed: false, active: false, needed: [], supported: true };
  const mk = (name: string): ModeInfo => ({ name, title: name, configured: true, active: false, needsAmbe: true });
  for (const n of ['bm', 'dmr', 'tgif', 'ysf', 'echotest', 'p25', 'm17', 'allstar', 'echolink']) {
    assert.equal(needsVocoder(mk(n), off, 'mmdvm'), false, n);
    assert.equal(needsVocoder(mk(n), off, ' MMDVM '), false, n);
  }
  assert.equal(needsVocoder(mk('ysf'), off, 'shari'), true);
  assert.equal(needsVocoder(mk('ysf'), off, ''), true);
  for (const n of ['bm', 'dmr', 'tgif', 'beacon', 'ysf', 'nxdn']) assert.equal(rfNotPassedText(mk(n), 'mmdvm'), '', n);
  for (const n of ['echotest', 'p25', 'm17', 'allstar', 'echolink']) assert.equal(rfNotPassedText(mk(n), 'mmdvm'), 'RF calls not passed in this preview', n);
  assert.equal(rfNotPassedText(mk('ysf'), 'shari'), '');
  assert.equal(rfNotPassedText(mk('p25'), undefined), '');
  assert.equal(rfNotPassedText(undefined, 'mmdvm'), '');
});

test('Parrot on a DMR hat: the node says the radio reaches it, so no RF badge and no vocoder', () => {
  const off = { installed: false, active: false, needed: [], supported: true };
  const parrot: ModeInfo = { name: 'echotest', title: 'Parrot', configured: true, active: false, needsAmbe: false, radio: 'DMR' };
  assert.equal(rfNotPassedText(parrot, 'mmdvm', 'dmr'), '');
  assert.equal(radioLine(parrot), 'Radio: DMR');
  assert.equal(needsVocoder(parrot, off, 'mmdvm'), false);
});

test('needsVocoder with the mmdvm preset: only the modes a DMR radio reaches through the vocoder', () => {
  const off = { installed: false, active: false, needed: [], supported: true };
  const on = { installed: true, active: true, needed: [], supported: true };
  const hat: ModeInfo = { name: 'allstar', title: 'ASL', configured: true, active: false, needsAmbe: true, hatVocoder: true, radio: 'DMR, via vocoder' };
  assert.equal(needsVocoder(hat, off, 'mmdvm'), true);
  assert.equal(needsVocoder(hat, { ...off, installed: true }, 'mmdvm'), true);
  assert.equal(needsVocoder(hat, on, 'mmdvm'), false);
  assert.equal(needsVocoder(hat, null, 'mmdvm'), false);
  assert.equal(needsVocoder({ ...hat, hatVocoder: false }, off, 'mmdvm'), false);
});

test('rfNotPassedText: a mode the node says the radio reaches is not marked', () => {
  for (const [name, radio] of [['allstar', 'DMR, via vocoder'], ['echolink', 'DMR, via vocoder'], ['p25', 'DMR, transcoded'], ['m17', 'DMR, transcoded']]) {
    const m: ModeInfo = { name, title: name, configured: true, active: false, needsAmbe: true, radio };
    assert.equal(rfNotPassedText(m, 'mmdvm'), '', name);
    assert.equal(rfNotPassedText({ ...m, radio: undefined }, 'mmdvm'), 'RF calls not passed in this preview', name);
  }
});

test('radioLine and radioWarning: the radio path and the transcoding warning', () => {
  const p25: ModeInfo = { name: 'p25', title: 'P25', configured: true, active: false, radio: 'DMR, transcoded', radioWarning: 'A DMR radio reaches P25 through two vocoders, which loses audio quality. Use a P25 radio for the best audio.' };
  assert.equal(radioLine(p25), 'Radio: DMR, transcoded');
  assert.match(radioWarning(p25), /two vocoders/);
  const asl: ModeInfo = { name: 'allstar', title: 'ASL', configured: true, active: false, radio: 'DMR, via vocoder' };
  assert.equal(radioLine(asl), 'Radio: DMR, via vocoder');
  assert.equal(radioWarning(asl), '');
  assert.equal(radioWarning(undefined), '');
  assert.equal(radioLine(undefined), '');
});

const ALL = ['allstar', 'echolink', 'bm', 'dmr', 'tgif', 'ysf', 'p25', 'nxdn', 'm17', 'echotest'];
const needing = (hat?: string) => ALL.filter((n) => mmdvmWouldNeedVocoder(n, hat));

test('vocoder matrix: a DMR or YSF hat needs it for ASL, EchoLink, P25 and M17', () => {
  for (const hat of [undefined, '', 'dmr', 'ysf', 'unknown']) assert.deepEqual(needing(hat), ['allstar', 'echolink', 'p25', 'm17'], String(hat));
  assert.deepEqual(mmdvmVocoderModes('dmr'), ['allstar', 'echolink', 'p25', 'm17']);
});

test('vocoder matrix: a P25 hat needs it for the DMR networks, YSF and NXDN', () => {
  assert.deepEqual(needing('p25'), ['bm', 'dmr', 'tgif', 'ysf', 'nxdn']);
});

test('vocoder matrix: an NXDN hat is the same as DMR', () => {
  assert.deepEqual(needing('nxdn'), needing('dmr'));
  assert.deepEqual(needing('nxdn'), ['allstar', 'echolink', 'p25', 'm17']);
});

test('RF calls pass without a vocoder to the modes of the hat codec, and only those', () => {
  for (const hat of ['dmr', 'ysf', 'nxdn']) assert.deepEqual([...mmdvmDirectModes(hat)], ['bm', 'dmr', 'tgif', 'beacon', 'ysf', 'nxdn'], hat);
  assert.deepEqual([...mmdvmDirectModes('p25')], ['p25']);
  for (const hat of ['dmr', 'ysf', 'nxdn', 'p25']) {
    for (const n of ALL) assert.ok(!(mmdvmDirectModes(hat).includes(n) && mmdvmWouldNeedVocoder(n, hat)), `${hat} ${n}`);
  }
  const mk = (name: string): ModeInfo => ({ name, title: name, configured: true, active: false });
  assert.equal(rfNotPassedText(mk('p25'), 'mmdvm', 'p25'), '');
  assert.equal(rfNotPassedText(mk('bm'), 'mmdvm', 'p25'), 'RF calls not passed in this preview');
  assert.equal(rfNotPassedText(mk('ysf'), 'mmdvm', 'nxdn'), '');
});

test('vocoderBusy: while the install job runs', () => {
  const v = { installed: false, active: false, needed: [], supported: true };
  assert.equal(vocoderBusy({ ...v, job: 'running' }), true);
  assert.equal(vocoderBusy({ ...v, job: 'failed' }), false);
  assert.equal(vocoderBusy(v), false);
  assert.equal(vocoderBusy(null), false);
});

test('linkStatsText is compact and hides zero extras', () => {
  assert.equal(linkStatsText(undefined), '');
  const base = { rxVoiceFull: 3, rxVoiceMini: 120, txVoice: 0, vnakSent: 0, vnakRecv: 0, retransmits: 0, parseErrors: 0, dropped: 0, gaps: 0 };
  assert.equal(linkStatsText(base), 'rx 3+120 · tx 0 · VNAK 0/0 · retx 0');
  assert.equal(linkStatsText({ ...base, gaps: 1, dropped: 30, parseErrors: 2 }), 'rx 3+120 · tx 0 · VNAK 0/0 · retx 0 · gaps 1 · dropped 30 · bad 2');
});

test('linkStatsText shows EchoLink packet counters', () => {
  const base = { proto: 'echolink', rxVoiceFull: 310, rxVoiceMini: 0, txVoice: 25, vnakSent: 0, vnakRecv: 0, retransmits: 0, parseErrors: 0, dropped: 0, gaps: 0 };
  assert.equal(linkStatsText(base), 'rx 310 pkts · tx 25 pkts');
  assert.equal(linkStatsText({ ...base, late: 2, dropped: 4, parseErrors: 1, txErrors: 3 }), 'rx 310 pkts · tx 25 pkts · late 2 · dropped 4 · bad 1 · send errors 3');
  assert.equal(linkStatsText(base, 50), 'rx 310 pkts · tx 25 pkts · not played 50');
  assert.equal(linkStatsText(base, 0), 'rx 310 pkts · tx 25 pkts');
  assert.match(linkStatsTitle(base), /audio packets/);
  assert.match(linkStatsTitle({ ...base, proto: undefined }), /VNAK/);
});

// ---- The Modes page helpers.
import { addedModeNames, rowModes, notAddedModes, withAdded, pickerModes, orderModes } from './modes.ts';
import { CONFIRM_MS, pendingOutcome, pickerKind, m17Tune, m17Split, m17Pick, targetValue, modeChip, favoritesInOrder, findFavorite, favoriteBlock, defaultFavName, validFavName, favoriteActive, pinnedFavorites, hasTarget, M17_MODULES } from './modes.ts';

const fav = (id: number, mode: string, target: string, over: Partial<Favorite> = {}): Favorite => ({ id, mode, target, label: target, group: '', position: id, pinned: false, pinPosition: 0, info: null, ...over });

test('a mode switch is confirmed, waiting or not confirmed after five seconds', () => {
  assert.equal(pendingOutcome(null, 'bm', 1000), 'none');
  const p = { mode: 'ysf', since: 1000 };
  assert.equal(pendingOutcome(p, 'ysf', 1100), 'confirmed');
  assert.equal(pendingOutcome(p, 'bm', 1000 + CONFIRM_MS - 1), 'waiting');
  assert.equal(pendingOutcome(p, 'bm', 1000 + CONFIRM_MS), 'unconfirmed');
  assert.equal(pendingOutcome({ mode: '', since: 0 }, undefined, 10), 'confirmed');
});

test('each mode gets the right kind of target picker', () => {
  const m = (name: string, needsHost = false) => ({ name, title: name, configured: true, active: false, needsHost }) as ModeInfo;
  assert.equal(pickerKind(m('allstar')), 'nodes');
  assert.equal(pickerKind(m('echolink')), 'nodes');
  assert.equal(pickerKind(m('ysf', true)), 'hosts');
  assert.equal(pickerKind(m('m17', true)), 'hosts');
  assert.equal(pickerKind(m('m17')), 'hosts');
  assert.equal(pickerKind(m('bm')), 'talkgroups');
  assert.equal(pickerKind(m('tgif')), 'talkgroups');
  assert.equal(pickerKind(m('dmr')), 'plain');
  assert.equal(pickerKind(m('echotest')), 'none');
  assert.equal(pickerKind(undefined), 'none');
  assert.equal(hasTarget(m('echotest')), false);
});

test('the M17 target joins the reflector and the module', () => {
  assert.equal(M17_MODULES.length, 26);
  assert.equal(m17Tune('m17-xxx', 'c'), 'M17-XXX C');
  assert.equal(m17Tune(' M17-XXX  b ', 'C'), 'M17-XXX B');
  assert.equal(m17Tune('nonsense', 'C'), '');
  assert.deepEqual(m17Split('M17-XXX C'), { reflector: 'M17-XXX', module: 'C' });
  assert.equal(m17Split('M17-XXX'), null);
  assert.deepEqual(m17Pick('m17-xxx', 'D'), { reflector: 'M17-XXX', module: 'D' });
  assert.deepEqual(m17Pick('M17-XXX B', 'D'), { reflector: 'M17-XXX', module: 'B' });
  assert.equal(m17Pick('junk', 'D'), null);
  assert.equal(m17Pick('M17-XXXX', 'D'), null);
  assert.equal(targetValue('m17', 'M17-XXX', 'D'), 'M17-XXX D');
  assert.equal(targetValue('bm', ' 91 ', 'D'), '91');
});

test('a mode button shows not set up, ready, or the link state of the active mode', () => {
  const base = { name: 'bm', title: 'BM', configured: true, active: false } as ModeInfo;
  assert.deepEqual(modeChip({ ...base, configured: false }, 'bm', 'connected'), { tone: 'unset', text: 'Set up' });
  assert.deepEqual(modeChip(base, '', undefined), { tone: 'off', text: 'Ready' });
  assert.deepEqual(modeChip(base, 'bm', 'connected'), { tone: 'ok', text: 'Connected' });
  assert.deepEqual(modeChip(base, 'bm', 'connecting'), { tone: 'warn', text: 'Connecting' });
  assert.deepEqual(modeChip(base, 'bm', 'error'), { tone: 'err', text: 'Error' });
  assert.deepEqual(modeChip({ ...base, name: 'echotest' }, 'echotest', 'connected'), { tone: 'ok', text: 'Running' });
  assert.deepEqual(modeChip({ ...base, error: 'x' }, 'allstar', 'connected'), { tone: 'err', text: 'Error' });
});

test('favorites keep the server order; the pinned ones follow the Pinned row order', () => {
  const all = [fav(1, 'bm', '91'), fav(2, 'ysf', 'YSF-TEST', { pinned: true, pinPosition: 2 }), fav(3, 'bm', '3100'), fav(4, 'bm', '9', { pinned: true, pinPosition: 0 }), fav(5, 'allstar', '1', { pinned: true, pinPosition: 1 })];
  assert.deepEqual(favoritesInOrder(all, 'bm').map((f) => f.id), [1, 3, 4]);
  assert.deepEqual(pinnedFavorites(all).map((f) => f.id), [4, 5, 2]);
  assert.deepEqual(all.map((f) => f.id), [1, 2, 3, 4, 5]); // the input is not reordered
  assert.deepEqual(pinnedFavorites([fav(7, 'bm', '1', { pinned: true }), fav(6, 'bm', '2', { pinned: true })]).map((f) => f.id), [7, 6]); // equal places keep the server order
});

test('saving the current target as a favorite is blocked when empty or already saved', () => {
  const all = [fav(1, 'bm', '91')];
  assert.equal(favoriteBlock(all, 'bm', ' '), 'Enter or connect a target first');
  assert.equal(favoriteBlock(all, 'bm', '91'), 'Already a favorite');
  assert.equal(favoriteBlock(all, 'ysf', '91'), '');
  assert.equal(findFavorite(all, 'bm', ' 91 ')?.id, 1);
});

test('favorite names: default and validation', () => {
  assert.equal(defaultFavName('91', 'World-wide'), 'World-wide');
  assert.equal(defaultFavName('91', '91'), '91');
  assert.equal(defaultFavName('91'), '91');
  assert.equal(defaultFavName('x', 'y'.repeat(60)).length, 40);
  // The talkgroup list names a favorite when nothing else does; a picked name wins.
  assert.equal(defaultFavName('91', '', 'World-wide'), 'World-wide');
  assert.equal(defaultFavName('91', '91', 'World-wide'), 'World-wide');
  assert.equal(defaultFavName('91', 'My TG', 'World-wide'), 'My TG');
  assert.equal(defaultFavName('91', undefined, ''), '91');
  assert.equal(defaultFavName('91', undefined, '91'), '91');
  assert.equal(validFavName('  Club  '), 'Club');
  assert.equal(validFavName('   '), null);
  assert.equal(validFavName('a'.repeat(41)), null);
  assert.equal(validFavName('bad\u0007name'), null);
});

test('a favorite is active when its mode is active and the target matches', () => {
  assert.equal(favoriteActive({ mode: 'bm', target: '91' }, 'bm', { id: '91' }), true);
  assert.equal(favoriteActive({ mode: 'bm', target: '91' }, 'ysf', { id: '91' }), false);
  assert.equal(favoriteActive({ mode: 'bm', target: '91' }, 'bm', { id: '3100' }), false);
  assert.equal(favoriteActive({ mode: 'bm', target: '91' }, 'bm', undefined), false);
  assert.equal(favoriteActive({ mode: 'm17', target: 'M17-XXX C' }, 'm17', { id: 'M17-XXX' }), true);
  assert.equal(favoriteActive({ mode: 'ysf', target: 'ysf-test' }, 'ysf', { id: 'YSF-TEST' }), true);
});

test('parrot codec: choices, saved value and the values to save', () => {
  assert.deepEqual(ECHO_CODECS.map((o) => o.value), ['plain', 'ambe', 'imbe', 'codec2', 'gsm', 'ulaw']);
  assert.equal(ECHO_CODECS.find((o) => o.value === 'ulaw')?.label, 'µ-law (ASL)');
  const m = { name: 'echotest', title: 'Parrot', configured: true, active: false, settings: { values: { codec: 'AMBE', playback_delay_ms: '1500' } } } as ModeInfo;
  assert.equal(echoCodec(m), 'ambe');
  assert.equal(echoCodec(undefined), 'plain');
  assert.equal(echoCodec({ ...m, settings: { values: { codec: 'bogus' } } }), 'plain');
  assert.deepEqual(echoCodecValues(m, 'gsm'), { codec: 'gsm', playback_delay_ms: '1500' });
  assert.deepEqual(echoCodecValues(undefined, 'imbe'), { codec: 'imbe' });
});

test('the mode row lists the added modes; a node from before keeps what it showed', () => {
  const l = [{ name: 'allstar', configured: true }, { name: 'bm', configured: true }, { name: 'nxdn', configured: true }, { name: 'm17', configured: false }];
  const names = (x: { name: string }[]) => x.map((m) => m.name);
  // Migration: no saved list = every mode that is not hidden, in the saved order.
  assert.deepEqual(addedModeNames(l, undefined, null), ['allstar', 'bm', 'nxdn', 'm17']);
  assert.deepEqual(addedModeNames(l, ['bm'], undefined, ['nxdn']), ['nxdn', 'allstar', 'm17']);
  // A saved list (a new node saves []) wins over the hidden list.
  assert.deepEqual(addedModeNames(l, ['bm'], []), []);
  assert.deepEqual(addedModeNames(l, ['bm'], ['bm', 'zzz']), ['bm'], 'unknown names are ignored');
  assert.deepEqual(names(rowModes(l, ['nxdn', 'allstar'], '')), ['allstar', 'nxdn']);
  assert.deepEqual(names(rowModes(l, [], '')), [], 'an empty row');
  assert.deepEqual(names(rowModes(l, ['allstar'], 'bm')), ['allstar', 'bm'], 'a running mode that was not added still shows');
  assert.deepEqual(names(notAddedModes(l, ['allstar'], 'bm')), ['nxdn', 'm17'], 'the picker lists what the row lacks');
  assert.deepEqual(names(notAddedModes(l, [], '', ['m17'])), ['m17', 'allstar', 'bm', 'nxdn']);
  assert.deepEqual(withAdded(['bm'], 'nxdn', true), ['bm', 'nxdn']);
  assert.deepEqual(withAdded(['bm', 'nxdn'], 'bm', true), ['nxdn', 'bm']);
  assert.deepEqual(withAdded(['bm', 'nxdn'], 'bm', false), ['nxdn']);
  assert.deepEqual(names(pickerModes(l, ['bm', 'm17'])), ['bm'], 'not-added and not-ready modes are not offered');
  assert.deepEqual(names(pickerModes(l, ['bm'], ['nxdn'])), ['bm', 'nxdn'], 'an existing favorite keeps its mode');
});

test('EchoLink results read as location, kind and status', async () => {
  const { echoDetail, echoKindLabel, echoStatusLabel } = await import('./modes.ts');
  assert.equal(echoDetail({ location: 'Springfield, ST', kind: 'link', status: 'online' }), 'Springfield, ST · Link · Online');
  assert.equal(echoDetail({ kind: 'conference', status: 'busy' }), 'Conference · Busy');
  assert.equal(echoDetail({ kind: 'repeater' }), 'Repeater');
  assert.equal(echoKindLabel('nope'), 'User');
  assert.equal(echoStatusLabel(''), '');
  assert.equal(echoStatusLabel('away'), 'Away');
});

test('vocoderStep: the latest meaningful apt line decides', () => {
  assert.equal(vocoderStep(''), 'starting');
  assert.equal(vocoderStep(undefined), 'starting');
  assert.equal(vocoderStep('Something odd'), 'starting');
  assert.equal(vocoderStep('Waiting for cache lock: Could not get lock /var/lib/dpkg/lock-frontend'), 'waiting for other system updates to finish');
  assert.equal(vocoderStep('E: Could not get lock /var/lib/dpkg/lock'), 'waiting for other system updates to finish');
  assert.equal(vocoderStep('Waiting for dpkg frontend lock'), 'waiting for other system updates to finish');
  assert.equal(vocoderStep('Get:1 http://192.0.2.1/debian stable InRelease'), 'downloading');
  assert.equal(vocoderStep('Hit:2 http://192.0.2.1/debian stable'), 'downloading');
  assert.equal(vocoderStep('Fetched 12 MB in 3s\nReading package lists...'), 'downloading');
  assert.equal(vocoderStep('Get:1 x\nUnpacking foo (1.0) ...\n'), 'installing');
  assert.equal(vocoderStep('Selecting previously unselected package foo.'), 'installing');
  assert.equal(vocoderStep('Setting up foo (1.0) ...'), 'installing');
  assert.equal(vocoderStep('Waiting for cache lock\nGet:1 x\nsome noise\n'), 'downloading');
});

test('vocoderLastLine: the last non-empty line', () => {
  assert.equal(vocoderLastLine('a\nE: Unable to locate package x\n\n'), 'E: Unable to locate package x');
  assert.equal(vocoderLastLine(''), '');
  assert.equal(vocoderLastLine(undefined), '');
});

test('elapsedText: seconds, then minutes and seconds', () => {
  assert.equal(elapsedText(1000, 1000), '0 s');
  assert.equal(elapsedText(0, 45_000), '45 s');
  assert.equal(elapsedText(0, 60_000), '1 min 0 s');
  assert.equal(elapsedText(0, 130_500), '2 min 10 s');
  assert.equal(elapsedText(5000, 1000), '0 s');
});

test('vocoderStartMs: jobStarted wins, else when the page first saw the job', () => {
  const v = { installed: false, active: false, needed: [], supported: true, job: 'running' as const };
  assert.equal(vocoderStartMs({ ...v, jobStarted: '2026-01-02T03:04:05Z' }, 99), Date.parse('2026-01-02T03:04:05Z'));
  assert.equal(vocoderStartMs(v, 99), 99);
  assert.equal(vocoderStartMs({ ...v, jobStarted: 'garbage' }, 99), 99);
  assert.equal(vocoderStartMs(null, 99), 99);
});

import { needsModesRefresh } from './modes.ts';
import type { NodeJSON } from './types';

const nj = (active: string, state?: 'connected' | 'idle', id?: string): NodeJSON =>
  ({ started: '', active, mode: active ? { mode: active, title: '', active: true, state: state ?? 'idle', target: id ? { id } : undefined } : undefined }) as unknown as NodeJSON;

test('needsModesRefresh: first status or an empty list refreshes', () => {
  assert.equal(needsModesRefresh(null, nj('ysf'), true), true);
  assert.equal(needsModesRefresh(nj('ysf'), nj('ysf'), false), true);
});

test('needsModesRefresh: a quiet poll does not refresh', () => {
  assert.equal(needsModesRefresh(nj('ysf', 'connected', 'A'), nj('ysf', 'connected', 'A'), true), false);
});

test('needsModesRefresh: active mode, target and link changes refresh', () => {
  assert.equal(needsModesRefresh(nj('ysf'), nj('bm'), true), true);
  assert.equal(needsModesRefresh(nj('ysf', 'connected', 'A'), nj('ysf', 'connected', 'B'), true), true);
  assert.equal(needsModesRefresh(nj('ysf', 'connected', 'B'), nj('ysf', 'idle'), true), true);
  assert.equal(needsModesRefresh(nj('ysf', 'idle'), nj('ysf', 'connected', 'A'), true), true);
});

test('needsModesRefresh: a change on TS1 or a slot swap refreshes in Split', () => {
  const sp = (a1: string, a2: string, id1?: string): NodeJSON => ({ started: '', active: a2, split: true, mode: a2 ? { mode: a2, state: 'idle' } : undefined,
    slots: [{ slot: 1, active: a1 || undefined, mode: a1 ? { mode: a1, state: id1 ? 'connected' : 'idle', target: id1 ? { id: id1 } : undefined } : undefined }, { slot: 2, active: a2 || undefined }] }) as unknown as NodeJSON;
  assert.equal(needsModesRefresh(sp('allstar', 'echolink'), sp('allstar', 'echolink'), true), false);
  assert.equal(needsModesRefresh(sp('allstar', 'echolink'), sp('ysf', 'echolink'), true), true); // TS2 and legacy fields unchanged
  assert.equal(needsModesRefresh(sp('', 'echolink'), sp('ysf', 'echolink'), true), true);
  assert.equal(needsModesRefresh(sp('ysf', 'echolink', 'A'), sp('ysf', 'echolink', 'B'), true), true);
  assert.equal(needsModesRefresh(sp('ysf', 'echolink', 'A'), sp('ysf', 'echolink'), true), true);
  assert.equal(needsModesRefresh(nj('ysf'), { ...nj('ysf'), split: true } as NodeJSON, true), true);
});

test('needsModesRefresh: a mode that only goes from connecting to ready refreshes (Split chip)', () => {
  const sp = (state: string): NodeJSON => ({ started: '', active: 'bm', split: true, mode: { mode: 'bm', state },
    slots: [{ slot: 1, active: 'bm', mode: { mode: 'bm', state } }, { slot: 2 }] }) as unknown as NodeJSON;
  assert.equal(needsModesRefresh(sp('connecting'), sp('connecting'), true), false);
  assert.equal(needsModesRefresh(sp('connecting'), sp('ready'), true), true);
  assert.equal(needsModesRefresh(nj('bm', 'idle'), { ...nj('bm'), mode: { mode: 'bm', state: 'ready' } } as unknown as NodeJSON, true), true);
});

// A number input may hand a JS number to the draft; nothing may call string methods on it.
import { asText } from './modes.ts';
test('asText turns numbers, null and undefined into text', () => {
  assert.equal(asText(1234567), '1234567');
  assert.equal(asText(0), '0');
  assert.equal(asText(null), '');
  assert.equal(asText(undefined), '');
  assert.equal(asText(' x '), ' x ');
});
test('savePayload, missingField, dirty and callsignWarning accept number-typed drafts', () => {
  const m = { name: 'dmr', title: 'DMR', configured: false, fields: [
    { key: 'dmr_id', label: 'DMR ID', kind: 'number', required: true },
    { key: 'color', label: 'Color', kind: 'number' },
    { key: 'callsign', label: 'Callsign', kind: 'text', stationSuffix: '-L' },
  ], settings: { values: { dmr_id: '1234567' } } } as unknown as ModeInfo;
  const draft = { dmr_id: 1234567, color: 2, callsign: 'N0CALL' } as unknown as Record<string, string>;
  assert.deepEqual(savePayload(m.fields!, draft), { dmr_id: '1234567', color: '2', callsign: 'N0CALL' });
  assert.equal(missingField(m, draft), null);
  assert.equal(missingField(m, { dmr_id: 0 } as unknown as Record<string, string>), null); // 0 is typed text "0", not empty
  assert.equal(dirty(m, draft), true); // color typed
  assert.equal(dirty(m, { dmr_id: 1234567, color: '', callsign: '' } as unknown as Record<string, string>), false);
  assert.doesNotThrow(() => callsignWarning(m.fields![2], 5 as unknown as string));
});

import { fieldApplies, visibleFields, detailLine, radioLine, noteLine, optionText } from './modes.ts';

test('hat-only fields show only with an MMDVM hat', () => {
  const f = [
    { key: 'dmrId', label: 'DMR ID', kind: 'number' as const },
    { key: 'connection', label: 'Connection', kind: 'select' as const, options: ['homebrew', 'rewind'], hatOnly: true },
  ];
  assert.deepEqual(visibleFields(f, true).map((x) => x.key), ['dmrId', 'connection']);
  assert.deepEqual(visibleFields(f, false).map((x) => x.key), ['dmrId']);
  assert.deepEqual(visibleFields(f).map((x) => x.key), ['dmrId']);
});

test('the detail line shows for an active, connected BrandMeister or DMR mode, unless it repeats the target', () => {
  const dyn = 'Homebrew · TG 91';
  const st = { mode: 'bm', title: 'BrandMeister', active: true, state: 'connected' as const, target: { id: '91' }, detail: dyn };
  assert.equal(detailLine('bm', st, true), dyn);
  assert.equal(detailLine('bm', st, false), '');
  assert.equal(detailLine('bm', { ...st, state: 'ready' as const }, true), '');
  assert.equal(detailLine('tgif', { ...st, mode: 'tgif' }, true), '');
  assert.equal(detailLine('dmr', { ...st, mode: 'dmr', detail: 'TG 91' }, true), '');
  assert.equal(detailLine('bm', undefined, true), '');
});

test('the radio line says a DMR radio reaches YSF and NXDN repacked', () => {
  assert.equal(radioLine({ radio: 'DMR, repacked' }), 'Radio: DMR, repacked');
  assert.equal(radioLine({}), '');
  assert.equal(radioLine(undefined), '');
});

test('the note line shows only on the active mode', () => {
  const st = { note: 'TG 91 is static on TS1; not sent on TS2. Set the radio channel to TS1.' };
  assert.equal(noteLine(st, true), st.note);
  assert.equal(noteLine(st, false), '');
  assert.equal(noteLine({}, true), '');
  assert.equal(noteLine(undefined, true), '');
});

test('a select option shows its label when the field has one', () => {
  const f = { optionLabels: { both: 'Both', '1': 'TS1 only' } };
  assert.equal(optionText(f, 'both'), 'Both');
  assert.equal(optionText(f, '1'), 'TS1 only');
  assert.equal(optionText(f, '2'), '2');
  assert.equal(optionText({}, 'x'), 'x');
});

test('incoming ASL connections', () => {
  assert.equal(inboundText(undefined), '');
  assert.equal(inboundText({ listening: true, port: 4569 }), 'Accepting incoming connections on UDP 4569');
  assert.equal(inboundText({ listening: false, port: 4569, reason: 'ASL is not the active mode' }), 'Not accepting: ASL is not the active mode');
  assert.equal(inboundText({ listening: false, port: 4569 }), 'Not accepting: not listening');
  const fmt = (d: Date) => d.toISOString();
  assert.equal(refusedText(undefined), '');
  assert.equal(refusedText({ node: '1998', name: 'N1CALL', at: '2026-11-30T12:00:00Z', reason: 'node 1998 is on the block list' }, fmt),
    'Last refused: node 1998 (N1CALL), 2026-11-30T12:00:00.000Z (node 1998 is on the block list)');
  assert.equal(refusedText({ node: '1998', at: '2026-11-30T12:00:00Z', reason: 'already linked', busy: true }, fmt),
    'Last busy: node 1998, 2026-11-30T12:00:00.000Z (already linked)');
  assert.equal(refusedText({ node: '1998', at: 'bad', reason: '' }, fmt), 'Last refused: node 1998, bad');
  assert.equal(refusedText({ node: '', app: true, callsign: 'N0CALL', at: '2026-11-30T12:00:00Z', reason: 'callsign N0CALL is on the block list' }, fmt),
    'Last refused: app N0CALL, 2026-11-30T12:00:00.000Z (callsign N0CALL is on the block list)');
  assert.equal(refusedText({ node: '', app: true, at: '2026-11-30T12:00:00Z', reason: 'bad app password' }, fmt),
    'Last refused: app, 2026-11-30T12:00:00.000Z (bad app password)');
});

test('fields shown only while another is on', () => {
  const f = { key: 'inbound_apps', label: 'Apps', kind: 'bool' as const, showIf: 'inbound' };
  assert.equal(fieldShown(f, { inbound: 'true' }), true);
  assert.equal(fieldShown(f, { inbound: 'false' }), false);
  assert.equal(fieldShown(f, {}), false);
  assert.equal(fieldShown({ key: 'node', label: 'Node', kind: 'text' as const }, {}), true);
  const p = { key: 'timer', label: 'Timer', kind: 'text' as const, showIf: 'options_format=freedmr' };
  assert.equal(fieldShown(p, { options_format: 'freedmr' }), true);
  assert.equal(fieldShown(p, { options_format: 'dmrplus' }), false);
  assert.equal(fieldShown(p, {}), false);
});

test('targetTag shortens Talkgroup to TG and keeps other labels', () => {
  assert.equal(targetTag({ targetLabel: 'Talkgroup' } as ModeInfo), 'TG');
  assert.equal(targetTag({ targetLabel: 'Reflector' } as ModeInfo), 'Reflector');
  assert.equal(targetTag(undefined), 'Target');
});

test('the Timeslot field is hidden while the mode keeps a talkgroup per slot', () => {
  const slot = { key: 'slot', label: 'Timeslot', kind: 'select' as const, options: ['1', '2'] };
  const other = { key: 'dmrId', label: 'DMR ID', kind: 'number' as const };
  assert.equal(fieldApplies(slot, { slots: [1, 2] }), false);
  assert.equal(fieldApplies(slot, { slots: [1] }), false);
  assert.equal(fieldApplies(slot, { slots: [] }), true);
  assert.equal(fieldApplies(slot, undefined), true);
  assert.equal(fieldApplies(other, { slots: [1, 2] }), true);
  // DMR+ keeps the Timeslot field on a duplex hat: its master needs a talkgroup on the right slot.
  assert.equal(fieldApplies(slot, { name: 'dmr', slots: [1, 2] }), true);
  assert.equal(fieldApplies(slot, { name: 'bm', slots: [1, 2] }), false);
});

test('a managed field (DMR+ static talkgroups) is neither saved nor dirty from the form', () => {
  const m = { name: 'dmr', title: 'DMR+', configured: true, active: false, settings: { values: { statics: '2:91' } },
    fields: [{ key: 'dmr_id', label: 'DMR ID', kind: 'number' as const }, { key: 'statics', label: 'Static talkgroups', kind: 'text' as const, managed: true }] };
  const d = draftOf(m);
  assert.equal(d.statics, '2:91');
  assert.deepEqual(savePayload(m.fields, d), { dmr_id: '' });
  assert.equal(dirty(m, { ...d, statics: '1:5' }), false);
  assert.equal(dirty(m, { ...d, dmr_id: '1234567' }), true);
});

test('vocoderInstallText: says what waits with an MMDVM hat', () => {
  assert.match(vocoderInstallText('usb', undefined), /BrandMeister, TGIF, Beacon, DMR\+, YSF and NXDN have no voice until it finishes/);
  for (const hat of [undefined, 'dmr']) {
    const t = vocoderInstallText('mmdvm', hat);
    assert.match(t, /Your radio already works on BrandMeister, TGIF, Beacon and DMR\+ through the hat/);
    assert.match(t, /ASL, EchoLink, P25 or M17 wait until it finishes/);
    assert.doesNotMatch(t, /have no voice/);
  }
  for (const hat of ['ysf', 'nxdn', 'p25']) assert.equal(vocoderInstallText('mmdvm', hat), "Installing the AMBE vocoder. This can take a few minutes. Calls in the hat's own mode don't need it.");
});

test('reconnectLabel names the target', () => {
  assert.equal(reconnectLabel({ targetLabel: 'Talkgroup' } as ModeInfo, { id: '92' }), 'Reconnect TG 92');
  assert.equal(reconnectLabel({ targetLabel: 'Reflector' } as ModeInfo, { id: '12301', name: 'M17-123' }), 'Reconnect M17-123');
  assert.equal(reconnectLabel({ targetLabel: 'Reflector' } as ModeInfo, { id: '12301' }), 'Reconnect 12301');
  assert.equal(reconnectLabel({ targetLabel: 'Node' } as ModeInfo, { id: '1999', name: 'N0CALL' }), 'Reconnect 1999');
  assert.equal(reconnectLabel(undefined, undefined), 'Reconnect');
});

test('parrot codec options: on a DMR hat plain is a passthrough, the rest keep their labels', () => {
  const label = (l: { value: string; label: string }[], v: string) => l.find((o) => o.value === v)?.label;
  for (const [preset, hat] of [['mmdvm', undefined], ['mmdvm', ''], ['mmdvm', 'dmr'], [' MMDVM ', 'dmr']] as const) {
    const o = echoCodecOptions(preset, hat);
    assert.equal(label(o, 'plain'), 'DMR passthrough (as received)', `${preset} ${hat}`);
    assert.deepEqual(o.map((x) => x.value), ['plain', 'ambe', 'imbe', 'codec2', 'gsm', 'ulaw']);
    assert.equal(label(o, 'ambe'), 'AMBE (DMR, YSF, NXDN)');
    assert.equal(label(o, 'ulaw'), 'µ-law (ASL)');
  }
  for (const [preset, hat] of [[undefined, undefined], ['shari', 'dmr'], ['mmdvm', 'ysf'], ['mmdvm', 'nxdn'], ['mmdvm', 'p25']] as const) {
    assert.equal(label(echoCodecOptions(preset, hat), 'plain'), 'Plain (no codec)', `${preset} ${hat}`);
    assert.equal(parrotOnDMRHat(preset, hat), false);
  }
});

test('needsVocoder on a DMR hat: the Parrot needs it only with a codec other than plain', () => {
  const off = { installed: false, active: false } as never;
  const plain = { name: 'echotest', needsAmbe: false, hatVocoder: false } as ModeInfo;
  const gsm = { name: 'echotest', needsAmbe: true, hatVocoder: true } as ModeInfo;
  assert.equal(needsVocoder(plain, off, 'mmdvm'), false);
  assert.equal(needsVocoder(gsm, off, 'mmdvm'), true);
});

test('isAnalogRadio: a present sound-chip radio, not a hat', () => {
  assert.equal(isAnalogRadio({ present: true, preset: 'shari-usb' }), true);
  assert.equal(isAnalogRadio({ present: false, kind: 'mmdvm', preset: 'mmdvm' }), false);
  assert.equal(isAnalogRadio({ present: true, preset: 'mmdvm' }), false);
  assert.equal(isAnalogRadio({ present: false }), false);
  assert.equal(isAnalogRadio(undefined), false);
});

test('txLine: where a key-up goes on an analog radio', () => {
  const bm = { name: 'bm', title: 'BrandMeister', targetLabel: 'Talkgroup', configured: true, active: true } as ModeInfo;
  const ysf = { name: 'ysf', title: 'YSF', targetLabel: 'Reflector', configured: true, active: true } as ModeInfo;
  const asl = { name: 'allstar', title: 'ASL', targetLabel: 'Node', configured: true, active: true } as ModeInfo;
  assert.deepEqual(txLine(bm, { target: { id: '91' } }, true, true), { text: 'Your transmissions go to TG 91', warn: false });
  assert.deepEqual(txLine(asl, { target: { id: '1997' } }, true, true), { text: 'Your transmissions go to node 1997', warn: false });
  assert.deepEqual(txLine(ysf, { target: { id: '12345', name: 'Example' } }, true, true), { text: 'Your transmissions go to reflector 12345 Example', warn: false });
  assert.deepEqual(txLine(bm, {}, true, true), { text: 'Nothing tuned: your transmissions are not sent', warn: true });
  assert.deepEqual(txLine(bm, undefined, true, true), { text: 'Nothing tuned: your transmissions are not sent', warn: true });
});

test('txLine: not shown on a hat, an inactive mode, the Parrot, an unready mode or an incoming link', () => {
  const bm = { name: 'bm', title: 'BrandMeister', targetLabel: 'Talkgroup', configured: true, active: true } as ModeInfo;
  const t = { target: { id: '91' } };
  assert.equal(txLine(bm, t, true, false), null);
  assert.equal(txLine(bm, t, false, true), null);
  assert.equal(txLine({ ...bm, name: 'echotest', title: 'Parrot' }, {}, true, true), null);
  assert.equal(txLine({ ...bm, configured: false }, {}, true, true), null);
  assert.equal(txLine(bm, { target: { id: '1999', incoming: true } }, true, true), null);
  assert.equal(txLine(undefined, t, true, true), null);
});

test('Beacon is a mode of its own, listed right before the Parrot with a room target', () => {
  assert.equal(modeTitle('beacon'), 'Beacon');
  const order = [...MODE_ORDER];
  assert.equal(order.indexOf('beacon') + 1, order.indexOf('echotest'));
  assert.equal(pickerKind({ name: 'beacon', title: 'Beacon', fields: [] } as unknown as ModeInfo), 'plain');
});

test('orderModes: listed modes first in the listed order, the rest in the built-in order, unknown names ignored', () => {
  const l = [{ name: 'allstar' }, { name: 'bm' }, { name: 'nxdn' }, { name: 'm17' }];
  const names = (x: { name: string }[]) => x.map((m) => m.name);
  const base = names(orderModes(l, undefined));
  assert.deepEqual(names(orderModes(l, [])), base, 'no order is the built-in order');
  assert.deepEqual(names(orderModes(l, ['m17', 'ghost', 'bm'])), ['m17', 'bm', ...base.filter((n) => n !== 'm17' && n !== 'bm')]);
  assert.deepEqual(names(orderModes(l, ['m17', 'm17'])), ['m17', ...base.filter((n) => n !== 'm17')], 'a repeated name counts once');
  assert.deepEqual(names(orderModes(l, [...base].reverse())), [...base].reverse());
  assert.deepEqual(names(pickerModes([{ name: 'bm', configured: true }, { name: 'nxdn', configured: true }], ['bm', 'nxdn'], [], ['nxdn'])), ['nxdn', 'bm'], 'the pickers use the order');
  assert.equal(l.length, 4, 'the input is not changed');
});
