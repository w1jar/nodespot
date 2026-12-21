// Pure helpers of the QSO log: what a Log QSO click prefills, UTC text, the export presets. Tested in qso.test.ts.
import type { Qso, QsoDefaults, QsoInput, QsoQuery } from './types';
import type { Caller } from './nowcalling';

/** Modes that carry a talkgroup (the rest carry a reflector, room or node: the link). */
const TG_MODES = ['bm', 'tgif', 'dmr', 'beacon'];
export const baseMode = (m: string) => m.split(':')[0];
export const hasTG = (mode: string) => TG_MODES.includes(baseMode(mode));
/** Modes whose heard entry names a person; AllStar does not (the node number goes into the notes). */
export const modeHasCall = (mode: string) => baseMode(mode) !== 'allstar';

const pad = (n: number, w = 2) => String(n).padStart(w, '0');
/** "2026-12-09 14:30:05" (UTC, to the second); "" for an empty or bad time. */
export function fmtUtc(iso: string | undefined, seconds = true): string {
  const t = iso ? new Date(iso) : null;
  if (!t || isNaN(t.getTime())) return '';
  const d = `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())} ${pad(t.getUTCHours())}:${pad(t.getUTCMinutes())}`;
  return seconds ? `${d}:${pad(t.getUTCSeconds())}` : d;
}
/** "14:05:32" (UTC) for a time in ms; always UTC. */
export const utcClock = (ms: number) => { const t = new Date(ms); return `${pad(t.getUTCHours())}:${pad(t.getUTCMinutes())}:${pad(t.getUTCSeconds())}`; };
/** "2026-12-09" (UTC). */
export const utcDate = (t: Date) => `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`;

/** Which clock the QSO log page shows: the browser's local time zone (the default) or UTC. Storage, the API and the exports are always UTC. */
export type TimeZoneMode = 'local' | 'utc';
export const parseTz = (v: string | null | undefined): TimeZoneMode => (v === 'utc' ? 'utc' : 'local');
/** The browser's IANA time zone ("America/New_York"); "local time" when it cannot say. */
export function localZoneName(): string {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || 'local time'; } catch { return 'local time'; }
}
/** "UTC" or the browser's zone: what a header or label says the times are in. */
export const tzName = (tz: TimeZoneMode) => (tz === 'utc' ? 'UTC' : localZoneName());
/** "2026-12-09 14:30:05" in the chosen clock (to the second, or the minute); "" for an empty or bad time. */
export function fmtTime(iso: string | undefined, tz: TimeZoneMode, seconds = true): string {
  if (tz === 'utc') return fmtUtc(iso, seconds);
  const t = iso ? new Date(iso) : null;
  if (!t || isNaN(t.getTime())) return '';
  const d = `${t.getFullYear()}-${pad(t.getMonth() + 1)}-${pad(t.getDate())} ${pad(t.getHours())}:${pad(t.getMinutes())}`;
  return seconds ? `${d}:${pad(t.getSeconds())}` : d;
}
/** An instant as the date ("YYYY-MM-DD") and time ("HH:MM:SS") of the chosen clock, for the date and time inputs; both "" for an empty or bad time. */
export function splitTime(iso: string | undefined, tz: TimeZoneMode): { d: string; t: string } {
  const s = fmtTime(iso, tz);
  return s ? { d: s.slice(0, 10), t: s.slice(11) } : { d: '', t: '' };
}
/** The reverse of splitTime: a date and a time ("HH:MM" or "HH:MM:SS") of the chosen clock as an RFC 3339 UTC instant; "" when either is missing or not a date. */
export function joinTime(d: string, t: string, tz: TimeZoneMode): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(d), n = /^(\d{2}):(\d{2})(?::(\d{2}))?$/.exec(t);
  if (!m || !n) return '';
  const [y, mo, da, h, mi, se] = [m[1], m[2], m[3], n[1], n[2], n[3] ?? '00'].map(Number);
  if (mo < 1 || mo > 12 || h > 23 || mi > 59 || se > 59 || new Date(Date.UTC(y, mo - 1, da)).getUTCDate() !== da) return ''; // 30 February, 25:00
  const ms = tz === 'utc' ? Date.UTC(y, mo - 1, da, h, mi, se) : new Date(y, mo - 1, da, h, mi, se).getTime();
  return isNaN(ms) ? '' : new Date(ms).toISOString().replace('.000Z', 'Z');
}
/**
 * The from and to of the API (UTC) for the date filters of the page, which are dates of the chosen clock. UTC passes them through (the API reads a bare
 * date as that UTC day, and a bare `to` includes it). Local: from is the start of the first day and to the last second of the last day, as UTC date-times
 * ("YYYY-MM-DDTHH:MM:SS"), so a day that is 23 or 25 hours long at a clock change still counts exactly.
 */
export function dayRange(from: string, to: string, tz: TimeZoneMode): { from?: string; to?: string } {
  const r: { from?: string; to?: string } = {};
  if (tz === 'utc') { if (from) r.from = from; if (to) r.to = to; return r; }
  const a = from ? joinTime(from, '00:00:00', 'local') : '', b = to ? joinTime(to, '23:59:59', 'local') : '';
  if (a) r.from = a.slice(0, 19); if (b) r.to = b.slice(0, 19);
  return r;
}
/** A running time as "H:MM:SS" (or "MM:SS" under an hour); never negative. */
export function elapsed(fromIso: string, nowMs: number): string {
  const s = Math.max(0, Math.floor((nowMs - Date.parse(fromIso)) / 1000)) || 0;
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
  return h > 0 ? `${h}:${pad(m)}:${pad(s % 60)}` : `${pad(m)}:${pad(s % 60)}`;
}
/** The talkgroup or link of a QSO as one text ("TG 91", "YSF-TEST"). */
export const where = (q: Pick<Qso, 'tg' | 'link'>) => (q.tg ? `TG ${q.tg}` : q.link ?? '');
/** Network names as the ADIF COMMENT uses them (the same as networkNames in internal/qsolog/adif.go). */
const NETWORK_NAMES: Record<string, string> = { allstar: 'AllStar', echolink: 'EchoLink', bm: 'BrandMeister', tgif: 'TGIF', dmr: 'DMR+', beacon: 'Beacon', ysf: 'YSF', p25: 'P25', nxdn: 'NXDN', m17: 'M17', dstar: 'D-STAR' };
/** Modes whose where reads "TG x" in the comment (the same as tgModes in internal/qsolog/adif.go; it has P25 and NXDN, unlike TG_MODES above). */
const COMMENT_TG_MODES = ['bm', 'tgif', 'dmr', 'beacon', 'p25', 'nxdn'];
const oneLine = (s: string | undefined) => (s ?? '').replace(/[\u0000-\u001f\u007f]/g, ' ').trim();
/**
 * The ADIF COMMENT of a QSO: the network and where ("BrandMeister TG 91", "AllStar 52879 (*FIRESIDE*)"), then " - " and the notes on one line.
 * A mode with no network name (RF only, the parrot) gives just the notes.
 * MUST MATCH Comment() in internal/qsolog/adif.go; both are tested with the same cases (qso.test.ts and qsolog_test.go).
 */
export function qsoComment(q: Pick<Qso, 'mode' | 'tg' | 'link' | 'notes'>): string {
  const mode = baseMode(q.mode ?? '');
  let w = oneLine(q.tg) || oneLine(q.link);
  if (w && COMMENT_TG_MODES.includes(mode)) w = 'TG ' + w;
  const name = NETWORK_NAMES[mode];
  const net = name ? `${name} ${w}`.trim() : '';
  const notes = oneLine(q.notes);
  return !net ? notes : !notes ? net : `${net} - ${notes}`;
}
export const isOpen = (q: Pick<Qso, 'timeOff'>) => !q.timeOff;
/** The QSO whose window is shown: the newest of the open ones (latest start, then the highest id); undefined when none. */
export const newestOpen = <T extends Pick<Qso, 'id' | 'timeOn' | 'timeOff'>>(l: T[]): T | undefined =>
  l.filter(isOpen).reduce<T | undefined>((a, x) => (!a || Date.parse(x.timeOn) > Date.parse(a.timeOn) || (Date.parse(x.timeOn) === Date.parse(a.timeOn) && x.id > a.id) ? x : a), undefined);

/** The callsign inside a call with a prefix or suffix ("N0CALL/P", "N0CALL-L", "VE3/N0CALL" give "N0CALL"): the longest part, split at "/" and "-", with a letter and a digit. */
export function baseCall(call: string | undefined): string {
  const c = (call ?? '').trim().toUpperCase();
  const parts = c.split(/[/\-\s]+/).filter((p) => /[A-Z]/.test(p) && /\d/.test(p));
  return parts.reduce((a, p) => (p.length > a.length ? p : a), '') || c;
}
/** True for the station's own call (or the station call of the defaults), with or without a suffix or prefix. */
export function isOwnCall(call: string | undefined, d: QsoDefaults | null): boolean {
  const b = baseCall(call);
  return !!d && b !== '' && [d.stationCallsign, ...(d.ownCalls ?? [])].some((o) => baseCall(o) === b);
}
/** True for an own DMR or NXDN ID: one of the station's, or a 7-digit DMR ID followed by an ESSID of 01 to 99. */
export function isOwnId(id: string | number | undefined, d: QsoDefaults | null): boolean {
  const s = String(id ?? '').trim().replace(/^0+/, '');
  if (!d || !s) return false;
  return (d.ownIds ?? []).some((o) => s === o || (o.length === 7 && s.length === 9 && s.startsWith(o) && s.slice(7) !== '00'));
}

/** The new QSO of a Log QSO click on a caller: the call (where the mode carries one), mode, TG or link, the node's frequency, band and grid. Your own transmission (your call or one of your IDs, e.g. echoed back by Beacon) starts with no call, name or DMR ID. */
export function qsoFromCaller(c: Caller, d: QsoDefaults | null, now = new Date()): QsoInput {
  const start = c.start && !isNaN(Date.parse(c.start)) ? new Date(c.start) : now;
  const allstar = !modeHasCall(c.kind);
  const own = !allstar && (isOwnCall(c.call, d) || isOwnId(c.dmrId, d));
  const target = (c.target ?? '').trim();
  const q: QsoInput = {
    call: allstar || own ? '' : (c.call ?? '').trim().toUpperCase(), timeOn: new Date(Math.floor(start.getTime() / 1000) * 1000).toISOString(), mode: c.kind,
    rstSent: '59', rstRcvd: '59', ...(c.name && !allstar && !own ? { name: c.name } : {}),
  };
  if (hasTG(c.kind)) { if (target) q.tg = target; }
  // AllStar: the node number, then the node's description (often the owner's or a hub's name) in parentheses.
  else if (allstar) { const n = (target || (c.node ?? '').trim()), desc = (c.targetName ?? '').trim(); if (n) q.link = (desc ? `${n} (${desc})` : n).slice(0, 64); }
  else if (target) q.link = target;
  // On NXDN the ID is an NXDN ID, not a DMR ID.
  if (c.dmrId && !own && c.kind !== 'nxdn') q.dmrId = c.dmrId;
  return withDefaults(q, d);
}
/** The ADIF bands with their edges in MHz (inclusive), the same table as internal/qsolog/adif.go. */
const BANDS: [name: string, lo: number, hi: number][] = [
  ['2190m', 0.1357, 0.1378], ['630m', 0.472, 0.479], ['560m', 0.501, 0.504], ['160m', 1.8, 2], ['80m', 3.5, 4], ['60m', 5.06, 5.45], ['40m', 7, 7.3],
  ['30m', 10.1, 10.15], ['20m', 14, 14.35], ['17m', 18.068, 18.168], ['15m', 21, 21.45], ['12m', 24.89, 24.99], ['10m', 28, 29.7], ['8m', 40, 45], ['6m', 50, 54],
  ['5m', 54.000001, 69.9], ['4m', 70, 71], ['2m', 144, 148], ['1.25m', 222, 225], ['70cm', 420, 450], ['33cm', 902, 928], ['23cm', 1240, 1300], ['13cm', 2300, 2450],
  ['9cm', 3300, 3500], ['6cm', 5650, 5925], ['3cm', 10000, 10500],
];
/** The bands the Band select offers (VHF/UHF first, then HF); a QSO with another ADIF band still shows its own. */
export const COMMON_BANDS = ['2m', '70cm', '1.25m', '33cm', '23cm', '6m', '10m', '12m', '15m', '17m', '20m', '30m', '40m', '60m', '80m', '160m'];
/** The ADIF band of a frequency in MHz ("" when there is none or f is not a positive number). */
export function bandFor(mhz: number): string {
  if (!(mhz > 0)) return '';
  return BANDS.find(([, lo, hi]) => mhz >= lo && mhz <= hi)?.[0] ?? '';
}

/** The modes a QSO can be logged in (the server's list, internal/qsolog modeBases, less the internal "rf"); the New and Edit QSO dialogs offer them. */
export const QSO_MODES = ['allstar', 'echolink', 'bm', 'tgif', 'dmr', 'ysf', 'p25', 'nxdn', 'm17', 'beacon', 'echotest', 'dstar', 'fm'];
/** The mode of a blank QSO when nothing is known (the server refuses a QSO with no mode: ADIF needs one). */
export const DEFAULT_MODE = 'fm';
/** The mode a new QSO starts with: the mode of the most recent QSO when it is one the dialog offers, else {@link DEFAULT_MODE}. */
export const startMode = (last?: string): string => { const m = baseMode((last ?? '').toLowerCase()); return QSO_MODES.includes(m) ? m : DEFAULT_MODE; };

/** A blank QSO for the Add button; the time is now and the mode is never empty (the server needs one). */
export const blankQso = (d: QsoDefaults | null, mode = '', now = new Date()): QsoInput =>
  withDefaults({ call: '', timeOn: new Date(Math.floor(now.getTime() / 1000) * 1000).toISOString(), mode: startMode(mode), rstSent: '59', rstRcvd: '59' }, d);

/** What a call lookup fills: the name, and the grid, only into fields that are empty (never over what is typed). Own call, no call or nothing found: nothing. */
export function lookupFill(found: { name?: string; grid?: string } | null | undefined, cur: { name: string; grid: string }): { name?: string; grid?: string } {
  const r: { name?: string; grid?: string } = {};
  if (!found) return r;
  if (!cur.name.trim() && found.name) r.name = found.name;
  if (!cur.grid.trim() && found.grid) r.grid = found.grid;
  return r;
}

function withDefaults(q: QsoInput, d: QsoDefaults | null): QsoInput {
  if (!d) return q;
  // The node's own frequency; a node that does not know it (frequencyMHz 0) takes the band, and frequency, of the last QSO that has a band.
  if (d.frequencyMHz) { q.freqMHz = d.frequencyMHz; if (d.band) q.band = d.band; }
  else if (d.lastBand) { q.band = d.lastBand; if (d.lastFreqMHz) q.freqMHz = d.lastFreqMHz; }
  if (d.gridSquare) q.myGrid = d.gridSquare;
  if (d.stationCallsign) q.stationCallsign = d.stationCallsign;
  return q;
}

/** An existing QSO as the body of a PUT. */
export function toInput(q: Qso): QsoInput {
  const { id: _i, createdAt: _c, updatedAt: _u, exportedAt: _e, ...rest } = q;
  return rest;
}

export type Preset = 'since' | 'today' | 'week' | 'month' | 'all' | 'custom';
export const PRESETS: { id: Preset; label: string }[] = [
  { id: 'since', label: 'Since last export' }, { id: 'today', label: 'Today' }, { id: 'week', label: 'Last 7 days' }, { id: 'month', label: 'Last 30 days' }, { id: 'all', label: 'All' },
];
/** The export filter of a preset (UTC); `custom` uses the typed from and to. Open QSOs are never exported, so the filter always asks for finished ones. */
export function presetQuery(p: Preset, now: Date, from = '', to = ''): QsoQuery {
  const day = (back: number) => utcDate(new Date(now.getTime() - back * 86400000));
  switch (p) {
    case 'since': return { ended: true, since: true };
    case 'today': return { ended: true, from: day(0), to: day(0) };
    case 'week': return { ended: true, from: day(6), to: day(0) };
    case 'month': return { ended: true, from: day(29), to: day(0) };
    case 'all': return { ended: true };
    default: return { ended: true, ...(from ? { from } : {}), ...(to ? { to } : {}) };
  }
}
/** The save file name the server gives an export: nodespot-qso-YYYYMMDD-HHMMSS.adi (or .csv), UTC. */
export function exportName(now: Date, format: 'adif' | 'csv'): string {
  const d = utcDate(now).replaceAll('-', '');
  return `nodespot-qso-${d}-${pad(now.getUTCHours())}${pad(now.getUTCMinutes())}${pad(now.getUTCSeconds())}.${format === 'adif' ? 'adi' : 'csv'}`;
}

/** One line for the result of an import: "Imported 3 QSOs, 2 already in the log, 1 skipped". */
export function importSummary(r: { imported: number; duplicates: number; skipped: number }): string {
  const n = (c: number, one: string, many: string) => `${c} ${c === 1 ? one : many}`;
  const parts = [`Imported ${n(r.imported, 'QSO', 'QSOs')}`];
  if (r.duplicates > 0) parts.push(`${r.duplicates} already in the log`);
  if (r.skipped > 0) parts.push(`${r.skipped} skipped`);
  return parts.join(', ');
}
