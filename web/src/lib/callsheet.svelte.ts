// The one caller details sheet: what it shows is chosen by whoever opens it (Now Calling, a talker line, Last heard).
import { app } from './store.svelte';
import { callerFromNow, callerFromTalker } from './nowcalling';
import type { Caller } from './nowcalling';
import type { NowCall, Talker } from './types';

/** `get` returns the freshest view of the clicked caller (so a live call can be seen ending); it never swaps in another caller. */
export const callSheet = $state<{ get: (() => Caller) | null; wasLive: boolean }>({ get: null, wasLive: false });

export function openCaller(get: () => Caller): void {
  callSheet.wasLive = get().active;
  callSheet.get = get;
}
export function closeCaller(): void {
  callSheet.get = null;
}

/** The caller of a Now Calling call, followed by its call id: once the call stops it reads as ended, and a new talker never replaces it. */
export const followNow = (c: NowCall, slots: boolean) => (): Caller => {
  const n = app.nowcalling;
  const f = [n?.current, ...(n?.calls ?? []), ...(n?.recent ?? [])].find((x) => x?.id === c.id);
  return callerFromNow(f ?? { ...c, active: false }, slots);
};

/** The caller of a mode's talker; it is live while `current()` still lists the same talker (same start, call and ID). */
export const followTalker = (t: Talker, kind: string, slots: boolean, current: () => (Talker | undefined)[]) => (): Caller =>
  callerFromTalker(t, kind, slots, current().some((x) => !!x && x.since === t.since && (x.callsign ?? '') === (t.callsign ?? '') && x.id === t.id));
