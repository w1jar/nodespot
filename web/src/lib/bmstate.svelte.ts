// The BrandMeister state (GET /api/bm) shared by the Talkgroups list, the slot cards, the Listen keeper and the mode sheets, so the page asks once.
// It is not polled: the statics change in SelfCare, which is rare, so the state is read when a caller first needs it (once per page load), again
// when the tab comes back into view, and after nodespot's own changes (a lock, a tune or a key change read it at once or take the answer, setBM).
import { api, ApiError } from './api';
import type { BMState } from './types';

export const bmShared = $state<{ st: BMState | null; err: string }>({ st: null, err: '' });
const errText = (e: unknown) => (e instanceof ApiError ? e.message : 'Cannot reach the server');
let inflight: Promise<void> | null = null;

/** Read the state now (a request already under way is shared). */
export function loadBM(): Promise<void> {
  if (inflight) return inflight;
  inflight = api.bm().then((s) => { bmShared.st = s; bmShared.err = ''; }, (e) => { bmShared.err = errText(e); }).finally(() => { inflight = null; });
  return inflight;
}
/** Take over a state a change answered with. */
export function setBM(s: BMState) { bmShared.st = s; bmShared.err = ''; }
export function setBMError(e: unknown) { bmShared.err = errText(e); }

let users = 0;
const back = () => { if (document.visibilityState === 'visible') void loadBM(); };
/** Keeps the state for as long as the caller needs it; returns the stop function. Reads it when there is none yet (or the last read failed)
 *  and when the tab comes back into view; fresh reads it at once (a key change). */
export function trackBM(fresh = false): () => void {
  if (fresh || !bmShared.st || bmShared.err) void loadBM();
  if (users++ === 0) document.addEventListener('visibilitychange', back);
  let done = false;
  return () => {
    if (done) return;
    done = true;
    if (--users === 0) document.removeEventListener('visibilitychange', back);
  };
}
