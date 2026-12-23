// Host lists: the master pickers of the DMR settings and the Host lists card. Pure functions, tested in hostlists.test.ts.
import type { HostItem, HostListsStatus } from './types';

/** The value of a master dropdown's "Other…" entry: the address is typed instead of picked. */
export const MASTER_OTHER = '__other__';

/** The master lists: BrandMeister, the DMR+ masters (the rest of the DMR list without the IPSC3 servers) and the IPSC3 servers (an IPSC3 connection). */
export type MasterKind = 'bm' | 'dmr-other' | 'ipsc3-masters';
type Kind = MasterKind;

/** The port a master without one in its address uses: BrandMeister 54006 (the list's port is the Homebrew one and is not used), the others 62031. */
export const DEFAULT_PORT: Record<Kind, number> = { bm: 54006, 'dmr-other': 62031, 'ipsc3-masters': 62031 };

/** A saved "host" or "host:port" split up; port 0 when there is none. */
export function splitAddress(address: string): { host: string; port: number } {
  const a = address.trim();
  const i = a.lastIndexOf(':');
  if (i > 0 && !a.slice(0, i).includes(':') && /^\d{1,5}$/.test(a.slice(i + 1))) return { host: a.slice(0, i), port: Number(a.slice(i + 1)) };
  return { host: a, port: 0 };
}

/** The list entry a saved address is exactly: its host and port (the default port when it has none). */
function exactHit(kind: Kind, address: string, items: readonly HostItem[]): HostItem | undefined {
  const s = splitAddress(address.trim());
  const port = s.port || DEFAULT_PORT[kind];
  // BrandMeister entries carry no usable port: only the engine's 54006 selects one.
  return items.find((it) => (it.address || it.value).toLowerCase() === s.host.toLowerCase() && port === (kind === 'bm' ? DEFAULT_PORT.bm : it.port || DEFAULT_PORT[kind]));
}

/** The IPSC3 server entry a saved address is another address of: its host at another port, or one of its aliases (an IPSC3 server is the same
 * server at any of them). None for the other lists. */
function sameServer(kind: Kind, address: string, items: readonly HostItem[]): HostItem | undefined {
  if (kind !== 'ipsc3-masters') return undefined;
  const h = splitAddress(address.trim()).host.toLowerCase().replace(/\.$/, '');
  return items.find((it) => (it.address || it.value).toLowerCase() === h || (it.aliases ?? []).some((x) => x.toLowerCase() === h));
}

/** The dropdown choice for a saved address: '' when none is saved, the list entry (its value) the address names, else "Other…". */
export function masterChoice(kind: Kind, address: string, items: readonly HostItem[]): string {
  if (address.trim() === '') return '';
  return (exactHit(kind, address, items) ?? sameServer(kind, address, items))?.value ?? MASTER_OTHER;
}

/** What picking an entry writes into the address field: BrandMeister the host alone, the others host:port when the list gives a port. */
export function masterAddress(kind: Kind, it: HostItem): string {
  const host = it.address || it.value;
  return kind !== 'bm' && it.port > 0 ? `${host}:${it.port}` : host;
}

/** The field changes of picking an entry: the address, and the list's password when the form has a password field that is empty with none saved (never for BrandMeister). */
export function masterPick(kind: Kind, it: HostItem, draft: Record<string, string>, passwordSaved: boolean): Record<string, string> {
  const out: Record<string, string> = { address: masterAddress(kind, it) };
  if (kind !== 'bm' && it.password && 'password' in draft && (draft.password ?? '') === '' && !passwordSaved) out.password = it.password;
  return out;
}

/** The label of a list entry in the dropdown. */
export function masterLabel(kind: Kind, it: HostItem): string {
  if (kind === 'bm') return it.name;
  const host = masterAddress(kind, it);
  return it.name && it.name !== it.value ? `${it.name} (${host})` : host;
}

/** One entry of a master combobox: value is what a pick writes into the field (masterAddress), name the label, item the list entry. */
export interface MasterOption { value: string; name: string; detail?: string; item: HostItem }

/** The combobox entries of a master list. The second line names the host when the label does not already show it. */
export function masterOptions(kind: Kind, items: readonly HostItem[]): MasterOption[] {
  return items.map((it) => {
    const value = masterAddress(kind, it), name = masterLabel(kind, it);
    const detail = [name.includes(value) ? '' : value, it.detail ?? ''].filter(Boolean).join(' · ');
    return { value, name, detail: detail || undefined, item: it };
  });
}

/** The entries matching typed text: every word must appear in the name (which carries the country), the host or the detail. */
export function masterSearch(opts: readonly MasterOption[], text: string, limit = 50): MasterOption[] {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  return opts.filter((o) => {
    const hay = `${o.name} ${o.value} ${o.item.address} ${o.detail ?? ''}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  }).slice(0, limit);
}

/** The line under a master combobox: which list entry the saved address is (or which IPSC3 server it is another address of), that it is used
 * as typed, or nothing when empty. */
export function masterHint(kind: Kind, address: string, items: readonly HostItem[]): string {
  if (address.trim() === '') return '';
  const it = exactHit(kind, address, items);
  if (it) return `From the list: ${masterLabel(kind, it)}`;
  const same = sameServer(kind, address, items);
  return same ? `${same.name}, at another of its addresses.` : 'Not in the list: used as typed.';
}

/** The host lists that make up a mode's reflector list: D-Star merges DPlus (REF), DExtra (XRF) and DCS (DCS, XLX); every other mode has its own. */
export const hostListModes = (mode: string): string[] => (mode === 'dstar' ? ['dplus', 'dextra', 'dcs'] : [mode]);

/** The name of a D-Star reflector from the lists ("USA, Ohio"), '' when it has none. The module, when there is one, is left out. */
export function dstarName(items: readonly HostItem[], text: string): string {
  const id = text.trim().toUpperCase().slice(0, 6);
  return items.find((it) => it.value === id)?.name ?? '';
}

/** How a reflector reads in the suggestions: "XLX038 – USA, Ohio" for D-Star, "12345 Name" for the others. */
export function hostLabel(mode: string, it: HostItem): string {
  return mode === 'dstar' && it.name ? `${it.value} – ${it.name}` : `${it.value} ${it.name}`.trim();
}

/** The note under a target search whose list is empty: the list has not been downloaded. */
export function emptyListNote(mode: string, title: string): string {
  const what = mode === 'p25' || mode === 'nxdn' ? 'talkgroup' : 'reflector';
  return `The ${title} ${what} list hasn't downloaded yet. See Settings → Station → Host lists.`;
}

/** The note under a master field whose list is empty. */
export function masterListNote(kind: Kind): string {
  return `The ${kind === 'bm' ? 'BrandMeister master' : 'master'} list hasn't downloaded yet, so type the address. See Settings → Station → Host lists.`;
}

export interface ListRow { id: string; label: string; count: number; updated: string; error: string }

const ROWS: [string, string][] = [['dmr', 'DMR masters'], ['ysf', 'YSF reflectors'], ['p25', 'P25 talkgroups'], ['nxdn', 'NXDN talkgroups'], ['m17', 'M17 reflectors'], ['dplus', 'DPlus (REF) reflectors'], ['dextra', 'DExtra (XRF) reflectors'], ['dcs', 'DCS and XLX reflectors'], ['bmtg', 'BrandMeister talkgroup names'], ['tgiftg', 'TGIF talkgroup names'], ['beacontg', 'Beacon rooms'], ['ipsc3', 'IPSC3 servers and talkgroups'], ['xlxnames', 'D-Star reflector names']];

/** The rows of the Host lists card, AllStar nodes first. A list that was never fetched has no update time. */
export function listRows(st: HostListsStatus | null): ListRow[] {
  if (!st) return [];
  const rows: ListRow[] = [];
  if (st.nodelist) rows.push({ id: 'nodelist', label: 'ASL nodes', count: st.nodelist.count, updated: st.nodelist.updated ?? '', error: st.nodelist.error ?? '' });
  for (const [id, label] of ROWS) {
    const l = st.lists?.[id];
    rows.push({ id, label, count: l?.entries ?? 0, updated: l?.updated ?? '', error: l?.error ?? '' });
  }
  return rows;
}

/** An update time for people: the local date and time, or "never". */
export function whenText(iso: string): string {
  if (!iso) return 'never';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? 'never' : d.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}

/** Seconds until the next manual refresh is allowed (0: now). */
export function refreshWait(nextManual: string | undefined, now: number): number {
  if (!nextManual) return 0;
  const t = new Date(nextManual).getTime();
  return Number.isNaN(t) ? 0 : Math.max(0, Math.ceil((t - now) / 1000));
}

// ---- Talkgroup names (BrandMeister, TGIF, Beacon rooms): the lists the node downloads once a day. Value is the number, name the description.

/** The host list that names the talkgroups of a mode: bmtg for BrandMeister, tgiftg for TGIF, beacontg for Beacon (its rooms); '' for any other mode. */
export function tgListMode(mode: string): string {
  return mode === 'bm' ? 'bmtg' : mode === 'tgif' ? 'tgiftg' : mode === 'beacon' ? 'beacontg' : '';
}

const tgNum = (s: string) => s.trim().replace(/^0+(?=\d)/, '');

/** The name of a talkgroup ("World-wide" for 91), '' when the list does not know it. */
export function tgName(items: readonly HostItem[], tg: string | number): string {
  const n = tgNum(String(tg));
  if (!/^\d+$/.test(n)) return '';
  return items.find((it) => it.value === n)?.name ?? '';
}

/** How a talkgroup reads in the suggestions and on the cards: "91 World-wide". */
export function tgLabel(it: HostItem): string {
  return `${it.value} ${it.name}`.trim();
}

/**
 * The talkgroups matching typed text, best first. Digits match the start of the number (an exact number first);
 * words must all appear in the number or the name, so "usa" finds "3100 USA" and "world" finds "91 World-wide".
 * Empty text lists the first entries. A bare number that is not in the list is still accepted by the input row.
 */
export function tgSearch(items: readonly HostItem[], text: string, limit = 50): HostItem[] {
  const t = text.trim().toLowerCase();
  if (t === '') return items.slice(0, limit);
  if (/^\d+$/.test(t)) {
    const n = tgNum(t);
    const exact = items.filter((it) => it.value === n);
    const starts = items.filter((it) => it.value !== n && it.value.startsWith(n));
    const inName = items.filter((it) => !it.value.startsWith(n) && it.name.toLowerCase().includes(t));
    return [...exact, ...starts, ...inName].slice(0, limit);
  }
  const words = t.split(/\s+/).filter(Boolean);
  return items.filter((it) => {
    const hay = `${it.value} ${it.name} ${it.detail ?? ''}`.toLowerCase(); // the detail is a Beacon room's place
    return words.every((w) => hay.includes(w));
  }).slice(0, limit);
}
