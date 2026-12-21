import test from 'node:test';
import assert from 'node:assert/strict';
import { DEFAULT_MODE, QSO_MODES, bandFor, blankQso, dayRange, elapsed, exportName, fmtTime, fmtUtc, importSummary, joinTime, lookupFill, newestOpen, parseTz, presetQuery, qsoComment, qsoFromCaller, splitTime, startMode, toInput, tzName, utcClock, where } from './qso.ts';
// The local-time tests need a known zone: one with daylight saving time, west of UTC.
process.env.TZ = 'America/New_York';
import type { Caller } from './nowcalling.ts';

const base: Caller = { kind: 'bm', slots: true, active: false };
const defs = { stationCallsign: 'N0CALL', gridSquare: 'AA00aa', frequencyMHz: 438.8, band: '70cm', clockSynced: true, ownCalls: ['N0CALL', 'N0CALL-B'], ownIds: ['3109001', '3109003'] };

test('a DMR caller: call, TG, ID, name and the node frequency', () => {
  const q = qsoFromCaller({ ...base, call: 'k1abc', name: 'Pat', dmrId: '3100001', target: '91', start: '2026-12-09T14:30:05.789Z' }, defs);
  assert.deepEqual(q, { call: 'K1ABC', timeOn: '2026-12-09T14:30:05.000Z', mode: 'bm', rstSent: '59', rstRcvd: '59', name: 'Pat', tg: '91', dmrId: '3100001', freqMHz: 438.8, band: '70cm', myGrid: 'AA00aa', stationCallsign: 'N0CALL' });
});
test('a reflector mode puts the target in the link, not the TG', () => {
  const q = qsoFromCaller({ ...base, kind: 'ysf', call: 'N0DEMO', target: 'YSF-TEST', start: '2026-12-09T10:00:00Z' }, null);
  assert.equal(q.link, 'YSF-TEST'); assert.equal(q.tg, undefined); assert.equal(q.freqMHz, undefined);
});
test('AllStar: no call, name or notes; the node and its description are the link', () => {
  const q = qsoFromCaller({ ...base, kind: 'allstar', call: 'TEST01', name: 'Pat Example', node: '1037', target: '1037', start: '2026-12-09T10:00:00Z' }, defs);
  assert.equal(q.call, ''); assert.equal(q.name, undefined); assert.equal(q.notes, undefined); assert.equal(q.link, '1037');
  assert.equal(qsoFromCaller({ ...base, kind: 'allstar', call: 'TEST01', node: '52879', target: '52879', targetName: '*FIRESIDE*', start: '2026-12-09T10:00:00Z' }, null).link, '52879 (*FIRESIDE*)');
  assert.equal(qsoFromCaller({ ...base, kind: 'allstar', node: '52879', start: '2026-12-09T10:00:00Z' }, null).link, '52879');
});
test('no start time: now, to the second', () => {
  const q = qsoFromCaller({ ...base, call: 'N0CALL' }, null, new Date('2026-12-09T08:00:01.900Z'));
  assert.equal(q.timeOn, '2026-12-09T08:00:01.000Z');
});
test('blank QSO and toInput', () => {
  assert.equal(blankQso(defs, '', new Date('2026-12-09T08:00:00Z')).myGrid, 'AA00aa');
  const { id: _i, ...rest } = { id: 1, call: 'K1ABC', timeOn: 'x', mode: 'bm', createdAt: 'a', updatedAt: 'b', exportedAt: 'c' };
  assert.deepEqual(toInput({ id: 1, ...rest } as never), { call: 'K1ABC', timeOn: 'x', mode: 'bm' });
});
test('UTC text, elapsed and where', () => {
  assert.equal(fmtUtc('2026-12-09T14:30:05Z'), '2026-12-09 14:30:05');
  assert.equal(fmtUtc('2026-12-09T14:30:05Z', false), '2026-12-09 14:30');
  assert.equal(fmtUtc('nope'), '');
  assert.equal(elapsed('2026-12-09T14:00:00Z', Date.parse('2026-12-09T14:01:05Z')), '01:05');
  assert.equal(elapsed('2026-12-09T14:00:00Z', Date.parse('2026-12-09T15:02:03Z')), '1:02:03');
  assert.equal(elapsed('2026-12-09T14:00:00Z', Date.parse('2026-12-09T13:00:00Z')), '00:00');
  assert.equal(where({ tg: '91' }), 'TG 91'); assert.equal(where({ link: 'YSF-TEST' }), 'YSF-TEST'); assert.equal(where({}), '');
});
test('export presets (UTC) always ask for finished QSOs', () => {
  const now = new Date('2026-12-09T23:59:00Z');
  assert.deepEqual(presetQuery('since', now), { ended: true, since: true });
  assert.deepEqual(presetQuery('today', now), { ended: true, from: '2026-12-09', to: '2026-12-09' });
  assert.deepEqual(presetQuery('week', now), { ended: true, from: '2026-12-03', to: '2026-12-09' });
  assert.deepEqual(presetQuery('month', now), { ended: true, from: '2026-11-10', to: '2026-12-09' });
  assert.deepEqual(presetQuery('all', now), { ended: true });
  assert.deepEqual(presetQuery('custom', now, '2026-12-01', ''), { ended: true, from: '2026-12-01' });
  assert.equal(exportName(new Date('2026-12-09T14:30:05Z'), 'adif'), 'nodespot-qso-20261209-143005.adi');
  assert.equal(exportName(new Date('2026-12-09T14:30:05Z'), 'csv'), 'nodespot-qso-20261209-143005.csv');
});
test('the window shows the newest open QSO', () => {
  const q = (id: number, timeOn: string, timeOff?: string) => ({ id, timeOn, timeOff });
  assert.equal(newestOpen([]), undefined);
  assert.equal(newestOpen([q(1, '2026-12-09T10:00:00Z', '2026-12-09T10:05:00Z')]), undefined);
  assert.equal(newestOpen([q(1, '2026-12-09T10:00:00Z'), q(2, '2026-12-09T11:00:00Z'), q(3, '2026-12-09T09:00:00Z')])?.id, 2);
  assert.equal(newestOpen([q(1, '2026-12-09T10:00:00Z'), q(2, '2026-12-09T10:00:00Z')])?.id, 2);
  assert.equal(newestOpen([q(5, '2026-12-09T12:00:00Z', '2026-12-09T12:01:00Z'), q(4, '2026-12-09T10:00:00Z')])?.id, 4);
});

test('an NXDN caller: the NXDN ID is not a DMR ID', () => {
  const q = qsoFromCaller({ ...base, kind: 'nxdn', call: 'K1ABC', dmrId: '4321', target: '65000' }, defs);
  assert.equal(q.call, 'K1ABC'); assert.equal(q.dmrId, undefined); assert.equal(q.mode, 'nxdn');
});

test('your own transmission starts with no call, name or DMR ID', () => {
  const own = { ...base, name: 'Pat', target: '91', start: '2026-12-09T14:30:05Z' };
  const check = (c: Partial<Caller>) => {
    const q = qsoFromCaller({ ...own, ...c }, defs);
    assert.equal(q.call, ''); assert.equal(q.name, undefined); assert.equal(q.dmrId, undefined);
    assert.equal(q.tg, '91'); assert.equal(q.timeOn, '2026-12-09T14:30:05.000Z'); assert.equal(q.mode, c.kind ?? 'bm');
    assert.equal(q.freqMHz, 438.8); assert.equal(q.band, '70cm'); assert.equal(q.myGrid, 'AA00aa');
  };
  check({ call: 'n0call', dmrId: '3109999' });
  check({ call: 'N0CALL/P' });
  check({ call: 'N0CALL-L' });
  check({ call: 'VE3/N0CALL' });
  check({ call: 'N0CALL-B' }); // a call saved for a mode
  check({ call: 'K1ABC', dmrId: '3109001' }); // own ID
  check({ dmrId: '310900142' }); // own ID + ESSID 42
  check({ dmrId: '310900101' });
  check({ kind: 'beacon', call: 'K1ABC', dmrId: '3109003', target: '91' }); // a per-network ID
});
test('a caller that is not you is prefilled; ID extensions only of 7-digit IDs, 01 to 99', () => {
  for (const c of [{ call: 'K1ABC', dmrId: '3100002' }, { call: 'N0CALLX', dmrId: '3100011' }, { call: 'K1ABC', dmrId: '310900100' }, { call: 'K1ABC', dmrId: '3109001421' }]) {
    const q = qsoFromCaller({ ...base, name: 'Pat', ...c }, defs);
    assert.equal(q.call, c.call); assert.equal(q.name, 'Pat'); assert.equal(q.dmrId, c.dmrId);
  }
  assert.equal(qsoFromCaller({ ...base, call: 'N0CALL' }, null).call, 'N0CALL'); // defaults not loaded: nothing known
});
test('the band follows the frequency', () => {
  assert.equal(bandFor(438.8), '70cm'); assert.equal(bandFor(145.5), '2m'); assert.equal(bandFor(14.2), '20m');
  assert.equal(bandFor(0), ''); assert.equal(bandFor(NaN), ''); assert.equal(bandFor(100), '');
});
test('no node frequency: the band of the last QSO is the prefill, the node frequency wins when known', () => {
  const unknown = { ...defs, frequencyMHz: 0, band: '' };
  const t = new Date('2026-12-09T08:00:00Z');
  assert.equal(blankQso(unknown, '', t).band, undefined);
  const b = blankQso({ ...unknown, lastBand: '2m', lastFreqMHz: 145.5 }, '', t);
  assert.equal(b.band, '2m'); assert.equal(b.freqMHz, 145.5);
  const onlyBand = blankQso({ ...unknown, lastBand: '20m' }, '', t);
  assert.equal(onlyBand.band, '20m'); assert.equal(onlyBand.freqMHz, undefined);
  const known = blankQso({ ...defs, lastBand: '2m', lastFreqMHz: 145.5 }, '', t);
  assert.equal(known.band, '70cm'); assert.equal(known.freqMHz, 438.8);
});

// The same cases as TestComment in internal/qsolog/qsolog_test.go: qsoComment() and Comment() must give the same text.
test('qsoComment matches the Go Comment()', () => {
  const cases: [string, Parameters<typeof qsoComment>[0], string][] = [
    ['bm', { mode: 'bm', tg: '91' }, 'BrandMeister TG 91'],
    ['tgif notes', { mode: 'tgif', tg: '31665', notes: 'nice\nsignal' }, 'TGIF TG 31665 - nice signal'],
    ['dmr connection', { mode: 'dmr:k3x9a2', tg: '9' }, 'DMR+ TG 9'],
    ['beacon', { mode: 'beacon', tg: '38306' }, 'Beacon TG 38306'],
    ['ysf', { mode: 'ysf', link: 'YSF-TEST' }, 'YSF YSF-TEST'],
    ['p25', { mode: 'p25', link: '10200', notes: 'nice signal' }, 'P25 TG 10200 - nice signal'],
    ['nxdn', { mode: 'nxdn', tg: '65000' }, 'NXDN TG 65000'],
    ['m17', { mode: 'm17', link: 'M17-XXX C' }, 'M17 M17-XXX C'],
    ['dstar', { mode: 'dstar', link: 'REF001 C' }, 'D-STAR REF001 C'],
    ['allstar', { mode: 'allstar', link: '52879 (*FIRESIDE*)' }, 'AllStar 52879 (*FIRESIDE*)'],
    ['echolink', { mode: 'echolink', link: '123456' }, 'EchoLink 123456'],
    ['no where', { mode: 'ysf', notes: 'hi' }, 'YSF - hi'],
    ['network only', { mode: 'ysf' }, 'YSF'],
    ['rf only keeps the notes', { mode: 'fm', link: 'x', notes: 'simplex' }, 'simplex'],
    ['parrot', { mode: 'echotest' }, ''],
  ];
  for (const [name, q, want] of cases) assert.equal(qsoComment(q), want, name);
});

test('a blank QSO always has a mode the server accepts (the Add button once sent none: "Unknown mode")', () => {
  const now = new Date('2026-12-09T08:00:00Z');
  assert.equal(blankQso(defs, '', now).mode, DEFAULT_MODE);
  assert.equal(blankQso(null, undefined, now).mode, DEFAULT_MODE);
  assert.equal(blankQso(defs, 'dmr:k3x9a2', now).mode, 'dmr'); // a DMR+ connection suffix is dropped
  assert.equal(blankQso(defs, 'bm', now).mode, 'bm');
  assert.equal(startMode('nonsense'), DEFAULT_MODE);
  assert.equal(startMode('YSF'), 'ysf');
  assert.ok(QSO_MODES.includes(DEFAULT_MODE));
  // The list matches the server's (internal/qsolog modeBases) so every offered mode can be saved and exported.
  assert.deepEqual([...QSO_MODES].sort(), ['allstar', 'beacon', 'bm', 'dmr', 'dstar', 'echolink', 'echotest', 'fm', 'm17', 'nxdn', 'p25', 'tgif', 'ysf']);
});
test('the time zone choice defaults to local', () => {
  assert.equal(parseTz(null), 'local'); assert.equal(parseTz(''), 'local'); assert.equal(parseTz('junk'), 'local');
  assert.equal(parseTz('utc'), 'utc'); assert.equal(parseTz('local'), 'local');
  assert.equal(tzName('utc'), 'UTC'); assert.equal(tzName('local'), 'America/New_York');
});
test('local and UTC text of an instant (EST in winter, EDT in summer)', () => {
  assert.equal(fmtTime('2026-12-09T14:30:05Z', 'utc'), '2026-12-09 14:30:05');
  assert.equal(fmtTime('2026-12-09T14:30:05Z', 'local'), '2026-12-09 09:30:05');
  assert.equal(fmtTime('2026-12-09T14:30:05Z', 'local', false), '2026-12-09 09:30');
  assert.equal(fmtTime('2026-07-01T02:30:00Z', 'local'), '2026-06-30 22:30:00'); // the date changes too
  assert.equal(fmtTime('nope', 'local'), ''); assert.equal(fmtTime(undefined, 'local'), '');
});
test('date and time inputs: split and join are inverse in both clocks', () => {
  assert.deepEqual(splitTime('2026-12-09T03:30:05Z', 'local'), { d: '2026-12-08', t: '22:30:05' });
  assert.deepEqual(splitTime('2026-12-09T03:30:05Z', 'utc'), { d: '2026-12-09', t: '03:30:05' });
  assert.deepEqual(splitTime(undefined, 'local'), { d: '', t: '' });
  assert.equal(joinTime('2026-12-08', '22:30:05', 'local'), '2026-12-09T03:30:05Z');
  assert.equal(joinTime('2026-12-08', '22:30', 'local'), '2026-12-09T03:30:00Z'); // an input without seconds
  assert.equal(joinTime('2026-12-09', '03:30:05', 'utc'), '2026-12-09T03:30:05Z');
  assert.equal(joinTime('2026-07-01', '12:00:00', 'local'), '2026-07-01T16:00:00Z'); // EDT, UTC-4
  assert.equal(joinTime('', '12:00', 'utc'), ''); assert.equal(joinTime('2026-12-09', '', 'local'), ''); assert.equal(joinTime('2026-13-45', '99:99', 'local'), '');
  for (const iso of ['2026-12-09T14:30:05Z', '2026-03-08T07:00:00Z', '2026-11-01T12:59:59Z']) for (const tz of ['local', 'utc'] as const) {
    const { d, t } = splitTime(iso, tz); assert.equal(joinTime(d, t, tz), iso);
  }
});
test('the date filters follow the clock: a local day is a UTC range', () => {
  assert.deepEqual(dayRange('2026-12-09', '2026-12-10', 'utc'), { from: '2026-12-09', to: '2026-12-10' });
  assert.deepEqual(dayRange('', '', 'utc'), {}); assert.deepEqual(dayRange('', '', 'local'), {});
  // 9 December 00:00 EST is 05:00 UTC; 10 December 23:59:59 EST is 11 December 04:59:59 UTC.
  assert.deepEqual(dayRange('2026-12-09', '2026-12-10', 'local'), { from: '2026-12-09T05:00:00', to: '2026-12-11T04:59:59' });
  assert.deepEqual(dayRange('2026-12-09', '', 'local'), { from: '2026-12-09T05:00:00' });
  assert.deepEqual(dayRange('', '2026-07-01', 'local'), { to: '2026-07-02T03:59:59' }); // EDT
  // The day the clocks go forward (8 March 2026) has 23 hours: it ends at 03:59:59 UTC of the 9th, not 04:59:59.
  assert.deepEqual(dayRange('2026-03-08', '2026-03-08', 'local'), { from: '2026-03-08T05:00:00', to: '2026-03-09T03:59:59' });
});
test('a looked-up name and grid fill only empty fields', () => {
  assert.deepEqual(lookupFill({ name: 'Pat', grid: 'AA00aa' }, { name: '', grid: '' }), { name: 'Pat', grid: 'AA00aa' });
  assert.deepEqual(lookupFill({ name: 'Pat', grid: 'AA00aa' }, { name: 'Sam', grid: '' }), { grid: 'AA00aa' });
  assert.deepEqual(lookupFill({ name: 'Pat', grid: 'AA00aa' }, { name: '  ', grid: 'BB11bb' }), { name: 'Pat' });
  assert.deepEqual(lookupFill({ name: 'Pat', grid: '' }, { name: '', grid: '' }), { name: 'Pat' });
  assert.deepEqual(lookupFill({ name: '', grid: '' }, { name: '', grid: '' }), {});
  assert.deepEqual(lookupFill(null, { name: '', grid: '' }), {});
});

test('the import summary names only what happened', () => {
  assert.equal(importSummary({ imported: 3, duplicates: 0, skipped: 0 }), 'Imported 3 QSOs');
  assert.equal(importSummary({ imported: 1, duplicates: 2, skipped: 0 }), 'Imported 1 QSO, 2 already in the log');
  assert.equal(importSummary({ imported: 0, duplicates: 0, skipped: 4 }), 'Imported 0 QSOs, 4 skipped');
});

test('utcClock is HH:MM:SS in UTC', () => {
  assert.equal(utcClock(Date.UTC(2026, 11, 9, 4, 5, 9)), '04:05:09');
  assert.equal(utcClock(Date.UTC(2026, 11, 9, 23, 59, 59, 999)), '23:59:59');
});
