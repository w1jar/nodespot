// Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { tilePlace, callerAria, callerFromHeard, callerFromNow, callerFromTalker, callerLinks, callerRows, callerTitle, hasCaller, lookupCall, modeHref, agoText, agoShort, ariaLabel, durationSec, durText, idleLine, mainLine, mmss, noModeNote, placeText, qrzUrl, radioidUrl, sourceDetail, sourceLabel, sourceShort, stateName, stripState, halfLink, halvesLabel, slotHalves, slotLastText, forModes } from './nowcalling.ts';
import { setModeTitles } from './modes.ts';
import type { ModeInfo, NowCall } from './types';

const base: NowCall = { id: 'a', kind: 'bm', call: 'N0CALL', first: 'Alex', name: 'Alex Example', city: 'Springfield', state: 'Illinois', country: 'United States', dmrId: '1234567', target: '91', targetName: 'Example', start: '2026-11-21T10:00:00Z', active: true };

test('state names', () => {
  assert.equal(stateName('IL'), 'Illinois');
  assert.equal(stateName(' nc '), 'North Carolina');
  assert.equal(stateName('DC'), 'District of Columbia');
  assert.equal(stateName('pr'), 'Puerto Rico');
  assert.equal(stateName('VI'), 'U.S. Virgin Islands');
  assert.equal(stateName('Illinois'), 'Illinois');
  assert.equal(stateName('Ontario'), 'Ontario');
  assert.equal(stateName('XX'), 'XX');
  assert.equal(stateName(undefined), '');
});

test('place: city, region, country (US state spelled out)', () => {
  assert.equal(placeText(base), 'Springfield, Illinois, United States');
  assert.equal(placeText({ city: 'Anytown', state: 'Bavaria', country: 'Germany' }), 'Anytown, Bavaria, Germany');
  assert.equal(placeText({ city: 'Anytown', country: 'Germany' }), 'Anytown, Germany');
  assert.equal(placeText({ city: 'Anytown', state: 'TX', country: 'USA' }), 'Anytown, Texas, USA');
  assert.equal(placeText({ city: 'Anytown', state: 'tx' }), 'Anytown, Texas');
  assert.equal(placeText({ country: 'Canada' }), 'Canada');
  assert.equal(placeText({ location: 'Example Hill' }), 'Example Hill');
  assert.equal(placeText({}), '');
});

test('mode titles and targets in the source labels', () => {
  assert.equal(sourceLabel(base), 'BrandMeister · 91');
  assert.equal(sourceLabel({ ...base, kind: 'p25', target: '10100' }), 'P25 · 10100');
  assert.equal(sourceLabel({ ...base, kind: 'nxdn', target: '65000' }), 'NXDN · 65000');
  assert.equal(sourceLabel({ ...base, kind: 'ysf', target: 'YSF-TEST' }), 'YSF · YSF-TEST');
  assert.equal(sourceLabel({ ...base, kind: 'allstar', target: '' }), 'ASL');
  assert.equal(sourceShort(base), 'BrandMeister 91');
  assert.equal(sourceShort({ ...base, kind: 'm17', target: 'M17-XXX C' }), 'M17 M17-XXX C');
  assert.equal(sourceShort({ ...base, kind: 'm17', target: '' }), 'M17');
  assert.equal(sourceDetail(base), 'BrandMeister · 91 Example');
  assert.equal(sourceDetail({ ...base, targetName: '' }), 'BrandMeister · 91');
  assert.equal(sourceDetail({ id: 'n', kind: 'allstar', start: base.start, active: true }), 'ASL');
});

test('main line leaves out what is unknown', () => {
  assert.equal(mainLine(base), 'N0CALL · Alex · Springfield, Illinois, United States');
  assert.equal(mainLine({ id: 'x', kind: 'allstar', node: '1000', start: base.start, active: true }), 'Node 1000');
  const asl = { id: 'x', kind: 'allstar', call: 'N0CALL', node: '1037', start: base.start, active: true };
  assert.equal(mainLine({ ...asl, desc: 'Example hub', location: 'Example Hill' }), 'N0CALL · Example hub · Example Hill');
  assert.equal(mainLine({ ...asl, desc: 'Example hub' }), 'N0CALL · Example hub');
  assert.equal(mainLine({ ...asl, location: 'Example Hill' }), 'N0CALL · Example Hill');
  // an AllStar call never shows a person's first name or city, even if the data has them
  assert.equal(mainLine({ ...asl, desc: 'Example hub', location: 'Example Hill', first: 'Alex', city: 'Springfield', state: 'IL' }), 'N0CALL · Example hub · Example Hill');
  assert.equal(mainLine({ ...base, call: '', city: '', state: '', country: '', first: '', name: '' }), 'ID 1234567');
});

test('links', () => {
  assert.equal(qrzUrl('n0call'), 'https://www.qrz.com/db/N0CALL');
  assert.equal(qrzUrl('bad call'), '');
  assert.equal(qrzUrl(''), '');
  assert.equal(radioidUrl(base), 'https://radioid.net/database/view?id=1234567');
  assert.equal(radioidUrl({ kind: 'allstar', dmrId: '1234567' }), '');
  assert.equal(radioidUrl({ kind: 'bm', dmrId: 'x' }), '');
  assert.equal(radioidUrl({ kind: 'nxdn', dmrId: '4321' }), '');
});

test('time text', () => {
  assert.equal(agoText(2), 'just now');
  assert.equal(agoText(12), '12 s ago');
  assert.equal(agoText(300), '5 min ago');
  assert.equal(agoText(7300), '2 h ago');
  assert.equal(agoText(90000), '1 d ago');
  assert.equal(agoShort(2), 'just now');
  assert.equal(agoShort(-3), 'just now');
  assert.equal(agoShort(57.9), '57s ago');
  assert.equal(agoShort(300), '5m ago');
  assert.equal(agoShort(7300), '2h ago');
  assert.equal(agoShort(3 * 86400 + 5), '3d ago');
  assert.equal(mmss(65), '01:05');
  assert.equal(mmss(3725), '1:02:05');
  assert.equal(mmss(-3), '00:00');
  assert.equal(durText(12), '12 s');
  assert.equal(durText(65), '1 min 5 s');
  assert.equal(durText(120), '2 min');
  assert.equal(durText(null), '');
});

test('duration', () => {
  const t = Date.parse(base.start);
  assert.equal(durationSec(base, t + 12000), 12);
  assert.equal(durationSec({ ...base, active: false, end: '2026-11-21T10:00:30Z' }, t + 99000), 30);
  assert.equal(durationSec({ ...base, active: false }, t), null);
});

test('strip state and idle line', () => {
  assert.deepEqual(stripState(null), { mode: 'none' });
  assert.deepEqual(stripState({ current: null, recent: [] }), { mode: 'none' });
  const done = { ...base, active: false, end: '2026-11-21T10:00:10Z' };
  const idle = stripState({ current: null, recent: [done] });
  assert.equal(idle.mode, 'idle');
  const now = Date.parse('2026-11-21T10:05:10Z');
  assert.equal(idleLine(done, now), 'Last: N0CALL · BrandMeister 91 · 5 min ago');
  assert.match(ariaLabel(idle, now), /^Last: N0CALL/);
  const talk = stripState({ current: base, recent: [done] });
  assert.equal(talk.mode, 'talking');
  assert.match(ariaLabel(talk, Date.parse(base.start) + 65000), /Now calling: N0CALL · Alex · Springfield, Illinois, United States, BrandMeister · 91, 01:05/);
});

test('a station on an analog radio says local radio', () => {
  const l = { ...base, via: 'local' };
  assert.equal(sourceLabel(l), 'BrandMeister · 91 · local radio');
  assert.equal(sourceShort(l), 'BrandMeister 91 local radio');
});

test('a call heard on the radio says via RF', () => {
  const rf = { ...base, via: 'rf', slot: 2 };
  assert.equal(sourceLabel(rf), 'BrandMeister · 91 · via RF');
  assert.match(sourceDetail(rf), /91 Example · via RF$/);
  assert.equal(sourceShort(rf), 'BrandMeister 91 via RF');
  assert.equal(sourceLabel(base), 'BrandMeister · 91');
  assert.equal(sourceShort(base), 'BrandMeister 91');
});

test('an RF call heard with no mode selected says it is not passed on', () => {
  const rf: NowCall = { ...base, kind: 'rf', via: 'rf', slot: 2, noMode: true, call: undefined, first: undefined, name: undefined, city: undefined, state: undefined, country: undefined };
  assert.equal(noModeNote(rf), 'No mode selected: this call is not passed on');
  assert.equal(noModeNote({ ...rf, active: false }), '');
  assert.equal(noModeNote(base), '');
  assert.equal(noModeNote(null), '');
  assert.equal(sourceLabel(rf), 'No mode · 91 · via RF');
  assert.equal(sourceShort(rf), 'No mode 91 via RF');
  const talk = stripState({ current: rf, recent: [] });
  assert.match(ariaLabel(talk, Date.parse(rf.start) + 5000), /00:05\. No mode selected: this call is not passed on\.$/);
  assert.doesNotMatch(ariaLabel(stripState({ current: base, recent: [] }), Date.parse(base.start)), /No mode/);
});

test('two calls at once (one per slot): strip state and label name both slots', () => {
  const now = Date.parse('2026-11-21T10:00:30Z');
  const c1: NowCall = { ...base, id: 'c1', slot: 1, target: '3100' }, c2: NowCall = { ...base, id: 'c2', call: 'N0CALL', slot: 2, start: '2026-11-21T10:00:10Z' };
  const s = stripState({ current: c2, recent: [], calls: [c1, c2] });
  assert.equal(s.mode === 'talking' && s.calls?.length, 2);
  const label = ariaLabel(s, now);
  assert.match(label, /3100 · TS1/);
  assert.match(label, /91 · TS2/);
  const one = stripState({ current: c2, recent: [], calls: [c2] });
  assert.equal(one.mode === 'talking' && one.calls, undefined);
  assert.equal(stripState({ current: c2, recent: [] }).mode === 'talking' && (stripState({ current: c2, recent: [] }) as { calls?: unknown }).calls, undefined);
});

test('modeHref opens the mode sheet of the Dashboard, with the slot when there is one', () => {
  assert.equal(modeHref('bm', 2), '#/?panel=bm&slot=2');
  assert.equal(modeHref('tgif', 1), '#/?panel=tgif&slot=1');
  assert.equal(modeHref('ysf'), '#/?panel=ysf');
  assert.equal(modeHref('ysf', 0), '#/?panel=ysf');
  assert.equal(modeHref(undefined, 1), '');
});

// The caller details sheet.
const fmt = (iso: string | undefined) => (iso ? `at ${iso}` : '');
const NOW = Date.parse('2026-11-21T10:00:30Z');
const labels = (rows: { label: string }[]) => rows.map((r) => r.label);
const val = (rows: { label: string; value: string }[], l: string) => rows.find((r) => r.label === l)?.value;

test('sheet rows: everything known, in order', () => {
  const c = callerFromNow({ ...base, dmrId: '1234567', name: 'Alex Example', city: 'Springfield', state: 'Illinois', country: 'United States', slot: 2, via: 'rf', end: '2026-11-21T10:00:12Z', active: false }, true);
  const rows = callerRows(c, NOW, { fmt });
  assert.deepEqual(labels(rows), ['Name', 'Location', 'DMR ID', 'Mode', 'Talkgroup', 'Timeslot', 'Via', 'When', 'Duration']);
  assert.equal(val(rows, 'Name'), 'Alex Example');
  assert.equal(val(rows, 'Location'), 'Springfield, Illinois, United States');
  assert.equal(val(rows, 'Talkgroup'), '91 Example');
  assert.equal(val(rows, 'Timeslot'), 'TS2');
  assert.equal(val(rows, 'Via'), 'RF');
  assert.equal(val(rows, 'Duration'), '12 s');
  assert.equal(rows.find((r) => r.label === 'When')?.note, undefined);
});

test('sheet rows: an NXDN ID is labelled as one', () => {
  const rows = callerRows({ kind: 'nxdn', call: 'N0CALL', dmrId: '4321', slots: false, active: false }, NOW, { fmt });
  assert.equal(val(rows, 'NXDN ID'), '4321');
  assert.equal(val(rows, 'DMR ID'), undefined);
});

test('sheet rows: unknown fields are left out', () => {
  const rows = callerRows({ kind: 'ysf', call: 'N0CALL', slots: false, active: false }, NOW, { fmt });
  assert.deepEqual(labels(rows), ['Mode', 'Via']);
  assert.equal(val(rows, 'Via'), 'Network');
});

test('sheet rows: the timeslot only where slots apply', () => {
  const on = callerRows(callerFromNow({ ...base, slot: 1 }, true), NOW, { fmt });
  assert.equal(val(on, 'Timeslot'), 'TS1');
  assert.equal(val(callerRows(callerFromNow({ ...base, slot: 1 }, false), NOW, { fmt }), 'Timeslot'), undefined);
  assert.equal(val(callerRows(callerFromNow({ ...base, slot: undefined }, true), NOW, { fmt }), 'Timeslot'), undefined);
  assert.equal(callerAria(callerFromNow({ ...base, slot: 2 }, true)), 'N0CALL on TS2: details');
  assert.equal(callerAria(callerFromNow({ ...base, slot: 2 }, false)), 'N0CALL: details');
});

test('sheet rows: live shows talking now with a running duration; an ended one is marked', () => {
  const live = callerRows(callerFromNow({ ...base, end: undefined, active: true }, false), NOW, { fmt });
  assert.deepEqual(live.find((r) => r.label === 'When'), { label: 'When', value: 'at ' + base.start, note: 'talking now' });
  assert.equal(val(live, 'Duration'), '30 s');
  assert.equal(live.find((r) => r.label === 'When')?.note, 'talking now');
  const ended = callerRows(callerFromNow({ ...base, end: '2026-11-21T10:00:20Z', active: false }, false), NOW, { fmt, ended: true });
  assert.equal(ended.find((r) => r.label === 'When')?.note, 'ended');
  assert.equal(val(ended, 'Duration'), '20 s');
  assert.equal(val(callerRows({ kind: 'bm', slots: false, active: true }, NOW, { fmt }), 'When'), 'Talking now');
});

test('sheet rows: target labels by mode', () => {
  assert.equal(callerRows({ kind: 'ysf', target: 'YSF-TEST', slots: false, active: false }, NOW, { fmt }).find((r) => r.value === 'YSF-TEST')?.label, 'Reflector');
  const as = callerFromNow({ id: 'x', kind: 'allstar', call: 'N0CALL', node: '2001', desc: 'Example hub', location: 'Sampleburg, ST', start: base.start, active: false }, false);
  const rows = callerRows(as, NOW, { fmt });
  assert.equal(val(rows, 'Node'), '2001 Example hub');
  assert.equal(val(rows, 'Location'), 'Sampleburg, ST');
  assert.equal(val(rows, 'Name'), undefined);
});

test('callers from heard rows and talkers', () => {
  const h = callerFromHeard({ mode: 'bm', id: 1234567, target: '91', slot: 2, via: 'rf', start: '2026-11-21T10:00:00Z', durationNs: 7e9, name: 'Pat Example', place: 'Springfield, XX' }, true);
  const rows = callerRows(h, NOW, { fmt });
  assert.equal(val(rows, 'Duration'), '7 s');
  assert.equal(val(rows, 'DMR ID'), '1234567');
  assert.equal(callerTitle(h), 'ID 1234567');
  const t = callerFromTalker({ callsign: 'N1CALL', id: 1234567, since: '2026-11-21T10:00:00Z', target: '9', slot: 1 }, 'bm', true, true);
  assert.equal(t.active, true);
  assert.equal(callerTitle(t), 'N1CALL');
});

test('title, clickable and links', () => {
  assert.equal(callerTitle({ call: 'N0CALL', dmrId: '1234567' }), 'N0CALL');
  assert.equal(callerTitle({ dmrId: '1234567' }), 'ID 1234567');
  assert.equal(callerTitle({ node: '2001' }), 'Node 2001');
  assert.equal(hasCaller({}), false);
  assert.equal(hasCaller({ call: ' ' }), false);
  assert.equal(hasCaller({ dmrId: '1234567' }), true);
  assert.deepEqual(callerLinks({ kind: 'bm', call: 'N0CALL', dmrId: '1234567', slots: false, active: false }), [
    { label: 'QRZ lookup', href: 'https://www.qrz.com/db/N0CALL' },
    { label: 'radioid.net', href: 'https://radioid.net/database/view?id=1234567' },
  ]);
  assert.deepEqual(callerLinks({ kind: 'bm', dmrId: '1234567', slots: false, active: false }).map((l) => l.label), ['radioid.net']);
  assert.deepEqual(callerLinks({ kind: 'allstar', call: 'N0CALL', dmrId: '1234567', slots: false, active: false }).map((l) => l.label), ['QRZ lookup']);
  assert.deepEqual(callerLinks({ kind: 'bm', call: 'Echo test', slots: false, active: false }), []);
  assert.deepEqual(callerLinks({ kind: 'bm', call: 'Echo test', slots: false, active: false, maps: 'https://maps.example/x' }), [{ label: 'Google Maps', href: 'https://maps.example/x' }]);
  assert.deepEqual(callerLinks({ kind: 'bm', call: 'Echo test', slots: false, active: false, maps: '' }), []);
  assert.equal(lookupCall('Private call'), '');
});

// Split timeslots: the bar is two halves too, each slot with its own mode.
const bm1: NowCall = { ...base, id: 'b', slot: 1, active: true, end: undefined };
const ysf2: NowCall = { ...base, id: 'y', kind: 'ysf', call: 'N1CALL', dmrId: undefined, target: 'US-WolfDen', slot: 2, active: true, end: undefined };

test('split: a call of any mode lands in its slot half', () => {
  const h = slotHalves({ current: ysf2, calls: [bm1, ysf2], recent: [] });
  assert.equal(h[0].call?.kind, 'bm');
  assert.equal(h[1].call?.kind, 'ysf');
  const one = slotHalves({ current: ysf2, recent: [] });
  assert.deepEqual(one.map((x) => x.call?.kind ?? null), [null, 'ysf']);
});

test('split: one call ends, the other slot stays lit', () => {
  // The server now sends only the remaining call as current (no calls list); it must stay in its own half.
  const ended: NowCall = { ...ysf2, active: false, end: '2026-11-21T10:01:00Z' };
  const h = slotHalves({ current: bm1, recent: [ended] });
  assert.equal(h[0].call?.kind, 'bm');
  assert.equal(h[1].call, null);
  assert.equal(h[1].last?.kind, 'ysf');
  assert.equal(stripState({ current: bm1, recent: [ended] }).mode, 'talking');
});

test('split: the source names mode and network, the slot is the half', () => {
  assert.equal(sourceLabel(bm1, false), 'BrandMeister · 91');
  assert.equal(sourceLabel(ysf2, false), 'YSF · US-WolfDen');
  const h = slotHalves({ current: ysf2, calls: [bm1, ysf2], recent: [] });
  const label = halvesLabel(h, Date.parse('2026-11-21T10:00:05Z'), false);
  assert.match(label, /TS1: N0CALL.*BrandMeister · 91, 00:05/);
  assert.match(label, /TS2: N1CALL.*YSF · US-WolfDen, 00:05/);
  assert.doesNotMatch(label, /91 · TS1/);
});

test('split: a half links to its slot mode; a slot with no mode links nowhere', () => {
  const h = slotHalves({ current: ysf2, recent: [] });
  assert.deepEqual(halfLink(h[1], 'ysf'), { href: '#/?panel=ysf&slot=2', none: '' });
  assert.deepEqual(halfLink(h[0], 'bm'), { href: '#/?panel=bm&slot=1', none: '' });
  assert.deepEqual(halfLink(h[0], ''), { href: '', none: 'Nothing runs on TS1.' });
  assert.equal(halfLink(h[1], '').none, '', 'a live call keeps its mode link');
  assert.equal(halfLink(h[1], '').href, '#/?panel=ysf&slot=2');
  const label = halvesLabel(h, Date.parse('2026-11-21T10:00:05Z'), false, (n) => (n === 1 ? 'Nothing runs on TS1.' : ''));
  assert.match(label, /TS1: Nothing runs on TS1\./);
});

test('duplex: halves link by the call, the last call or the active mode, as before', () => {
  const h = slotHalves({ current: { ...bm1, slot: 2 }, recent: [{ ...bm1, kind: 'bm', slot: 1, active: false }] });
  assert.equal(halfLink(h[0], null, 'bm').href, '#/?panel=bm&slot=1');
  assert.equal(halfLink(h[1], null, 'bm').href, '#/?panel=bm&slot=2');
  assert.equal(halfLink(slotHalves(null)[0], null, 'bm').href, '#/?panel=bm&slot=1');
});

test('the last call of a slot, for the slot card', () => {
  const end = '2026-11-21T10:00:04Z', now = Date.parse(end) + 180e3;
  const h = slotHalves({ current: null as never, recent: [{ ...base, slot: 1, active: false, end }] });
  assert.equal(slotLastText(h[0], now), 'last N0CALL 3 min ago');
  assert.equal(slotLastText(h[1], now), '');
  assert.equal(slotLastText(undefined, now), '');
});

test('the source label names the DMR+ connection', () => {
  try {
    setModeTitles([{ name: 'dmr:k3x9a2', title: 'FreeSTAR' } as ModeInfo]);
    const c: NowCall = { id: 'x', kind: 'dmr:k3x9a2', call: 'N0CALL', target: '320', slot: 2, start: '2026-01-01T00:00:00Z', active: true };
    assert.equal(sourceLabel(c, true), 'FreeSTAR · 320 · TS2');
    assert.equal(sourceShort(c, true), 'FreeSTAR 320 · TS2');
    assert.equal(sourceLabel({ ...c, kind: 'dmr:zzzzzz' }, true), 'DMR+ · 320 · TS2');
  } finally { setModeTitles([]); }
});

test('forModes keeps only the calls of the active mode(s)', () => {
  const bm = { ...base, id: 'a', kind: 'bm' }, ysf = { ...base, id: 'b', kind: 'ysf' }, rf = { ...base, id: 'c', kind: 'rf', noMode: true };
  const old = { ...base, id: 'd', kind: 'ysf', active: false };
  const n = { current: ysf, recent: [old, { ...bm, active: false }], calls: [bm, ysf] };
  assert.equal(forModes(null, ['bm']), null);
  assert.deepEqual(forModes(n, ['bm']), { current: bm, recent: [{ ...bm, active: false }], calls: [bm] });
  assert.deepEqual(forModes(n, ['ysf']), { current: ysf, recent: [old], calls: [ysf] });
  assert.deepEqual(forModes(n, ['bm', 'ysf'])?.calls, [bm, ysf]);
  assert.deepEqual(forModes({ current: ysf, recent: [old] }, ['bm']), { current: null, recent: [] });
  assert.deepEqual(forModes({ current: rf, recent: [] }, []), { current: rf, recent: [] });
  assert.deepEqual(forModes({ current: ysf, recent: [] }, []), { current: null, recent: [] });
});

test('tilePlace: no country after a US state or a Canadian province, kept elsewhere', () => {
  assert.equal(tilePlace('Shelbyville, XX, United States', { cc: 'us', country: 'United States' }), 'Shelbyville, XX');
  assert.equal(tilePlace('Springfield, XX, Germany', { cc: 'de', country: 'Germany' }), 'Springfield, XX, Germany');
  assert.equal(tilePlace('Shelbyville, United States', { cc: 'US', country: 'United States' }), 'Shelbyville, United States');
  assert.equal(tilePlace(undefined, {}), '');
});
