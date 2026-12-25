// The first start of a ready-made image for `npm run dev:mock`. Dev only.
// MOCK_FIRSTRUN=1 walks through the steps in about 45 s from the first GET /api/setup, with failed polls while
// "nodespot" and "the Pi" restart; =offline and =failed stay there until an action.
// Sign-in is then with the Linux user (see plugin.ts, MOCK_LINUX).
import type { FirstRun } from '../src/lib/types.ts';

const MODE = process.env.MOCK_FIRSTRUN ?? '';

const PACKAGES = 96;
// [seconds it lasts, what GET /api/setup says]; null is a server that does not answer.
const WALK: [number, FirstRun | null | ((frac: number) => FirstRun)][] = [
  [3, { state: 'running', step: 'starting' }],
  [3, { state: 'running', step: 'network' }],
  [4, (x) => ({ state: 'running', step: 'nodespot', phase: 'download', percent: x * 100 })],
  [3, (x) => ({ state: 'running', step: 'nodespot', phase: 'install', percent: x * 100 })],
  [5, null],
  [9, (x) => ({ state: 'running', step: 'system', phase: 'download', packages: PACKAGES, percent: x * 100 })],
  [9, (x) => ({ state: 'running', step: 'system', phase: 'install', packages: PACKAGES, percent: x * 100 })],
  [4, { state: 'restarting', step: 'system' }],
  [6, null],
];
const SYSTEM_AT = 18;

let held: FirstRun | null =
  MODE === 'offline' ? { state: 'offline', step: 'network' }
    : MODE === 'failed' ? { state: 'failed', step: 'system', error: 'apt could not finish: the archive returned an error (made-up message).' }
      : null;
let over = !MODE;
let t0 = 0;

/** What the first run is doing now: undefined when it is over, null while the server is "down". */
export function firstRunNow(): FirstRun | null | undefined {
  if (over) return undefined;
  if (held) return held;
  t0 ||= Date.now();
  let t = (Date.now() - t0) / 1000;
  for (const [secs, what] of WALK) {
    if (t < secs) return typeof what === 'function' ? what(t / secs) : what;
    t -= secs;
  }
  over = true;
  return undefined;
}

/** POST /api/setup/first-run; false when the state does not allow it. */
export function firstRunAction(action: unknown): boolean {
  if (over || !held || (action !== 'retry' && action !== 'continue')) return false;
  if (action === 'continue') over = true;
  else t0 = Date.now() - (held.step === 'system' ? SYSTEM_AT * 1000 : 0);
  held = null;
  return true;
}
