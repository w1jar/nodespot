// The DMR dial plan card (components/settings/DialPlanCard.svelte): the form, the hint on a mode's row, and the
// checks made before Save. The node and the API check again (internal/native/mode/dialplan.go), and their messages
// are shown on the same rows as the ones made here.
import type { DialPlan, DialPlanInfo, DialPlanRow } from './types';

export const MAX_DMR_ID = 16777215;
export const ECHO_TG = 9990;
export const DEFAULT_UNLINK = 4000;
export const DEFAULT_TALK = 7;

/** The help under the talk-through talkgroup box. */
export const TALK_HELP = "A group call to this talkgroup talks on whatever is linked now, without relinking. 0 turns it off.";

/** What a dialed number is called, by mode. */
const NOUN: Record<string, string> = { ysf: 'reflector', nxdn: 'reflector', p25: 'talkgroup', allstar: 'node', echolink: 'node' };

/** The hint on a mode's row, e.g. "A group call to 12345 links reflector 12345 and talks on it." (M17: "...links M17-123 B", letters dial as phone-keypad digits, the last two digits are the module). digits is the most digits the mode dials (5 or 6); '' for a mode that is not dialed. */
export function dialHint(mode: string, digits: number): string {
  if (!digits) return '';
  const example = mode === 'm17' ? '12302'.slice(0, digits) : '123456789'.slice(0, digits);
  // The same number on an analog radio is keyed as DTMF after a *.
  const dtmf = ` An analog radio keys *${example}#.`;
  if (mode === 'm17') return `A group call to ${example} links M17-123 B and talks on it; letters dial as on a phone keypad (M17-XOR B is 96702).${dtmf}`;
  return `A group call to ${example} links ${NOUN[mode] ?? 'number'} ${example} and talks on it.${dtmf}`;
}

export interface DialPlanForm {
  modeSwitch: boolean;
  /** Say the new mode's name on the air after a switch. */
  announce: boolean;
  /** Comma or space separated DMR IDs. */
  switchIds: string;
  unlinkTg: string;
  /** The talk-through talkgroup: '' is the default (7), '0' is off. */
  talkTg: string;
  /** By mode name; '' is the default. */
  codes: Record<string, string>;
}

const blank = (n: number | undefined, dflt: number) => (n === undefined || n === dflt ? '' : String(n));

/** The form of a saved plan: a value that is the default shows as an empty box with the default as its placeholder. */
export function dialPlanForm(info: DialPlanInfo): DialPlanForm {
  const f: DialPlanForm = { modeSwitch: info.modeSwitch, announce: info.announce ?? info.plan.announce !== false, switchIds: (info.plan.switchIds ?? []).join(', '), unlinkTg: blank(info.plan.unlinkTg, DEFAULT_UNLINK), talkTg: blank(info.plan.talkTg, DEFAULT_TALK), codes: {} };
  for (const r of info.modes) {
    f.codes[r.mode] = blank(info.plan.codes?.[r.mode], r.defaultCode);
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
  if (f.talkTg.trim()) p.talkTg = num(f.talkTg);
  for (const r of rows) {
    if (f.codes[r.mode]?.trim()) (p.codes ??= {})[r.mode] = num(f.codes[r.mode]);
  }
  return p;
}

/** The field names are those of the API: "unlinkTg", "talkTg", "switchIds", "codes.<mode>". */
export type FieldErrors = Record<string, string>;

/** Checks made in the browser before Save: whole numbers in range, and codes that differ. The node's own checks (the dial ranges, the echo number) come back from the API on the same rows. */
export function dialPlanErrors(f: DialPlanForm, rows: readonly DialPlanRow[]): FieldErrors {
  const e: FieldErrors = {};
  const range = (n: number) => !Number.isInteger(n) || n < 1 || n > MAX_DMR_ID;
  for (const n of parseIds(f.switchIds)) if (range(n)) { e.switchIds = `IDs are whole numbers from 1 to ${MAX_DMR_ID}`; break; }
  if (f.unlinkTg.trim() && range(num(f.unlinkTg))) e.unlinkTg = `A whole number from 1 to ${MAX_DMR_ID}`;
  if (f.talkTg.trim()) {
    const n = num(f.talkTg);
    if (n !== 0 && range(n)) e.talkTg = `A whole number from 1 to ${MAX_DMR_ID}, or 0 for off`;
    else if (n !== 0 && n === (f.unlinkTg.trim() ? num(f.unlinkTg) : DEFAULT_UNLINK)) e.talkTg = 'Same as the unlink talkgroup';
    else if (n === ECHO_TG) e.talkTg = `${ECHO_TG} is the echo test`;
  }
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

/** The card shows on a DMR or YSF hat or a sound-chip radio. */
export function dialPlanVisible(info: Pick<DialPlanInfo, 'dmr' | 'analog' | 'ysf'> | null | undefined): boolean {
  return !!info && (!!info.dmr || !!info.analog || !!info.ysf);
}

/** The hint on a mode's row for a YSF radio, e.g. "Room 12345 links reflector 12345."; room numbers have 5 digits. */
export function roomHint(mode: string, digits: number): string {
  if (mode === 'echotest') return '';
  if (mode === 'm17') return 'Room 12302 links M17-123 B; letters as on a phone keypad (M17-XOR B is 96702).';
  if (!digits) return 'Room 00091 tunes talkgroup 91.';
  return mode === 'allstar' || mode === 'echolink' ? 'Room 01997 links node 1997.' : `Room 12345 links ${NOUN[mode] ?? 'number'} 12345.`;
}

/** The card's help on a YSF hat, null on any other radio. */
export function wiresxHelp(info: Pick<DialPlanInfo, 'ysf' | 'unlinkTg'> | null | undefined): string | null {
  if (!info?.ysf) return null;
  return `The radio's Wires-X menu links the node. Connect to a room number: a mode's code switches to that mode, ${info.unlinkTg} (or Disconnect) unlinks, and any other number links it in the active mode. The radio's room list has your favorites first, then the modes, then the mode's own list. A favorite with a number over 99999 gets a room number from 80000 up, shown in the radio's list.`;
}

/** The DMR-only fields (allowed IDs, unlink and talk-through talkgroups) show on a DMR hat only; a sound-chip radio shows the switch, the codes and the announcement. */
export function dialPlanDmrFields(info: Pick<DialPlanInfo, 'dmr'> | null | undefined): boolean {
  return !!info?.dmr;
}

/** The card's title. */
export function dialPlanTitle(info: Pick<DialPlanInfo, 'dmr' | 'ysf'> | null | undefined): string {
  if (info?.ysf) return 'Wires-X dial plan';
  return dialPlanDmrFields(info) ? 'DMR dial plan' : 'Switch modes from the radio';
}

/** What an analog radio keys, for the card's help: mode code, the number to dial, the unlink code. Null off an analog radio. */
export function analogDialHelp(info: Pick<DialPlanInfo, 'analog' | 'unlinkTg' | 'modes'> | null | undefined): string | null {
  if (!info?.analog) return null;
  return `Key up, press *, the digits and #. A mode's code switches to that mode. A number tunes the active mode directly (the same numbers as a DMR radio's group call: *12345# links YSF reflector 12345, *1997# ASL node 1997), and on BrandMeister, TGIF, Beacon and DMR+ a talkgroup tunes it (*91# is TG 91). *${info.unlinkTg}# unlinks (so a number equal to the unlink code cannot be dialed from the keypad). Anything else does nothing.`;
}

/** The hint under the "Switch modes from the radio" toggle. */
export function switchHint(info: Pick<DialPlanInfo, 'dmr' | 'ysf' | 'stationId'> | null | undefined): string {
  if (info?.ysf) return "Connecting to a mode's code, from a radio with this station's callsign or that of a DMR ID below, makes that mode the active one. With this off a code is a room number like any other.";
  if (!dialPlanDmrFields(info)) return 'Key up and press * then the code, a number to dial, or the unlink code, then #. With this off none of them work.';
  return `A private call to a mode's code, from this station's DMR ID${info?.stationId ? '' : ' (not set yet)'} or an ID below, makes that mode the active one.`;
}
