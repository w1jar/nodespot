import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { KEEP_MAX, bubblePlace, cardPlace, clampView, countryCode, fitView, flight, kMin, locate, mapX, mapsUrl, mercator, mergeCallers, normPlace, onSlot, parsePlaces, rowScroll, slotBusy, spotOf, worldSpan } from './callermap.ts';
import type { NowCall } from './types';

const places = (cc: string) => parsePlaces(readFileSync(new URL(`../map/places/${cc}.txt`, import.meta.url), 'utf8'));
const at = (c: Partial<NowCall>) => { const s = spotOf(c); return s && locate(places(s.cc), s); };
/** Within about a tenth of a degree of the real place. */
const near = (c: Partial<NowCall>, lon: number, lat: number) => {
  const r = at(c), p = mercator(lon, lat);
  assert.ok(r && !r.near, `found: ${JSON.stringify(c)}`);
  assert.ok(Math.hypot(r.at.x - p.x, r.at.y - p.y) < 0.0005, `${JSON.stringify(c)} at ${JSON.stringify(r)}`);
};

test('normPlace folds accents, case, dots and the usual short forms', () => {
  assert.equal(normPlace('Québec'), 'quebec');
  assert.equal(normPlace('Saint Louis'), normPlace('St. Louis'));
  assert.equal(normPlace("Coeur d'Alene"), 'coeur dalene');
  assert.equal(normPlace('Łódź'), 'lodz');
});

test('countryCode knows names and the usual aliases', () => {
  for (const [n, c] of [['United States', 'us'], ['USA', 'us'], ['UK', 'gb'], ['Germany', 'de'], ['Korea, Republic of', 'kr'], ['Atlantis', ''], ['', '']]) assert.equal(countryCode(n), c, n);
});

test('a city is found in its own state, by code or name', () => {
  near({ city: 'Springfield', state: 'Illinois', country: 'United States', cc: 'US' }, -89.64, 39.8);
  near({ city: 'Springfield', state: 'MO', country: 'United States', cc: 'US' }, -93.29, 37.21);
  near({ city: 'New York', state: 'New York', cc: 'us' }, -74.0, 40.71);
  near({ city: 'St Louis', state: 'Missouri' }, -90.2, 38.63);
  near({ city: 'London', state: 'Ontario', country: 'Canada', cc: 'CA' }, -81.23, 42.98);
  near({ city: 'London', state: 'England', country: 'United Kingdom', cc: 'GB' }, -0.13, 51.51);
});

test('a city elsewhere is found whatever its region says, under its own or its English name', () => {
  near({ city: 'München', state: 'Bayern', country: 'Germany' }, 11.58, 48.14);
  near({ city: 'Muenchen', country: 'Germany' }, 11.58, 48.14);
  near({ city: 'Koeln', country: 'Germany' }, 6.95, 50.93);
  near({ city: 'Osaka', country: 'Japan', cc: 'JP' }, 135.5, 34.69);
});

test('a town written with or without spaces is found; one written exactly like that goes first', () => {
  near({ city: 'Yarmouthport', state: 'Massachusetts', country: 'United States' }, -70.24, 41.7);
  near({ city: 'New Port Richey', state: 'FL', country: 'United States' }, -82.72, 28.24);
  const p = parsePlaces('5,5\ngreen acres||10,10\ngreenacres||20,20\nyarmouth port||30,30\n');
  const x = (city: string) => Math.round((locate(p, { cc: 'xx', region: '', city })?.at.x ?? 0) * 1e5);
  assert.deepEqual(['green acres', 'greenacres', 'yarmouthport', 'yar mouth'].map(x), [10, 20, 30, 5]);
});

test('small places that callers name are in the data', () => {
  near({ city: 'Bass River', state: 'Massachusetts', country: 'United States' }, -70.2, 41.65);
});

test('an unknown town falls back to the state, then the country', () => {
  const s = at({ city: 'Nowhere Corners', state: 'Texas', country: 'United States', cc: 'US' });
  assert.ok(s?.near);
  assert.ok(s.at.x > mercator(-106.6, 0).x && s.at.x < mercator(-93.5, 0).x);
  assert.ok(at({ city: 'Nirgendwo', country: 'Germany' })?.near);
});

test('the free text of the node list is read only when it names a state or a country', () => {
  near({ location: 'Springfield, IL' }, -89.64, 39.8);
  near({ location: 'Toronto, ON' }, -79.42, 43.7);
  near({ location: 'Leeds, England, UK' }, -1.55, 53.8);
  near({ location: 'San Juan, PR' }, -66.11, 18.47);
  for (const location of ['', 'Hub (fake)', 'In the shack', 'Exampleton, ST']) assert.equal(spotOf({ location }), null, location);
});

test('nothing known means no place and no link', () => {
  assert.equal(spotOf({}), null);
  assert.equal(mapsUrl({}), '');
  assert.equal(mapsUrl({ city: 'Tampa', state: 'FL', country: 'United States' }), 'https://www.google.com/maps/search/?api=1&query=Tampa%2C%20Florida%2C%20United%20States');
});

test('the bubble names the state in the US and Canada, the country elsewhere', () => {
  const is = (c: Parameters<typeof bubblePlace>[0], want: string) => assert.equal(bubblePlace(c), want, JSON.stringify(c));
  is({ city: 'Springfield', state: 'IL', country: 'United States', cc: 'US' }, 'Springfield, Illinois');
  is({ city: 'Springfield', state: 'Illinois' }, 'Springfield, Illinois');
  is({ city: 'Toronto', state: 'ON', country: 'Canada' }, 'Toronto, Ontario');
  is({ city: 'San Juan', state: 'PR', country: 'United States', cc: 'US' }, 'San Juan, Puerto Rico');
  is({ city: 'Leeds', state: 'England', country: 'United Kingdom', cc: 'GB' }, 'Leeds, United Kingdom');
  is({ city: 'Perth', state: 'WA', country: 'Australia', cc: 'AU' }, 'Perth, Australia');
  is({ city: 'Osaka', country: 'Japan' }, 'Osaka, Japan');
  // Parts missing, or the same name twice.
  is({ city: 'Tampa', country: 'United States' }, 'Tampa, United States');
  is({ state: 'TX', country: 'United States' }, 'Texas');
  is({ country: 'Canada' }, 'Canada');
  is({ state: 'Bayern', country: 'Germany' }, 'Bayern, Germany');
  is({ city: 'Singapore', country: 'Singapore' }, 'Singapore');
  is({}, '');
  // The free text of the node list.
  is({ location: 'Springfield, IL' }, 'Springfield, Illinois');
  is({ location: 'Springfield, IL, USA' }, 'Springfield, Illinois');
  is({ location: 'Toronto, ON' }, 'Toronto, Ontario');
  is({ location: 'Toronto, ON, Canada' }, 'Toronto, Ontario');
  is({ location: 'Leeds, England, UK' }, 'Leeds, UK');
  is({ location: 'Hub (fake)' }, 'Hub (fake)');
});

const T0 = Date.parse('2026-01-01T00:00:00Z');
const call = (id: string, who: string, min: number, on = false): NowCall => ({ id, kind: 'bm', call: who, start: new Date(T0 + min * 60e3).toISOString(), active: on, ...(on ? {} : { end: new Date(T0 + min * 60e3 + 5000).toISOString() }) });

test('mergeCallers keeps one call per caller, newest first, for half an hour before the newest call', () => {
  const first = mergeCallers([], { current: call('c', 'N3CALL', 20, true), recent: [call('b', 'N0CALL', 10), call('a', 'N1CALL', 5), call('z', 'N0CALL', 1)] });
  assert.deepEqual(first.map((c) => c.id), ['c', 'b', 'a']);
  // The server has dropped the older ones; the page still shows them, and the call that vanished is over.
  const next = mergeCallers(first, { current: call('d', 'N4CALL', 36, true), recent: [] });
  assert.deepEqual(next.map((c) => [c.id, c.active]), [['d', true], ['c', false], ['b', false]]);
});

test('mergeCallers shows both calls of a duplex node, ends a call, and has a limit', () => {
  const a = call('a', 'N0CALL', 1, true), b = call('b', 'N1CALL', 2, true);
  const both = mergeCallers([], { current: b, calls: [a, b], recent: [] });
  assert.deepEqual(both.map((c) => c.active), [true, true]);
  assert.equal(mergeCallers(both, { current: b, recent: [call('a', 'N0CALL', 1)] }).find((c) => c.id === 'a')?.active, false);
  assert.equal(mergeCallers([], { current: null, recent: Array.from({ length: 40 }, (_, i) => call(`x${i}`, `N${i}CALL`, 1)) }).length, KEEP_MAX);
  assert.deepEqual(mergeCallers([], null), []);
});

const scr = { w: 1180, h: 820, v: 600 };
type S = { w: number; h: number; v: number; south?: boolean };
const onScreen = (v: { x: number; y: number; k: number }, p: { x: number; y: number }, s: S) => { const x = (mapX(p.x) - v.x) * v.k + s.w / 2, y = (p.y - v.y) * v.k + s.v / 2; return x >= 0 && x <= s.w && y >= 0 && y <= s.v; };
const SCREENS: S[] = [scr, { w: 1920, h: 1080, v: 860 }, { w: 820, h: 1180, v: 940 }, { w: 390, h: 844, v: 560 }];

test('mergeCallers leaves kerchunks out', () => {
  const long = call('a', 'N0CALL', 1), kerchunk = { ...call('b', 'N0CALL', 5), durationMs: 1900 }, silent = { ...call('c', 'N1CALL', 6), noAudio: true };
  const old = mergeCallers([], { current: null, recent: [silent, kerchunk, long] });
  assert.deepEqual(old.map((c) => c.id), ['a'], 'the caller keeps the older, real call');
  assert.deepEqual(mergeCallers([], { current: null, recent: [{ ...kerchunk, durationMs: 2000 }] }).map((c) => c.id), ['b']);
  // A running call waits until it is ready; once shown it stays, however short it turned out.
  const d = call('d', 'N2CALL', 7, true), n = { current: d, recent: [] };
  assert.deepEqual(mergeCallers(old, n, () => false).map((c) => c.id), ['a']);
  const shown = mergeCallers(old, n);
  assert.deepEqual(shown.map((c) => c.id), ['d', 'a']);
  assert.deepEqual(mergeCallers(shown, { current: null, recent: [{ ...d, active: false, end: d.start, durationMs: 1900 }] }).map((c) => [c.id, c.active]), [['d', false], ['a', false]]);
});

test('onSlot keeps the calls of the timeslot picked', () => {
  const c = (id: string, slot?: number, active = false) => ({ id, slot, active, kind: 'dmr', call: id, start: '2026-01-01T00:00:00Z' }) as unknown as NowCall;
  const a = c('A', 1, true), b = c('B', 2, true), n = { current: b, calls: [a, b], recent: [c('C', 1), c('D', 2), c('E')] };
  const ids = (s: number) => { const r = onSlot(n, s)!; return [r.current?.id, r.calls?.length, r.recent.map((x) => x.id).join('')]; };
  assert.deepEqual(ids(1), ['A', undefined, 'CE']);
  assert.deepEqual(ids(2), ['B', undefined, 'DE']);
  assert.equal(onSlot(n, 0), n);
  assert.equal(onSlot({ current: b, recent: [] }, 1)!.current, null);
  assert.equal(onSlot(null, 1), null);
});

test('slotBusy: a running call past the kerchunk time, on its own timeslot', () => {
  const c = (id: string, slot?: number, active = true) => ({ id, slot, active, kind: 'dmr', start: '2026-01-01T00:00:00Z' }) as unknown as NowCall;
  const a = c('A', 1), b = c('B', 2), on = (n: Parameters<typeof slotBusy>[0], ready?: (x: NowCall) => boolean) => [1, 2].map((s) => slotBusy(n, s, ready));
  assert.deepEqual(on({ current: b, recent: [c('C', 1, false)] }), [false, true]);
  assert.deepEqual(on({ current: b, calls: [a, b], recent: [] }), [true, true]);
  assert.deepEqual(on({ current: b, calls: [a, b], recent: [] }, (x) => x.id !== 'B'), [true, false]);
  assert.deepEqual(on({ current: c('E'), recent: [] }), [true, true]);
  assert.deepEqual(on({ current: null, recent: [a] }), [false, false]);
  assert.deepEqual(on(null), [false, false]);
});

test('fitView holds every caller, near or far apart', () => {
  const sets = [[mercator(-89, 39)], [mercator(-89, 39), mercator(-1, 53)], [mercator(135, 34), mercator(-122, 47)], [mercator(25, 65), mercator(175, -41), mercator(-122, 47), mercator(-58, -34)]];
  for (const s of SCREENS) for (const ps of sets) { const v = fitView(ps, s)!; for (const p of ps) assert.ok(onScreen(v, p, s), JSON.stringify([s, v, p])); }
  assert.equal(fitView([], scr), null);
});

test('a wide, low screen zooms out until callers far north and south fit, with room for the bubble', () => {
  const ps = [mercator(-22.6, 64), mercator(145, -37.8), mercator(-95.4, 29.8)];
  for (const s of [{ w: 2060, h: 1000, v: 748 }, { w: 2560, h: 1300, v: 1000 }, { w: 1920, h: 1080, v: 815 }]) {
    const v = fitView(ps, s)!, ys = ps.map((p) => (p.y - v.y) * v.k + s.v / 2);
    assert.ok(Math.min(...ys) >= 140 && Math.max(...ys) <= s.v - 20, JSON.stringify([s, ys]));
  }
  // Callers side by side do not need it: the map keeps the full width.
  assert.ok(fitView([mercator(-122, 47), mercator(135, 34)], { w: 2060, h: 1000, v: 748 })!.k >= 2060);
});

test('the map runs from the Americas on the left to the east end of Russia, once', () => {
  assert.ok(mapX(mercator(-160, 60).x) < mapX(mercator(0, 51).x));
  assert.ok(mapX(mercator(0, 51).x) < mapX(mercator(135, 34).x) && mapX(mercator(135, 34).x) < mapX(mercator(-171, 66).x));
  for (const s of SCREENS) for (const x of [-5, 0.5, 5]) {
    const v = clampView({ x, y: 0.4, k: 1 }, s), left = v.x - s.w / 2 / v.k, right = v.x + s.w / 2 / v.k;
    const [a, b] = worldSpan(v, s);
    // Either the world fills the screen or all of it is on it, in the middle.
    if (v.k >= s.w) assert.ok(left >= 0.028 && right <= 1.029 && right - left <= 1 + 1e-9);
    else assert.ok(a > 0 && Math.abs(a - (s.w - b)) < 1e-6 && Math.abs(b - a - v.k) < 1e-6);
  }
});

test('Antarctica shows only while a caller is there', () => {
  const p = mercator(166.7, -77.85);
  assert.ok(!onScreen(clampView({ ...p, k: 9000 }, scr), p, scr));
  assert.ok(onScreen(fitView([p], { ...scr, south: true })!, p, scr));
});

test('a flight starts and ends where it should', () => {
  const a = fitView([mercator(-89, 39)], scr)!;
  for (const b of [fitView([mercator(-89, 39), mercator(135, 34)], scr)!, { ...a, k: a.k / 3 }]) {
    const f = flight(a, b, scr), s = f.at(0), e = f.at(1 - 1e-9);
    for (const [p, q] of [[s, a], [e, b]] as const) { assert.ok(Math.abs(p.x - q.x) < 1e-5 && Math.abs(p.y - q.y) < 1e-5); assert.ok(Math.abs(p.k / q.k - 1) < 1e-4); }
    assert.ok(f.ms >= 900 && f.ms <= 3000);
  }
  assert.equal(clampView({ x: 0, y: 0.5, k: 1 }, scr).k, kMin(scr));
});

test('cardPlace leaves out the country only after a US state or a Canadian province', () => {
  const is = (c: Parameters<typeof cardPlace>[0], want: string) => assert.equal(cardPlace(c), want, JSON.stringify(c));
  is({ city: 'Springfield', state: 'IL', country: 'United States', cc: 'US' }, 'Springfield, Illinois');
  is({ city: 'Toronto', state: 'ON', country: 'Canada' }, 'Toronto, Ontario');
  is({ city: 'Tampa', country: 'United States', cc: 'US' }, 'Tampa, United States');
  is({ city: 'Leeds', state: 'England', country: 'United Kingdom', cc: 'GB' }, 'Leeds, England, United Kingdom');
  is({ location: 'Springfield, IL' }, 'Springfield, IL');
});

test('rowScroll: the running mode in the middle, all of it when it fits', () => {
  // Ten buttons of 100 with gaps of 10: 1090 wide.
  const row = (now: number[], on = -1) => Array.from({ length: 10 }, (_, i) => ({ l: i * 110, r: i * 110 + 100, now: now.includes(i), on: i === on }));
  assert.equal(rowScroll(row([4, 5]), 500, 20), 295); // 440 to 650 in the middle
  assert.equal(rowScroll(row([0, 1]), 500, 20), 0); // not before the start
  assert.equal(rowScroll(row([8, 9]), 500, 20), 590); // nor past the end
  assert.equal(rowScroll(row([4, 5]), 1200, 20), 0); // the whole row fits
  assert.equal(rowScroll(row([]), 500, 20), null); // no favorite of this mode: stay
  // Three don't fit: from the first one, then on to the one the radio is on.
  assert.equal(rowScroll(row([3, 4, 5]), 300, 20), 310);
  assert.equal(rowScroll(row([3, 4, 5], 3), 300, 20), 310);
  assert.equal(rowScroll(row([3, 4, 5], 5), 300, 20), 370);
  // Narrower than one button: its start shows.
  assert.equal(rowScroll(row([3, 4, 5], 5), 90, 20), 530);
});
