// The "tune your audio" reminder: when the dashboard shows it and where its button goes. Pure functions, tested in tuning.test.ts.
import type { NodeJSON } from './types';

/** Where "Tune now" goes: Settings > Sound > Levels, step 1, with Auto-set emphasized (the `tune` flag). */
export const TUNE_HREF = '#/settings/sound/levels?tune=1';

/** The reminder shows while the node says its audio needs tuning (a radio with a receive level control that
 * has not been tuned or dismissed for this hardware). It is hidden while the node cannot be reached: the flag is then stale. */
export function showTuneBanner(node: Pick<NodeJSON, 'running'> & { radio: Pick<NodeJSON['radio'], 'present' | 'needsTuning'> } | null | undefined): boolean {
  return !!node && node.running && node.radio.present && node.radio.needsTuning === true;
}

/** True when the Levels page was opened from the reminder: the query has the `tune` flag. */
export function wantsAutosetFocus(query: string): boolean {
  return new URLSearchParams(query).has('tune');
}

/** The Browser mic card on Settings > Sound > Browser mic and PTT: the link scrolls to it and highlights it. */
export const MIC_HREF = '#/settings/sound/mic?mic=1';

export function wantsMicFocus(query: string): boolean {
  return new URLSearchParams(query).has('mic');
}

/** The text of the dashboard notice while a guided audio test runs. */
export const TUNE_RUNNING_TEXT = 'Guided audio test running: transmissions are not passed on';
/** The same on a DMR hat, where only the Listen step runs: your transmissions still go out. */
export const TUNE_RUNNING_HAT_TEXT = 'Guided listening test running: network calls are held back while the sample plays';
/** The notice's text for the radio (a DMR hat has hatMode "dmr"). */
export const tuneRunningText = (radio: { hatMode?: string } | undefined): string => (radio?.hatMode === 'dmr' ? TUNE_RUNNING_HAT_TEXT : TUNE_RUNNING_TEXT);

/** The notice shows while the node says a guided audio test is running. It is hidden while the node cannot be reached: the flag is then stale. */
export function showTuneRunning(node: Pick<NodeJSON, 'running'> & { radio: Pick<NodeJSON['radio'], 'tuneRunning'> } | null | undefined): boolean {
  return !!node && node.running && node.radio.tuneRunning === true;
}

/** The request that cancels the guided test when the page is left (closed, reloaded or navigated away). fetch with keepalive survives the unload
 * and can carry the X-nodespot header that sendBeacon cannot set; the cookie goes along with same-origin credentials. */
export const tuneLeaveRequest = (): { url: string; init: RequestInit } => ({
  url: '/api/radio/tune',
  init: { method: 'DELETE', keepalive: true, credentials: 'same-origin', headers: { 'X-nodespot': '1', Accept: 'application/json' } },
});
