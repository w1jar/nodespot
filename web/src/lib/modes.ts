// The modes of the node: names, order and small helpers for the UI. Pure functions, tested in modes.test.ts.
import { isMMDVM } from './mmdvm.ts';
import type { Favorite, Heard, ModeField, ModeInfo, NodeJSON, ModeStatus, NowCall, SlotStatus, Station, Target, Vocoder } from './types';

/** The kinds of mode in the order the UI lists them. The DMR+ connections ("dmr", "dmr:k3x9a2", ...) all take the place of "dmr",
 * after TGIF, in the order the node lists them (see sortModes). */
export const MODE_ORDER = ['allstar', 'echolink', 'bm', 'tgif', 'dmr', 'ysf', 'p25', 'nxdn', 'm17', 'dstar', 'beacon', 'echotest'] as const;

/** True for a DMR+ connection: the first one is "dmr", the others "dmr:" and a short ID. */
export const isDMRPlus = (name: string | undefined): boolean => name === 'dmr' || /^dmr:[a-z0-9-]+$/.test(name ?? '');

/** The kind of a mode: "dmr" for every DMR+ connection, else the name itself. */
export const baseMode = (name: string | undefined): string => (isDMRPlus(name) ? 'dmr' : (name ?? ''));

const TITLES: Record<string, string> = {
  allstar: 'ASL', echolink: 'EchoLink', bm: 'BrandMeister', dmr: 'DMR+', tgif: 'TGIF', beacon: 'Beacon', ysf: 'YSF', p25: 'P25', nxdn: 'NXDN', m17: 'M17', dstar: 'D-Star', echotest: 'Parrot', rf: 'No mode',
};

/** The titles of the modes the node listed (GET /api/modes), by mode name: a DMR+ connection's own name ("dmr:k3x9a2" -> "FreeSTAR").
 * The store fills it whenever the list is loaded, so modeTitle can name a connection without every caller passing the list. */
let registry: Record<string, string> = {};
let track: () => void = () => {};

/** Replace the registry with the titles of the loaded mode list. */
export function setModeTitles(list: readonly ModeInfo[] | undefined): void {
  registry = {};
  for (const m of list ?? []) if (m.title) registry[m.name] = m.title;
}

/** Make modeTitle reactive: the store passes a function that reads the state holding the mode list, so a view that shows a title redraws when it changes. */
export function trackModeTitles(read: () => void): void { track = read; }

/** The display name of a mode; the server's title wins: the list given, else the registry of the last loaded list (`titles` replaces it in tests). */
export function modeTitle(name: string, list?: ModeInfo[], titles?: Record<string, string>): string {
  track();
  return list?.find((m) => m.name === name)?.title || (titles ?? registry)[name] || TITLES[baseMode(name)] || name.toUpperCase();
}

/** Sort modes into the fixed order; unknown names go last, alphabetically. The DMR+ connections keep the order they came in. */
export function sortModes<T extends { name: string }>(l: T[]): T[] {
  const rank = (n: string) => { const i = (MODE_ORDER as readonly string[]).indexOf(baseMode(n)); return i < 0 ? 99 : i; };
  return [...l].sort((a, b) => rank(a.name) - rank(b.name) || (isDMRPlus(a.name) && isDMRPlus(b.name) ? 0 : a.name.localeCompare(b.name)));
}

/** "Target" label of a mode: the server's targetLabel, else a generic one. */
export const targetLabel = (m: ModeInfo | undefined): string => m?.targetLabel || 'Target';
/** The short label in front of a linked target on the mode card: "TG" for a talkgroup, else the target label. */
export const targetTag = (m: ModeInfo | undefined): string => (/^talkgroup$/i.test(targetLabel(m)) ? 'TG' : targetLabel(m));

/** What a target looks like in a line: the name when known, else its ID. */
export function targetText(t: Target | undefined): string {
  if (!t) return '';
  if (t.incoming && t.app) return `Incoming from app: ${t.name || t.id}`;
  if (t.incoming) return `Incoming from node ${t.id}${t.name && t.name !== t.id ? ` (${t.name})` : ''}`;
  return t.name && t.name !== t.id ? `${t.id} ${t.name}` : t.id;
}

// ---- Timeslots: a DMR mode that runs on both slots of the hat (ModeInfo.slots) gives each target a slot, TS1 or TS2.

/** The slot a target without one gets, and the one an unset favorite slot means. */
export const DEFAULT_SLOT = 2;

/** True when the mode runs on both slots, so its targets have a timeslot. */
export const hasSlots = (m: Pick<ModeInfo, 'slots'> | undefined): boolean => (m?.slots?.length ?? 0) >= 2;

/** A slot as 1 or 2: anything but 1 is the default, slot 2. */
export const effectiveSlot = (slot: number | undefined): 1 | 2 => (slot === 1 ? 1 : DEFAULT_SLOT);

/** The slot the tune box starts on: the one last used on the mode (the server's `slot`), else TS2. */
export function defaultSlot(m: Pick<ModeInfo, 'slots' | 'slot'> | undefined): 1 | 2 {
  return hasSlots(m) ? effectiveSlot(m?.slot) : DEFAULT_SLOT;
}

/** " · TS1" or " · TS2" for a slot that is set (1 or 2), else "". */
export const slotSuffix = (slot: number | undefined): string => (slot === 1 || slot === 2 ? ` · TS${slot}` : '');

/** "TS1" or "TS2" for a slot that is set (1 or 2), else "". */
export const slotName = (slot: number | undefined): string => slotSuffix(slot).slice(3);

/** The slot to send with a connect: the chosen one on a mode with both slots, else none (a single-slot connection ignores it). */
export const slotFor = (m: Pick<ModeInfo, 'slots'> | undefined, slot: number | undefined): number | undefined => (hasSlots(m) ? effectiveSlot(slot) : undefined);

/** A sound-chip (analog) radio: one is present and it is not an MMDVM hat. */
export const isAnalogRadio = (r: { present?: boolean; kind?: string; preset?: string } | undefined | null): boolean => !!r && !!r.present && r.kind !== 'mmdvm' && !isMMDVM(r.preset);

/** A target as a line: its name or ID, and the slot when the mode runs on both. "91 World · TS1". */
export function targetLine(t: Target | undefined, m?: Pick<ModeInfo, 'slots'>): string {
  const base = targetText(t);
  return base && hasSlots(m) ? base + slotSuffix(t?.slot) : base;
}

/** The linked slots of a mode that holds a talkgroup per slot, ordered TS1 then TS2; empty for a single-target mode (no `slots`) or when no slot is linked. */
export const linkedSlots = (st: Pick<ModeStatus, 'slots'> | undefined): SlotStatus[] => (st?.slots ?? []).filter((s) => !!s.target).sort((a, b) => a.slot - b.slot);

/** The active mode keeps a talkgroup per slot: both slots in use (the mode runs on TS1 and TS2). Timeslots-single and simplex are not. */
export const perSlotActive = (info: Pick<ModeInfo, 'slots'> | undefined, st: Pick<ModeStatus, 'slots'> | undefined): boolean => hasSlots(info) || (st?.slots?.length ?? 0) >= 2;

/** The remembered talkgroup of one slot: from `lastSlots`, else `last` when it is that slot's (a tune with no slot counts as TS2); undefined when none. */
export function lastForSlot(info: Pick<ModeInfo, 'last' | 'lastSlots'> | undefined, slot: 1 | 2): Target | undefined {
  const own = info?.lastSlots?.find((t) => !!t.id && t.slot === slot);
  if (own) return own;
  const l = info?.last;
  return l && l.id && effectiveSlot(l.slot) === slot ? l : undefined;
}

/** One slot of a per-slot card: what is linked on it (with its talker), else the remembered talkgroup for Reconnect. */
export interface SlotView { slot: 1 | 2; linked?: SlotStatus; last?: Target }

/** Both slots, TS1 then TS2, whether linked or not, for the mode card of a per-slot mode. */
export function slotViews(info: Pick<ModeInfo, 'last' | 'lastSlots'> | undefined, st: Pick<ModeStatus, 'slots'> | undefined): SlotView[] {
  const linked = linkedSlots(st);
  return ([1, 2] as const).map((slot) => {
    const l = linked.find((r) => r.slot === slot);
    return l ? { slot, linked: l } : { slot, last: lastForSlot(info, slot) };
  });
}

/** A slot's talker came in over the radio (the hat): shown in the local station's color. */
export const slotLocal = (s: Pick<SlotStatus, 'talker'>): boolean => s.talker?.via === 'rf';


/** The body of POST /api/connect for a typed or picked target. */
export function targetBody(id: string, extra: Partial<Target> = {}) {
  const b: { target: string; name?: string; host?: string; port?: number; slot?: number; private?: boolean } = { target: id.trim() };
  if (extra.name) b.name = extra.name;
  if (extra.host) { b.host = extra.host; if (extra.port) b.port = extra.port; }
  if (extra.slot) b.slot = extra.slot;
  if (extra.private) b.private = true;
  return b;
}

/** Favorites of one mode, pinned first, in their saved order. */
export function favoritesOf(all: Favorite[], mode: string): Favorite[] {
  return all.filter((f) => f.mode === mode).sort((a, b) => Number(b.pinned) - Number(a.pinned) || a.position - b.position);
}

/** Recently heard targets of one mode (distinct, newest first), for the "recent" picker. */
export function recentTargets(heard: Heard[], calls: NowCall[], mode: string, limit = 8): string[] {
  const seen = new Set<string>(), out: string[] = [];
  const add = (t: string | undefined) => { const v = (t ?? '').trim(); if (v && !seen.has(v)) { seen.add(v); out.push(v); } };
  for (const c of calls) if (c.kind === mode) add(c.target);
  for (const h of heard) if (h.mode === mode) add(h.target);
  return out.slice(0, limit);
}

/** A draft value as text: drafts hold strings, but a number input may hand over a number, so never call string methods on a raw value. */
export const asText = (v: unknown): string => (v == null ? '' : String(v));

/** Whether the form shows a field: one with showIf only while that bool field is on in the draft; "key=value" while that field has that value. */
export function fieldShown(f: ModeField, draft: Record<string, string>): boolean {
  if (!f.showIf) return true;
  const i = f.showIf.indexOf('=');
  return i < 0 ? draft[f.showIf] === 'true' : draft[f.showIf.slice(0, i)] === f.showIf.slice(i + 1);
}

/** The Timeslot setting (key "slot") does not apply on a duplex hat over Homebrew: the hat's Timeslots setting picks the slots
 * (the server then reports slots, [1, 2] or the one slot). The field is hidden then; its saved value stays in the draft and the
 * payload. DMR+ is the exception: its master takes a talkgroup only on the right slot, so the field stays. Every other field applies. */
export function fieldApplies(f: ModeField, m: Pick<ModeInfo, 'slots'> & Partial<Pick<ModeInfo, 'name'>> | undefined, split = false): boolean {
  if (split && SPLIT_SLOT_KEYS.includes(f.key)) return false;
  return !(f.key === 'slot' && !isDMRPlus(m?.name) && (m?.slots?.length ?? 0) > 0);
}

/** The fields that pick a DMR network's timeslot. In Split the network always sees TS2, so the form hides them. */
const SPLIT_SLOT_KEYS = ['slot', 'timeslots'];
export const SPLIT_SLOT_NOTE = 'Split: always network TS2';
/** The note under the settings of a DMR network in Split (it has a slot field the form hides); '' otherwise. */
export const splitSlotNote = (fields: ModeField[], split: boolean): string => (split && fields.some((f) => SPLIT_SLOT_KEYS.includes(f.key)) ? SPLIT_SLOT_NOTE : '');

/** A form value draft of a mode: every field's current value; secrets start empty (blank keeps the saved one). */
export function draftOf(m: ModeInfo): Record<string, string> {
  const d: Record<string, string> = {};
  for (const f of m.fields ?? []) d[f.key] = f.secret ? '' : m.settings?.values?.[f.key] ?? f.default ?? '';
  return d;
}

/** The fields the form shows: those marked hatOnly (the BrandMeister connection) only when an MMDVM hat is fitted;
 * those marked managed (the BrandMeister API key, kept by its own card) never. */
export function visibleFields(fields: ModeField[], hat?: boolean): ModeField[] {
  return fields.filter((f) => !f.managed && (!f.hatOnly || hat));
}

/** The text of a select option: its label when the field gives one, else the stored value. */
export const optionText = (f: Pick<ModeField, 'optionLabels'>, o: string): string => f.optionLabels?.[o] ?? o;

/** The warning of a mode a DMR radio reaches through two vocoders (P25, M17 on a DMR hat) or that the hat does not transmit (D-Star), or "". */
export function radioWarning(info: Pick<ModeInfo, 'radioWarning'> | undefined): string {
  return info?.radioWarning ?? '';
}

/** The tile's line for a mode the hat does not transmit at all (D-Star), or "": the warning of a mode with no way to the radio. A transcoded mode's quality warning stays in its settings. */
export const notOnHatText = (info: Pick<ModeInfo, 'radio' | 'radioWarning'> | undefined): string => (info?.radio ? '' : radioWarning(info));

/** The values to save: a blank secret is left out so the server keeps it, and so is a managed field. */
export function savePayload(fields: ModeField[], draft: Record<string, string>): Record<string, string> {
  const v: Record<string, string> = {};
  for (const f of fields) {
    if (f.managed) continue; // kept by its own card (the API key, the DMR+ static talkgroups); the server keeps the saved value
    const x = asText(draft[f.key]).trim();
    if (f.secret && x === '') continue;
    v[f.key] = f.kind === 'password' ? asText(draft[f.key]) : x;
  }
  return v;
}

/** The station values the modes fall back to. */
export type StationValues = Pick<Station, 'callsign' | 'dmrId' | 'nxdnId'>;

/** The station value a field falls back to, as the form shows it ("" when the station has none). */
export function stationValue(f: ModeField, st?: StationValues, draft?: Record<string, string>): string {
  if (!f.stationDefault || !st) return '';
  const v = f.stationDefault === 'callsign' ? (st.callsign ?? '').trim().toUpperCase() : st[f.stationDefault] ? String(st[f.stationDefault]) : '';
  return v ? v + stationSuffix(f, draft) : '';
}

/** The suffix added to the station value: the one in parentheses at the end of the chosen option of the field's
 * stationSuffixFrom select ("Repeater (-R)" gives "-R"), else the field's stationSuffix. */
export function stationSuffix(f: ModeField, draft?: Record<string, string>): string {
  const m = f.stationSuffixFrom ? /\((-[A-Za-z0-9]+)\)\s*$/.exec(asText(draft?.[f.stationSuffixFrom])) : null;
  return m ? m[1] : f.stationSuffix ?? '';
}

/** The warning under an explicit EchoLink callsign without -L or -R ("" for an empty one, or any other field). */
export function callsignWarning(f: ModeField, value: string): string {
  if (f.key !== 'callsign' || f.stationSuffix !== '-L') return '';
  const v = asText(value).trim().toUpperCase();
  if (!v || /-[LR]$/.test(v)) return '';
  return 'Without -L or -R this is a single-user login; EchoLink expects a radio node to use -L or -R.';
}

/** The hint under a field that falls back to the station: "from station: N0CALL", or what to set when the station has none. */
export function stationHint(f: ModeField, st?: StationValues, draft?: Record<string, string>): string {
  const v = stationValue(f, st, draft);
  if (v) return `from station: ${v}`;
  const what = f.stationDefault === 'callsign' ? 'callsign' : f.stationDefault === 'nxdnId' ? 'NXDN ID' : 'DMR ID';
  return st ? `the station has no ${what} yet` : 'empty uses the station value';
}

/** The first required field that is empty (and not a saved secret), or null. A field with a stationDefault may be empty
 * when the station has that value; `st` is the station, and leaving it out assumes the node will check. */
export function missingField(m: ModeInfo, draft: Record<string, string>, st?: StationValues): ModeField | null {
  for (const f of m.fields ?? []) {
    if (!f.required) continue;
    if (f.stationDefault && (!st || stationValue(f, st))) continue;
    if (asText(draft[f.key]).trim() !== '') continue;
    if (f.secret && m.secretsSet?.[f.key]) continue;
    return f;
  }
  return null;
}

/** Why a mode is not ready, in plain words, from the server's `missing` keys ("" when ready). The word "login" is only for a password. */
export function notReadyText(m: ModeInfo): string {
  if (m.configured) return '';
  const title = m.title || modeTitle(m.name);
  const out: string[] = [];
  for (const key of m.missing ?? []) {
    const f = m.fields?.find((x) => x.key === key);
    if (f?.stationDefault) {
      const what = f.stationDefault === 'callsign' ? 'callsign' : f.stationDefault === 'nxdnId' ? 'NXDN ID' : 'DMR ID';
      out.push(`Set your ${what} in Settings → Station or on this mode's page.`);
    } else if (f) out.push(`${title} needs its ${f.label.toLowerCase()}.`);
    else out.push(`${title} needs ${key}.`);
  }
  if (!out.length) return m.error ? `${title} cannot start: ${m.error}` : `${title} needs setting up.`;
  return out.join(' ');
}

/** A short card line for a mode that is not ready. */
export function notReadyShort(m: ModeInfo): string {
  const n = m.missing?.length ?? 0;
  return n ? `Needs ${m.missing!.map((k) => m.fields?.find((f) => f.key === k)?.label.toLowerCase() ?? k).join(', ')}` : 'Not set up';
}

/** True when the draft differs from the saved values (a typed secret counts). */
export function dirty(m: ModeInfo, draft: Record<string, string>): boolean {
  const base = draftOf(m);
  return (m.fields ?? []).some((f) => !f.managed && asText(draft[f.key]) !== asText(base[f.key]));
}

/**
 * True when the mode needs a vocoder and the node has none (nv.none), or the software one is not installed and running. v is null until GET /api/vocoder answered.
 * Never when a chip is configured or the owner chose noVocoder (nv is app.node.vocoder).
 * With the MMDVM hat, matching voice frames pass as they are: only the modes the radio reaches through the vocoder (hatVocoder) need it.
 */
export function needsVocoder(m: ModeInfo | undefined, v: Vocoder | null, preset?: string, nv?: { kind?: string; noVocoder?: boolean; none?: boolean; second?: { kind?: string } }): boolean {
  if ((nv?.kind === 'none' ? nv.second?.kind : nv?.kind) || nv?.noVocoder) return false; // an AMBE chip is configured (its trouble is shown elsewhere), or the owner declined a vocoder
  if (isMMDVM(preset) && !m?.hatVocoder) return false;
  return !!m?.needsAmbe && (!!nv?.none || (!!v && !(v.installed && v.active)));
}

/** The running modes (one, or one per timeslot in Split) that have no voice because the AMBE vocoder is not running (needsVocoder). */
export function voicelessModes(node: Pick<NodeJSON, 'active' | 'slots' | 'vocoder'> & { radio: { preset?: string } } | null | undefined, modes: ModeInfo[], v: Vocoder | null): ModeInfo[] {
  if (!node) return [];
  const names = new Set([...(node.slots ?? []).map((s) => s.active), node.active]);
  return modes.filter((m) => names.has(m.name) && needsVocoder(m, v, node.radio.preset, node.vocoder));
}

/** The modes that are set up and need the vocoder this node does not run: what a restore onto a new card leaves to install. */
export const setUpVoiceless = (node: Pick<NodeJSON, 'vocoder'> & { radio: { preset?: string } }, modes: ModeInfo[], v: Vocoder | null): ModeInfo[] =>
  modes.filter((m) => m.configured && needsVocoder(m, v, node.radio.preset, node.vocoder));

/** What the Dashboard says about voicelessModes. On an MMDVM hat the vocoder only carries the voice between the radio and the mode. */
export function noVoiceText(l: ModeInfo[], v: Vocoder | null, preset?: string, none = false): string {
  const who = l.map((m) => modeTitle(m.name, l)).join(' and ');
  const why = none ? 'this node has no vocoder' : `the AMBE vocoder is not ${v?.installed ? 'running' : 'installed'}`;
  return `${isMMDVM(preset) ? `No voice between your radio and ${who}` : `No voice on ${who}`}: ${why}.${v && !v.supported && v.reason ? ` ${v.reason}` : ''}`;
}

/** The button that gives the node its vocoder (setUpVocoder), or "" when there is nothing it can do: another AMBE server or a stick is chosen. */
export function vocoderAction(v: Vocoder | null, nv?: { kind?: string; none?: boolean }): string {
  if (nv?.kind || v?.supported === false) return '';
  if (!v || !v.installed) return nv?.none ? 'Set up' : 'Install';
  return nv?.none ? 'Set up' : v.active ? '' : 'Start';
}

/** The mode the MMDVM hat runs: "dmr" (also when unset), "dstar", "ysf", "nxdn" or "p25". */
export type HatMode = 'dmr' | 'dstar' | 'ysf' | 'nxdn' | 'p25';
const hatOf = (hat?: string): HatMode => (hat === 'dstar' || hat === 'ysf' || hat === 'nxdn' || hat === 'p25' ? hat : 'dmr');

/** The text of the vocoder install banner. With an MMDVM hat the hat's own mode needs no vocoder, so the text says what still waits. */
export function vocoderInstallText(preset?: string, hat?: string): string {
  if (!isMMDVM(preset)) return 'Installing the AMBE vocoder. This can take a few minutes; BrandMeister, TGIF, Beacon, DMR+, YSF and NXDN have no voice until it finishes.';
  if (hatOf(hat) === 'dmr') return 'Installing the AMBE vocoder. This can take a few minutes. Your radio already works on BrandMeister, TGIF, Beacon and DMR+ through the hat; calls between the radio and ASL, EchoLink, P25 or M17 wait until it finishes.';
  if (hatOf(hat) === 'dstar') return "Installing the AMBE vocoder. This can take a few minutes. Calls in the hat's own mode don't need it.";
  const waits = hatOf(hat) === 'p25' ? 'BrandMeister, TGIF, Beacon, DMR+, YSF or NXDN' : 'ASL, EchoLink, P25 or M17';
  return `Installing the AMBE vocoder. This can take a few minutes. Your radio already works on its other modes; calls between the radio and ${waits} wait until it finishes.`;
}

/**
 * The modes whose frames match the hat's voice codec, so RF calls pass as they are with no vocoder. A DMR, YSF or NXDN hat
 * carries AMBE+2: the DMR networks, YSF and NXDN take it. A P25 hat carries IMBE: only P25 takes it. A D-Star hat carries
 * D-Star's own AMBE frames: only the D-Star mode (radio to reflector) takes them.
 */
export function mmdvmDirectModes(hat?: string): readonly string[] {
  if (hatOf(hat) === 'dstar') return ['dstar'];
  return hatOf(hat) === 'p25' ? ['p25'] : ['bm', 'dmr', 'tgif', 'beacon', 'ysf', 'nxdn'];
}

/**
 * The modes that need the software AMBE vocoder to reach the hat's RF calls, by hat mode (see ModeInfo.hatVocoder). DMR, YSF or
 * NXDN hat: ASL, EchoLink, P25 and M17. P25 hat: the DMR networks, YSF and NXDN. D-Star hat: none (the D-Star mode needs no vocoder, the other modes get no RF calls). On any other hat
 * the D-Star mode gets no RF calls.
 */
export function mmdvmVocoderModes(hat?: string): readonly string[] {
  if (hatOf(hat) === 'dstar') return [];
  return hatOf(hat) === 'p25' ? ['bm', 'dmr', 'tgif', 'beacon', 'ysf', 'nxdn'] : ['allstar', 'echolink', 'p25', 'm17'];
}

/** True when RF calls of the hat need the vocoder to reach this mode. */
export const mmdvmWouldNeedVocoder = (name: string | undefined, hat?: string): boolean => mmdvmVocoderModes(hat).includes(baseMode(name));

/**
 * The muted badge text of a mode that gets no RF calls with the MMDVM hat, or "" (not the hat, a mode that takes the hat's frames,
 * or one the node says the radio reaches: ModeInfo.radio is set).
 */
export function rfNotPassedText(m: ModeInfo | undefined, preset?: string, hat?: string): string {
  if (!m || !isMMDVM(preset) || m.radio || mmdvmDirectModes(hat).includes(baseMode(m.name))) return '';
  return 'RF calls not passed in this preview';
}

/** Whether to keep polling GET /api/vocoder: an install is running. */
export const vocoderBusy = (v: Vocoder | null): boolean => v?.job === 'running';

/** A short line for a mode's link state, for the mode cards. */
export function stateText(state: string | undefined, detail?: string, err?: string): string {
  if (err) return err;
  const s = ({ idle: 'Idle', starting: 'Starting', ready: 'Ready', connecting: 'Connecting', connected: 'Connected', error: 'Error' } as Record<string, string>)[state ?? ''] ?? '';
  return detail && state !== 'idle' ? `${s} · ${detail}` : s;
}

// ---- The mode row and the mode sheets: mode buttons, the tune box, favorites and the dashboard pins.

/** How long a mode switch may wait for the node to report it before the page says "Not confirmed". */
export const CONFIRM_MS = 5000;
/** The longest name a favorite gets from the page (the server allows 120). */
export const FAV_NAME_MAX = 40;

/** A mode switch waiting for the node status to show it. */
export interface Pending { mode: string; since: number }
export type Outcome = 'none' | 'waiting' | 'confirmed' | 'unconfirmed';

/** `confirmed` once the node reports the mode as active, `unconfirmed` after CONFIRM_MS without it, else `waiting`. */
export function pendingOutcome(p: Pending | null, active: string | undefined, now: number): Outcome {
  if (!p) return 'none';
  if ((active ?? '') === p.mode) return 'confirmed';
  return now - p.since >= CONFIRM_MS ? 'unconfirmed' : 'waiting';
}

/** True for a mode that has a target to type (the echo test has none). */
export const hasTarget = (m: ModeInfo | undefined): boolean => !!m && m.name !== 'echotest';

/** The kind of target picker a mode gets: a search of the AllStar node list, a list of reflectors, or a plain input. */
export type PickerKind = 'nodes' | 'hosts' | 'talkgroups' | 'plain' | 'none';
export function pickerKind(m: ModeInfo | undefined): PickerKind {
  if (!m || !hasTarget(m)) return 'none';
  if (m.name === 'allstar' || m.name === 'echolink') return 'nodes';
  if (m.name === 'bm' || m.name === 'tgif' || m.name === 'beacon') return 'talkgroups'; // Beacon: its rooms are talkgroups
  // M17's target is a reflector plus a module, so the Go spec leaves needsHost off; it still picks from the reflector list.
  return m.needsHost || m.name === 'm17' ? 'hosts' : 'plain';
}

/** The modules of a reflector (M17, D-Star): A to Z. */
export const M17_MODULES: readonly string[] = Array.from({ length: 26 }, (_, i) => String.fromCharCode(65 + i));
export const DSTAR_MODULES: readonly string[] = M17_MODULES;
/** True for a mode whose target is a reflector plus a module ("M17-XXX C", "XRF757 A"). */
export const hasModule = (mode: string | undefined): boolean => mode === 'm17' || mode === 'dstar';

const M17_REFLECTOR = /^M17-[A-Z0-9]{3}$/;
const M17_TARGET = /^M17-[A-Z0-9]{3} [A-Z]$/;
/** The M17 target ("M17-XXX C") from the picked or typed reflector and the module. A text that already ends in a module is taken as it is; '' when it is not an M17 designator. */
export function m17Tune(text: string, module: string): string {
  const t = text.trim().replace(/\s+/g, ' ').toUpperCase();
  if (M17_TARGET.test(t)) return t;
  return M17_REFLECTOR.test(t) ? `${t} ${module.toUpperCase()}` : '';
}
/** An M17 target split into reflector and module; null when it is not one. */
export function m17Split(value: string): { reflector: string; module: string } | null {
  const v = asText(value).trim().toUpperCase();
  return M17_TARGET.test(v) ? { reflector: v.slice(0, 7), module: v.slice(8) } : null;
}
/** What picking a reflector list item sets: "M17-XXX B" gives reflector and module; a bare "M17-XXX" keeps the current module; null for anything else. */
export function m17Pick(value: string, module: string): { reflector: string; module: string } | null {
  const s = m17Split(value);
  if (s) return s;
  const v = asText(value).trim().toUpperCase();
  return /^M17-[A-Z0-9]{3}$/.test(v) ? { reflector: v, module } : null;
}

// D-Star: a reflector (REF, XRF, XLX or DCS, three letters or digits) and a module, "REF001 C" or "XRF757 A".
const DSTAR_REFLECTOR = /^(?:REF|XRF|XLX|DCS)[A-Z0-9]{3}$/;
const DSTAR_TARGET = /^((?:REF|XRF|XLX|DCS)[A-Z0-9]{3}) ?([A-Z])$/;
const dstarNorm = (s: string): string => asText(s).trim().replace(/\s+/g, ' ').toUpperCase();
/** The D-Star target ("XRF757 A") from the picked or typed reflector and the module. A text that already ends in a module ("REF001 C" or "REF001C") is taken as it is; '' for anything else. */
export function dstarTune(text: string, module: string): string {
  const t = dstarNorm(text);
  const s = DSTAR_TARGET.exec(t);
  if (s) return `${s[1]} ${s[2]}`;
  return DSTAR_REFLECTOR.test(t) ? `${t} ${module.toUpperCase()}` : '';
}
/** A D-Star target split into reflector and module; null when it is not one. */
export function dstarSplit(value: string): { reflector: string; module: string } | null {
  const s = DSTAR_TARGET.exec(dstarNorm(value));
  return s ? { reflector: s[1]!, module: s[2]! } : null;
}
/** What picking a reflector list item sets: "REF001 B" gives reflector and module; a bare "REF001" keeps the current module; null for anything else. */
export function dstarPick(value: string, module: string): { reflector: string; module: string } | null {
  const s = dstarSplit(value);
  if (s) return s;
  const v = dstarNorm(value);
  return DSTAR_REFLECTOR.test(v) ? { reflector: v, module } : null;
}

/** What picking a reflector list item sets for a mode with modules (M17, D-Star); null for any other mode or an item that is no reflector. */
export function reflectorPick(mode: string, value: string, module: string): { reflector: string; module: string } | null {
  return mode === 'm17' ? m17Pick(value, module) : mode === 'dstar' ? dstarPick(value, module) : null;
}

/** The YSF target from the picked or typed reflector and the DG-ID, its room on a reflector that has several: "12345#22". A text that already ends in a DG-ID is taken as it is; no DG-ID (or one that is not 1 to 99) adds none. */
export function ysfTune(text: string, dgid: string | number | null | undefined): string {
  const t = text.trim(), n = Number(dgid ?? '');
  return t && !/#\d{1,2}$/.test(t) && Number.isInteger(n) && n >= 1 && n <= 99 ? `${t}#${n}` : t;
}

/** A YSF target as its reflector and its DG-ID (null: none), the reverse of ysfTune. */
export function ysfSplit(target: string): { text: string; dgid: number | null } {
  const m = /^(.+)#(\d{1,2})$/.exec(target.trim()), n = Number(m?.[2] ?? 0);
  return m && n >= 1 ? { text: m[1], dgid: n } : { text: target.trim(), dgid: null };
}

/** The target to connect to from what is typed: M17 and D-Star add the module, YSF the DG-ID, the others use the text as it is. */
export function targetValue(mode: string, text: string, module = 'A', dgid?: string | number | null): string {
  return mode === 'm17' ? m17Tune(text, module) : mode === 'dstar' ? dstarTune(text, module) : mode === 'ysf' ? ysfTune(text, dgid) : text.trim();
}

/** The placeholder of the target input. */
export function targetPlaceholder(m: ModeInfo | undefined): string {
  if (!m) return '';
  if (m.name === 'm17') return 'Reflector (M17-XXX)';
  if (m.name === 'dstar') return 'Reflector (REF001)';
  if (m.name === 'allstar') return 'Node number, callsign or name';
  return m.targetHelp?.replace(/\.$/, '') ?? '';
}

/**
 * A short status for a mode button: a dot tone and one word. A mode that is not set up is neutral ("unset": a grey dot and
 * "Set up"); yellow and red are kept for real problems. The active one shows its link state.
 */
export interface Chip { tone: 'ok' | 'warn' | 'err' | 'off' | 'unset'; text: string }
export function modeChip(m: ModeInfo, active: string, state: string | undefined): Chip {
  if (!m.configured) return { tone: 'unset', text: 'Set up' };
  if (m.name === active) {
    if (state === 'connected') return { tone: 'ok', text: m.name === 'echotest' ? 'Running' : 'Connected' };
    if (state === 'error') return { tone: 'err', text: 'Error' };
    if (state === 'connecting' || state === 'starting') return { tone: 'warn', text: 'Connecting' };
    return { tone: 'ok', text: 'Active' };
  }
  if (m.error) return { tone: 'err', text: 'Error' };
  return { tone: 'off', text: 'Ready' };
}

/** Favorites of one mode in the order the server keeps them (the order the Re-order button changes). */
export const favoritesInOrder = (all: Favorite[], mode: string): Favorite[] => all.filter((f) => f.mode === mode);

/**
 * The favorite of a mode with this target, if any. On a mode with both slots pass `slot`: the same target on TS1 and TS2 are two
 * favorites (an unset slot is TS2). Without `slot` the slot is not compared.
 */
export const findFavorite = (all: Favorite[], mode: string, target: string, slot?: number): Favorite | undefined =>
  all.find((f) => f.mode === mode && f.target === target.trim() && (slot === undefined || effectiveSlot(f.slot) === effectiveSlot(slot)));

/** True when two favorites are the same one: the same mode and target and, when slots are in use, the same effective slot. */
export const sameFavorite = (a: Pick<Favorite, 'mode' | 'target' | 'slot'>, b: Pick<Favorite, 'mode' | 'target' | 'slot'>): boolean =>
  a.mode === b.mode && a.target === b.target && effectiveSlot(a.slot) === effectiveSlot(b.slot);

/** The favorites without repeats: the first of each mode, target and slot stays. */
export function dedupeFavorites<T extends Pick<Favorite, 'mode' | 'target' | 'slot'>>(all: T[]): T[] {
  return all.filter((f, i) => all.findIndex((g) => sameFavorite(f, g)) === i);
}

/** The second line of a favorite's chip: its target and, when it has a slot, "· TS1" or "· TS2". */
export const favoriteTargetText = (f: Pick<Favorite, 'target' | 'slot'>): string => f.target + slotSuffix(f.slot);

/** The small line under a favorite's name on its chip: the target (when the name differs) and the slot (when set); "" for neither. */
export function favoriteSub(f: Pick<Favorite, 'target' | 'label' | 'slot'>): string {
  return f.label && f.label !== f.target ? favoriteTargetText(f) : slotName(f.slot);
}

/** Why the current target cannot be saved as a favorite ("" when it can). */
export function favoriteBlock(all: Favorite[], mode: string, target: string, slot?: number): string {
  const t = target.trim();
  if (!t) return 'Enter or connect a target first';
  if (findFavorite(all, mode, t, slot)) return 'Already a favorite';
  return '';
}

/** A name a new favorite gets: the target's own name when known, else the name the talkgroup list gives it (BrandMeister, TGIF), else its ID, cut to FAV_NAME_MAX. */
export function defaultFavName(target: string, name?: string, listName?: string): string {
  const n = (name && name !== target ? name : listName && listName !== target ? listName : target).trim();
  return [...n].slice(0, FAV_NAME_MAX).join('');
}

/** The name of a favorite when it is valid (1 to FAV_NAME_MAX printable characters), else null. */
export function validFavName(name: string): string | null {
  const t = name.trim();
  const n = [...t].length;
  return n >= 1 && n <= FAV_NAME_MAX && ![...t].some((c) => c < ' ' || c === '\x7f') ? t : null;
}

/** The pinned favorites for the dashboard in the order of the Pinned row (their own order across modes; the server's order breaks ties). */
export const pinnedFavorites = (all: Favorite[]): Favorite[] => all.filter((f) => f.pinned).sort((a, b) => (a.pinPosition ?? 0) - (b.pinPosition ?? 0));

/** True when a favorite is what the node is connected to now (its mode is active and its target is the current one). */
export function favoriteActive(f: Pick<Favorite, 'mode' | 'target' | 'slot'>, active: string | undefined, target: Target | undefined): boolean {
  if (!target || f.mode !== active) return false;
  if (target.slot && effectiveSlot(f.slot) !== effectiveSlot(target.slot)) return false; // a slot only counts when the connection has one
  const a = target.id.trim().toUpperCase(), b = f.target.trim().toUpperCase();
  return a === b || (hasModule(f.mode) && b.startsWith(a + ' '));
}

/** The targets a mode is connected to now: the linked slots of a mode with a talkgroup per slot, else its one target (none when unset). */
export function linkedTargets(status: Pick<ModeStatus, 'slots' | 'target'> | undefined): Target[] {
  const linked = linkedSlots(status).map((s) => s.target).filter((t): t is Target => !!t);
  if (linked.length) return linked;
  return status?.target ? [status.target] : [];
}

/** True when a favorite is active on any of the given targets (see favoriteActive). */
export function favoriteActiveAny(f: Pick<Favorite, 'mode' | 'target' | 'slot'>, active: string | undefined, targets: Target[]): boolean {
  return targets.some((t) => favoriteActive(f, active, t));
}


/** The echo test's codec choices on an analog radio: the stored value and the label the picker shows. */
export const ECHO_CODECS: { value: string; label: string }[] = [
  { value: 'plain', label: 'Plain (no codec)' },
  { value: 'ambe', label: 'AMBE (DMR, YSF, NXDN)' },
  { value: 'imbe', label: 'IMBE (P25)' },
  { value: 'codec2', label: 'Codec 2 (M17)' },
  { value: 'gsm', label: 'GSM (EchoLink)' },
  { value: 'ulaw', label: 'µ-law (ASL)' },
];

/**
 * What the Parrot tile says instead of the codec picker on an MMDVM hat, for example "YSF (passthrough)": the radio hears its own
 * frames as they came, in whatever mode the hat runs. Empty for an analog radio, which has the picker.
 */
export const parrotPassthrough = (preset?: string, hat?: string): string =>
  isMMDVM(preset) ? `${{ dmr: 'DMR', dstar: 'D-Star', ysf: 'YSF', nxdn: 'NXDN', p25: 'P25' }[hatOf(hat)]} (passthrough)` : '';

/** The echo test's codec in use on an analog radio: the saved one, or "plain" when none (or an unknown one) is stored. */
export function echoCodec(m: ModeInfo | undefined): string {
  const c = (m?.settings?.values?.codec ?? '').trim().toLowerCase();
  return ECHO_CODECS.some((o) => o.value === c) ? c : 'plain';
}

/** The values to save for a new echo test codec. The server replaces a mode's values, so the stored ones (the playback delay) go along. */
export function echoCodecValues(m: ModeInfo | undefined, codec: string): Record<string, string> {
  return { ...(m?.settings?.values ?? {}), codec };
}

// ---- Added modes (Settings.addedModes): the modes in the Dashboard's mode row. Removing one never touches its settings, favorites or schedules
// (unless the user also clears the settings).

/**
 * The modes in the user's order (Settings.modeOrder, set by dragging in the Dashboard's mode row, Edit): the listed modes first, in the listed order,
 * then the rest in their built-in order (sortModes). Names in `order` that are no mode are ignored; no order gives the built-in one.
 */
export function orderModes<T extends { name: string }>(list: T[], order?: readonly string[]): T[] {
  const base = sortModes(list);
  if (!order?.length) return base;
  const rank = new Map<string, number>();
  order.forEach((n) => { if (!rank.has(n)) rank.set(n, rank.size); });
  const at = (n: string) => rank.get(n) ?? Infinity;
  return base.map((m, i) => ({ m, i })).sort((a, b) => (at(a.m.name) === at(b.m.name) ? a.i - b.i : at(a.m.name) < at(b.m.name) ? -1 : 1)).map((x) => x.m);
}

/**
 * The names of the added modes (Settings.addedModes: the modes in the Dashboard's mode row), in the user's order. `added` null/undefined is a node
 * from before 1.5.0 that never saved the list: every mode that is not hidden counts as added, so nobody's row empties on an upgrade. A new node saves [].
 */
export function addedModeNames<T extends { name: string }>(list: T[], hidden: readonly string[] | undefined, added: readonly string[] | null | undefined, order?: readonly string[]): string[] {
  if (added) return orderModes(list, order).filter((m) => added.includes(m.name)).map((m) => m.name);
  const h = new Set(hidden ?? []);
  return orderModes(list, order).filter((m) => !h.has(m.name)).map((m) => m.name);
}

/** The modes the mode row shows: the added ones in order; a running mode that was not added shows anyway, so it can be seen and stopped. */
export function rowModes<T extends { name: string }>(list: T[], added: readonly string[], running: string | readonly string[], order?: readonly string[]): T[] {
  const on = new Set([running].flat());
  return orderModes(list, order).filter((m) => added.includes(m.name) || on.has(m.name));
}

/** The modes the "Add mode" picker offers: those not in the row (not added and not running), in order. */
export function notAddedModes<T extends { name: string }>(list: T[], added: readonly string[], running: string | readonly string[] = [], order?: readonly string[]): T[] {
  const on = new Set([running].flat());
  return orderModes(list, order).filter((m) => !added.includes(m.name) && !on.has(m.name));
}

/** The added list after adding (on true) or removing one mode: no duplicates, new ones last. */
export function withAdded(added: readonly string[], name: string, on: boolean): string[] {
  const rest = added.filter((n) => n !== name);
  return on ? [...rest, name] : rest;
}

/**
 * The modes a favorite or schedule picker offers: the ready ones that are added, plus the modes in `keep` (the one an
 * existing favorite or schedule already uses), so editing it never loses its mode.
 */
export function pickerModes<T extends { name: string; configured: boolean }>(list: T[], added: readonly string[], keep: readonly string[] = [], order?: readonly string[]): T[] {
  return orderModes(list.filter((m) => keep.includes(m.name) || (m.configured && added.includes(m.name))), order);
}

// ---- The EchoLink directory search (GET /api/echolink/search).

/** The note the EchoLink picker shows while the directory is not loaded. */
export const ECHO_NOT_LOADED = 'EchoLink directory not loaded: log in to EchoLink first (make it the active mode).';

const ECHO_KINDS: Record<string, string> = { conference: 'Conference', link: 'Link', repeater: 'Repeater', user: 'User' };
/** A station kind for people: Conference, Link, Repeater or User. */
export const echoKindLabel = (k: string | undefined): string => ECHO_KINDS[k ?? ''] ?? 'User';

/** A station status for people: Online, Busy, the directory's own word, or '' when it gave none. */
export function echoStatusLabel(s: string | undefined): string {
  if (!s) return '';
  if (s === 'online') return 'Online';
  if (s === 'busy') return 'Busy';
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** The second line of an EchoLink result: location, kind and status. */
export function echoDetail(e: { location?: string; status?: string; kind?: string }): string {
  return [e.location, echoKindLabel(e.kind), echoStatusLabel(e.status)].filter(Boolean).join(' · ');
}

/** What the vocoder install is doing, from the latest apt output in jobLog: scans from the last line back for a line that says. */
export function vocoderStep(log: string | undefined): string {
  const lines = (log ?? '').split('\n').map((l) => l.trim()).filter(Boolean);
  for (let i = lines.length - 1; i >= 0; i--) {
    const l = lines[i];
    if (/Waiting for cache lock|Could not get lock|dpkg frontend lock/i.test(l)) return 'waiting for other system updates to finish';
    if (/^(Get:|Hit:|Ign:)|Fetched|Reading package lists/.test(l)) return 'downloading';
    if (/Unpacking|Setting up|Selecting previously unselected/.test(l)) return 'installing';
  }
  return 'starting';
}

/** The last non-empty line of the job output, "" when none: the reason a failed install shows. */
export function vocoderLastLine(log: string | undefined): string {
  const lines = (log ?? '').split('\n').map((l) => l.trim()).filter(Boolean);
  return lines.length ? lines[lines.length - 1] : '';
}

/** Elapsed time as "45 s" or "2 min 10 s"; never negative. */
export function elapsedText(startMs: number, nowMs: number): string {
  const s = Math.max(0, Math.floor((nowMs - startMs) / 1000));
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`;
}

/** When the install started: jobStarted when it parses, else the time the page first saw it running. */
export function vocoderStartMs(v: Vocoder | null, firstSeen: number): number {
  const t = v?.jobStarted ? Date.parse(v.jobStarted) : NaN;
  return Number.isFinite(t) ? t : firstSeen;
}

/**
 * Whether the modes list (GET /api/modes, with each mode's `last`) must be re-read after a node status:
 * when the list is empty, the active mode changed, or the active mode's link target or state changed (also on a slot in Split).
 * One refresh per change, not per status.
 */
export function needsModesRefresh(prev: NodeJSON | null | undefined, next: NodeJSON, haveModes: boolean): boolean {
  if (!haveModes || !prev) return true;
  if ((prev.active ?? '') !== (next.active ?? '')) return true;
  // The hat was set to another mode: how its radio reaches each mode, and the warnings that name it, change with it.
  if ((prev.radio?.hatMode ?? '') !== (next.radio?.hatMode ?? '') || (prev.radio?.preset ?? '') !== (next.radio?.preset ?? '')) return true;
  const key = (t?: Target) => (t ? [t.id, t.host ?? '', t.port ?? '', t.slot ?? '', t.private ? 1 : 0].join('|') : '');
  // Any change of the state counts: in Split a mode's chip reads its status from the modes list, so "Connecting…" to "Active" (no target, never "connected") must be re-read too.
  const differs = (a?: ModeStatus, b?: ModeStatus) => (a?.state ?? '') !== (b?.state ?? '') || key(a?.target) !== key(b?.target);
  if (differs(prev.mode, next.mode)) return true;
  // Split: the legacy fields mirror TS2, so TS1 (and a mode that moved between slots) is read from the slots.
  if (!!prev.split !== !!next.split) return true;
  for (const n of [1, 2]) {
    const a = prev.slots?.find((x) => x.slot === n), b = next.slots?.find((x) => x.slot === n);
    if ((a?.active ?? '') !== (b?.active ?? '') || differs(a?.mode, b?.mode)) return true;
  }
  return false;
}

/** ASL's "Opus audio (48 kHz)" setting: on unless saved as false (the node leaves it out of the saved values while on). */
export const hdLinks = (m: ModeInfo | undefined): boolean => m?.settings?.values?.opus !== 'false';
/** The values that save it: a save replaces them all. */
export function hdLinksValues(m: ModeInfo | undefined, on: boolean): Record<string, string> {
  return { ...(m?.settings?.values ?? {}), opus: on ? 'true' : 'false' };
}
