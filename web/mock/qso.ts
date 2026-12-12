// In-memory QSO log for `npm run dev:mock` (docs/API.md "QSO log"). Dev only. Every call and ID is made up.
type Ctx = {
  m: string; p: string; url: URL; body: any; user: { username: string } | undefined;
  json: (code: number, body?: unknown) => void; err: (code: number, msg: string, c: string) => void;
  file: (name: string, mime: string, text: string, count: number) => void;
  /** The raw request body (latin1), for the multipart upload. */ raw?: string;
};
type Q = { id: number; call: string; timeOn: string; timeOff?: string; mode: string; tg?: string; link?: string; dmrId?: string; freqMHz?: number; band?: string; rstSent?: string; rstRcvd?: string; name?: string; grid?: string; notes?: string; stationCallsign?: string; myGrid?: string; createdAt: string; updatedAt: string; exportedAt?: string };

const now = Date.now();
const iso = (ms: number) => new Date(Math.floor(ms / 1000) * 1000).toISOString();
const seed = (i: number, q: Partial<Q>): Q => {
  const on = now - (5 + i * 7) * 3600e3;
  return { id: i + 1, call: '', timeOn: iso(on), timeOff: iso(on + (2 + i) * 60e3), mode: 'bm', rstSent: '59', rstRcvd: '59', freqMHz: 438.8, band: '70cm', stationCallsign: 'N0CALL', myGrid: 'AA00aa', createdAt: iso(on), updatedAt: iso(on), ...q };
};
const qsos: Q[] = [
  seed(0, { call: 'K1ABC', tg: '91', dmrId: '3100001', name: 'Pat', grid: 'AA00aa', rstRcvd: '57' }),
  seed(1, { call: 'N0DEMO', mode: 'ysf', link: 'YSF-TEST', name: 'Sam', grid: 'BB11bb' }),
  seed(2, { call: 'N1CALL', mode: 'allstar', link: '1999', notes: 'Tuesday net' }),
  seed(3, { call: 'N2CALL', mode: 'echolink', link: '2001', name: 'Alex', grid: 'CC22cc', rstRcvd: '58' }),
  seed(4, { call: 'N3CALL', tg: '3100', dmrId: '3100002', freqMHz: undefined, band: undefined }), // no band: shows the marker and the export warning
  // More QSOs with the callers the Dashboard shows (TEST01 on AllStar, N1CALL on BrandMeister), for the "Past QSOs" dialog.
  seed(5, { call: 'N1CALL', tg: '3100', dmrId: '1234568', name: 'Sam', rstRcvd: '57', notes: 'Weekly check-in' }),
  seed(6, { call: 'TEST01', mode: 'allstar', link: '2000', name: 'Pat', notes: 'Hub test' }),
  seed(7, { call: 'TEST01', mode: 'allstar', link: '2000', name: 'Pat' }),
];
// MOCK_PAST=1: the AllStar live talker (TEST02) has past QSOs too, so the big callsign's badge on the tile shows (MOCK_PAST=12 for a two-digit count).
if (process.env.MOCK_PAST) for (let i = 0; i < Math.max(1, Number(process.env.MOCK_PAST) || 3); i++) qsos.push(seed(8 + i, { call: 'TEST02', mode: 'allstar', link: '2000', name: 'Sam' }));
let seq = qsos.length + 1;
const CLOCK_SYNCED = process.env.MOCK_QSO_CLOCK === 'off' ? false : true;
const BANDS: [number, number, string][] = [[144, 148, '2m'], [420, 450, '70cm'], [222, 225, '1.25m'], [28, 29.7, '10m'], [50, 54, '6m'], [14, 14.35, '20m']];
const band = (f: number) => BANDS.find(([a, b]) => f >= a && f <= b)?.[2] ?? '';
/** What hamdb.org would answer (name and grid) for the made-up calls: the lookup asks it live, as the node does. */
const HAMDB: Record<string, { name: string; grid: string }> = { K1ABC: { name: 'Pat Example', grid: 'AA00aa' }, N0DEMO: { name: 'Sam Example', grid: 'BB11bb' }, N2CALL: { name: 'Lee Example', grid: 'CC22cc' }, N4NEW: { name: 'Kim Example', grid: 'DD33dd' }, N6LIVE: { name: 'Alex Example', grid: 'EE44ee' } };
/** Full names the made-up radioid.net user list has (no grid): they win over hamdb.org's name. */
const USERS: Record<string, string> = { K1ABC: 'Pat Example', N0DEMO: 'Sam Example', N5TEST: 'Robin Example' };
const MODES = ['allstar', 'echolink', 'bm', 'dmr', 'tgif', 'beacon', 'ysf', 'p25', 'nxdn', 'm17', 'dstar', 'fm', 'rf', 'echotest'];
const base = (m: string) => m.split(':')[0].toLowerCase();

function check(b: any, ending: boolean): string {
  const call = String(b.call ?? '').trim().toUpperCase();
  if (call && !/^[A-Z0-9][A-Z0-9/-]{0,31}$/.test(call)) return `call "${call}" is not a valid callsign`;
  if (ending && !call) return 'call is required to end a QSO';
  if (!b.timeOn || isNaN(Date.parse(b.timeOn))) return 'timeOn is required';
  if (!MODES.includes(base(String(b.mode ?? '')))) return `unknown mode "${base(String(b.mode ?? ''))}"`; // as the server: a QSO needs a mode
  if (b.timeOff && Date.parse(b.timeOff) < Date.parse(b.timeOn)) return 'timeOff is before timeOn';
  return '';
}
function norm(b: any, id: number, old?: Q): Q {
  const t = iso(Date.now());
  const q: Q = { id, call: String(b.call ?? '').trim().toUpperCase(), timeOn: iso(Date.parse(b.timeOn)), mode: base(String(b.mode ?? '')), createdAt: old?.createdAt ?? t, updatedAt: t, exportedAt: old?.exportedAt };
  for (const k of ['tg', 'link', 'dmrId', 'rstSent', 'rstRcvd', 'name', 'grid', 'notes', 'stationCallsign', 'myGrid', 'band'] as const) if (b[k]) (q as any)[k] = String(b[k]).trim();
  if (b.timeOff) q.timeOff = iso(Date.parse(b.timeOff));
  if (!('grid' in b) && old) q.grid = old.grid; // an absent grid keeps the stored one
  if (!q.grid && q.call && q.call !== old?.call) q.grid = HAMDB[q.call]?.grid; // a new call gets its grid from HamDB
  if (b.freqMHz) { q.freqMHz = Number(b.freqMHz); q.band ||= band(q.freqMHz); }
  return q;
}
function filter(u: URL): Q[] {
  const g = (k: string) => u.searchParams.get(k) ?? '';
  const call = g('q').trim().toUpperCase(), exact = g('call').trim().toUpperCase(), mode = g('mode').toLowerCase();
  const from = g('from') ? Date.parse(g('from').length === 10 ? g('from') + 'T00:00:00Z' : g('from') + 'Z') : 0;
  let to = g('to') ? Date.parse(g('to').length === 10 ? g('to') + 'T00:00:00Z' : g('to') + 'Z') : 0;
  if (to) to += g('to').length === 10 ? 86400e3 : 1000;
  return qsos.filter((x) => {
    const on = Date.parse(x.timeOn);
    return (!call || x.call.includes(call)) && (!exact || x.call === exact) && (!mode || base(x.mode) === mode) && (!from || on >= from) && (!to || on < to)
      && (g('noband') !== '1' || !x.band) && (g('skipNoBand') !== '1' || !!x.band) && (g('open') !== '1' || !x.timeOff) && (g('ended') !== '1' || !!x.timeOff)
      && (g('since') !== 'last' || !x.exportedAt || Date.parse(x.updatedAt) > Date.parse(x.exportedAt));
  }).sort((a, b) => Date.parse(b.timeOn) - Date.parse(a.timeOn));
}
const NET: Record<string, string> = { allstar: 'AllStar', echolink: 'EchoLink', bm: 'BrandMeister', tgif: 'TGIF', dmr: 'DMR+', beacon: 'Beacon', ysf: 'YSF', p25: 'P25', nxdn: 'NXDN', m17: 'M17', dstar: 'D-STAR' };
/** ADIF COMMENT / CSV comment: the network and where, then the notes (internal/qsolog Comment). */
function comment(x: Q): string {
  const m = base(x.mode), net = NET[m], notes = (x.notes ?? '').replace(/\s+/g, ' ').trim();
  if (!net) return notes;
  let where = x.tg || x.link || '';
  if (where && ['bm', 'tgif', 'dmr', 'beacon', 'p25', 'nxdn'].includes(m)) where = `TG ${where}`;
  const n = `${net} ${where}`.trim();
  return notes ? `${n} - ${notes}` : n;
}
const adifTime = (s: string) => s.slice(0, 19).replace(/[-:T]/g, '');
const field = (n: string, v?: string | number) => (v === undefined || v === '' ? '' : `<${n}:${String(v).length}>${v} `);
function adif(l: Q[]): string {
  const rows = l.map((x) => {
    const on = adifTime(x.timeOn), off = adifTime(x.timeOff ?? x.timeOn);
    return field('CALL', x.call) + field('QSO_DATE', on.slice(0, 8)) + field('TIME_ON', on.slice(8)) + field('QSO_DATE_OFF', off.slice(0, 8)) + field('TIME_OFF', off.slice(8)) + field('BAND', x.band) + field('FREQ', x.freqMHz)
      + field('MODE', ['bm', 'dmr', 'tgif', 'beacon'].includes(base(x.mode)) ? 'DIGITALVOICE' : 'FM') + field('RST_SENT', x.rstSent) + field('RST_RCVD', x.rstRcvd) + field('NAME', x.name) + field('GRIDSQUARE', x.grid) + field('COMMENT', comment(x)) + '<EOR>';
  });
  return `nodespot QSO export (mock)\n<ADIF_VER:5>3.1.5 <PROGRAMID:8>nodespot <EOH>\n${rows.join('\n')}\n`;
}
const csv = (l: Q[]) => ['call,time_on,time_off,mode,tg,link,rst_sent,rst_rcvd,name,notes,gridsquare,comment', ...l.map((x) => [x.call, x.timeOn, x.timeOff, x.mode, x.tg, x.link, x.rstSent, x.rstRcvd, x.name, x.notes, x.grid, comment(x)].map((v) => `"${(v ?? '').replaceAll('"', '""')}"`).join(','))].join('\r\n') + '\r\n';

export function handleQso(c: Ctx): boolean {
  const { m, p, url, body } = c;
  if (p !== '/qso' && !p.startsWith('/qso/')) return false;
  if (p === '/qso' && m === 'GET') {
    const l = filter(url), limit = Math.min(Number(url.searchParams.get('limit')) || 50, 500), offset = Math.max(Number(url.searchParams.get('offset')) || 0, 0);
    c.json(200, { items: l.slice(offset, offset + limit), total: l.length, limit, offset }); return true;
  }
  if (p === '/qso/defaults' && m === 'GET') { c.json(200, { stationCallsign: 'N0CALL', gridSquare: 'AA00aa', frequencyMHz: 438.8, band: '70cm', clockSynced: CLOCK_SYNCED, lastBand: [...qsos].reverse().find((x) => x.band)?.band ?? '', lastFreqMHz: [...qsos].reverse().find((x) => x.band)?.freqMHz ?? 0 }); return true; }
  if (p === '/qso/lookup' && m === 'GET') {
    // As the server: trimmed and upper-cased, the suffix or prefix part dropped; the user list gives the name, hamdb.org (asked live, a moment) the grid and a missing name; never the station's own call.
    const call = (url.searchParams.get('call') ?? '').trim().toUpperCase(), b = call.split(/[/-]/).sort((x, y) => y.length - x.length)[0] ?? '';
    const empty = { name: '', grid: '' };
    if (!/^(?=.*[A-Z])(?=.*\d)[A-Z0-9]{3,10}$/.test(b) || b === 'N0CALL') { c.json(200, empty); return true; }
    const u = USERS[b], h = HAMDB[b], name = u ?? h?.name ?? '';
    setTimeout(() => c.json(200, { name, grid: h?.grid ?? '', ...(name ? { source: u ? 'radioid.net' : 'hamdb.org' } : {}) }), h ? 300 : 0); return true;
  }
  if (p === '/qso/import' && m === 'POST') {
    // Reads the uploaded ADIF loosely: one QSO per <EOR>, call and start from CALL, QSO_DATE and TIME_ON; the same call and minute is a duplicate.
    const recs = (c.raw ?? '').split(/<eor>/i).slice(0, -1);
    if (!recs.length) { c.err(400, 'no ADIF records found; is this an .adi file?', 'bad_request'); return true; }
    const f = (r: string, n: string) => { const m = new RegExp(`<${n}:(\\d+)(?::\\w+)?>`, 'i').exec(r); return m ? r.slice(m.index + m[0].length, m.index + m[0].length + Number(m[1])) : ''; };
    let imported = 0, duplicates = 0; const errors: { record: number; reason: string }[] = [];
    recs.forEach((r, i) => {
      const call = f(r, 'call').toUpperCase(), d = f(r, 'qso_date'), t = f(r, 'time_on').padEnd(6, '0');
      const on = /^\d{8}$/.test(d) && /^\d{6}$/.test(t) ? Date.parse(`${d.slice(0, 4)}-${d.slice(4, 6)}-${d.slice(6)}T${t.slice(0, 2)}:${t.slice(2, 4)}:${t.slice(4)}Z`) : NaN;
      if (!call) { errors.push({ record: i + 1, reason: 'no CALL' }); return; }
      if (Number.isNaN(on)) { errors.push({ record: i + 1, reason: 'no valid QSO_DATE and TIME_ON' }); return; }
      if (qsos.some((x) => x.call === call && Math.floor(Date.parse(x.timeOn) / 60e3) === Math.floor(on / 60e3))) { duplicates++; return; }
      const q = seed(seq - 1, { id: seq++, call, timeOn: iso(on), timeOff: iso(on + 60e3), exportedAt: iso(Date.now()) });
      qsos.push(q); imported++;
    });
    c.json(200, { imported, duplicates, skipped: errors.length, errors }); return true;
  }
  if (p === '/qso/export' && m === 'GET') {
    const l = filter(url).filter((x) => x.timeOff), fmt = url.searchParams.get('format') === 'csv' ? 'csv' : 'adif';
    if (url.searchParams.get('mark') !== '0') { const t = iso(Date.now() + 1000); for (const x of l) x.exportedAt = t; }
    const d = new Date(), z = (n: number) => String(n).padStart(2, '0');
    const name = `nodespot-qso-${d.getUTCFullYear()}${z(d.getUTCMonth() + 1)}${z(d.getUTCDate())}-${z(d.getUTCHours())}${z(d.getUTCMinutes())}${z(d.getUTCSeconds())}.${fmt === 'adif' ? 'adi' : 'csv'}`;
    c.file(name, fmt === 'adif' ? 'text/plain; charset=utf-8' : 'text/csv; charset=utf-8', fmt === 'adif' ? adif(l) : csv(l), l.length); return true;
  }
  if (p === '/qso' && m === 'POST') {
    const e = check(body, !!body.timeOff); if (e) { c.err(400, e, 'bad_request'); return true; }
    if (body.timeOff && !body.band && !band(Number(body.freqMHz))) { c.err(400, 'pick the band (or a frequency): QRZ drops QSOs without one', 'band_required'); return true; }
    const q = norm(body, seq, undefined), dup = qsos.find((x) => x.call === q.call && x.timeOn === q.timeOn);
    if (dup && !body.force && q.call) { c.json(409, { error: 'a QSO with this call and start time is logged already', code: 'duplicate_qso', existingId: dup.id }); return true; }
    seq++; qsos.push(q); c.json(201, q); return true;
  }
  const mm = /^\/qso\/(\d+)(\/end)?$/.exec(p);
  if (!mm) return false;
  const id = Number(mm[1]), i = qsos.findIndex((x) => x.id === id);
  if (i < 0) { c.err(404, 'no such QSO', 'not_found'); return true; }
  if (mm[2] && m === 'POST') {
    const q = qsos[i];
    if (!q.timeOff) { if (!q.band) { c.err(400, 'pick the band (or a frequency): QRZ drops QSOs without one', 'band_required'); return true; } if (!q.call) { c.err(400, 'call is required to end a QSO', 'bad_request'); return true; } q.timeOff = iso(Math.max(Date.now(), Date.parse(q.timeOn))); q.updatedAt = iso(Date.now()); }
    c.json(200, q); return true;
  }
  if (m === 'GET') { c.json(200, qsos[i]); return true; }
  if (m === 'DELETE') { qsos.splice(i, 1); c.json(204); return true; }
  if (m === 'PUT') {
    const e = check(body, !!body.timeOff); if (e) { c.err(400, e, 'bad_request'); return true; }
    if (body.timeOff && !body.band && !band(Number(body.freqMHz))) { c.err(400, 'pick the band (or a frequency): QRZ drops QSOs without one', 'band_required'); return true; }
    const q = norm(body, id, qsos[i]), dup = qsos.find((x) => x.id !== id && x.call === q.call && x.timeOn === q.timeOn);
    if (dup && !body.force && q.call) { c.json(409, { error: 'a QSO with this call and start time is logged already', code: 'duplicate_qso', existingId: dup.id }); return true; }
    qsos[i] = q; c.json(200, q); return true;
  }
  return false;
}
