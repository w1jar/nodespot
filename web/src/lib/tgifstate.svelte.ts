// The TGIF static talkgroups state (GET /api/tgif), shared by the Talkgroups list. The node reads TGIF once after each login and keeps the
// answer, so these calls only read that cache; opening the page asks for one paced refresh (refresh=1). There is no timer: the state changes
// when the page opens, the user presses Refresh, or a lock/unlock answers with the new list.
import { api, ApiError } from './api';
import type { TGIFState } from './types';

export const tgifShared = $state<{ st: TGIFState | null; err: string }>({ st: null, err: '' });
const errText = (e: unknown) => (e instanceof ApiError ? e.message : 'Cannot reach the server');
let inflight: Promise<void> | null = null;

/** Read the state (a request already under way is shared). refresh asks the node to read TGIF again; it paces that itself. */
export function loadTGIF(refresh = false): Promise<void> {
  if (inflight) return inflight;
  inflight = api.tgif(refresh).then((s) => { tgifShared.st = s; tgifShared.err = ''; }, (e) => { tgifShared.err = errText(e); }).finally(() => { inflight = null; });
  return inflight;
}
/** Take over a state a change answered with. */
export function setTGIF(s: TGIFState) { tgifShared.st = s; tgifShared.err = ''; }
