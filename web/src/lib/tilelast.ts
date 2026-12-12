import type { NowCall, NowCalling } from './types';

/** What a tile remembers: the target it was last linked to, and the calls heard before it moved to another one. */
export interface TileMemory { key: string; hidden: ReadonlySet<string> }

/** One key per mode and target; '' while the tile is linked to nothing (disconnected, connecting). */
export const tileKey = (mode: string, target: string | undefined): string => (mode && target ? `${mode}|${target}` : '');

/** The tile's memory after seeing its current target. A different target (another talkgroup, reflector or mode) hides every call heard so far;
 * not linked, or the same target again (a reconnect), changes nothing. Returns `mem` itself when nothing changed. */
export function noteTarget(mem: TileMemory | undefined, key: string, n: NowCalling | null): TileMemory | undefined {
  if (!key || mem?.key === key) return mem;
  if (!mem?.key) return { key, hidden: mem?.hidden ?? new Set() };
  const hidden = new Set(mem.hidden);
  for (const c of [...(n?.recent ?? []), ...(n?.calls ?? []), ...(n?.current ? [n.current] : [])]) hidden.add(c.id);
  return { key, hidden };
}

/** Now Calling without the calls a tile hides. */
export function hideHeard(n: NowCalling | null, mem: TileMemory | undefined): NowCalling | null {
  if (!n || !mem?.hidden.size) return n;
  return { ...n, recent: n.recent.filter((c) => !mem.hidden.has(c.id)) };
}

/** The last caller heard on a tile: the latest recent call of its mode (a call without a kind counts) and, in Split (slot 1 or 2), on its timeslot
 * (a call without a slot is on TS2). */
export function tileLast(n: Pick<NowCalling, 'recent'> | null | undefined, mode: string, slot: number): NowCall | null {
  return (n?.recent ?? []).find((x) => (!slot || (x.slot === 1 ? 1 : 2) === slot) && (!x.kind || x.kind === mode)) ?? null;
}
