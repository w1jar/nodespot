// The K4H818 card (SHARI RevK boards with a Kits 4 Hams K4H818; untested on hardware): the ranges, the checks and what the
// card shows. Pure functions, tested in k4h818.test.ts. The node checks the same rules (internal/native/radio/k4h818).
import type { K4H818Config, K4H818Filters, K4H818Settings } from './types';
import { CTCSS } from './station.ts';

/** The tones the module takes: the 38 standard CTCSS tones of the vendor's table. */
export const K4H818_CTCSS = CTCSS;
/** The 83 DCS codes of the vendor's table, without the D and the polarity. */
export const K4H818_DCS = [
  '023', '025', '026', '031', '032', '043', '047', '051', '054', '065', '071', '072', '073', '074', '114', '115', '116', '125', '131', '132',
  '134', '143', '152', '155', '156', '162', '165', '172', '174', '205', '223', '226', '243', '244', '245', '251', '261', '263', '265', '271',
  '306', '311', '315', '331', '343', '346', '351', '364', '365', '371', '411', '412', '413', '423', '431', '432', '445', '464', '465', '466',
  '503', '506', '516', '532', '546', '565', '606', '612', '624', '627', '631', '632', '654', '662', '664', '703', '712', '723', '731', '732',
  '734', '743', '754',
];
/** The bands the module covers, in MHz, ends included. */
export const K4H818_BANDS: [number, number][] = [[144, 148], [222, 225], [420, 450]];
export const K4H818_MAX_SQUELCH = 15;
export const K4H818_MAX_VOLUME = 39;
export const K4H818_MAX_GAIN = 15;
export const K4H818_DEFAULTS = { squelch: 5, volume: 30, txGain: 11 } as const;

/** The vendor's receive volume table: step i is the analog gain VOLUME1[i] and the DSP gain VOLUME2[i]. */
const VOLUME1 = [3, 5, 5, 6, 5, 6, 6, 8, 6, 5, 7, 10, 8, 10, 8, 9, 8, 9, 11, 10, 11, 10, 11, 9, 11, 9, 12, 9, 12, 15, 12, 15, 12, 15, 12, 15, 13, 15, 15, 15];
const VOLUME2 = [8, 4, 5, 4, 6, 5, 6, 4, 7, 9, 7, 5, 7, 6, 8, 8, 9, 9, 8, 9, 9, 10, 10, 12, 11, 13, 11, 14, 12, 9, 13, 10, 14, 11, 15, 12, 15, 13, 14, 15];

/** The volume step of a raw gain pair, or -1 when the pair is not in the table. */
export function volumeIndex(v1: number, v2: number): number {
  return VOLUME1.findIndex((v, i) => v === v1 && VOLUME2[i] === v2);
}

export const K4H818_FILTER_KEYS = ['emphasis', 'voiceHighPass', 'voiceLowPass', 'toneLowPass', 'toneHighPass', 'rssiLowPass'] as const;
export type K4H818FilterKey = (typeof K4H818_FILTER_KEYS)[number];
export const K4H818_FILTER_LABELS: Record<K4H818FilterKey, string> = {
  emphasis: 'Pre/de-emphasis',
  voiceHighPass: 'Voice high-pass (removes PL tone)',
  voiceLowPass: 'Voice low-pass',
  toneLowPass: 'Tone low-pass (CTCSS/DCS)',
  toneHighPass: 'Tone high-pass (CTCSS/DCS)',
  rssiLowPass: 'Signal strength (RSSI) low-pass',
};

/** A filter is on unless it was turned off (the vendor's default is every filter on). */
export const k4h818FilterOn = (f: K4H818Filters | undefined, k: K4H818FilterKey): boolean => f?.[k] !== false;

/** A tone as the module takes it: '' (none), one of its CTCSS tones or one of its DCS codes with N or I. Returns an error text or ''. */
export function k4h818ToneError(t: string | undefined): string {
  const s = (t ?? '').trim().toUpperCase();
  if (s === '' || s === 'NONE') return '';
  const m = /^D([0-7]{3})([NI])$/.exec(s);
  if (m) return K4H818_DCS.includes(m[1]!) ? '' : `DCS code ${m[1]} is not one the K4H818 takes`;
  const hz = Number(s);
  if (Number.isFinite(hz) && K4H818_CTCSS.some((c) => Math.round(Number(c) * 100) === Math.round(hz * 100))) return '';
  return `Tone ${s} is not a standard CTCSS tone (such as 100.0) or DCS code (such as D023N)`;
}

const empty = (v: unknown): boolean => v === undefined || v === null || v === '';
const inBand = (mhz: number): boolean => K4H818_BANDS.some(([lo, hi]) => Math.round(mhz * 1000) >= lo * 1000 && Math.round(mhz * 1000) <= hi * 1000);
/** True when the MHz value is a whole number of kHz (to 1e-6 kHz, as the node checks). */
const wholeKHz = (mhz: number): boolean => Math.abs(mhz * 1000 - Math.round(mhz * 1000)) < 1e-6;
function rangeError(name: string, v: number | undefined, max: number): string {
  if (empty(v)) return '';
  return Number.isInteger(v) && v! >= 0 && v! <= max ? '' : `${name} is 0 to ${max}`;
}

/** The first problem with the K4H818 settings, or ''. No receive frequency is allowed: the module is then left as it is. */
export function k4h818Error(k: K4H818Config | undefined): string {
  if (!k) return '';
  const rx = empty(k.rxMHz) ? 0 : Number(k.rxMHz), tx = empty(k.txMHz) ? 0 : Number(k.txMHz);
  if (!rx) return tx ? 'Set the receive frequency too' : '';
  if (!inBand(rx)) return 'The receive frequency must be in 144-148, 222-225 or 420-450 MHz';
  if (tx && !inBand(tx)) return 'The transmit frequency must be in 144-148, 222-225 or 420-450 MHz';
  if (!wholeKHz(rx)) return 'The receive frequency must be a whole number of kHz (such as 446.100); the module takes no finer steps';
  if (tx && !wholeKHz(tx)) return 'The transmit frequency must be a whole number of kHz (such as 446.100); the module takes no finer steps';
  for (const [name, t, ste] of [['receive', k.rxTone, k.rxSte], ['transmit', k.txTone, k.txSte]] as const) {
    const e = k4h818ToneError(t);
    if (e && name === 'receive' && /^\s*\d+(\.\d+)?\s*$/.test(t ?? '')) return `Receive CTCSS ${(t ?? '').trim()} Hz is not supported yet: the module only detects the tones in its table (67.0 to 250.3 Hz)`;
    if (e) return `${name[0]!.toUpperCase()}${name.slice(1)} tone: ${e}`;
    if (ste && (t ?? '').trim() === '') return `Squelch tail elimination on ${name} needs a tone`;
  }
  return rangeError('Squelch', k.squelch, K4H818_MAX_SQUELCH) || rangeError('Volume', k.volume, K4H818_MAX_VOLUME) ||
    rangeError('TX gain', k.txGain, K4H818_MAX_GAIN);
}

/** The K4H818 settings to save: empty numbers, automatic choices, unset filters and false STE flags left out, tones trimmed. */
export function k4h818Body(k: K4H818Config | undefined): K4H818Config | undefined {
  if (!k) return undefined;
  const out: K4H818Config = {};
  for (const key of ['port', 'reset'] as const) {
    const v = (k[key] ?? '').trim();
    if (v && v !== 'auto') out[key] = v;
  }
  for (const key of ['rxMHz', 'txMHz', 'squelch', 'volume', 'txGain'] as const) {
    if (!empty(k[key]) && !(key.endsWith('MHz') && Number(k[key]) === 0)) out[key] = Number(k[key]);
  }
  for (const key of ['rxTone', 'txTone'] as const) {
    const v = (k[key] ?? '').trim().toUpperCase();
    if (v && v !== 'NONE') out[key] = v;
  }
  if (k.rxSte) out.rxSte = true;
  if (k.txSte) out.txSte = true;
  const off = K4H818_FILTER_KEYS.filter((f) => k.filters?.[f] === false);
  if (off.length) out.filters = Object.fromEntries(off.map((f) => [f, false]));
  return Object.keys(out).length ? out : undefined;
}

/** A tone for the table: "none" when empty, with "+STE" when the tail elimination is on. */
export function toneText(t: string | undefined, ste: boolean | undefined): string {
  const s = (t ?? '').trim();
  return (s || 'none') + (s && ste ? ' +STE' : '');
}

/** The rows of the settings table: what was last programmed next to what the module reported. Either side may be missing. */
export function settingsRows(sent: K4H818Settings | undefined, read: K4H818Settings | undefined): { label: string; sent: string; read: string; differs: boolean }[] {
  const mhz = (k: number) => (k / 1000).toFixed(3);
  const vol = (s: K4H818Settings) => { const i = volumeIndex(s.volume1, s.volume2); return i >= 0 ? String(i) : `raw ${s.volume1}/${s.volume2}`; };
  const onOff = (b: boolean | undefined) => (b === false ? 'off' : 'on');
  const fields: [string, (s: K4H818Settings) => string][] = [
    ['Receive (MHz)', (s) => mhz(s.rxKHz)],
    ['Transmit (MHz)', (s) => mhz(s.txKHz)],
    ['Receive tone', (s) => toneText(s.rxTone, s.rxSte)],
    ['Transmit tone', (s) => toneText(s.txTone, s.txSte)],
    ['Squelch', (s) => String(s.squelch)],
    ['Volume', vol],
    ['TX gain', (s) => String(s.txGain)],
    ...K4H818_FILTER_KEYS.map((k): [string, (s: K4H818Settings) => string] => [K4H818_FILTER_LABELS[k], (s) => onOff(s.filters?.[k])]),
  ];
  return fields.map(([label, f]) => {
    const a = sent ? f(sent) : '', b = read ? f(read) : '';
    const differs = !!sent && !!read && a !== b;
    return { label, sent: a || '-', read: b || '-', differs };
  });
}

/** One line about the last session, e.g. "Firmware 1.5.13, read 9 Dec 2026 14:05." */
export function lastText(last: { firmware: string; programmed: boolean; at: string } | undefined, fmt: (iso: string) => string = (s) => new Date(s).toLocaleString()): string {
  if (!last) return 'The node has not talked to the module yet.';
  return `Firmware ${last.firmware || 'unknown'}, ${last.programmed ? 'programmed' : 'read'} ${fmt(last.at)}.`;
}
