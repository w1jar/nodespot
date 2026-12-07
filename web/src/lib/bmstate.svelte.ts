// The BrandMeister state (GET /api/bm) shared by the Talkgroups list and the slot cards and the mode sheets of the Dashboard, so the page asks once.
// trackBM() starts the polling for as long as the caller wants it (several callers share one timer): at once, every 15 s while the tab is
// visible and when the tab becomes visible again. The node answers from its 60 second cache, so BrandMeister is asked at most once a minute.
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

let users = 0, timer: ReturnType<typeof setInterval> | undefined;
const tick = () => { if (document.visibilityState === 'visible') void loadBM(); };
/** Poll while the caller needs the state; returns the stop function. Calling it again (a key change) reads at once. */
export function trackBM(): () => void {
  void loadBM();
  if (users++ === 0) {
    timer = setInterval(tick, 15000);
    document.addEventListener('visibilitychange', tick);
  }
  let done = false;
  return () => {
    if (done) return;
    done = true;
    if (--users === 0) { clearInterval(timer); document.removeEventListener('visibilitychange', tick); }
  };
}
