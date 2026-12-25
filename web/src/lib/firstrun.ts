// The first start of a ready-made image (GET /api/setup firstRun): the pure part of components/FirstRun.svelte.
import type { FirstRun, SetupStatus } from './types';

export const FIRST_RUN_STEPS = ['Connect to the network', 'Update nodespot', 'Update the system', 'Restart'] as const;
export type StepMark = 'done' | 'current' | 'waiting';

/** The index in FIRST_RUN_STEPS of the step the node is on. */
export function currentStep(f: FirstRun): number {
  if (f.state === 'restarting') return 3;
  return f.step === 'system' ? 2 : f.step === 'nodespot' ? 1 : 0;
}

export function stepMarks(f: FirstRun): { label: string; mark: StepMark }[] {
  const at = currentStep(f);
  return FIRST_RUN_STEPS.map((label, i) => ({ label, mark: i < at ? 'done' : i === at ? 'current' : 'waiting' }));
}

/** The plain line under the steps. */
export function statusLine(f: FirstRun): string {
  if (f.state === 'restarting') return 'Restarting the Pi';
  if (f.state === 'offline') return 'No internet connection';
  if (f.state === 'failed') return 'The update did not finish';
  if (f.step === 'starting') return 'Getting ready';
  if (f.step === 'network') return 'Connecting to the network';
  const verb = f.phase === 'download' ? 'Downloading' : f.phase === 'install' ? 'Installing' : '';
  if (f.step === 'nodespot') return verb ? `${verb} the nodespot update` : 'Checking for a nodespot update';
  if (!verb) return 'Checking for system updates';
  return f.packages ? `${verb} ${f.packages} system update${f.packages === 1 ? '' : 's'}` : `${verb} system updates`;
}

/** A whole percent from 0 to 100, or null when the node gives none. */
export function clampPercent(p: number | undefined): number | null {
  return typeof p === 'number' && Number.isFinite(p) ? Math.round(Math.min(100, Math.max(0, p))) : null;
}

export interface PollState { firstRun: FirstRun; reconnecting: boolean; over: boolean }

/** The next state after one poll; `answer` is null when the request failed (normal while nodespot or the Pi restarts). */
export function afterPoll(prev: PollState, answer: SetupStatus | null): PollState {
  // Anything that is not the setup answer (an empty body) counts as a failed poll.
  if (!answer || typeof answer.needed !== 'boolean') return { ...prev, reconnecting: true };
  if (!answer.firstRun) return { firstRun: prev.firstRun, reconnecting: false, over: true };
  return { firstRun: answer.firstRun, reconnecting: false, over: false };
}
