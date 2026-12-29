// Text helpers for the Now Calling strip and its details sheet. Pure functions, tested in nowcalling.test.ts.
import type { Heard, NowCall, NowCalling, Talker } from './types';
import { isDMRPlus, modeTitle } from './modes.ts';

const US: Record<string, string> = {
  AL: 'Alabama', AK: 'Alaska', AZ: 'Arizona', AR: 'Arkansas', CA: 'California', CO: 'Colorado', CT: 'Connecticut', DE: 'Delaware',
  DC: 'District of Columbia', FL: 'Florida', GA: 'Georgia', HI: 'Hawaii', ID: 'Idaho', IL: 'Illinois', IN: 'Indiana', IA: 'Iowa', KS: 'Kansas',
  KY: 'Kentucky', LA: 'Louisiana', ME: 'Maine', MD: 'Maryland', MA: 'Massachusetts', MI: 'Michigan', MN: 'Minnesota', MS: 'Mississippi',
  MO: 'Missouri', MT: 'Montana', NE: 'Nebraska', NV: 'Nevada', NH: 'New Hampshire', NJ: 'New Jersey', NM: 'New Mexico', NY: 'New York',
  NC: 'North Carolina', ND: 'North Dakota', OH: 'Ohio', OK: 'Oklahoma', OR: 'Oregon', PA: 'Pennsylvania', RI: 'Rhode Island', SC: 'South Carolina',
  SD: 'South Dakota', TN: 'Tennessee', TX: 'Texas', UT: 'Utah', VT: 'Vermont', VA: 'Virginia', WA: 'Washington', WV: 'West Virginia',
  WI: 'Wisconsin', WY: 'Wyoming', PR: 'Puerto Rico', VI: 'U.S. Virgin Islands', GU: 'Guam', AS: 'American Samoa', MP: 'Northern Mariana Islands',
};
const US_NAMES = new Set(['united states', 'united states of america', 'usa', 'us']);

/** "TX" -> "Texas" (a two-letter US code, any case, the states, DC and the territories); anything else, a full name included, is returned trimmed, as it came. */
export function stateName(state: string | undefined): string {
  const s = (state ?? '').trim();
  return US[s.toUpperCase()] ?? s;
}

/** "City, Region, Country" with the empty parts left out: the region is the full state name for a US caller (a two-letter code is spelled out), the state as given elsewhere; the country keeps its spelling and is shown for US callers too. The node's `location` when none of the three is known. */
export function placeText(c: Pick<NowCall, 'city' | 'state' | 'country' | 'location'>): string {
  const city = (c.city ?? '').trim(), country = (c.country ?? '').trim();
  const region = country === '' || US_NAMES.has(country.toLowerCase()) ? stateName(c.state) : (c.state ?? '').trim();
  const out = [city, region, country].filter(Boolean).join(', ');
  return out || (c.location ?? '').trim();
}

/** The full place for the details sheet: city, state, country. */
export function placeFull(c: Pick<NowCall, 'city' | 'state' | 'country'>): string {
  return [c.city, c.state, c.country].map((x) => (x ?? '').trim()).filter(Boolean).join(', ');
}

/** A caller's place in a Dashboard tile: without the country after a US state or a Canadian province, as on the map's card (the flag shows it). */
export function tilePlace(place: string | undefined, c: { cc?: string; country?: string }): string {
  const p = (place ?? '').trim(), cc = (c.cc ?? '').toLowerCase(), end = `, ${(c.country ?? '').trim()}`;
  return (cc === 'us' || cc === 'ca') && end.length > 2 && p.endsWith(end) && p.slice(0, -end.length).includes(',') ? p.slice(0, -end.length) : p;
}

/** The talker's name for the strip: the first name, else the full name's first word. */
export function firstName(c: Pick<NowCall, 'first' | 'name'>): string {
  return (c.first ?? '').trim() || (c.name ?? '').trim().split(/\s+/)[0] || '';
}

/** Who is talking: callsign, or the DMR ID when no callsign is known. */
export function who(c: Pick<NowCall, 'call' | 'dmrId' | 'node'>): string {
  return (c.call ?? '').trim() || (c.dmrId ? `ID ${c.dmrId}` : c.node ? `Node ${c.node}` : 'Unknown');
}

/** "N0CALL · Alex · Springfield, Illinois" with the empty parts left out. AllStar: "N0CALL · description · location" (the node list, no person). */
export function mainLine(c: NowCall): string {
  if (c.kind === 'allstar') return [who(c), (c.desc ?? '').trim(), (c.location ?? '').trim()].filter(Boolean).join(' · ');
  return [who(c), firstName(c), placeText(c)].filter(Boolean).join(' · ');
}

/** The target of a call as the UI shows it: "91" (no "TG"), "Room", "2001". */
function targetPart(c: Pick<NowCall, 'kind' | 'target' | 'slot'>, slots = false): string {
  const t = (c.target ?? '').trim();
  if (!t) return '';
  if (c.kind === 'bm' || isDMRPlus(c.kind) || c.kind === 'tgif' || c.kind === 'beacon' || c.kind === 'rf') return `${t}${slots && (c.slot === 1 || c.slot === 2) ? ` · TS${c.slot}` : ''}`;
  return t;
}

/** The "via RF" tag of a call that came in over the hat's radio, "local radio" for a station on an analog radio, "Web" for push-to-talk in a browser; '' for a network call. */
export const viaTag = (via: string | undefined): string => (via === 'rf' ? 'via RF' : via === 'local' ? 'local radio' : via === 'web' ? 'Web' : '');

/** The note for an RF call heard while no mode is selected and still going; '' for any other call. */
export function noModeNote(c: Pick<NowCall, 'noMode' | 'active'> | null | undefined): string {
  return c?.noMode && c.active ? 'No mode selected: this call is not passed on' : '';
}

/** "AllStar", "BrandMeister · 91", "YSF · Room". `slots` (the mode runs on both slots) adds the slot: "BrandMeister · 91 · TS1". The target name is left to sourceDetail. A call heard on the hat adds "via RF". */
export function sourceLabel(c: NowCall, slots = false): string {
  return [modeTitle(c.kind), targetPart(c, slots), viaTag(c.via)].filter(Boolean).join(' · ');
}

/** The full source for the details sheet: "AllStar · 2001 Example hub", "BrandMeister · 91 Example". */
export function sourceDetail(c: NowCall, slots = false): string {
  return [modeTitle(c.kind), [targetPart(c, slots), (c.targetName ?? '').trim()].filter(Boolean).join(' '), viaTag(c.via)].filter(Boolean).join(' · ');
}

/** The short form for the idle line: "AllStar", "BrandMeister 91". */
export function sourceShort(c: NowCall, slots = false): string {
  return [[modeTitle(c.kind), targetPart(c, slots)].filter(Boolean).join(' '), viaTag(c.via)].filter(Boolean).join(' ');
}

export function qrzUrl(call: string | undefined): string {
  const c = (call ?? '').trim();
  return /^[A-Za-z0-9/]{3,12}$/.test(c) ? `https://www.qrz.com/db/${encodeURIComponent(c.toUpperCase())}` : '';
}
/** A callsign worth a lookup: letters and a digit, so "Echo test", a bare DMR ID and "Private call" are not. */
export function lookupCall(call: string | undefined): string {
  const c = (call ?? '').trim();
  return /[A-Za-z]/.test(c) && /\d/.test(c) ? qrzUrl(c) : '';
}
/** radioid.net's page of a DMR ID; '' on AllStar and EchoLink, and on NXDN, whose ID is an NXDN ID (radioid.net has no page for one). */
export function radioidUrl(c: Pick<NowCall, 'kind' | 'dmrId'>): string {
  const id = (c.dmrId ?? '').trim();
  return c.kind !== 'allstar' && c.kind !== 'echolink' && c.kind !== 'nxdn' && /^\d{1,9}$/.test(id) ? `https://radioid.net/database/view?id=${id}` : '';
}

/** "just now", "12 s ago", "5 min ago", "2 h ago", "3 d ago". */
export function agoText(sec: number): string {
  sec = Math.max(0, Math.floor(sec));
  if (sec < 5) return 'just now';
  if (sec < 60) return `${sec} s ago`;
  if (sec < 3600) return `${Math.floor(sec / 60)} min ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} h ago`;
  return `${Math.floor(sec / 86400)} d ago`;
}

/** The short form of agoText for tight spots: "just now", "57s ago", "5m ago", "2h ago", "3d ago". */
export function agoShort(sec: number): string {
  sec = Math.max(0, Math.floor(sec));
  if (sec < 5) return 'just now';
  if (sec < 60) return `${sec}s ago`;
  if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ago`;
  return `${Math.floor(sec / 86400)}d ago`;
}

/** Seconds -> "m:ss" (minutes keep growing past 59; "h:mm:ss" from one hour). */
export function mmss(sec: number): string {
  sec = Math.max(0, Math.floor(sec));
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
  const p = (n: number) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`;
}

/** Seconds a call lasted: its end (or `now` while talking) minus its start; null when unknown. */
export function durationSec(c: NowCall, now: number): number | null {
  const s = Date.parse(c.start);
  if (!Number.isFinite(s)) return null;
  if (c.active) return Math.max(0, (now - s) / 1000);
  const e = c.end ? Date.parse(c.end) : NaN;
  return Number.isFinite(e) ? Math.max(0, (e - s) / 1000) : null;
}

/** "12 s", "1 min 5 s" for a finished call. */
export function durText(sec: number | null): string {
  if (sec == null) return '';
  sec = Math.round(sec);
  if (sec < 60) return `${sec} s`;
  const m = Math.floor(sec / 60), s = sec % 60;
  return s ? `${m} min ${s} s` : `${m} min`;
}

/** Seconds since a finished call ended (its start when the end is unknown). */
export function sinceSec(c: NowCall, now: number): number {
  const t = Date.parse(c.end || c.start);
  return Number.isFinite(t) ? Math.max(0, (now - t) / 1000) : 0;
}

/** Now Calling reduced to the calls of the active mode(s) `modes` (the node's active mode; in Split the mode on each slot). Calls heard on modes in the background are left out;
 * with no active mode only a call with no mode ("rf", the radio heard with nothing selected) stays. */
export function forModes(n: NowCalling | null, modes: readonly string[]): NowCalling | null {
  if (!n) return n;
  const keep = (c: NowCall) => (modes.length ? modes.includes(c.kind) : c.kind === 'rf');
  const calls = n.calls?.filter(keep);
  const current = n.current && keep(n.current) ? n.current : (calls?.find((c) => c.active !== false) ?? null);
  return { current, recent: n.recent.filter(keep), ...(calls && calls.length ? { calls } : {}) };
}

/** `calls` is set only while two calls run at once (one per DMR slot), ordered by slot. */
export type StripState = { mode: 'none' } | { mode: 'talking'; call: NowCall; calls?: NowCall[] } | { mode: 'idle'; call: NowCall };

/** What the strip shows: the talker, else the last one heard, else nothing. */
export function stripState(n: NowCalling | null): StripState {
  if (n?.current) return n.calls && n.calls.length > 1 ? { mode: 'talking', call: n.current, calls: n.calls } : { mode: 'talking', call: n.current };
  const last = n?.recent?.[0];
  return last ? { mode: 'idle', call: last } : { mode: 'none' };
}

/** One half of the Now Calling bar on a per-slot mode: a slot and the call running on it (null when nobody talks). */
export interface SlotHalf { slot: 1 | 2; call: NowCall | null; /** The slot's most recent finished call (from `recent`), when nobody talks on it. */ last: NowCall | null }

/** The two fixed halves of the bar, TS1 then TS2. A slot's call comes from `calls` (two at once) when present, else from `current` by its slot (none: TS2). */
export function slotHalves(n: NowCalling | null): SlotHalf[] {
  const all = n?.calls && n.calls.length > 1 ? n.calls : n?.current ? [n.current] : [];
  const slotOf = (c: NowCall): 1 | 2 => (c.slot === 1 ? 1 : 2);
  return ([1, 2] as const).map((slot) => ({ slot, call: all.find((c) => c.active !== false && slotOf(c) === slot) ?? null, last: n?.recent?.find((c) => slotOf(c) === slot) ?? null }));
}

/** The spoken label of the halves bar. `slots` (default) puts the slot in each source ("91 · TS1"); in Split timeslots the label already starts with the slot. `idle` is the text of a slot that runs no mode, by slot. */
export function halvesLabel(h: SlotHalf[], now: number, slots = true, idle: (slot: number) => string = () => ''): string {
  const part = (x: SlotHalf) => (x.call ? `TS${x.slot}: ${mainLine(x.call)}, ${sourceLabel(x.call, slots)}, ${mmss(durationSec(x.call, now) ?? 0)}` : idle(x.slot) ? `TS${x.slot}: ${idle(x.slot)}` : x.last ? `TS${x.slot}: last ${who(x.last)}, ${agoText(sinceSec(x.last, now))}` : `TS${x.slot}: nobody is talking`);
  return `Now calling: ${h.map(part).join('; ')}.`;
}

/** Where a half of the bar links and what it says when its slot runs nothing. Duplex (`modeOn` null): the mode of its call, else of its last call, else the active mode. Split: the mode on that slot; a slot with no mode and no call links nowhere and says "Nothing runs on TS2." (as the Dashboard card does). */
export function halfLink(h: SlotHalf, modeOn: string | null, active?: string): { href: string; none: string } {
  if (modeOn === null) return { href: modeHref(h.call?.kind ?? h.last?.kind ?? active, h.slot), none: '' };
  const kind = modeOn || h.call?.kind;
  return kind ? { href: modeHref(kind, h.slot), none: '' } : { href: '', none: `Nothing runs on TS${h.slot}.` };
}

/** The tail of a slot card's idle talker line: "last N1CALL 3 min ago" for the slot's last finished call, '' when none is known. */
export function slotLastText(h: Pick<SlotHalf, 'last'> | undefined, now: number): string {
  return h?.last ? `last ${who(h.last)} ${agoText(sinceSec(h.last, now))}` : '';
}

/** "Last: N0CALL · AllStar · 5 min ago". */
export function idleLine(c: NowCall, now: number): string {
  return `Last: ${who(c)} · ${sourceShort(c)} · ${agoText(sinceSec(c, now))}`;
}

/** The spoken label of the strip. */
export function ariaLabel(s: StripState, now: number): string {
  if (s.mode === 'talking' && s.calls) return `Now calling: ${s.calls.map((c) => `${mainLine(c)}, ${sourceLabel(c, true)}, ${mmss(durationSec(c, now) ?? 0)}`).join('; ')}.`;
  if (s.mode === 'talking') return `Now calling: ${mainLine(s.call)}, ${sourceLabel(s.call)}, ${mmss(durationSec(s.call, now) ?? 0)}.${noModeNote(s.call) ? ` ${noModeNote(s.call)}.` : ''}`;
  if (s.mode === 'idle') return idleLine(s.call, now);
  return '';
}

/** One row of the details sheet. */
export interface SheetRow { label: string; value: string; cls?: string; note?: string }

/** The controls of a mode: the Dashboard opens its mode sheet, on the slot when the call or half is on one ("#/?panel=bm&slot=2"); '' without a mode. */
export function modeHref(mode: string | undefined, slot?: number): string {
  if (!mode) return '';
  return `#/?panel=${encodeURIComponent(mode)}${slot === 1 || slot === 2 ? `&slot=${slot}` : ''}`;
}

/** Everything the one caller details sheet shows, whichever list the caller was clicked in (Now Calling, a talker line, Last Heard). Every field is optional: a row appears only when known. */
export interface Caller {
  call?: string; name?: string; place?: string; dmrId?: string; node?: string;
  /** The mode ("bm", "ysf", "allstar"). */
  kind: string; target?: string; targetName?: string; slot?: number;
  /** The mode runs on both timeslots, so the slot means something. */
  slots: boolean;
  via?: string; start?: string; end?: string; /** Duration in seconds when the source gave one but no end time. */ durSec?: number; active: boolean;
  /** Set where the sheet offers Google Maps (the Now Calling map): the link to the caller's place, '' when it is not known. */ maps?: string;
}

const trim = (s: string | undefined): string => (s ?? '').trim();

/** A Now Calling call as a caller. AllStar has no person: the node description names the target and the node list's location is the place. */
export function callerFromNow(c: NowCall, slots: boolean): Caller {
  const as = c.kind === 'allstar';
  return {
    call: trim(c.call), name: as ? '' : trim(c.name) || trim(c.first), place: as ? trim(c.location) : placeFull(c) || trim(c.location),
    dmrId: trim(c.dmrId), node: trim(c.node), kind: c.kind, target: trim(c.target) || (as ? trim(c.node) : ''), targetName: trim(c.targetName) || (as ? trim(c.desc) : ''),
    slot: c.slot, slots, via: c.via, start: c.start, end: c.end, active: c.active,
  };
}

/** A GET /api/heard row as a caller (finished). `slots`: the row's mode runs on both timeslots. */
export function callerFromHeard(h: Heard, slots: boolean): Caller {
  return {
    call: trim(h.callsign), name: trim(h.name), place: trim(h.place), dmrId: h.id ? String(h.id) : '', kind: h.mode, target: trim(h.target),
    slot: h.slot, slots, via: h.via, start: h.start, end: h.end, durSec: h.durationNs ? h.durationNs / 1e9 : undefined, active: false,
  };
}

/** A mode's talker as a caller; `active` says whether it is still talking. */
export function callerFromTalker(t: Talker, kind: string, slots: boolean, active: boolean): Caller {
  return {
    call: trim(t.callsign), name: trim(t.name), place: trim(t.place), dmrId: t.id ? String(t.id) : '', kind, target: trim(t.target),
    slot: t.slot, slots, via: t.via, start: t.since, active,
  };
}

/** Whether there is anything to look up or show: a callsign, an ID or an AllStar node. A row with none is not clickable. */
export const hasCaller = (c: Pick<Caller, 'call' | 'dmrId' | 'node'>): boolean => !!(trim(c.call) || trim(c.dmrId) || trim(c.node));

/** The sheet title: the callsign, else the DMR ID, else the node. */
export function callerTitle(c: Pick<Caller, 'call' | 'dmrId' | 'node'>): string {
  return trim(c.call) || (trim(c.dmrId) ? `ID ${trim(c.dmrId)}` : trim(c.node) ? `Node ${trim(c.node)}` : 'Unknown');
}

/** The slot of a caller when it means something ("TS2"); '' otherwise. */
export const callerSlot = (c: Pick<Caller, 'slot' | 'slots'>): string => (c.slots && (c.slot === 1 || c.slot === 2) ? `TS${c.slot}` : '');

/** The label of the clickable caller: "N0CALL: details", "N0CALL on TS2: details". */
export function callerAria(c: Caller): string {
  const s = callerSlot(c);
  return `${callerTitle(c)}${s ? ` on ${s}` : ''}: details`;
}

const TARGET_LABEL: Record<string, string> = { bm: 'Talkgroup', dmr: 'Talkgroup', tgif: 'Talkgroup', beacon: 'Room', rf: 'Talkgroup', ysf: 'Reflector', p25: 'Reflector', nxdn: 'Reflector', m17: 'Reflector', dstar: 'Reflector', allstar: 'Node' };

/** "May 3, 2026, 10:00:05 AM" in the viewer's locale. */
export function whenText(iso: string | undefined): string {
  const t = Date.parse((iso ?? '').replace(' ', 'T'));
  return Number.isFinite(t) ? new Date(t).toLocaleString() : '';
}

/** The sheet rows of a caller, each only when known. `ended`: the sheet was opened on a live call that has stopped since. `fmt` formats the start time. */
export function callerRows(c: Caller, now: number, o: { ended?: boolean; fmt?: (iso: string | undefined) => string } = {}): SheetRow[] {
  const rows: SheetRow[] = [];
  const add = (label: string, value: string, note?: string) => { if (value) rows.push(note ? { label, value, note } : { label, value }); };
  add('Name', trim(c.name));
  add('Location', trim(c.place));
  add(c.kind === 'nxdn' ? 'NXDN ID' : 'DMR ID', trim(c.dmrId));
  add('Mode', c.kind ? modeTitle(c.kind) : '');
  add(TARGET_LABEL[c.kind] ?? 'Target', [targetPart(c as Pick<NowCall, 'kind' | 'target' | 'slot'>), trim(c.targetName)].filter(Boolean).join(' '));
  add('Timeslot', callerSlot(c));
  add('Via', c.kind ? (c.via === 'rf' ? 'RF' : c.via === 'local' ? 'Local radio' : c.via === 'web' ? 'Web' : 'Network') : '');
  const start = (o.fmt ?? whenText)(c.start);
  if (c.active) add('When', start || 'Talking now', start ? 'talking now' : undefined);
  else add('When', start, o.ended ? 'ended' : undefined);
  const secs = durationSec({ id: '', kind: c.kind, start: c.start ?? '', end: c.end, active: c.active }, now) ?? (c.durSec ?? null);
  add('Duration', durText(secs));
  return rows;
}

/** The lookup buttons of a caller: QRZ for a real-looking callsign, radioid.net for a DMR ID (not for AllStar, EchoLink or NXDN), Google Maps when the caller came with that link. */
export function callerLinks(c: Caller): { label: string; href: string }[] {
  const out: { label: string; href: string }[] = [];
  const q = lookupCall(c.call), r = radioidUrl({ kind: c.kind, dmrId: c.dmrId });
  if (q) out.push({ label: 'QRZ lookup', href: q });
  if (r) out.push({ label: 'radioid.net', href: r });
  if (c.maps) out.push({ label: 'Google Maps', href: c.maps });
  return out;
}
