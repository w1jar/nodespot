// The DMR dial plan card (components/settings/DialPlanCard.svelte): the form, the hint under a dial prefix, and the
// checks made before Save. The node and the API check again (internal/native/mode/dialplan.go), and their messages
// are shown on the same rows as the ones made here.
import type { DialPlan, DialPlanInfo, DialPlanRow } from './types';

export const MAX_DMR_ID = 16777215;
export const ECHO_TG = 9990;
export const DEFAULT_PREFIX = 7;
export const DEFAULT_UNLINK = 4000;

/** What a dialed number is called, by mode. */
const NOUN: Record<string, string> = { ysf: 'reflector', nxdn: 'reflector', p25: 'talkgroup', allstar: 'node', echolink: 'node' };

/** The hint under a dial prefix, e.g. "TG 712345 links reflector 12345" (M17: "TG 712302 links M17-123 B", letters dial as phone-keypad digits, the last two digits are the module). digits is the real number width of the mode (5 or 6); '' for a mode that is not dialed or a prefix that is not a number. */
export function dialHint(mode: string, prefix: number | string, digits: number): string {
  const p = typeof prefix === 'number' ? prefix : /^\d+$/.test(prefix.trim()) ? Number(prefix) : NaN;
  if (!digits || !Number.isInteger(p) || p < 1) return '';
  const example = mode === 'm17' ? '12302'.slice(0, digits) : '123456789'.slice(0, digits);
  const tg = `${p}${example}`;
  if (Number(`${p}${'9'.repeat(digits)}`) > MAX_DMR_ID) return `A prefix of ${p} is too long for ${digits} digits`;
  // The same number on an analog radio is keyed as DTMF after a *.
  const dtmf = ` An analog radio keys *${tg}#.`;
  if (mode === 'm17') return `TG ${tg} links M17-123 B; letters dial as on a phone keypad (M17-XOR B is 96702).${dtmf}`;
  return `TG ${tg} links ${NOUN[mode] ?? 'number'} ${example}.${dtmf}`;
}

export interface DialPlanForm {
  modeSwitch: boolean;
  /** Say the new mode's name on the air after a switch. */
  announce: boolean;
  /** Comma or space separated DMR IDs. */
  switchIds: string;
  unlinkTg: string;
  /** By mode name; '' is the default. */
  codes: Record<string, string>;
  prefixes: Record<string, string>;
}

const blank = (n: number | undefined, dflt: number) => (n === undefined || n === dflt ? '' : String(n));

/** The form of a saved plan: a value that is the default shows as an empty box with the default as its placeholder. */
export function dialPlanForm(info: DialPlanInfo): DialPlanForm {
  const f: DialPlanForm = { modeSwitch: info.modeSwitch, announce: info.announce ?? info.plan.announce !== false, switchIds: (info.plan.switchIds ?? []).join(', '), unlinkTg: blank(info.plan.unlinkTg, DEFAULT_UNLINK), codes: {}, prefixes: {} };
  for (const r of info.modes) {
    f.codes[r.mode] = blank(info.plan.codes?.[r.mode], r.defaultCode);
    if (r.digits) f.prefixes[r.mode] = blank(info.plan.prefixes?.[r.mode], DEFAULT_PREFIX);
  }
  return f;
}

/** The IDs typed in the "also allowed" box; NaN marks a word that is not a whole number. */
export function parseIds(s: string): number[] {
  return s.split(/[\s,;]+/).filter(Boolean).map((w) => (/^\d+$/.test(w) ? Number(w) : NaN));
}

const num = (s: string): number => (/^\d+$/.test(s.trim()) ? Number(s.trim()) : NaN);

/** The plan a form saves. Boxes left empty take the defaults and are left out. */
export function dialPlanBody(f: DialPlanForm, rows: readonly DialPlanRow[]): DialPlan {
  const p: DialPlan = {};
  if (!f.modeSwitch) p.modeSwitch = false;
  if (!f.announce) p.announce = false;
  const ids = parseIds(f.switchIds).filter((n) => !Number.isNaN(n));
  if (ids.length) p.switchIds = ids;
  if (f.unlinkTg.trim()) p.unlinkTg = num(f.unlinkTg);
  for (const r of rows) {
    if (f.codes[r.mode]?.trim()) (p.codes ??= {})[r.mode] = num(f.codes[r.mode]);
    if (r.digits && f.prefixes[r.mode]?.trim()) (p.prefixes ??= {})[r.mode] = num(f.prefixes[r.mode]);
  }
  return p;
}

/** The field names are those of the API: "unlinkTg", "switchIds", "codes.<mode>", "prefixes.<mode>". */
export type FieldErrors = Record<string, string>;

/** Checks made in the browser before Save: whole numbers in range, and codes that differ. The node's own checks (the dial ranges, the echo number) come back from the API on the same rows. */
export function dialPlanErrors(f: DialPlanForm, rows: readonly DialPlanRow[]): FieldErrors {
  const e: FieldErrors = {};
  const range = (n: number) => !Number.isInteger(n) || n < 1 || n > MAX_DMR_ID;
  for (const n of parseIds(f.switchIds)) if (range(n)) { e.switchIds = `IDs are whole numbers from 1 to ${MAX_DMR_ID}`; break; }
  if (f.unlinkTg.trim() && range(num(f.unlinkTg))) e.unlinkTg = `A whole number from 1 to ${MAX_DMR_ID}`;
  const seen = new Map<number, string>();
  for (const r of rows) {
    const raw = f.codes[r.mode]?.trim() ?? '';
    const c = raw ? num(raw) : r.defaultCode;
    if (raw && range(c)) { e[`codes.${r.mode}`] = `A whole number from 1 to ${MAX_DMR_ID}`; continue; }
    const other = seen.get(c);
    if (other) {
      e[`codes.${r.mode}`] = `Same code as ${other}`;
      e[`codes.${other}`] ||= `Same code as ${r.title}`;
    } else seen.set(c, r.mode);
    if (c === ECHO_TG && !e[`codes.${r.mode}`]) e[`codes.${r.mode}`] = `${ECHO_TG} is the echo test`;
    const pre = f.prefixes[r.mode]?.trim();
    if (r.digits && pre && (!/^\d+$/.test(pre) || Number(pre) < 1 || Number(`${pre}${'9'.repeat(r.digits)}`) > MAX_DMR_ID)) {
      e[`prefixes.${r.mode}`] = `Too long for ${r.digits} digits`;
    }
  }
  return e;
}

/** The "fields" map of a refused save (ApiError.body), or an empty one. */
export function fieldErrors(body: Record<string, unknown> | undefined): FieldErrors {
  const raw = body?.fields;
  if (!raw || typeof raw !== 'object') return {};
  const out: FieldErrors = {};
  for (const [k, v] of Object.entries(raw)) if (typeof v === 'string') out[k] = v;
  return out;
}

/** The card shows on a DMR hat or a sound-chip radio. */
export function dialPlanVisible(info: Pick<DialPlanInfo, 'dmr' | 'analog'> | null | undefined): boolean {
  return !!info && (!!info.dmr || !!info.analog);
}

/** The DMR-only fields (allowed IDs, unlink talkgroup, dial prefixes) show on a DMR hat only; a sound-chip radio shows the switch, the codes and the announcement. */
export function dialPlanDmrFields(info: Pick<DialPlanInfo, 'dmr'> | null | undefined): boolean {
  return !!info?.dmr;
}

/** The card's title. */
export function dialPlanTitle(info: Pick<DialPlanInfo, 'dmr'> | null | undefined): string {
  return dialPlanDmrFields(info) ? 'DMR dial plan' : 'Switch modes from the radio';
}

/** What an analog radio keys, for the card's help: mode code, dial prefix and number, the unlink code. Null off an analog radio. */
export function analogDialHelp(info: Pick<DialPlanInfo, 'analog' | 'unlinkTg' | 'modes'> | null | undefined): string | null {
  if (!info?.analog) return null;
  const pre = (m: string) => info.modes.find((r) => r.mode === m)?.prefix || DEFAULT_PREFIX;
  return `Key up, press *, the digits and #. A mode's code switches to that mode. ${DEFAULT_PREFIX} and a number tunes the active mode (the same numbers as a DMR radio's group call: *${pre('ysf')}12345# links YSF reflector 12345, *${pre('allstar')}001997# ASL node 1997), and on BrandMeister, TGIF and DMR+ ${DEFAULT_PREFIX} and a talkgroup tunes it (*${DEFAULT_PREFIX}91# is TG 91). *${info.unlinkTg}# unlinks. Anything else does nothing.`;
}

/** The hint under the "Switch modes from the radio" toggle. */
export function switchHint(info: Pick<DialPlanInfo, 'dmr' | 'stationId'> | null | undefined): string {
  if (!dialPlanDmrFields(info)) return 'Key up and press * then the code, a dial prefix and number, or the unlink code, then #. With this off none of them work.';
  return `A private call to a mode's code, from this station's DMR ID${info?.stationId ? '' : ' (not set yet)'} or an ID below, makes that mode the active one.`;
}
