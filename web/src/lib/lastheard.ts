// The rows of the Dashboard's activity list (HeardList.svelte).
// A call of any mode ends up in the same shape: callsign, mode, target, when, and the lookup links the callsign opens.
import { isDMRPlus, modeTitle } from './modes.ts';
import { rfQualityText } from './mmdvm.ts';
import { callerFromHeard, callerFromNow, lookupCall, placeText, radioidUrl, viaTag } from './nowcalling.ts';
import type { Caller } from './nowcalling.ts';
import type { Heard, NowCall } from './types';

export interface HeardItem {
  key: string;
  /** What the callsign cell shows ("N0CALL", a DMR ID, "Echo test", "Private call"). */
  call: string;
  /** "AllStar", "BrandMeister", "YSF", ... */
  mode: string;
  /** The raw mode name the row came from ("allstar", "bm", "dmr:k3x9a2"); what the Last heard filter matches against the active modes. */
  modeName: string;
  /** "91 · TS2", "YSF-TEST", "2001" (the Mode column says which); '' when not known. */
  target: string;
  /** When it was heard (ms); 0 when unknown. */
  at: number;
  /** When the transmission started (ms); 0 when unknown. Used to match the same transmission from two sources. */
  start: number;
  /** How many consecutive transmissions of the same station on the same target the row stands for; absent for one. */
  count?: number;
  /** "via RF" when the call came in over the radio (the MMDVM hat), "local radio" for a station on an analog radio, "Web" for push-to-talk in a browser; '' for a network call. */
  via: string;
  /** A network call with no speech, never sent to the radio: the row says "no audio". */
  noAudio?: boolean;
  /** "BER 0.8 % · loss 0.0 %" for an RF call on the hat; absent otherwise. */
  quality?: string;
  /** The caller's name and place for the muted second line under the callsign ("Pat Example · Springfield, XX"); '' when not known. */
  person: string;
  /** Tooltip for the row. */
  title?: string;
  /** Lookup links; '' when there is nothing to look up (a pseudo-callsign, no DMR ID). */
  qrz: string;
  radioid: string;
  /** What the details sheet shows for this row: that call, on that slot. */
  caller: Caller;
}

/** Whether a mode runs on both timeslots (the table then names the slot in the sheet). */
export type SlotsOf = (mode: string) => boolean;

/** The second line under a callsign: the name and the place, whichever are known. */
export const personLine = (name: string | undefined, place: string | undefined): string => [name, place].map((x) => (x ?? '').trim()).filter(Boolean).join(' · ');

export { lookupCall };

const parseAt = (s: string | undefined): number => { const t = s ? Date.parse(s.replace(' ', 'T')) : NaN; return Number.isFinite(t) ? t : 0; };

/** The "target" cell: as the node gives it, a talkgroup "91" (no "TG") and an AllStar node "2001" (no "Node"): the Mode column says which. */
export function targetCell(_mode: string, target: string | undefined): string {
  return (target ?? '').trim();
}

/** GET /api/heard rows (every mode) as table rows. */
export function heardItems(heard: Heard[] | undefined, slotsOf: SlotsOf = () => false): HeardItem[] {
  return (heard ?? []).map((h, i) => {
    const call = (h.callsign ?? '').trim();
    return {
      key: `h:${i}:${h.start}`,
      call: call || (h.id ? `ID ${h.id}` : 'Unknown'),
      mode: modeTitle(h.mode),
      modeName: h.mode,
      target: targetCell(h.mode, h.target),
      at: parseAt(h.end || h.start),
      start: parseAt(h.start),
      via: viaTag(h.via),
      ...(h.noAudio ? { noAudio: true } : {}),
      ...(h.ber !== undefined ? { quality: rfQualityText(h.ber, h.loss ?? 0) } : {}),
      person: personLine(h.name, h.place),
      title: h.id ? `ID ${h.id}` : undefined,
      qrz: lookupCall(call),
      radioid: h.id ? radioidUrl({ kind: h.mode, dmrId: String(h.id) }) : '',
      caller: callerFromHeard(h, slotsOf(h.mode)),
    };
  });
}

/** Now Calling's recent list (of every mode) as table rows. */
export function callItems(recent: NowCall[] | undefined, slotsOf: SlotsOf = () => false): HeardItem[] {
  return (recent ?? []).map((c) => {
    const call = (c.call ?? '').trim();
    return {
      key: `c:${c.id}`,
      call: call || (c.dmrId ? `ID ${c.dmrId}` : c.node ? `Node ${c.node}` : 'Unknown'),
      mode: modeTitle(c.kind),
      modeName: c.kind,
      target: targetCell(c.kind, c.target),
      at: parseAt(c.end || c.start),
      start: parseAt(c.start),
      via: viaTag(c.via),
      ...(c.noAudio ? { noAudio: true } : {}),
      person: c.kind === 'allstar' ? (c.desc ?? '').trim() : personLine(c.first || c.name, placeText(c)),
      title: (c.targetName ?? '').trim() || undefined,
      qrz: lookupCall(call),
      radioid: radioidUrl(c),
      caller: callerFromNow(c, slotsOf(c.kind)),
    };
  });
}

/** Two rows this close in start time (ms) on the same mode and target are one transmission. */
export const SAME_TX_MS = 3000;

const richness = (r: HeardItem): number => (r.person ? 2 : 0) + (r.qrz ? 1 : 0);

/** Rows of the same transmission (same mode, target and start time within SAME_TX_MS, whatever the call text) once, the richer row kept. */
export function dedupeHeard(rows: HeardItem[]): HeardItem[] {
  const out: HeardItem[] = [];
  for (const r of rows) {
    const t = r.start || r.at;
    const i = t ? out.findIndex((o) => o.mode === r.mode && o.target === r.target && Math.abs((o.start || o.at) - t) <= SAME_TX_MS) : -1;
    if (i < 0) out.push(r);
    else {
      const noAudio = r.noAudio || out[i].noAudio, quality = r.quality || out[i].quality;
      if (richness(r) > richness(out[i])) out[i] = r;
      if (noAudio) out[i] = { ...out[i], noAudio: true };
      if (quality) out[i] = { ...out[i], quality }; // only the heard log carries it
    }
  }
  return out;
}

/** Newest-first rows with consecutive ones of the same mode, target and call as one row (newest time, count). */
export function collapseHeard(rows: HeardItem[]): HeardItem[] {
  const out: HeardItem[] = [];
  for (const r of rows) {
    const p = out[out.length - 1];
    if (p && p.mode === r.mode && p.target === r.target && p.call === r.call && !p.noAudio === !r.noAudio) p.count = (p.count ?? 1) + 1;
    else out.push({ ...r });
  }
  return out;
}

/** The one Last heard list: the node's heard log and the strip's recent calls, newest first, each transmission once, repeats collapsed. With `modes` (raw mode names) only the rows of those modes are kept, before the limit; absent or empty keeps every row. */
export function mergeHeard(recent: NowCall[] | undefined, heard: Heard[] | undefined, limit = 12, slotsOf: SlotsOf = () => false, modes?: ReadonlySet<string> | string[]): HeardItem[] {
  const keep = modes ? new Set(modes) : null;
  const all = [...callItems(recent, slotsOf), ...heardItems(heard, slotsOf)].filter((r) => !keep?.size || keep.has(r.modeName)).sort((a, b) => b.at - a.at);
  return collapseHeard(dedupeHeard(all)).slice(0, limit);
}

/** Lower case without accents, so "sao" finds "São Paulo". */
const fold = (s: string): string => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

/** The rows matching the Last heard search box: every word of `text` has to be in the row, each in any field; blank text keeps every row.
 * A DMR ID matches only from its start and only for a word of 6 or more digits, so a talkgroup search ("91", "3100") does not turn up
 * unrelated IDs; for the same reason the callsign cell and the tooltip are not searched (they can read "ID 1234567"). */
export function searchHeard(rows: HeardItem[], text: string): HeardItem[] {
  const words = fold(text).split(/\s+/).filter(Boolean);
  if (!words.length) return rows;
  return rows.filter((r) => {
    const c = r.caller;
    // One line per field, so a word cannot match across two. Of the raw mode name only the part before ':' ("dmr:k3x9a2" has a random key).
    const hay = fold([c.call, c.node, r.person, c.name, c.place, r.target, c.targetName, r.mode, r.modeName.split(':')[0]].map((x) => x ?? '').join('\n'));
    return words.every((w) => hay.includes(w) || (/^\d{6,}$/.test(w) && !!c.dmrId?.startsWith(w)));
  });
}
