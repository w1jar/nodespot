// The BrandMeister and TGIF talkgroup name lists and the Beacon room list (GET /api/hostlists?mode=bmtg|tgiftg|beacontg), fetched once per page load and shared by the
// input row and the Talkgroups list. A failed fetch (not downloaded yet) is tried again after a minute.
import { api } from './api';
import { tgListMode } from './hostlists';
import type { HostItem } from './types';

export const tgLists = $state<{ items: Record<string, HostItem[]> }>({ items: {} });
const asked = new Map<string, number>();

/** Fetch the talkgroup list of a mode (bm, tgif, beacon) unless it is loaded or was tried a moment ago. */
export function loadTGList(mode: string): void {
  const key = tgListMode(mode);
  if (!key || tgLists.items[key]) return;
  const now = Date.now();
  if (now - (asked.get(key) ?? -Infinity) < 60000) return;
  asked.set(key, now);
  api.hostLists(key).then((l) => { if (l.items?.length) tgLists.items[key] = l.items; }).catch(() => {});
}

/** The loaded list of a mode (empty until it arrives). */
export const tgItems = (mode: string): HostItem[] => tgLists.items[tgListMode(mode)] ?? [];
