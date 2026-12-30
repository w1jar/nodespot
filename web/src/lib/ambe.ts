// The Vocoders page's logic: which vocoder the node uses (software, a stick, an AMBE server, none), what that takes in the list of this computer's
// vocoders (its AMBE server's settings, which the owner sees only under Advanced), and the address other nodes enter.
import type { AmbeDevice, AmbeEncoder, AmbeEncoderStatus, AmbeSettings, NodeVocoder, StationAdvanced } from './types';

export const FIRST_PORT = 2460, MIN_PORT = 1024, MAX_ENCODERS = 16, MAX_IDLE = 3600;
/** The speeds of sticks, in the order in which Automatic tries them (devices.Speeds). */
export const AMBE_BAUDS = [460800, 230400, 921600];
export const AUTO_DEVICE = 'auto';

/** A row of the list being edited. `key` keeps the row apart from the others and `was` is its saved name (its status is found by it). `auto` is set on a row that
 * a choice added, and `from` is the port that a row had before such a row took it: another choice undoes both. */
export type EncoderRow = AmbeEncoder & { key: number; was?: string; auto?: boolean; from?: number };

let keys = 0;
export const toRow = (e: AmbeEncoder, saved = true): EncoderRow => ({ ...e, key: ++keys, ...(saved ? { was: e.name } : {}) });

/** The settings as they are saved: only what the type of each encoder uses, empty values left out. */
export function toSettings(idle: number, rows: readonly AmbeEncoder[]): AmbeSettings {
  return {
    idle,
    encoders: rows.map((r) => ({
      name: r.name.trim(), type: r.type, port: r.port,
      ...(r.type === 'stick' ? { device: r.device ?? '', ...(r.baud ? { baud: r.baud } : {}), ...(r.more?.length ? { more: [...r.more] } : {}), ...(r.ownName ? { ownName: true } : {}) } : {}),
    })),
  };
}
const same = (a: AmbeSettings) => JSON.stringify(toSettings(a.idle, a.encoders ?? []));
export const sameSettings = (a: AmbeSettings, b: AmbeSettings) => same(a) === same(b);

/** The UDP ports of one encoder: one per channel of a stick. The AMBE server gives a stick with several the ports in `more`, once it knows the chip. */
export const portsOf = (e: Pick<AmbeEncoder, 'port' | 'more' | 'type'>): number[] => (e.type === 'stick' && e.more ? [e.port, ...e.more] : [e.port]);

/** Ports in words: "2460", "2460 to 2462", "2460, 2463 and 2464". */
export function portText(ports: readonly number[]): string {
  if (ports.length > 2 && ports.every((p, i) => p === ports[0]! + i)) return `${ports[0]} to ${ports.at(-1)}`;
  return ports.length > 1 ? `${ports.slice(0, -1).join(', ')} and ${ports.at(-1)}` : `${ports[0]}`;
}

/** The list with a port of its own for each channel of a stick after the first, near the first one's, as the server gives them (config.Settings.Fit).
 * Those that have one keep it, but not those of `moved`. `channels` is how many a stick has, if that is known better than by its ports. */
export function fitPorts<T extends AmbeEncoder>(list: readonly T[], moved?: T, channels?: (e: T) => number): T[] {
  const used = new Set(list.map((e) => e.port)), again: number[] = [];
  const want = list.map((e) => (e.type === 'stick' ? (channels ? channels(e) - 1 : e.more?.length ?? 0) : 0));
  for (const [i, e] of list.entries()) {
    const more = e.type === 'stick' ? e.more ?? [] : [];
    if (e === moved || more.length !== want[i] || more.some((p) => used.has(p))) again.push(i); else more.forEach((p) => used.add(p));
  }
  const out = [...list];
  for (const i of again) {
    const { more: _, ...e } = out[i]!, more: number[] = [];
    const take = (p: number) => { if (more.length < want[i]! && !used.has(p)) { more.push(p); used.add(p); } };
    for (let p = Math.max(e.port + 1, MIN_PORT); p <= 65535 && more.length < want[i]!; p++) take(p);
    for (let p = Math.min(e.port - 1, 65535); p >= MIN_PORT && more.length < want[i]!; p--) take(p);
    out[i] = { ...e, ...(more.length ? { more } : {}) } as T;
  }
  return out;
}

/** Edited rows with the channels that the server found meanwhile in sticks that were saved: the same list if there are none. */
export function withChannels(rows: EncoderRow[], saved: readonly AmbeEncoder[]): EncoderRow[] {
  const found = (r: EncoderRow) => saved.find((e) => e.name === r.was && e.type === 'stick' && r.type === 'stick' && e.device === r.device) ?? r;
  return rows.every((r) => portsOf(found(r)).length === portsOf(r).length) ? rows : fitPorts(rows, undefined, (r) => portsOf(found(r)).length);
}

/** The ports of all encoders, each once, in the order of the list (as the node takes them: by itself, the first two for its timeslots). */
export const channels = (list: readonly AmbeEncoder[]): number[] => [...new Set(list.flatMap(portsOf))];

export function nextPort(list: readonly AmbeEncoder[]): number {
  const used = new Set(list.flatMap(portsOf));
  let p = FIRST_PORT;
  while (used.has(p)) p++;
  return p;
}

export function nextName(list: readonly AmbeEncoder[], type: AmbeEncoder['type']): string {
  const word = type === 'stick' ? 'Stick' : 'Vocoder', names = new Set(list.map((e) => e.name.trim()));
  let n = 1;
  while (names.has(`${word} ${n}`)) n++;
  return `${word} ${n}`;
}

/** What keeps the settings from being saved, in words ('' when nothing). The server checks the rest and says so. */
export function settingsError(idle: number, rows: readonly EncoderRow[]): string {
  if (!Number.isInteger(idle) || idle < 1 || idle > MAX_IDLE) return `The idle time must be 1 to ${MAX_IDLE} seconds.`;
  return rows.some((r) => !Number.isInteger(r.port) || r.port < MIN_PORT || r.port > 65535) ? `The UDP ports must be ${MIN_PORT} to 65535.` : '';
}

/** The status lines of a row: one, or one per channel of a stick. */
export const statusOf = (row: Pick<EncoderRow, 'was'>, status: readonly AmbeEncoderStatus[]): AmbeEncoderStatus[] =>
  row.was === undefined ? [] : status.filter((s) => s.name === row.was).sort((a, b) => a.channel - b.channel);

/** The stick's chip is an AMBE3000F, which clients are told is an AMBE3000R unless the row says otherwise. */
export const isF = (row: Pick<EncoderRow, 'was' | 'type' | 'ownName'>, status: readonly AmbeEncoderStatus[]): boolean =>
  row.type === 'stick' && (!!row.ownName || statusOf(row, status).some((s) => s.chip.startsWith('AMBE3000F')));

const thisComputer = (client: string) => /^(127\.|\[::1\]|::1)/.test(client);

export function statusText(s: AmbeEncoderStatus): { text: string; tone: 'ok' | 'warn' | 'muted' } {
  if (!s.ready) return s.problem ? { text: s.problem, tone: 'warn' } : { text: 'Starting…', tone: 'muted' };
  if (s.refused) return { text: 'This chip cannot do what the client asks for', tone: 'warn' };
  if (s.inUse && s.client) return { text: thisComputer(s.client) ? 'In use' : `In use by ${s.client.replace(/:\d+$/, '')}`, tone: 'ok' };
  return { text: 'Ready', tone: 'ok' };
}
/** One status for several rows: a problem, else one in use, else the first. */
export function statusOfAll(rows: readonly EncoderRow[], status: readonly AmbeEncoderStatus[]): ReturnType<typeof statusText> | undefined {
  const all = rows.flatMap((r) => statusOf(r, status)).map(statusText);
  return all.find((t) => t.tone === 'warn') ?? all.find((t) => t.tone === 'muted') ?? all.find((t) => t.text !== 'Ready') ?? all[0];
}

// ---- An AMBE server on another computer: stored as host:port in station.advanced.ambeServer, timeslot 2's port in ambePort2, or its own server in ambeServer2.

/** "host", "host:port", "[v6]:port" or a bare IPv6 address. */
export function parseServer(s: string | undefined): { host: string; port: string } {
  const t = (s ?? '').trim();
  const v6 = /^\[(.*)\](?::(.*))?$/.exec(t);
  if (v6) return { host: v6[1]!, port: v6[2] ?? '' };
  const parts = t.split(':');
  return parts.length === 2 ? { host: parts[0]!, port: parts[1]! } : { host: t, port: '' };
}

const bracket = (host: string) => (host.includes(':') ? `[${host}]` : host);
export function formatServer(host: string, port: string): string {
  const h = host.trim();
  return h ? `${bracket(h)}:${port.trim() || FIRST_PORT}` : '';
}

/** A host name or address, with nothing else in it. */
export const validHost = (h: string) => /^[A-Za-z0-9._-]+$/.test(h.trim()) || /^[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*:[0-9A-Fa-f:.%a-z0-9]*$/.test(h.trim());
/** Whether two addresses are the same server and port. */
const sameServer = (a: string, b: string): boolean => fullServer(a).toLowerCase() === fullServer(b).toLowerCase();
/** An address as it is saved: with its port. */
const fullServer = (s: string | undefined): string => { const p = parseServer(s); return formatServer(p.host, p.port); };
const showServer = (s: string | undefined): string => { const p = parseServer(s); return shortServer(p.host, p.port || FIRST_PORT); };
/** As it is shown and typed: without the usual port. */
export const shortServer = (host: string, port: string | number): string => (String(port).trim() === String(FIRST_PORT) ? host.trim() : formatServer(host, String(port)));

// ---- Which vocoder the node uses for timeslot 1 (or for everything) and for timeslot 2 (while both are in use: Split, a duplex hat).

export const SERVER = 'server', SAME = 'same', NONE = 'none';
/** `one` and `two` are SERVER, NONE, SAME (timeslot 2 shares timeslot 1's), a vocoder of this computer (slotValue), or '' for one that is gone. A node with one
 * timeslot in use has only `one`. `server` and `server2` are the addresses as typed. */
export interface Choice { one: string; two: string; server: string; server2: string }

/** Channel `n` of a row, as a choice. It stays the same while the row's port is edited. */
export const slotValue = (row: Pick<EncoderRow, 'key'>, n = 0): string => `${row.key}:${n}`;
/** The UDP port of a choice, 0 if it is not one of this computer's vocoders (any more). */
export function portOfValue(rows: readonly EncoderRow[], value: string): number {
  const [key, n] = value.split(':'), r = rows.find((x) => String(x.key) === key);
  return (r && portsOf(r)[Number(n)]) || 0;
}
export function valueOfPort(rows: readonly EncoderRow[], port: number): string {
  for (const r of rows) { const n = portsOf(r).indexOf(port); if (n >= 0) return slotValue(r, n); }
  return '';
}
/** The port a timeslot has if the settings do not say: the first one that is not `port`, 0 for none (as Engine.encoderPlaces). */
const otherPort = (rows: readonly EncoderRow[], port: number): number => channels(rows).find((p) => p !== port) ?? 0;

/** The saved station's choice; "usb" (old versions) is this computer. `rows` are the saved vocoders. */
export function choiceOf(a: StationAdvanced, rows: readonly EncoderRow[]): Choice {
  const none = a.vocoder === 'none', remote = a.vocoder === 'server', remote2 = a.vocoder2 === 'server' || (!a.vocoder2 && remote);
  if (none && !remote2 && a.vocoder2 !== 'local') return { one: NONE, two: NONE, server: '', server2: '' };
  const server = remote ? showServer(a.ambeServer) : '', at = parseServer(a.ambeServer);
  let server2 = remote2 ? showServer(a.ambeServer2 || formatServer(at.host, String(a.ambePort2 || at.port))) : '';
  const port1 = none || remote ? 0 : a.ambeLocal || otherPort(rows, 0), one = none ? NONE : remote ? SERVER : valueOfPort(rows, port1);
  let two = SAME;
  if (a.vocoder2 === 'none') two = NONE;
  else if (remote2) { if (remote && sameServer(server, server2)) server2 = ''; else two = SERVER; }
  else if (a.vocoder2 === 'local') two = valueOfPort(rows, a.ambeLocal2 ?? 0);
  else if (!a.vocoder2) two = valueOfPort(rows, otherPort(rows, port1)) || SAME;
  return { one, two: two === one && one !== SERVER && one ? SAME : two, server, server2 };
}

/** The station.advanced keys of a choice; what the node does by itself is left out, so that they name a port only where they must. */
export function choiceKeys(c: Choice, rows: readonly EncoderRow[]): StationAdvanced {
  const out: StationAdvanced = {}, here = c.one !== SERVER && c.one !== NONE, port1 = here ? portOfValue(rows, c.one) : 0;
  if (c.one === NONE) {
    out.vocoder = 'none';
    if (c.two === NONE || c.two === SAME || !c.two) return out;
  } else if (c.one === SERVER) {
    out.vocoder = 'server';
    if (fullServer(c.server)) out.ambeServer = fullServer(c.server);
  } else if (port1 && port1 !== otherPort(rows, 0)) out.ambeLocal = port1;
  if (c.two === SERVER) {
    const s = parseServer(c.server2), full = fullServer(c.server2);
    if (c.one !== SERVER) { out.vocoder2 = 'server'; if (full) out.ambeServer = full; }
    // Another port of the same server is said as versions before 1.9.7 know it.
    else if (full && s.host.trim().toLowerCase() === parseServer(c.server).host.trim().toLowerCase()) out.ambePort2 = Number(s.port || FIRST_PORT);
    else if (full) out.ambeServer2 = full;
  } else if (c.two === NONE) out.vocoder2 = 'none';
  else if (c.two === SAME) { if (here && otherPort(rows, port1)) out.vocoder2 = 'same'; }
  else {
    const p = portOfValue(rows, c.two);
    if (p && (!here || p !== otherPort(rows, port1))) { out.vocoder2 = 'local'; out.ambeLocal2 = p; }
  }
  return out;
}

/** The saved choice as station.advanced keys, to compare with choiceKeys: also a port that is not there any more. */
export function savedKeys(a: StationAdvanced, rows: readonly EncoderRow[]): StationAdvanced {
  const c = choiceOf(a, rows), out = choiceKeys(c, rows);
  if (!c.one && a.ambeLocal) out.ambeLocal = a.ambeLocal;
  if (!c.two) { out.vocoder2 = 'local'; out.ambeLocal2 = a.ambeLocal2; }
  return out;
}
export const sameKeys = (a: StationAdvanced, b: StationAdvanced): boolean => {
  const text = (k: StationAdvanced) => JSON.stringify(Object.entries(k).sort(([x], [y]) => (x < y ? -1 : 1)));
  return text(a) === text(b);
};

/** What the node has for timeslot 2 by itself. */
const autoTwo = (rows: readonly EncoderRow[], one: string): string => valueOfPort(rows, otherPort(rows, portOfValue(rows, one))) || SAME;

/** The choice on a list that was read again, whose rows are new ones: by port. */
export function moveChoice(c: Choice, from: readonly EncoderRow[], to: readonly EncoderRow[]): Choice {
  const m = (v: string) => (v === SERVER || v === SAME || v === NONE ? v : valueOfPort(to, portOfValue(from, v)));
  return { ...c, one: m(c.one), two: m(c.two) };
}

const badPort = (p: string) => !/^\d+$/.test(p.trim()) || Number(p) < 1 || Number(p) > 65535;
/** What is wrong with an address; `slot`: " for timeslot 1", or nothing. */
function serverError(text: string, slot: string): string {
  const s = parseServer(text);
  if (!s.host.trim()) return `Enter the address of the AMBE server${slot}.`;
  if (!validHost(s.host)) return `The address${slot} is a host name or an IP address, without spaces or "/".`;
  return s.port && badPort(s.port) ? `The port${slot} must be 1 to 65535.` : '';
}
/** Both timeslots have an AMBE server of their own, and it is the same one. The page takes no such address: that is sharing. */
export const sameAddress = (c: Choice): boolean => c.one === SERVER && c.two === SERVER && !!c.server.trim() && sameServer(c.server, c.server2);
/** What keeps the choice from being saved. `both`: both timeslots are in use. */
export function choiceError(c: Choice, rows: readonly EncoderRow[], both: boolean): string {
  const gone = (v: string) => v !== SERVER && v !== NONE && v !== SAME && !portOfValue(rows, v), slot = (n: number) => (both ? ` for timeslot ${n}` : '');
  // A node without any may stay so while the list is edited: the page says that it has none.
  if (channels(rows).length && gone(c.one)) return both ? 'Choose the vocoder for timeslot 1.' : 'Choose the vocoder of this node.';
  if (both && gone(c.two)) return 'Choose the vocoder for timeslot 2.';
  const e = (c.one === SERVER && serverError(c.server, slot(1))) || (both && c.two === SERVER && serverError(c.server2, slot(2))) || '';
  if (e || !both || !sameAddress(c)) return e;
  return 'Both timeslots have the same address. Enter another one for timeslot 2, or let it share.';
}

// ---- What the page asks: software, a stick, an AMBE server or none, for each timeslot if both are in use.

export const SOFTWARE = 'software';
/** The kind of a stick, by its serial port. */
export const stickKind = (device: string): string => `stick:${device}`;
export interface StickOption { kind: string; device: string; label: string; here: boolean; row?: EncoderRow }

/** The name of a serial port in short: ttyUSB0, or of a stick that is not plugged in what it calls itself. */
const shortDevice = (path: string, devices: readonly AmbeDevice[]): string => {
  const d = devices.find((x) => x.path === path);
  return /\((tty\w+)\)$/.exec(d?.name ?? '')?.[1] ?? path.split('/').at(-1)!.replace(/^usb-(.*?)(-if\d+.*)?$/, '$1').replaceAll('_', ' ');
};
/** The sticks to choose from: those in the list, and those that are plugged in and that the node does not need itself. */
export function stickOptions(rows: readonly EncoderRow[], devices: readonly AmbeDevice[], uses: Record<string, string>, status: readonly AmbeEncoderStatus[]): StickOption[] {
  const listed = rows.filter((r) => r.type === 'stick').map((row) => ({ device: row.device ?? '', row }));
  const all: { device: string; row?: EncoderRow }[] = [...listed, ...devices.filter((d) => d.stick && !uses[d.path] && !listed.some((l) => l.device === d.path)).map((d) => ({ device: d.path }))];
  const place = (x: { device: string }) => { const i = devices.findIndex((d) => d.path === x.device); return i < 0 ? devices.length : i; };
  return all.sort((a, b) => place(a) - place(b)).map(({ device, row }) => {
    const chip = row && statusOf(row, status).find((s) => s.chip)?.chip, auto = device === AUTO_DEVICE;
    const name = all.length > 1 && !auto ? `USB stick ${shortDevice(device, devices)}` : 'USB stick';
    return { kind: stickKind(device), device, label: chip ? `${name}, ${chip.split(' ')[0]}` : name, here: auto || devices.some((d) => d.path === device), ...(row ? { row } : {}) };
  });
}
/** The serial ports a stick may be on that does not look like one. */
export const otherDevices = (rows: readonly EncoderRow[], devices: readonly AmbeDevice[], uses: Record<string, string>): AmbeDevice[] =>
  devices.filter((d) => !d.stick && !uses[d.path] && !rows.some((r) => r.type === 'stick' && r.device === d.path));

const isKind = (r: EncoderRow, kind: string): boolean => (r.type === 'stick' ? stickKind(r.device ?? '') : SOFTWARE) === kind;
/** The kind of a choice: SOFTWARE, a stick's, or SERVER, NONE, SAME and '' as they are. */
export function kindOf(rows: readonly EncoderRow[], value: string): string {
  if (!value || value === SERVER || value === NONE || value === SAME) return value;
  const r = rows.find((x) => String(x.key) === value.split(':')[0]);
  return r ? (r.type === 'stick' ? stickKind(r.device ?? '') : SOFTWARE) : '';
}

/** The list without what the last choice did to it. */
export const undo = (rows: readonly EncoderRow[]): EncoderRow[] =>
  rows.filter((r) => !r.auto).map(({ from, ...r }) => (from === undefined ? r : { ...r, port: from }));
/** The list with a stick on `device`. It gets the first port that no other stick has, so that the usual one is a stick's; software gives way. */
export function addStick(rows: readonly EncoderRow[], device: string, auto = false): EncoderRow[] {
  const out = [...rows], theirs = new Set(rows.filter((r) => r.type === 'stick').flatMap(portsOf));
  let port = FIRST_PORT;
  while (theirs.has(port)) port++;
  out.push({ ...toRow({ name: nextName(out, 'stick'), type: 'stick', port, device }, false), ...(auto ? { auto } : {}) });
  return out.map((r) => (r.type === 'software' && r.port === port ? { ...r, port: nextPort(out), from: r.from ?? r.port } : r));
}
export function addSoftware(rows: readonly EncoderRow[], auto = false): EncoderRow[] {
  return [...rows, { ...toRow({ name: nextName(rows, 'software'), type: 'software', port: nextPort(rows) }, false), ...(auto ? { auto } : {}) }];
}

export interface Picked { rows: EncoderRow[]; choice: Choice }
/** The first channel of a kind that is not `not`; the list gets a vocoder for it if there is none. */
function slotOf(rows: EncoderRow[], kind: string, not = ''): { rows: EncoderRow[]; value: string } {
  const find = (l: EncoderRow[]) => l.filter((r) => isKind(r, kind)).flatMap((r) => portsOf(r).map((_, n) => slotValue(r, n))).find((v) => v !== not);
  const had = find(rows);
  if (had) return { rows, value: had };
  if (rows.length >= MAX_ENCODERS || (kind !== SOFTWARE && rows.some((r) => isKind(r, kind)))) return { rows, value: SAME };
  const next = kind === SOFTWARE ? addSoftware(rows, true) : addStick(rows, kind.slice(stickKind('').length), true);
  return { rows: next, value: find(next)! };
}
/** The owner chooses a kind for a node with one timeslot in use. */
export function pick(p: Picked, kind: string): Picked {
  const base = undo(p.rows), c = p.choice;
  if (kind === NONE || kind === SERVER) return { rows: base, choice: { ...c, one: kind, two: kind === NONE ? NONE : SAME } };
  const { rows, value: one } = slotOf(base, kind);
  return { rows, choice: { ...c, one, two: autoTwo(rows, one) } };
}
/** The kinds of both timeslots. */
export const kindsOf = (p: Picked): [string, string] => [kindOf(p.rows, p.choice.one), kindOf(p.rows, p.choice.two)];
/** The owner chooses a kind for one of two timeslots. The other one keeps what it uses: what both shared stays with timeslot 2 when timeslot 1 takes
 * something else, and a stick with one channel is shared once both want it. */
export function pickSlot(p: Picked, slot: 1 | 2, kind: string): Picked {
  const c = { ...p.choice }, [was1, was2] = kindsOf(p), local = (k: string) => !!k && k !== SERVER && k !== NONE && k !== SAME;
  let rows = undo(p.rows), other = slot === 1 ? was2 : was1, had = slot === 1 ? c.two : c.one;
  if (slot === 1 && was2 === SAME && kind !== was1) {
    if (local(was1) || was1 === SERVER) { other = was1; had = c.one; if (was1 === SERVER) c.server2 = c.server; }
    else if (kind === SOFTWARE || kind === NONE) other = kind;
  }
  // One that the list lost with the last choice is made again, timeslot 1's first.
  let keep = local(other) ? (portOfValue(rows, had) ? had : '') : other, mine = kind;
  const again = local(other) && !keep;
  if (again && slot === 2) ({ rows, value: keep } = slotOf(rows, other));
  if (local(kind)) ({ rows, value: mine } = slotOf(rows, kind, keep));
  if (again && slot === 1) ({ rows, value: keep } = slotOf(rows, other, mine));
  if (slot === 2) return { rows, choice: { ...c, one: keep, two: mine } };
  if (mine === SAME) return { rows, choice: { ...c, one: portOfValue(rows, keep) ? keep : '', two: SAME } };
  return { rows, choice: { ...c, one: mine, two: keep } };
}
/** A row goes: the node chooses again if it used that one. */
export function removeRow(p: Picked, key: number): Picked {
  const rows = p.rows.filter((r) => r.key !== key), gone = (v: string) => v.split(':')[0] === String(key), c = p.choice;
  return { rows, choice: { ...c, one: gone(c.one) ? '' : c.one, two: gone(c.two) ? SAME : c.two } };
}
/** The station's settings as the page shows them: a node whose owner wanted no vocoder installed, and that has none, uses none. */
export function shownStation(a: StationAdvanced, rows: readonly EncoderRow[], installed: boolean | undefined): StationAdvanced {
  return a.noVocoder && installed === false && kindOf(rows, choiceOf(a, rows).one) === SOFTWARE ? { vocoder: 'none' } : a;
}

/** What another node enters to use this computer's vocoders: one that this node leaves free if there is one, sticks before software. '' when there is none. */
export function addressForOthers(rows: readonly EncoderRow[], c: Choice | undefined, both: boolean, installed: boolean, host: string): string {
  const mine = new Set(c ? [portOfValue(rows, c.one), ...(both ? [portOfValue(rows, c.two)] : [])] : []);
  const all = rows.filter((r) => r.type === 'stick' || installed).flatMap((r) => portsOf(r).map((port) => ({ port, rank: (mine.has(port) ? 2 : 0) + Number(r.type === 'software') })));
  const best = all.sort((a, b) => a.rank - b.rank || a.port - b.port)[0];
  return best ? shortServer(host, best.port) : '';
}

/** Whether a real chip codes a call of the tile's timeslot now; 0 is the one tile of a node, or a call on no timeslot. */
export const chipOn = (nv: Pick<NodeVocoder, 'chipOn'> | undefined, slot: number): boolean => !!nv?.chipOn?.some((s) => !s || !slot || s === slot);

// ---- The quick set-up: the software vocoders the node lacks, one for each call it codes at the same time.

export const vocodersNeeded = (nv: Pick<NodeVocoder, 'twoSlots'> | undefined): number => (nv?.twoSlots ? 2 : 1);

/** What the quick set-up saves: a timeslot without a vocoder, or that only shares one because there was no other, gets a software one. What was chosen
 * and is there stays. */
export function quickSetUp(saved: StationAdvanced, encoders: readonly AmbeEncoder[], both: boolean): { encoders: EncoderRow[]; keys: StationAdvanced } {
  const a: StationAdvanced = saved.vocoder === 'none' && choiceOf(saved, []).two === NONE ? {} : saved, rows = encoders.map((e) => toRow(e));
  let p: Picked = { rows, choice: choiceOf(a, rows) };
  if (!p.choice.one) p = both ? pickSlot(p, 1, SOFTWARE) : pick(p, SOFTWARE);
  if (both && (!p.choice.two || (p.choice.two === SAME && a.vocoder2 !== 'same' && p.choice.one !== SERVER))) p = pickSlot(p, 2, SOFTWARE);
  return { encoders: p.rows, keys: choiceKeys(p.choice, p.rows) };
}
