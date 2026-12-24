// Makes the data files of the Now Calling map in web/src/map (committed; the build only copies them):
//   world.json    outlines (Natural Earth, public domain) as SVG paths in Mercator units, grouped into tiles, in two levels of detail, and the names of US states and cities
//   places/*.txt  one file per country with its cities (GeoNames, CC BY 4.0, 1000 people and up, and the smaller places that DMR users give as their town); the format is at parsePlaces in web/src/lib/callermap.ts
// The smaller places: the towns in the public DMR user list that the list of cities lacks are looked up in GeoNames' full country files. Only place names GeoNames has are kept, nothing else of the user list.
// It downloads about 400 MB, needs unzip, and prints how many users' towns are found. Run it before a minor release, or when a caller's town is missing.
// To run it:  cd scripts/map && npm i --no-save sane-topojson@4.0.0 world-atlas@2.0.2 us-atlas@3.0.1 all-the-cities@3.1.0 topojson-client@3.1.0 d3-geo@3.1.1 && npm run build
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import os from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import * as tj from 'topojson-client';
import * as geo from 'd3-geo';
import { UNITS, cityNames, countryCode, locate, mercator, normPlace, parsePlaces, regionKey, spotOf } from '../../web/src/lib/callermap.ts';

const require = createRequire(import.meta.url);
const OUT = new URL('../../web/src/map/', import.meta.url);
const X = (lon) => Math.round(mercator(lon, 0).x * UNITS);
const Y = (lat) => Math.round(mercator(0, Math.max(-85.05, Math.min(85.05, lat))).y * UNITS);

// ---- Outlines

// Outlines that cross the date line carry on past the edge instead of jumping back across the map; a ring around the pole is closed along the bottom.
function unwrap(pts, close) {
  let off = 0;
  const r = pts.map(([lon, lat], i) => {
    if (i) { const d = lon - pts[i - 1][0]; if (d > 180) off -= 360; else if (d < -180) off += 360; }
    return [lon + off, lat];
  });
  if (close && Math.abs(r.at(-1)[0] - r[0][0]) > 180) r.push([r.at(-1)[0], -85], [r[0][0], -85]);
  return r;
}
const grow = (a, b) => [Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.max(a[2], b[2]), Math.max(a[3], b[3])];
function path(pts, step, close) {
  pts = unwrap(pts, close);
  let d = '', px, py, n = 0, b = [1e9, 1e9, -1e9, -1e9];
  pts.forEach(([lon, lat], i) => {
    const x = X(lon), y = Y(lat);
    if (i && i < pts.length - 1 && Math.abs(x - px) < step && Math.abs(y - py) < step) return;
    d += n++ ? `${x - px},${y - py} ` : `M${x},${y}l`;
    px = x; py = y; b = grow(b, [x, y, x, y]);
  });
  return n < (close ? 4 : 2) ? null : { d: d.trim() + (close ? 'z' : ''), b };
}
function tiles(items) {
  const t = {};
  items.filter(Boolean).forEach((it, i) => {
    const g = t[it.b[2] - it.b[0] > 9000 ? `big${i}` : `${Math.floor(it.b[0] / 4000)},${Math.floor(it.b[1] / 4000)}`] ??= { b: it.b, d: '' };
    g.d += it.d; g.b = grow(g.b, it.b);
  });
  return Object.values(t).map((g) => [...g.b, g.d]);
}
const polygonsOf = (g) => (g.type === 'Polygon' ? [g.coordinates] : g.coordinates);
const areas = (t, o, step) => tiles(tj.feature(t, o).features.filter((f) => f.geometry).flatMap((f) => polygonsOf(f.geometry)).map((p) => {
  const rings = p.map((r) => path(r, step, true)).filter(Boolean);
  return rings[0] && { d: rings.map((r) => r.d).join(''), b: rings[0].b };
}));
const lines = (g, step) => tiles((g.type === 'LineString' ? [g.coordinates] : g.coordinates).map((c) => path(c, step)));
function level(res, step) {
  // sane-topojson's land lacks the Europe-Asia-Africa polygon, so the fill comes from world-atlas (the same Natural Earth outlines).
  const t = require(`sane-topojson/dist/world_${res}.json`), o = t.objects, w = require(`world-atlas/land-${res}.json`);
  const inner = (x) => lines(tj.mesh(t, x, (a, b) => a !== b), step);
  return { land: areas(w, w.objects.land, step), lakes: areas(t, o.lakes, step), coast: lines(tj.mesh(t, o.coastlines), step), border: inner(o.countries), state: inner(o.subunits), river: lines(tj.mesh(t, o.rivers), step) };
}

// ---- Names: the US states at the middle of their largest polygon, with its width
function label(f) {
  const p = polygonsOf(f.geometry).map((coordinates) => ({ type: 'Polygon', coordinates })).sort((a, b) => geo.geoArea(b) - geo.geoArea(a))[0];
  const [lon, lat] = geo.geoCentroid(p), xs = p.coordinates[0].map((q) => X(q[0]));
  return [f.properties.name, X(lon), Y(lat), Math.max(...xs) - Math.min(...xs)];
}
const us = require('us-atlas/states-10m.json'), all = require('all-the-cities');
const states = tj.feature(us, us.objects.states).features.filter((f) => +f.id < 60).map(label);
const xy = (c) => [X(c.loc.coordinates[0]), Y(c.loc.coordinates[1])];
const bySize = all.slice().sort((a, b) => b.population - a.population);
// r: the distance to the nearest larger city, so a name shows once there is room for it.
const seen = [], cities = [];
for (const c of bySize.filter((x) => x.population > 70000 && x.featureCode !== 'PPLX').slice(0, 3500)) {
  const [x, y] = xy(c), r = Math.round(seen.reduce((d, p) => Math.min(d, Math.hypot(p[0] - x, p[1] - y)), 20000));
  seen.push([x, y]);
  if (r > 60) cities.push([c.name, x, y, r]);
}

// ---- Places, by country
// GeoNames' region codes of the countries whose region is kept (regionKey).
const ADMIN = {
  CA: { '01': 'AB', '02': 'BC', '03': 'MB', '04': 'NB', '05': 'NL', '07': 'NS', '08': 'ON', '09': 'PE', 10: 'QC', 11: 'SK', 12: 'YT', 13: 'NT', 14: 'NU' },
  AU: { '01': 'ACT', '02': 'NSW', '03': 'NT', '04': 'QLD', '05': 'SA', '06': 'TAS', '07': 'VIC', '08': 'WA' },
};
// Cities the list has under one name only and callers write under another.
const ALSO = {
  DE: { Köln: 'Cologne', München: 'Munich', Munich: 'Muenchen', Nuremberg: 'Nürnberg', Hannover: 'Hanover', Braunschweig: 'Brunswick' }, AT: { Wien: 'Vienna' }, CH: { Genève: 'Geneva', Geneva: 'Genf', Zürich: 'Zurich', Basel: 'Basle' },
  IT: { Roma: 'Rome', Milano: 'Milan', Torino: 'Turin', Napoli: 'Naples', Firenze: 'Florence', Genova: 'Genoa', Venezia: 'Venice', Padova: 'Padua' }, CZ: { Praha: 'Prague' }, PL: { Warszawa: 'Warsaw', Kraków: 'Krakow' },
  PT: { Lisboa: 'Lisbon' }, ES: { Sevilla: 'Seville' }, DK: { København: 'Copenhagen' }, SE: { Göteborg: 'Gothenburg' }, NL: { 'Den Haag': 'The Hague' }, BE: { Bruxelles: 'Brussels', Brussel: 'Brussels', Antwerpen: 'Antwerp', Gent: 'Ghent' },
  RU: { Moskva: 'Moscow' }, RO: { București: 'Bucharest' }, RS: { Beograd: 'Belgrade' }, GR: { Athina: 'Athens' }, UA: { Kiev: 'Kyiv' },
};
const byCountry = Map.groupBy(bySize, (c) => c.country);
const mean = (list) => { // where the people are
  const w = list.reduce((n, c) => n + c.population, 0), m = (i) => Math.round(list.reduce((n, c) => n + xy(c)[i] * c.population, 0) / w);
  return `${m(0)},${m(1)}`;
};
const regionOf = (cc, code) => regionKey(cc.toLowerCase(), ADMIN[cc] ? ADMIN[cc][code] : code);
const placesOf = (cc, list) => {
  const region = (c) => regionOf(cc, c.adminCode);
  const out = [mean(list)], had = new Set();
  for (const [r, cs] of Map.groupBy(list, region)) if (r) out.push(`=${r},${mean(cs)}`);
  const also = Object.entries(ALSO[cc] ?? {});
  for (const c of list) {
    const names = [c.name], n = normPlace(c.name);
    for (const pair of also) if (pair.some((p) => normPlace(p) === n)) names.push(...pair);
    for (const name of new Set(names.map(normPlace))) {
      const k = `${name}|${region(c)}`;
      if (!name || had.has(k)) continue; // the largest city of a name in a region is the one found
      had.add(k); out.push(`${k}|${xy(c).join()}`);
    }
  }
  return out.join('\n') + '\n';
};

// ---- The smaller places DMR users name

async function get(url) {
  for (let i = 1; ; i++) {
    try {
      const r = await fetch(url);
      if (!r.ok) throw new Error(`${url}: ${r.status}`);
      return Buffer.from(await r.arrayBuffer());
    } catch (e) { if (i === 4) throw e; await new Promise((f) => setTimeout(f, 2000 * 2 ** i)); }
  }
}

/** The towns of the DMR user list, by country: each place once, with how many users give it. */
async function userTowns() {
  const out = new Map();
  for (const line of (await get('https://radioid.net/static/user.csv')).toString('utf8').split('\n').slice(1)) {
    const f = line.trim().split(',');
    if (f.length !== 7) continue;
    const spot = spotOf({ city: f[4], state: f[5], country: f[6] });
    if (!spot?.city) continue;
    const cc = spot.cc.toUpperCase(), k = `${spot.city}|${spot.region}`;
    if (!out.has(cc)) out.set(cc, new Map());
    const had = out.get(cc).get(k);
    if (had) had.n++; else out.get(cc).set(k, { spot, n: 1 });
  }
  return out;
}

const NOT_A_TOWN = new Set(['none', 'null', 'na', 'n a', 'nil', 'unknown', 'test', 'home', 'city', 'town', 'village', 'other', 'private']);
const GONE = new Set(['PPLH', 'PPLQ', 'PPLW', 'PPLCH']); // historical, abandoned, destroyed
const squeeze = (s) => s.replace(/ /g, '');
/** A town, not the country or the region itself written in the wrong field. */
const isTown = ({ cc, region, city }) => !NOT_A_TOWN.has(city) && countryCode(city) !== cc && (!regionKey(cc, city) || (region !== '' && regionKey(cc, city) !== region));

/** The lines of a file in a zip of GeoNames, each split at the tabs. */
async function* geonames(url, name, tmp) {
  const zip = join(tmp, url.replace(/\W+/g, '-'));
  fs.writeFileSync(zip, await get(`https://download.geonames.org/export/${url}`));
  const un = spawn('unzip', ['-p', zip, name], { stdio: ['ignore', 'pipe', 'inherit'] });
  const done = new Promise((ok, bad) => un.on('error', bad).on('close', (code) => (code ? bad(new Error(`${url}: unzip ${code}`)) : ok())));
  for await (const line of createInterface({ input: un.stdout })) yield line.split('\t');
  await done;
  fs.rmSync(zip);
}

// Which of two places of one name: in a known region the one with a post office of that name (US), then the one whose own name it is ("Bass River" is also an old name of Beverly, Massachusetts), then the larger.
// Anywhere in a country the larger goes first ("Muenchen" is Munich, not the hamlet).
const inRegion = (a, b) => a.office - b.office || a.own - b.own || a.pop - b.pop;
const anywhere = (a, b) => a.pop - b.pop || a.office - b.office || a.own - b.own;

/** The lines to add to a country's file for the towns it lacks, the largest place first. */
async function smallPlaces(cc, towns, tmp) {
  const want = new Map(); // a name without spaces -> the best place of that name, by region ('*': anywhere)
  for (const { spot } of towns) for (const n of cityNames(spot.city)) want.set(squeeze(n), new Map());
  const offices = new Map();
  if (cc === 'US') for await (const f of geonames('zip/US.zip', 'US.txt', tmp)) {
    const k = `${squeeze(normPlace(f[2]))}|${regionOf(cc, f[4])}`, at = [X(+f[10]), Y(+f[9])];
    if (offices.has(k)) offices.get(k).push(at); else offices.set(k, [at]);
  }
  for await (const f of geonames(`dump/${cc}.zip`, `${cc}.txt`, tmp)) {
    if (f[6] !== 'P' || GONE.has(f[7])) continue;
    // Second names of one or two letters are abbreviations.
    const own = new Set([f[1], f[2]].map((n) => squeeze(normPlace(n)))), second = f[3].split(',').map((n) => squeeze(normPlace(n))).filter((n) => n.length > 2);
    for (const n of new Set([...own, ...second])) {
      const best = want.get(n);
      if (!best) continue;
      const region = regionOf(cc, f[10]), x = X(+f[5]), y = Y(+f[4]);
      // 50 units are about 10 miles in the US.
      const office = !!offices.get(`${n}|${region}`)?.some(([ox, oy]) => Math.hypot(ox - x, oy - y) < 50);
      const item = { region, pop: +f[14], own: own.has(n), office, at: `${x},${y}` };
      for (const [r, by] of [['*', anywhere], [region, inRegion]]) if (!best.has(r) || by(item, best.get(r)) > 0) best.set(r, item);
    }
  }
  const out = new Map();
  for (const { spot } of towns) for (const n of cityNames(spot.city)) {
    const hit = want.get(squeeze(n)).get(spot.region || '*');
    if (hit) { out.set(`${n}|${hit.region}`, hit); break; }
  }
  return [...out].sort((a, b) => b[1].pop - a[1].pop || (a[0] < b[0] ? -1 : 1)).map(([k, p]) => `${k}|${p.at}\n`).join('');
}

const files = new Map([...byCountry].filter(([cc]) => /^[A-Z]{2}$/.test(cc)).map(([cc, list]) => [cc, placesOf(cc, list)]));
const users = await userTowns(), tmp = fs.mkdtempSync(join(os.tmpdir(), 'nodespot-map-'));
const lacking = (cc) => { const p = parsePlaces(files.get(cc)); return [...users.get(cc).values()].filter(({ spot }) => locate(p, spot)?.near !== false); };
const count = (list) => list.reduce((n, t) => n + t.n, 0);
const jobs = [...users.keys()].filter((cc) => files.has(cc)), report = [];
await Promise.all(Array.from({ length: 6 }, async () => {
  for (let cc; (cc = jobs.shift()); ) {
    const before = lacking(cc), towns = before.filter((t) => isTown(t.spot));
    if (towns.length) files.set(cc, files.get(cc) + (await smallPlaces(cc, towns, tmp)));
    report.push([cc, count([...users.get(cc).values()]), count(before), count(lacking(cc))]);
  }
}));
fs.rmSync(tmp, { recursive: true });
const pct = (all, miss) => `${((100 * (all - miss)) / all).toFixed(1)}%`;
for (const [cc, all, a, b] of [['all', ...[1, 2, 3].map((i) => report.reduce((n, r) => n + r[i], 0))], ...report.sort((a, b) => b[1] - a[1]).slice(0, 30)]) console.log(`${cc}: ${all} users, town found ${pct(all, a)} -> ${pct(all, b)}`);

fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(new URL('places/', OUT), { recursive: true });
fs.writeFileSync(new URL('world.json', OUT), JSON.stringify({ hi: level('50m', 9), lo: level('110m', 30), states, cities }).replace(/\],\[/g, '],\n[') + '\n');
for (const [cc, text] of files) fs.writeFileSync(new URL(`places/${cc.toLowerCase()}.txt`, OUT), text);
