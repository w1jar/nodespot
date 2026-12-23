import test from 'node:test';
import assert from 'node:assert/strict';
import { callItems, collapseHeard, dedupeHeard, heardItems, mergeHeard, searchHeard, targetCell } from './lastheard.ts';
import type { Heard, NowCall } from './types';

const h = (o: Partial<Heard> = {}): Heard => ({ mode: 'bm', callsign: 'N0CALL', target: '91', start: '2026-11-20T10:00:00Z', end: '2026-11-20T10:00:05Z', ...o });
const c = (o: Partial<NowCall> = {}): NowCall => ({ id: 'a', kind: 'allstar', call: 'N1CALL', target: '1000', start: '2026-11-20T10:05:00Z', end: '2026-11-20T10:05:09Z', active: false, ...o });

test('targetCell formats by mode', () => {
  assert.equal(targetCell('bm', '91'), '91');
  assert.equal(targetCell('dmr:k3x9a2', '91'), '91');
  assert.equal(targetCell('allstar', '1000'), '1000');
  assert.equal(targetCell('ysf', 'YSF-TEST'), 'YSF-TEST');
  assert.equal(targetCell('bm', undefined), '');
});

test('heardItems: one row per heard entry with the mode title and links', () => {
  const [r] = heardItems([h({ id: 1234567, name: 'Pat Example', place: 'Springfield, XX' })]);
  assert.equal(r.call, 'N0CALL');
  assert.equal(r.mode, 'BrandMeister');
  assert.equal(r.target, '91');
  assert.equal(r.person, 'Pat Example · Springfield, XX');
  assert.equal(r.qrz, 'https://www.qrz.com/db/N0CALL');
  assert.notEqual(r.radioid, '');
  assert.equal(heardItems([h({ callsign: '', id: 1234567 })])[0].call, 'ID 1234567');
  assert.equal(heardItems([h({ callsign: '' })])[0].call, 'Unknown');
});

test('callItems: ASL rows show the node description', () => {
  const [r] = callItems([c({ desc: 'Hub (fake)', node: '1000' })]);
  assert.equal(r.mode, 'ASL');
  assert.equal(r.person, 'Hub (fake)');
  assert.equal(r.target, '1000');
});

test('mergeHeard: newest first, the same call from both sources once, limited', () => {
  const heard = [h(), h({ callsign: 'N1CALL', mode: 'allstar', target: '1000', start: '2026-11-20T10:05:00Z', end: '2026-11-20T10:05:09Z' })];
  const rows = mergeHeard([c()], heard);
  assert.equal(rows.length, 2);
  assert.equal(rows[0].call, 'N1CALL');
  assert.equal(mergeHeard([c()], heard, 1).length, 1);
  assert.deepEqual(mergeHeard(undefined, undefined), []);
});

test('callItems: the place is "City, Region, Country" (US state spelled out), else the location', () => {
  const [us] = callItems([c({ kind: 'bm', call: 'N0CALL', first: 'Pat', city: 'Springfield', state: 'Illinois', country: 'United States' })]);
  assert.match(us.person, /Springfield, Illinois, United States/);
  const [intl] = callItems([c({ kind: 'bm', call: 'N1CALL', first: 'Sam', city: 'Exampleton', state: 'Ontario', country: 'Canada' })]);
  assert.match(intl.person, /Exampleton, Ontario, Canada/);
  const [loc] = callItems([c({ kind: 'ysf', call: 'N1CALL', first: 'Sam', location: 'Sampleburg, ST' })]);
  assert.match(loc.person, /Sampleburg, ST/);
  const [as] = callItems([c({ kind: 'allstar', desc: 'Hub (fake)', city: 'Springfield', state: 'Illinois' })]);
  assert.equal(as.person, 'Hub (fake)');
});

test('mergeHeard: the same ASL transmission from both sources is one row, the resolved one', () => {
  const heard = [h({ mode: 'allstar', callsign: '1997', name: 'Fav Hub', target: '1997', start: '2026-11-20T10:05:01Z', end: '2026-11-20T10:05:09Z' })];
  const recent = [c({ call: 'N1CALL', target: '1997', desc: 'Example Hub', node: '1997', start: '2026-11-20T10:05:00Z', end: '2026-11-20T10:05:09Z' })];
  const rows = mergeHeard(recent, heard);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].call, 'N1CALL');
  assert.equal(rows[0].person, 'Example Hub');
  // Far apart in time: two transmissions.
  const later = [h({ mode: 'allstar', callsign: '1997', target: '1997', start: '2026-11-20T10:09:00Z', end: '2026-11-20T10:09:05Z' })];
  assert.equal(mergeHeard(recent, later).length, 2);
});

test('collapseHeard: consecutive repeats become one row with a count; another station in between breaks the run', () => {
  const rows = mergeHeard(undefined, [
    h({ mode: 'allstar', callsign: 'N1CALL', target: '1997', start: '2026-11-20T10:00:00Z', end: '2026-11-20T10:00:05Z' }),
    h({ mode: 'allstar', callsign: 'N1CALL', target: '1997', start: '2026-11-20T10:01:00Z', end: '2026-11-20T10:01:05Z' }),
    h({ mode: 'allstar', callsign: 'N1CALL', target: '1997', start: '2026-11-20T10:02:00Z', end: '2026-11-20T10:02:05Z' }),
    h({ mode: 'allstar', callsign: 'N2CALL', target: '1997', start: '2026-11-20T10:03:00Z', end: '2026-11-20T10:03:05Z' }),
    h({ mode: 'allstar', callsign: 'N1CALL', target: '1997', start: '2026-11-20T10:04:00Z', end: '2026-11-20T10:04:05Z' }),
  ]);
  assert.deepEqual(rows.map((r) => [r.call, r.count]), [['N1CALL', undefined], ['N2CALL', undefined], ['N1CALL', 3]]);
  assert.equal(rows[2].at, Date.parse('2026-11-20T10:02:05Z'));
  const one = [rows[0]];
  assert.equal(collapseHeard(one)[0].count, undefined);
  assert.equal(collapseHeard([rows[0], { ...rows[0], target: '2000' }]).length, 2);
});

test('rows heard on an analog radio carry the local radio tag', () => {
  assert.equal(heardItems([h({ via: 'local' })])[0].via, 'local radio');
  assert.equal(callItems([c({ kind: 'bm', via: 'local' })])[0].via, 'local radio');
});

test('rows sent from a browser (push-to-talk) carry the Web tag', () => {
  assert.equal(heardItems([h({ via: 'web' })])[0].via, 'Web');
  assert.equal(callItems([c({ kind: 'bm', via: 'web' })])[0].via, 'Web');
});

test('rows heard on the radio carry the via RF tag', () => {
  assert.equal(heardItems([h({ via: 'rf', slot: 2 })])[0].via, 'via RF');
  assert.equal(heardItems([h()])[0].via, '');
  assert.equal(callItems([c({ kind: 'bm', via: 'rf' })])[0].via, 'via RF');
});

test('rows carry the caller for the details sheet, with the slot only where slots apply', () => {
  const [a] = heardItems([h({ slot: 1, id: 1234567 })], (m) => m === 'bm');
  assert.equal(a.caller.slots, true);
  assert.equal(a.caller.slot, 1);
  assert.equal(a.caller.dmrId, '1234567');
  assert.equal(heardItems([h({ slot: 1 })])[0].caller.slots, false);
  assert.equal(callItems([c({ kind: 'bm', slot: 2 })], () => true)[0].caller.slots, true);
  assert.equal(mergeHeard(undefined, [h({ callsign: '' })], 12)[0].caller.call, '');
});

test('a call with no audio says so, from either source, and is not collapsed with calls that had audio', () => {
  const start = '2026-12-05T12:00:00Z', end = '2026-12-05T12:00:02Z';
  const h: Heard[] = [{ mode: 'bm', callsign: 'N0CALL', id: 1234567, target: '91', start, end, noAudio: true }];
  assert.equal(heardItems(h)[0].noAudio, true);
  const c: NowCall[] = [{ id: 'bm:x:N0CALL', kind: 'bm', call: 'N0CALL', dmrId: '1234567', target: '91', start, end, active: false, noAudio: true }];
  assert.equal(callItems(c)[0].noAudio, true);
  const plain: NowCall[] = [{ id: 'bm:y:N0CALL', kind: 'bm', call: 'N0CALL', dmrId: '1234567', first: 'Pat', target: '91', start, end, active: false }];
  const rows = mergeHeard(plain, h);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].noAudio, true); // the richer row, still flagged
  const later: Heard[] = [{ mode: 'bm', callsign: 'N0CALL', id: 1234567, target: '91', start: '2026-12-05T12:01:00Z', end: '2026-12-05T12:01:05Z' }, ...h];
  const two = mergeHeard([], later);
  assert.equal(two.length, 2);
  assert.equal(two[0].noAudio, undefined);
  assert.equal(two[1].noAudio, true);
});

test('mergeHeard: the modes filter applies before the limit, and an empty set filters nothing', () => {
  const heard = [
    ...[0, 1, 2].map((i) => h({ mode: 'bm', callsign: `N0BM${i}`, start: `2026-11-20T10:0${i}:00Z`, end: `2026-11-20T10:0${i}:05Z` })),
    ...[3, 4, 5].map((i) => h({ mode: 'allstar', callsign: `N0AS${i}`, target: '1000', start: `2026-11-20T10:0${i}:00Z`, end: `2026-11-20T10:0${i}:05Z` })),
  ];
  const all = mergeHeard(undefined, heard, 3);
  assert.deepEqual(all.map((r) => r.modeName), ['allstar', 'allstar', 'allstar']);
  const bm = mergeHeard(undefined, heard, 3, () => false, new Set(['bm']));
  assert.deepEqual(bm.map((r) => r.call), ['N0BM2', 'N0BM1', 'N0BM0']);
  assert.equal(mergeHeard(undefined, heard, 12, () => false, ['bm', 'allstar']).length, 6);
  assert.equal(mergeHeard(undefined, heard, 12, () => false, new Set()).length, 6);
  assert.equal(mergeHeard(undefined, heard, 12, () => false, ['ysf']).length, 0);
});

test('mergeHeard: an unbounded limit returns every row, so a caller can slice and tell whether more exist', () => {
  const heard = [0, 1, 2, 3, 4].map((i) => h({ callsign: `N0X${i}`, start: `2026-11-20T10:0${i}:00Z`, end: `2026-11-20T10:0${i}:05Z` }));
  const all = mergeHeard(undefined, heard, Infinity);
  assert.equal(all.length, 5);
  assert.deepEqual(all.slice(0, 3), mergeHeard(undefined, heard, 3));
});

test('items carry the raw mode name', () => {
  assert.equal(heardItems([h()])[0].modeName, 'bm');
  assert.equal(callItems([c()])[0].modeName, 'allstar');
});

test('an RF row carries its quality, also when the same call is merged with a strip row', () => {
  const rows = heardItems([h({ via: 'rf', ber: 0.008, loss: 0 }), h({ callsign: 'N1CALL' })]);
  assert.equal(rows[0].quality, 'BER 0.8 % \u00b7 loss 0.0 %');
  assert.equal(rows[1].quality, undefined);
  const dup = dedupeHeard([{ ...rows[1], key: 'a', start: 1000, at: 1000 }, { ...rows[0], key: 'b', start: 1500, at: 1500, person: 'x' }]);
  assert.equal(dup.length, 1);
  assert.equal(dup[0].quality, 'BER 0.8 % \u00b7 loss 0.0 %');
});

const found = (rows: ReturnType<typeof heardItems>, q: string): string[] => searchHeard(rows, q).map((r) => r.call);

test('searchHeard: finds a row by each of its fields, whatever the case', () => {
  const rows = [
    ...heardItems([h({ name: 'Pat Example', place: 'Springfield, XX' })]),
    ...callItems([c({ node: '2001', desc: 'Example hub', targetName: 'Test net' })]),
  ];
  for (const q of ['n0call', 'N0C', 'pat', 'SPRINGFIELD', '91', 'brandmeister', 'bm']) assert.deepEqual(found(rows, q), ['N0CALL'], q);
  for (const q of ['n1call', '2001', 'hub', '1000', 'test net', 'asl', 'AllStar']) assert.deepEqual(found(rows, q), ['N1CALL'], q);
});

test('searchHeard: accents do not matter, on either side', () => {
  const rows = heardItems([h({ name: 'Pat Example', place: 'São Paulo' })]);
  assert.equal(searchHeard(rows, 'sao').length, 1);
  assert.equal(searchHeard(rows, 'SÃO').length, 1);
  assert.equal(searchHeard(rows, 'pát exämple').length, 1);
});

test('searchHeard: every word must match, each in any field; blank keeps all; no match is empty', () => {
  const rows = heardItems([h({ name: 'Pat Example', place: 'Springfield' }), h({ callsign: 'N1CALL', target: '3100', place: 'Springfield' })]);
  assert.deepEqual(found(rows, 'springfield 91'), ['N0CALL']);
  assert.deepEqual(found(rows, '  3100   n1 '), ['N1CALL']);
  assert.deepEqual(found(rows, 'n1call pat'), []);
  assert.deepEqual(found(rows, 'n0callpat'), []);
  assert.equal(searchHeard(rows, ''), rows);
  assert.equal(searchHeard(rows, '   '), rows);
  assert.deepEqual(found(rows, 'nowhere'), []);
});

test('searchHeard: a DMR ID matches only from its start, with 6 digits or more', () => {
  for (const callsign of ['N0CALL', '']) {
    const rows = heardItems([h({ callsign, id: 3109100, target: '2' })]);
    for (const q of ['91', '3109', '31091', '109100', 'id']) assert.equal(searchHeard(rows, q).length, 0, `${callsign}: ${q}`);
    for (const q of ['310910', '3109100']) assert.equal(searchHeard(rows, q).length, 1, `${callsign}: ${q}`);
  }
  const recent = callItems([c({ kind: 'bm', call: '', dmrId: '3109100', target: '2' })]);
  assert.equal(searchHeard(recent, '91').length, 0);
  assert.equal(searchHeard(recent, '3109100').length, 1);
});

test('searchHeard: the key of a DMR+ connection is not searched', () => {
  const rows = heardItems([h({ mode: 'dmr:k3x9a2', target: '8' })]);
  assert.equal(searchHeard(rows, 'k3x9a2').length, 0);
  assert.equal(searchHeard(rows, 'k3').length, 0);
  assert.equal(searchHeard(rows, 'dmr').length, 1);
});

test('searchHeard: finds rows past the first page of 25', () => {
  const heard = Array.from({ length: 40 }, (_, i) => h({ callsign: i === 39 ? 'N1CALL' : 'N0CALL', target: String(100 + i), start: new Date(Date.UTC(2026, 10, 20, 10, 59 - i)).toISOString(), end: '' }));
  const rows = mergeHeard(undefined, heard, Infinity);
  assert.equal(rows.length, 40);
  assert.equal(rows[39].call, 'N1CALL');
  assert.deepEqual(found(rows, 'n1call'), ['N1CALL']);
});
