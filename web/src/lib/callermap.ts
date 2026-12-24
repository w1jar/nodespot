// The Now Calling map (#/map): where a caller is, which callers are on the map, and the camera. Pure functions, tested in callermap.test.ts.
// The map is Mercator; x and y run from 0 to 1 over the world. scripts/map/build.mjs makes the data files in src/map.
import type { NowCall, NowCalling } from './types';
import { placeText, stateName } from './nowcalling.ts';

export interface Point { x: number; y: number }

// ---- Places

/** The data files give x and y in this many units per world width. */
export const UNITS = 1e5;

export const mercator = (lon: number, lat: number): Point => ({ x: (lon + 180) / 360, y: 0.5 - Math.log(Math.tan(Math.PI / 4 + (lat * Math.PI) / 360)) / (2 * Math.PI) });

const LETTERS: Record<string, string> = { ß: 'ss', ø: 'o', æ: 'ae', œ: 'oe', ł: 'l', đ: 'd', ð: 'd', þ: 'th', ı: 'i' };
const SHORT: Record<string, string> = { saint: 'st', sainte: 'ste', fort: 'ft', mount: 'mt' };

/** A place name reduced to what is compared: "St. Louis" and "Saint Louis" -> "st louis", "Québec" -> "quebec". */
export function normPlace(s: string): string {
  return s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[ßøæœłđðþı]/g, (c) => LETTERS[c]).replace(/['’`.]/g, '')
    .split(/[^\p{L}\p{N}]+/u).filter(Boolean).map((w) => SHORT[w] ?? w).join(' ');
}

// The regions kept in the data files, by the code used there: the countries whose callers give one that tells two towns of the same name apart.
const REGIONS: Record<string, Record<string, string>> = {
  ca: { AB: 'Alberta', BC: 'British Columbia', MB: 'Manitoba', NB: 'New Brunswick', NL: 'Newfoundland and Labrador', NS: 'Nova Scotia', NT: 'Northwest Territories', NU: 'Nunavut', ON: 'Ontario', PE: 'Prince Edward Island', QC: 'Quebec', SK: 'Saskatchewan', YT: 'Yukon' },
  au: { ACT: 'Australian Capital Territory', NSW: 'New South Wales', NT: 'Northern Territory', QLD: 'Queensland', SA: 'South Australia', TAS: 'Tasmania', VIC: 'Victoria', WA: 'Western Australia' },
  gb: { ENG: 'England', SCT: 'Scotland', WLS: 'Wales', NIR: 'Northern Ireland' },
};

/** The region of a place as the data files write it ("ON" for "Ontario" or "on"; a US state as its normalized full name); '' when not known. */
export function regionKey(cc: string, state: string | undefined): string {
  const s = (state ?? '').trim();
  if (!s) return '';
  if (cc === 'us') return normPlace(stateName(s));
  const up = s.toUpperCase(), n = normPlace(s);
  for (const [code, name] of Object.entries(REGIONS[cc] ?? {})) if (code === up || normPlace(name) === n) return code;
  return '';
}

const COUNTRY_ALIAS: Record<string, string> = { usa: 'us', us: 'us', 'united states of america': 'us', uk: 'gb', 'great britain': 'gb', england: 'gb', scotland: 'gb', wales: 'gb', 'northern ireland': 'gb', holland: 'nl', 'the netherlands': 'nl', 'czech republic': 'cz', turkey: 'tr', 'korea republic of': 'kr', korea: 'kr', 'russian federation': 'ru' };
let countries: Map<string, string> | undefined;

/** The two-letter code (lower case) of a country's English name; '' when not known. */
export function countryCode(name: string | undefined): string {
  const n = normPlace(name ?? '');
  if (!n) return '';
  if (COUNTRY_ALIAS[n]) return COUNTRY_ALIAS[n];
  if (!countries) {
    countries = new Map();
    const names = new Intl.DisplayNames(['en'], { type: 'region', fallback: 'none' });
    for (let a = 65; a <= 90; a++) for (let b = 65; b <= 90; b++) {
      const code = String.fromCharCode(a, b), full = names.of(code);
      // Withdrawn codes (DD, "Germany") resolve to the one in use.
      if (full && new Intl.Locale(`und-${code}`).region === code) countries.set(normPlace(full), code.toLowerCase());
    }
  }
  return countries.get(n) ?? '';
}

/** What is looked up for a caller. */
export interface Spot { cc: string; region: string; city: string }

/** A caller's place split for the lookup: from its city, state and country, else from the free text of the node list ("Springfield, IL", "Leeds, England, UK"). null when it names no country or known state. */
export function spotOf(c: Pick<NowCall, 'city' | 'state' | 'country' | 'cc' | 'location'>): Spot | null {
  const city = (c.city ?? '').trim();
  let cc = (c.cc ?? '').trim().toLowerCase() || countryCode(c.country);
  if (cc || city || (c.state ?? '').trim()) {
    // A US caller of the user lists can come without a country.
    if (!cc && stateKnown(c.state)) cc = 'us';
    // The territories have files of their own.
    if (cc === 'us') cc = TERRITORY[normPlace(stateName(c.state))] ?? cc;
    return cc ? { cc, region: regionKey(cc, c.state), city: normPlace(city) } : null;
  }
  const parts = (c.location ?? '').split(',').map((p) => p.trim()).filter(Boolean);
  if (!parts.length) return null;
  const last = parts[parts.length - 1];
  // A state first: "GA" alone is Georgia the state, and a country is not written as a code here.
  if (parts.length > 1 && stateKnown(last)) return spotOf({ city: parts[0], state: last });
  for (const r of ['ca', 'au']) if (parts.length > 1 && regionKey(r, last)) return { cc: r, region: regionKey(r, last), city: normPlace(parts[0]) };
  cc = countryCode(last);
  if (!cc) return null;
  const region = parts.length > 2 ? regionKey(cc, parts[parts.length - 2]) : regionKey(cc, last);
  return { cc, region, city: parts.length > 1 ? normPlace(parts[0]) : '' };
}

const STATES = new Set('AL AK AZ AR CA CO CT DE DC FL GA HI ID IL IN IA KS KY LA ME MD MA MI MN MS MO MT NE NV NH NJ NM NY NC ND OH OK OR PA RI SC SD TN TX UT VT VA WA WV WI WY PR VI GU AS MP'.split(' ').map(stateName));
const TERRITORY: Record<string, string> = { 'puerto rico': 'pr', 'us virgin islands': 'vi', guam: 'gu', 'american samoa': 'as', 'northern mariana islands': 'mp' };
const STATE_NAMES = new Map([...STATES].map((s) => [normPlace(s), s]));
const stateKnown = (s: string | undefined): boolean => STATES.has(stateName(s)) || STATE_NAMES.has(normPlace(s ?? ''));

/** One country's data file, ready for lookups. `joined` has the cities by their name without the spaces. */
export interface Places { center: Point | null; regions: Map<string, Point>; cities: Map<string, City[]>; joined: Map<string, City[]> }
interface City { region: string; at: Point }

const join = (name: string): string => name.replace(/ /g, '');

/** Reads a data file: "x,y" of the country, "=region,x,y" lines, then "name|region|x,y" lines, the largest city first (then the small places callers name, see scripts/map/build.mjs). */
export function parsePlaces(text: string): Places {
  const out: Places = { center: null, regions: new Map(), cities: new Map(), joined: new Map() };
  const pt = (x: string, y: string): Point => ({ x: +x / UNITS, y: +y / UNITS });
  for (const line of text.split('\n')) {
    if (!line) continue;
    if (line[0] === '=') { const [r, x, y] = line.slice(1).split(','); out.regions.set(r, pt(x, y)); continue; }
    const [name, region, xy] = line.split('|');
    if (xy === undefined) { const [x, y] = line.split(','); out.center = pt(x, y); continue; }
    const [x, y] = xy.split(','), item = { region, at: pt(x, y) };
    for (const [by, k] of [[out.cities, name], [out.joined, join(name)]] as const) { const list = by.get(k); if (list) list.push(item); else by.set(k, [item]); }
  }
  return out;
}

/** The names a city is looked up by, the one given first. "New York" is listed as "New York City"; people also write "Foo Township" and Koeln for Köln. */
export function cityNames(c: string): string[] {
  return c ? [...new Set([c, `${c} city`, c.replace(/ (city|township|twp|town|village)$/, ''), c.replace(/ae/g, 'a').replace(/oe/g, 'o').replace(/ue/g, 'u')])] : [];
}

/** Where a place is: the city (in its region when one is given; else the largest of that name; "Yarmouthport" finds "Yarmouth Port" when no city is written like that), else the middle of the region, else of the country. `near` says it is only the region or the country. */
export function locate(p: Places, s: Spot): { at: Point; near: boolean } | null {
  const names = cityNames(s.city);
  for (const [by, keys] of [[p.cities, names], [p.joined, names.map(join)]] as const) for (const n of keys) {
    const list = by.get(n);
    const hit = list && (s.region ? list.find((x) => x.region === s.region) : list[0]);
    if (hit) return { at: hit.at, near: false };
  }
  const at = (s.region && p.regions.get(s.region)) || p.center;
  return at ? { at, near: true } : null;
}

/** The place line of a caller's bubble: "City, State" in the US and Canada (the name written out), "City, Country" elsewhere. Without a city, the state or the country alone. */
export function bubblePlace(c: Pick<NowCall, 'city' | 'state' | 'country' | 'cc' | 'location'>): string {
  let city = (c.city ?? '').trim(), state = (c.state ?? '').trim(), country = (c.country ?? '').trim(), cc = (c.cc ?? '').trim().toLowerCase() || countryCode(country);
  if (!city && !state && !country) {
    // The free text of the node list, read as spotOf reads it; text that names no place stays as it is.
    const parts = (c.location ?? '').split(',').map((p) => p.trim()).filter(Boolean), last = parts[parts.length - 1], spot = spotOf({ location: c.location });
    if (!spot || parts.length < 2) return parts.join(', ');
    const isState = stateKnown(last) || (spot.cc === 'ca' && regionKey('ca', last) !== '');
    city = parts[0]; country = isState ? '' : last; cc = isState && spot.cc !== 'ca' ? 'us' : spot.cc;
    state = isState ? last : parts.length > 2 ? parts[parts.length - 2] : '';
  }
  if (!cc && stateKnown(state)) cc = 'us';
  const region = cc === 'ca' ? (REGIONS.ca[regionKey('ca', state)] ?? state) : cc === 'us' ? stateName(state) : '';
  const out = region ? [city, region] : [city || state, country];
  return out.filter((x, i) => x && out.indexOf(x) === i).join(', ');
}

/** The place line of the Now calling card: everything known, but without the country after a US state or a Canadian province (the flag shows it). */
export function cardPlace(c: Pick<NowCall, 'city' | 'state' | 'country' | 'cc' | 'location'>): string {
  const cc = (c.cc ?? '').trim().toLowerCase() || countryCode(c.country);
  return (cc === 'us' || cc === 'ca') && (c.state ?? '').trim() ? bubblePlace(c) : placeText(c);
}

/** A Google Maps search for a caller's place; '' when the place is not known. */
export function mapsUrl(c: Pick<NowCall, 'city' | 'state' | 'country' | 'location'>): string {
  const q = placeText(c);
  return q ? `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(q)}` : '';
}

// ---- The callers on the map

/** How long a caller stays on the map after the newest call, and how many are kept. */
export const KEEP_MS = 30 * 60e3;
export const KEEP_MAX = 10;
/** A call shorter than this is a kerchunk: it does not go on the map. */
export const KERCHUNK_MS = 2000;

/** Who a call is from, for telling callers apart; '' when nothing is known. */
export const callerKey = (c: Pick<NowCall, 'call' | 'dmrId' | 'node'>): string => (c.call ?? '').trim().toUpperCase() || (c.dmrId ?? '').trim() || (c.node ? `node ${c.node}` : '');

const startMs = (c: NowCall): number => Date.parse(c.start) || 0;

/** A finished call too short to count, or one with no speech in it. */
export function isKerchunk(c: NowCall): boolean {
  if (c.active) return false;
  return !!c.noAudio || (c.durationMs ?? (Date.parse(c.end ?? '') || Infinity) - startMs(c)) < KERCHUNK_MS;
}

/** The calls running now, by slot. */
export const liveCalls = (n: NowCalling | null): NowCall[] => (n?.calls && n.calls.length > 1 ? n.calls : n?.current ? [n.current] : []).filter((c) => c.active !== false);

/** Whether a call is going on on the timeslot, whoever it is from (a call without a slot counts for both). `ready` as for mergeCallers: kerchunks do not count. */
export const slotBusy = (n: NowCalling | null, slot: number, ready: (c: NowCall) => boolean = () => true): boolean => liveCalls(n).some((c) => (!c.slot || c.slot === slot) && ready(c));

/** Now Calling reduced to one timeslot; slot 0 leaves it as it is, and a call without a slot stays on both. */
export function onSlot(n: NowCalling | null, slot: number): NowCalling | null {
  if (!n || !slot) return n;
  const keep = (c: NowCall) => !c.slot || c.slot === slot;
  return { current: n.current && keep(n.current) ? n.current : (n.calls?.find((c) => keep(c) && c.active !== false) ?? null), recent: n.recent.filter(keep) };
}

/** The callers to show, newest first, one call each: those already shown (`prev`; the server keeps only its last ten calls) and those in `n`, back to half an hour before the newest call.
 * Kerchunks are left out; `ready` says whether a running call has lasted long enough not to be one. A call once shown stays. */
export function mergeCallers(prev: readonly NowCall[], n: NowCalling | null, ready: (c: NowCall) => boolean = () => true): NowCall[] {
  const live = liveCalls(n), ids = new Set(live.map((c) => c.id)), shown = new Set(prev.map((c) => c.id)), by = new Map<string, NowCall>();
  // A call that ended without coming back in `recent` is over all the same.
  const over = (c: NowCall): NowCall => (c.active && !ids.has(c.id) ? { ...c, active: false, end: c.end || c.start } : c);
  for (const c of [...prev.map(over), ...(n?.recent ?? []).filter((c) => shown.has(c.id) || !isKerchunk(c)), ...live.filter((c) => shown.has(c.id) || ready(c))]) {
    const k = callerKey(c), had = by.get(k);
    if (k && (!had || startMs(c) >= startMs(had))) by.set(k, c);
  }
  const out = [...by.values()].sort((a, b) => startMs(b) - startMs(a)), top = out.length ? startMs(out[0]) : 0;
  return out.filter((c) => c.active || startMs(c) >= top - KEEP_MS).slice(0, KEEP_MAX);
}

// ---- The camera

/** The map's camera: x, y is the middle of the part of the screen above the card, k the pixels per world width. */
export interface View { x: number; y: number; k: number }
/** The screen: its size, and `v`, the height left clear above the card. */
export interface Screen { w: number; h: number; v: number; south?: boolean }

export const K_MAX = 60000;
/** The map is one flat world, cut at the Bering Strait: the Americas on the left, the east end of Russia on the right. */
const EDGE = 0.0283;
/** Where a longitude's x (0 to 1 from the date line) is on that map. */
export const mapX = (x: number): number => (x < EDGE ? x + 1 : x);

/** The map ends below Cape Horn: Antarctica is drawn only while a caller is there (`Screen.south`). */
export const SOUTH = 0.7;
const NORTH = 0.07;
const end = (s: Screen): number => (s.south ? 0.93 : SOUTH);

/** The whole map fits: one world wide, or on a wide, low screen as much smaller as it takes to hold it from north to south (sea on both sides). */
export const kMin = (s: Screen): number => Math.min(s.w, s.v / (end(s) - NORTH));

/** The part of the screen the world takes, left and right: it is drawn once, never repeated beside itself. */
export const worldSpan = (v: View, s: Screen): [number, number] => [(EDGE - v.x) * v.k + s.w / 2, (EDGE + 1 - v.x) * v.k + s.w / 2];

/** A view kept within the zoom limits and over the lands people live in; a tall screen has sea above and below the whole world. */
export function clampView(c: View, s: Screen): View {
  const k = Math.min(K_MAX, Math.max(kMin(s), c.k)), h = s.v / 2 / k, half = Math.min(0.5, s.w / 2 / k), e = end(s);
  return { x: Math.min(EDGE + 1 - half, Math.max(EDGE + half, c.x)), y: h * 2 > e - NORTH ? (NORTH + e) / 2 : Math.min(e - h, Math.max(NORTH + h, c.y)), k };
}

/** A pinned favorite's button in the row on the map: its edges, whether its mode runs now, and whether the radio is on it. */
export interface RowPin { l: number; r: number; now: boolean; on: boolean }

/** Where the row of pinned favorites scrolls to: those of the modes running now in the middle. When they don't all fit it starts at the first of them,
 * and moves on only as far as the one the radio is on needs. `edge` is kept free at both ends, where the row fades out. null: nothing to show, stay. */
export function rowScroll(ps: readonly RowPin[], width: number, edge: number): number | null {
  const now = ps.filter((p) => p.now);
  if (!now.length) return null;
  const l = Math.min(...now.map((p) => p.l)), r = Math.max(...now.map((p) => p.r)), most = Math.max(0, Math.max(...ps.map((p) => p.r)) - width);
  const on = now.find((p) => p.on);
  const x = r - l <= width - 2 * edge ? (l + r - width) / 2 : Math.max(l - edge, on ? Math.min(on.r + edge - width, on.l - edge) : 0);
  return Math.round(Math.min(most, Math.max(0, x)));
}

/** The view that holds every point, with room for their labels; a single point gets about 13 degrees of longitude, a few states. null without points. */
export function fitView(ps: readonly Point[], s: Screen): View | null {
  if (!ps.length) return null;
  const xs = ps.map((p) => mapX(p.x)), ys = ps.map((p) => p.y), x0 = Math.min(...xs), w = Math.max(...xs) - x0;
  const y0 = Math.min(...ys), h = Math.max(...ys) - y0, m = Math.min(s.w, s.v);
  const side = Math.min(150, s.w * 0.17), top = Math.min(190, m * 0.32), bottom = Math.min(60, m * 0.1);
  // Callers far apart north to south (Iceland and Melbourne) get a map narrower than the screen, but with less room around them, so no narrower than needed.
  const tall = Math.max((s.v - top - bottom) / (h || 1e-9), Math.min(s.w, (s.v - Math.min(150, top) - Math.min(36, bottom)) / (h || 1e-9)));
  const k = Math.min(Math.max(s.w, (s.w - 2 * side) / (w || 1e-9)), tall, (Math.max(s.w, s.h) * 360) / 13);
  const z = Math.min(K_MAX, Math.max(kMin(s), k)), room = Math.max(0, (s.v - h * z) / 2 - 12);
  return clampView({ x: x0 + w / 2, y: y0 + h / 2 - Math.min((top - bottom) / 2, room) / z, k: z }, s);
}

/** A smooth zoom-and-pan flight (van Wijk and Nuij): `at` takes 0 to 1. */
export function flight(a: View, b: View, s: Screen): { at: (t: number) => View; ms: number } {
  const S = Math.max(s.w, s.h), r = 1.3, w0 = S / a.k, w1 = S / b.k, dx = b.x - a.x, dy = b.y - a.y, d2 = dx * dx + dy * dy, d = Math.sqrt(d2);
  let len: number, at: (t: number) => [number, number];
  if (d < 1e-7) {
    len = Math.log(w1 / w0) / r;
    at = (t) => [0, w0 * Math.exp(r * t * len)];
  } else {
    const f = (w: number, q: number) => { const z = (w1 * w1 - w0 * w0 + q * r ** 4 * d2) / (2 * w * r * r * d); return Math.log(Math.sqrt(z * z + 1) - z); };
    const r0 = f(w0, 1), r1 = f(w1, -1), c = Math.cosh(r0);
    len = (r1 - r0) / r;
    at = (t) => { const q = r * t * len + r0; return [(w0 / (r * r * d2)) * (c * Math.tanh(q) - Math.sinh(r0)) * d, (w0 * c) / Math.cosh(q)]; };
  }
  return { ms: Math.min(3000, Math.max(900, Math.abs(len) * 1100)), at: (t) => { if (t >= 1) return b; const [u, w] = at(t); return { x: a.x + u * dx, y: a.y + u * dy, k: S / w }; } };
}
