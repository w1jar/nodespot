// The pure part of the "Past QSOs" count cache (pastqsos.svelte.ts): the key of a call, when an entry is stale, and the size cap.
export const STALE_MS = 60_000;
export const MAX_CALLS = 200;
/** The cache key of a call: trimmed and upper-cased ('' for no call). */
export const pastKey = (call: string | undefined | null): string => (call ?? '').trim().toUpperCase();
/** True when there is no entry (`at` undefined) or it is older than STALE_MS. */
export const isStale = (at: number | undefined, now: number): boolean => at === undefined || now - at >= STALE_MS;
/** Drops the oldest entries (Map order is insertion order) until at most `max` are left. Returns the dropped keys. */
export function trimOldest<V>(m: Map<string, V>, max = MAX_CALLS): string[] {
  const dropped: string[] = [];
  for (const k of m.keys()) { if (m.size - dropped.length <= max) break; dropped.push(k); }
  for (const k of dropped) m.delete(k);
  return dropped;
}
/** The label and aria-label of the button for a count. */
export const pastLabel = (n: number): string => `Past QSOs (${n})`;
export const pastAria = (n: number, call: string): string => `${n} past ${n === 1 ? 'QSO' : 'QSOs'} with ${pastKey(call)}`;
