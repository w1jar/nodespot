// The update banner on the Dashboard, and the update confirmation it shares with the Updates page.
import type { UpdateInfo, UpdatesBadge } from './types';

export function showUpdateBanner(u: UpdatesBadge, updating: object | null): boolean {
  return u.nodespot && !!u.nodespotVersion && !u.later && !updating;
}

// False: the Updates page says why Update now cannot work (or shows the job that is already running).
export function canUpdateNow(u: UpdateInfo): boolean {
  return u.available && u.upgradable && !u.applyReason && u.job !== 'running';
}

export const UPDATE_TITLE = 'Update nodespot?';
export const updateMessage = (version: string): string => `Update to ${version}? nodespot will restart; the active link drops for a moment. A call in progress is cut off.`;
