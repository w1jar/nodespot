// The presets of a new DMR+ connection (GET /api/connections/presets), split into the Add mode list's entries: "DMR+ connection" (DMR+ IPSC2,
// Custom), "FreeSTAR connection" and "IPSC3 connection" (one per server). Pure functions, tested in connpresets.test.ts.
import type { ConnectionPreset, ModeInfo } from './types.ts';

export type ConnKind = 'dmrplus' | 'freestar' | 'ipsc3';

/** The entries of the Add mode list, in order: the kind, its label and what it is. */
export const CONN_KINDS: readonly { kind: ConnKind; label: string; title: string }[] = [
  { kind: 'dmrplus', label: 'DMR+ connection', title: 'Another DMR+ login: its own server, password, options and favorites' },
  { kind: 'freestar', label: 'FreeSTAR connection', title: 'A login to the FreeSTAR network' },
  { kind: 'ipsc3', label: 'IPSC3 connection', title: 'A login to an IPSC3 server: one connection per server' },
];

/** The presets of one entry (a preset with no kind, from an older node, is a DMR+ one). */
export function presetsOfKind(presets: readonly ConnectionPreset[], kind: ConnKind): ConnectionPreset[] {
  return presets.filter((p) => (p.kind ?? 'dmrplus') === kind);
}

/** The IPSC3 servers (preset IDs) that already have a connection, with that connection's name. */
export function takenMasters(modes: readonly Pick<ModeInfo, 'conn'>[]): Map<string, string> {
  const out = new Map<string, string>();
  for (const m of modes) if (m.conn?.master && !out.has(m.conn.master)) out.set(m.conn.master, m.conn.name);
  return out;
}

/** The preset the form starts on: the current one if it can be picked, else the first that can ('' for none). */
export function pickPreset(presets: readonly ConnectionPreset[], taken: ReadonlyMap<string, string>, current: string): string {
  const free = presets.filter((p) => !taken.has(p.id));
  if (free.some((p) => p.id === current)) return current;
  return free[0]?.id ?? '';
}

/** How a preset reads in the IPSC3 server picker: "FreeDMR-UK", not "FreeDMR-UK IPSC3". */
export function masterLabel(p: Pick<ConnectionPreset, 'name'>): string {
  return p.name.replace(/\s+IPSC3$/i, '');
}
