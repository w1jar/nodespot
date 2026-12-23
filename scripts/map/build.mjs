// Makes the data files of the Now Calling map in web/src/map (committed; the build only copies them):
//   world.json    outlines (Natural Earth, public domain) as SVG paths in Mercator units, grouped into tiles, in two levels of detail, and the names on the map
//   places/*.txt  one file per country with its cities (GeoNames, CC BY 4.0, 1000 people and up); the format is at parsePlaces in web/src/lib/callermap.ts
// To run it:  cd scripts/map && npm i --no-save sane-topojson@4.0.0 world-atlas@2.0.2 us-atlas@3.0.1 all-the-cities@3.1.0 topojson-client@3.1.0 d3-geo@3.1.1 && npm run build
import fs from 'node:fs';
import { createRequire } from 'node:module';
import * as tj from 'topojson-client';
import * as geo from 'd3-geo';
import { UNITS, mercator, normPlace, regionKey } from '../../web/src/lib/callermap.ts';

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

// ---- Names: countries and states at the middle of their largest polygon, with its width
function label(f) {
  const p = polygonsOf(f.geometry).map((coordinates) => ({ type: 'Polygon', coordinates })).sort((a, b) => geo.geoArea(b) - geo.geoArea(a))[0];
  const [lon, lat] = geo.geoCentroid(p), xs = p.coordinates[0].map((q) => X(q[0]));
  return [f.properties.name, X(lon), Y(lat), Math.max(...xs) - Math.min(...xs)];
}
const world = require('world-atlas/countries-50m.json'), us = require('us-atlas/states-10m.json'), all = require('all-the-cities');
const countries = tj.feature(world, world.objects.countries).features.filter((f) => f.geometry && f.properties.name !== 'Antarctica').map(label);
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
const placesOf = (cc, list) => {
  const lower = cc.toLowerCase(), region = (c) => regionKey(lower, ADMIN[cc] ? ADMIN[cc][c.adminCode] : c.adminCode);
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

fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(new URL('places/', OUT), { recursive: true });
fs.writeFileSync(new URL('world.json', OUT), JSON.stringify({ hi: level('50m', 9), lo: level('110m', 30), countries, states, cities }).replace(/\],\[/g, '],\n[') + '\n');
for (const [cc, list] of byCountry) if (/^[A-Z]{2}$/.test(cc)) fs.writeFileSync(new URL(`places/${cc.toLowerCase()}.txt`, OUT), placesOf(cc, list));
