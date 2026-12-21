// IPSC3 servers (GET /api/ipsc3): a DMR+ connection whose master is one gets the server's talkgroup names, its call channel and its idle timeouts in the tuner.
// Pure functions, tested in ipsc3.test.ts.
import { dmrSlot } from './dmr.ts';
import type { StaticEntry } from './tglist.ts';
import type { HostItem, IPSC3Server, IPSC3Talkgroup } from './types.ts';

/** The host of a saved master address: no port, lower case, no trailing dot ("IPSC3.VKDMR.com:55555" gives "ipsc3.vkdmr.com"). */
export function masterHost(address: string | undefined): string {
  let a = (address ?? '').trim().toLowerCase();
  if (a.startsWith('[')) { const e = a.indexOf(']'); return e > 0 ? a.slice(1, e) : a; }
  if ((a.match(/:/g) ?? []).length === 1) a = a.slice(0, a.indexOf(':'));
  return a.replace(/\.$/, '');
}

/** The IPSC3 server a DMR+ connection logs in to, as the node decides it (mode/dv/ipsc3.go): by the master address (any of a server's host names or
 * addresses) unless the Server setting is "ipsc2"; with "ipsc3" a master the node does not know is one too, without talkgroups. */
export function ipsc3Server(servers: readonly IPSC3Server[], address: string | undefined, server?: string): IPSC3Server | undefined {
  const pick = (server ?? '').trim().toLowerCase();
  if (pick === 'ipsc2') return undefined;
  const h = masterHost(address);
  const known = h ? servers.find((s) => s.hosts?.some((x) => x.toLowerCase() === h)) : undefined;
  if (known || pick !== 'ipsc3') return known;
  return { id: '', name: h, hosts: h ? [h] : [], talkgroups: [] };
}

/** What marks a talkgroup of the server: its call channel, or listen only ('' for an ordinary one). */
export function ipsc3Tag(t: Pick<IPSC3Talkgroup, 'static' | 'listenOnly'>): string {
  return [t.static ? 'call channel' : '', t.listenOnly ? 'listen only' : ''].filter(Boolean).join(', ');
}

/** The server's talkgroups as picker items: the number, the name and the tag as detail. */
export function ipsc3Items(s: IPSC3Server | undefined): HostItem[] {
  return (s?.talkgroups ?? []).map((t) => ({ value: String(t.tg), name: t.name ?? '', ...(ipsc3Tag(t) ? { detail: ipsc3Tag(t) } : {}), address: '', port: 0 }));
}

/** How a talkgroup reads in the suggestions: "505 VKDMR Call Channel (call channel)". */
export function ipsc3Label(it: HostItem): string {
  return `${it.value} ${it.name}${it.detail ? ` (${it.detail})` : ''}`.trim();
}

/** The tag of talkgroup `tg` on the server, '' when it is ordinary or unknown. */
export function ipsc3TagOf(s: IPSC3Server | undefined, tg: string | number): string {
  const n = Number(tg);
  const t = Number.isInteger(n) ? s?.talkgroups?.find((x) => x.tg === n) : undefined;
  return t ? ipsc3Tag(t) : '';
}

/** The server's call channel as static rows (it is static on the server; the saved statics of the connection are not used). */
export function ipsc3Statics(s: IPSC3Server | undefined, duplex: boolean): StaticEntry[] {
  return (s?.talkgroups ?? []).filter((t) => t.static).map((t) => ({ slot: dmrSlot(duplex, t.slot), tg: t.tg, kind: 'static' as const }));
}

/** The line that replaces the static talkgroups editing of a connection to an IPSC3 server. */
export function ipsc3Note(s: IPSC3Server | undefined): string {
  if (!s) return '';
  const calls = (s.talkgroups ?? []).filter((t) => t.static).map((t) => `TG ${t.tg}`);
  const secs = (s.talkgroups ?? []).filter((t) => !t.static && (t.campTimeout ?? 0) > 0).map((t) => t.campTimeout as number);
  const lo = Math.min(...secs), hi = Math.max(...secs);
  const idle = !secs.length ? 'after a while with no voice' : lo === hi ? `after ${lo} s idle` : `after ${lo} to ${hi} s idle`;
  if (!s.talkgroups?.length) return `IPSC3: a talkgroup links when you tune it or key up on it, and drops ${idle}.`;
  const first = calls.length ? `the call channel ${calls.join(', ')} ${calls.length > 1 ? 'are' : 'is'} static on the server` : 'the server has no static talkgroups';
  return `IPSC3: ${first}; another talkgroup links when you tune it or key up on it, and drops ${idle}.`;
}
