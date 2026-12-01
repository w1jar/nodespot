// Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { modeHref, agoText, ariaLabel, durationSec, durText, idleLine, mainLine, mmss, noModeNote, placeText, qrzUrl, radioidUrl, sourceDetail, sourceLabel, sourceShort, stateAbbrev, stripState } from './nowcalling.ts';
import type { NowCall } from './types';

const base: NowCall = { id: 'a', kind: 'bm', call: 'N0CALL', first: 'Alex', name: 'Alex Example', city: 'Springfield', state: 'Illinois', country: 'United States', dmrId: '1234567', target: '91', targetName: 'Example', start: '2026-11-21T10:00:00Z', active: true };

test('state abbreviations', () => {
  assert.equal(stateAbbrev('Illinois'), 'IL');
  assert.equal(stateAbbrev('new york'), 'NY');
  assert.equal(stateAbbrev('Ontario'), 'Ontario');
  assert.equal(stateAbbrev(undefined), '');
});

test('place: city, ST in the US, city, country elsewhere', () => {
  assert.equal(placeText(base), 'Springfield, IL');
  assert.equal(placeText({ city: 'Anytown', state: 'Bavaria', country: 'Germany' }), 'Anytown, Germany');
  assert.equal(placeText({ city: 'Anytown', state: 'TX' }), 'Anytown, TX');
  assert.equal(placeText({ country: 'Canada' }), 'Canada');
  assert.equal(placeText({ location: 'Example Hill' }), 'Example Hill');
  assert.equal(placeText({}), '');
});

test('mode titles and targets in the source labels', () => {
  assert.equal(sourceLabel(base), 'BrandMeister · TG 91');
  assert.equal(sourceLabel({ ...base, kind: 'p25', target: '10100' }), 'P25 · 10100');
  assert.equal(sourceLabel({ ...base, kind: 'nxdn', target: '65000' }), 'NXDN · 65000');
  assert.equal(sourceLabel({ ...base, kind: 'ysf', target: 'YSF-TEST' }), 'YSF · YSF-TEST');
  assert.equal(sourceLabel({ ...base, kind: 'allstar', target: '' }), 'ASL');
  assert.equal(sourceShort(base), 'BrandMeister TG 91');
  assert.equal(sourceShort({ ...base, kind: 'm17', target: 'M17-XXX C' }), 'M17 M17-XXX C');
  assert.equal(sourceShort({ ...base, kind: 'm17', target: '' }), 'M17');
  assert.equal(sourceDetail(base), 'BrandMeister · TG 91 Example');
  assert.equal(sourceDetail({ ...base, targetName: '' }), 'BrandMeister · TG 91');
  assert.equal(sourceDetail({ id: 'n', kind: 'allstar', start: base.start, active: true }), 'ASL');
});

test('main line leaves out what is unknown', () => {
  assert.equal(mainLine(base), 'N0CALL · Alex · Springfield, IL');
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
});

test('time text', () => {
  assert.equal(agoText(2), 'just now');
  assert.equal(agoText(12), '12 s ago');
  assert.equal(agoText(300), '5 min ago');
  assert.equal(agoText(7300), '2 h ago');
  assert.equal(agoText(90000), '1 d ago');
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
  assert.equal(idleLine(done, now), 'Last: N0CALL · BrandMeister TG 91 · 5 min ago');
  assert.match(ariaLabel(idle, now), /^Last: N0CALL/);
  const talk = stripState({ current: base, recent: [done] });
  assert.equal(talk.mode, 'talking');
  assert.match(ariaLabel(talk, Date.parse(base.start) + 65000), /Now calling: N0CALL · Alex · Springfield, IL, BrandMeister · TG 91, 01:05/);
});

test('a call heard on the radio says via RF', () => {
  const rf = { ...base, via: 'rf', slot: 2 };
  assert.equal(sourceLabel(rf), 'BrandMeister · TG 91 · via RF');
  assert.match(sourceDetail(rf), /TG 91 Example · via RF$/);
  assert.equal(sourceShort(rf), 'BrandMeister TG 91 via RF');
  assert.equal(sourceLabel(base), 'BrandMeister · TG 91');
  assert.equal(sourceShort(base), 'BrandMeister TG 91');
});

test('an RF call heard with no mode selected says it is not passed on', () => {
  const rf: NowCall = { ...base, kind: 'rf', via: 'rf', slot: 2, noMode: true, call: undefined, first: undefined, name: undefined, city: undefined, state: undefined, country: undefined };
  assert.equal(noModeNote(rf), 'No mode selected: this call is not passed on');
  assert.equal(noModeNote({ ...rf, active: false }), '');
  assert.equal(noModeNote(base), '');
  assert.equal(noModeNote(null), '');
  assert.equal(sourceLabel(rf), 'No mode · TG 91 · via RF');
  assert.equal(sourceShort(rf), 'No mode TG 91 via RF');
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
  assert.match(label, /TG 3100 · TS1/);
  assert.match(label, /TG 91 · TS2/);
  const one = stripState({ current: c2, recent: [], calls: [c2] });
  assert.equal(one.mode === 'talking' && one.calls, undefined);
  assert.equal(stripState({ current: c2, recent: [] }).mode === 'talking' && (stripState({ current: c2, recent: [] }) as { calls?: unknown }).calls, undefined);
});

test('modeHref links to the Modes page of the mode, with the slot when there is one', () => {
  assert.equal(modeHref('bm', 2), '#/modes?mode=bm&slot=2');
  assert.equal(modeHref('tgif', 1), '#/modes?mode=tgif&slot=1');
  assert.equal(modeHref('ysf'), '#/modes?mode=ysf');
  assert.equal(modeHref('ysf', 0), '#/modes?mode=ysf');
  assert.equal(modeHref(undefined, 1), '');
});
