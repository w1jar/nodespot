// The IPSC3 servers (GET /api/ipsc3), fetched once per page load and shared by the tuner. Until the node has downloaded the talkgroups the servers have none,
// so a fetch with no talkgroups is tried again after a minute.
import { api } from './api';
import type { IPSC3Server } from './types';

export const ipsc3Lists = $state<{ servers: IPSC3Server[] }>({ servers: [] });
let asked = -Infinity, full = false;

/** Fetch the IPSC3 servers unless they are loaded with talkgroups or were asked for a moment ago. */
export function loadIPSC3(): void {
  if (full) return;
  const now = Date.now();
  if (now - asked < 60000) return;
  asked = now;
  api.ipsc3().then((r) => {
    ipsc3Lists.servers = r.servers ?? [];
    full = ipsc3Lists.servers.some((s) => s.talkgroups?.length);
  }).catch(() => {});
}
