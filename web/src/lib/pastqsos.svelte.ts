// How many QSOs are logged with a call, for the "Past QSOs" buttons (they show only when there is at least one). Read from templates:
// pastCount() never writes state while it runs; the in-flight set and the timestamps are plain, only the count is reactive and is written
// when a request answers. Entries go stale after a minute, and forgetPastQsos() (a QSO was created, changed or deleted) makes them all stale.
import { SvelteMap } from 'svelte/reactivity';
import { api } from './api';
import { MAX_CALLS, isStale, pastKey, trimOldest } from './pastqsos';

const counts = new SvelteMap<string, number>();
const stamps = new Map<string, number>(); // when each key was fetched, or last failed
const inflight = new Set<string>();
let gen = 0; // bumped by forgetPastQsos: answers of older requests are dropped
let version = $state(0); // read by pastCount so a forget re-renders the buttons, which then fetch again

function store(key: string, n: number | undefined) {
  if (n === undefined) counts.delete(key); else { counts.delete(key); counts.set(key, n); } // delete first: a re-set entry is the newest
  stamps.delete(key);
  stamps.set(key, Date.now());
  trimOldest(stamps, MAX_CALLS);
  for (const k of trimOldest(counts, MAX_CALLS)) stamps.delete(k);
}

/** The number of QSOs logged with `call`: undefined while unknown (or after an error). Starts a fetch when the entry is missing or stale. */
export function pastCount(call: string | undefined | null): number | undefined {
  void version;
  const key = pastKey(call);
  if (!key) return undefined;
  const n = counts.get(key);
  if (!inflight.has(key) && isStale(stamps.get(key), Date.now())) {
    inflight.add(key);
    const g = gen;
    queueMicrotask(() => {
      api.qsos({ call: key, limit: 1 })
        .then((p) => { if (g === gen) store(key, p.total); })
        .catch(() => { if (g === gen) store(key, undefined); }) // unknown: hidden, tried again after the stale period
        .finally(() => { if (g === gen) inflight.delete(key); });
    });
  }
  return n;
}

/** The dialog loaded the list: its total is the newest number. */
export function notePastCount(call: string, total: number): void {
  const key = pastKey(call);
  if (key) store(key, total);
}

/** A QSO was created, changed, ended, deleted or imported: every count is fetched again on its next read. */
export function forgetPastQsos(): void {
  gen++; stamps.clear(); inflight.clear(); version++;
}
