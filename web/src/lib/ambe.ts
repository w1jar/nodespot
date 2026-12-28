// The Vocoders page's logic: this computer's vocoders as they are edited and saved, the next free port and name, the status of a row, which vocoder
// each timeslot of the node uses, and what the quick set-up makes.
import type { AmbeDevice, AmbeEncoder, AmbeEncoderStatus, AmbeSettings, NodeVocoder, StationAdvanced } from './types';

export const FIRST_PORT = 2460, MIN_PORT = 1024, MAX_ENCODERS = 16, MAX_IDLE = 3600, CHANNELS = 3;
export const AMBE_BAUDS = [230400, 460800, 921600];
export const AUTO_DEVICE = 'auto';

/** A row of the list being edited. `key` keeps the row apart from the others and `was` is its saved name (its status is found by it). */
export type EncoderRow = AmbeEncoder & { key: number; was?: string };

let keys = 0;
export const toRow = (e: AmbeEncoder, saved = true): EncoderRow => ({ ...e, key: ++keys, ...(saved ? { was: e.name } : {}) });

/** The settings as they are saved: only what the type of each encoder uses, empty values left out. */
export function toSettings(idle: number, rows: readonly AmbeEncoder[]): AmbeSettings {
  return {
    idle,
    encoders: rows.map((r) => ({
      name: r.name.trim(), type: r.type, port: r.port, ...(r.share ? { share: true } : {}),
      ...(r.type === 'stick' ? { device: r.device ?? '', ...(r.baud ? { baud: r.baud } : {}), ...(r.split ? { split: true } : {}) } : {}),
    })),
  };
}
const same = (a: AmbeSettings) => JSON.stringify(toSettings(a.idle, a.encoders ?? []));
export const sameSettings = (a: AmbeSettings, b: AmbeSettings) => same(a) === same(b);

/** The UDP ports of one encoder: a split stick takes three. */
export const portsOf = (e: Pick<AmbeEncoder, 'port' | 'split' | 'type'>): number[] =>
  e.type === 'stick' && e.split ? Array.from({ length: CHANNELS }, (_, i) => e.port + i) : [e.port];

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

/** The port a new stick starts with: the first free stick, else "find it" where that is allowed, else none chosen. */
export function freeDevice(list: readonly AmbeEncoder[], devices: readonly AmbeDevice[], uses: Record<string, string>, mayFind: boolean): string {
  const taken = new Set(list.map((e) => e.device));
  return devices.find((d) => d.stick && !uses[d.path] && !taken.has(d.path))?.path ?? (mayFind ? AUTO_DEVICE : '');
}

export function newEncoder(list: readonly AmbeEncoder[], type: AmbeEncoder['type'], device = '', share = false): AmbeEncoder {
  return { name: nextName(list, type), type, port: nextPort(list), ...(share ? { share } : {}), ...(type === 'stick' ? { device } : {}) };
}

export interface DeviceOption { value: string; label: string; disabled: boolean }

/** The serial port choices of one row: sticks first; a port the node or another row uses is shown but cannot be taken. */
export function deviceOptions(rows: readonly EncoderRow[], row: EncoderRow, devices: readonly AmbeDevice[], uses: Record<string, string>, mayFind: boolean): DeviceOption[] {
  const out: DeviceOption[] = [...devices].sort((a, b) => Number(b.stick) - Number(a.stick)).map((d) => {
    const by = uses[d.path] || rows.find((r) => r.key !== row.key && r.type === 'stick' && r.device === d.path)?.name;
    return { value: d.path, label: `${d.name || d.path}${d.name && d.name !== d.path ? ` (${d.path})` : ''}${by ? `, used by ${by}` : ''}`, disabled: !!by && row.device !== d.path };
  });
  const cur = row.device ?? '';
  if (mayFind || cur === AUTO_DEVICE) out.push({ value: AUTO_DEVICE, label: 'Find it automatically', disabled: false });
  if (cur && cur !== AUTO_DEVICE && !devices.some((d) => d.path === cur)) out.push({ value: cur, label: `${cur} (not found now)`, disabled: false });
  return out;
}

/** What keeps the settings from being saved, in words ('' when nothing). The server checks the rest and says so. */
export function settingsError(idle: number, rows: readonly EncoderRow[]): string {
  if (!Number.isInteger(idle) || idle < 1 || idle > MAX_IDLE) return `The idle time must be 1 to ${MAX_IDLE} seconds.`;
  const names = new Set<string>(), shared = new Map<number, EncoderRow>();
  for (const [i, r] of rows.entries()) {
    const name = r.name.trim();
    if (!name) return `Vocoder ${i + 1} needs a name.`;
    if (names.has(name)) return `Two vocoders are called "${name}".`;
    names.add(name);
    if (!Number.isInteger(r.port) || r.port < MIN_PORT || portsOf(r).some((p) => p > 65535)) return `${name}: the port must be ${MIN_PORT} to 65535.`;
    if (r.type === 'stick' && !r.device) return `Choose the serial port of ${name}.`;
    for (const p of portsOf(r)) {
      const other = shared.get(p);
      if (other && !!other.share !== !!r.share) return `${other.name.trim()} and ${name} have the same UDP port: other computers can use both or neither.`;
      shared.set(p, r);
    }
  }
  return '';
}

/** The status lines of a row: one, or one per channel of a stick. */
export const statusOf = (row: Pick<EncoderRow, 'was'>, status: readonly AmbeEncoderStatus[]): AmbeEncoderStatus[] =>
  row.was === undefined ? [] : status.filter((s) => s.name === row.was).sort((a, b) => a.channel - b.channel);

const thisComputer = (client: string) => /^(127\.|\[::1\]|::1)/.test(client);

export function statusText(s: AmbeEncoderStatus): { text: string; tone: 'ok' | 'warn' | 'muted' } {
  if (!s.ready) return s.problem ? { text: s.problem, tone: 'warn' } : { text: 'Starting…', tone: 'muted' };
  if (s.refused) return { text: 'This chip cannot do what the client asks for', tone: 'warn' };
  if (s.inUse && s.client) return { text: `In use by ${thisComputer(s.client) ? 'this computer' : s.client}`, tone: 'ok' };
  return { text: 'Ready', tone: 'ok' };
}

// ---- Another AMBE server: stored as host:port in station.advanced.ambeServer, timeslot 2's port in ambePort2.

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
/** The web page of nodespot on that host: on the port this page has, as far as that is a plain one (`here`, the page's location), else on 8080. */
export function serverPage(host: string, here: { protocol: string; port: string }): string {
  if (!validHost(host)) return '';
  const port = here.protocol === 'http:' ? here.port : '8080';
  return `http://${bracket(host.trim())}${port ? `:${port}` : ''}/`;
}

// ---- Which vocoder the node uses for timeslot 1 (or for everything) and for timeslot 2 (while both are in use: Split, a duplex hat).

export const SERVER = 'server', SAME = 'same', NONE = 'none';
/** A menu's value: SERVER, NONE (the whole node uses none), SAME (timeslot 2 only), a vocoder of this computer (slotValue), or '' for none. */
export interface Choice { one: string; two: string; host: string; port: string; port2: string; noVocoder: boolean }

/** Channel `n` of a row, as a menu's value. It stays the same while the row's port is edited. */
export const slotValue = (row: Pick<EncoderRow, 'key'>, n = 0): string => `${row.key}:${n}`;
export interface SlotOption { value: string; label: string }
/** This computer's vocoders as menu options: one per channel of a stick with a port for each. */
export const localOptions = (rows: readonly EncoderRow[]): SlotOption[] => rows.flatMap((r, i) => {
  const name = r.name.trim() || `Vocoder ${i + 1}`, ports = portsOf(r);
  return ports.map((_, n) => ({ value: slotValue(r, n), label: ports.length > 1 ? `${name}, channel ${n + 1}` : name }));
});
/** The UDP port of a menu's value, 0 if it is not one of this computer's vocoders (any more). */
export function portOfValue(rows: readonly EncoderRow[], value: string): number {
  const [key, n] = value.split(':'), r = rows.find((x) => String(x.key) === key);
  return (r && portsOf(r)[Number(n)]) || 0;
}
export function valueOfPort(rows: readonly EncoderRow[], port: number): string {
  for (const r of rows) { const n = portsOf(r).indexOf(port); if (n >= 0) return slotValue(r, n); }
  return '';
}
/** The ports of the vocoders for this node itself. The shared ones are for other computers: the node uses one only if it was chosen. */
const own = (rows: readonly EncoderRow[]): number[] => channels(rows.filter((r) => !r.share));
/** The port a timeslot has if the settings do not say: the first own one that is not `port`, 0 for none (as Engine.encoderPlaces). */
const otherPort = (rows: readonly EncoderRow[], port: number): number => own(rows).find((p) => p !== port) ?? 0;

/** The saved station's choice; "usb" (old versions) is this computer. `rows` are the saved vocoders. */
export function choiceOf(a: StationAdvanced, rows: readonly EncoderRow[]): Choice {
  if (a.vocoder === 'none') return { one: NONE, two: SAME, host: '', port: String(FIRST_PORT), port2: String(FIRST_PORT), noVocoder: !!a.noVocoder };
  const remote = a.vocoder === 'server', remote2 = a.vocoder2 === 'server' || (!a.vocoder2 && remote);
  const s = remote || remote2 ? parseServer(a.ambeServer) : { host: '', port: '' };
  const port = s.port || String(FIRST_PORT), port1 = a.ambeLocal || otherPort(rows, 0);
  let two = SAME;
  if (remote2) { if (!remote || (a.ambePort2 && String(a.ambePort2) !== port)) two = SERVER; }
  else if (a.vocoder2 === 'local') two = valueOfPort(rows, a.ambeLocal2 ?? 0);
  else if (!a.vocoder2) two = valueOfPort(rows, otherPort(rows, port1)) || SAME;
  const one = remote ? SERVER : valueOfPort(rows, port1);
  return { one, two: two === one && one !== SERVER ? SAME : two, host: s.host, port, port2: String(a.ambePort2 || (remote ? FIRST_PORT + 1 : port)), noVocoder: !!a.noVocoder };
}

/** The station.advanced keys of a choice; what the node does by itself is left out, so that they name a port only where they must. */
export function choiceKeys(c: Choice, rows: readonly EncoderRow[]): StationAdvanced {
  const out: StationAdvanced = c.noVocoder ? { noVocoder: true } : {};
  if (c.one === NONE) return { ...out, vocoder: 'none' };
  const remote = c.one === SERVER, remote2 = c.two === SERVER, port1 = remote ? 0 : portOfValue(rows, c.one), port2 = Number(c.port2.trim() || 0);
  if (remote) out.vocoder = 'server';
  else if (port1 && port1 !== otherPort(rows, 0)) out.ambeLocal = port1;
  if ((remote || remote2) && c.host.trim()) out.ambeServer = formatServer(c.host, remote ? c.port : c.port2);
  if (remote2) {
    if (!remote) out.vocoder2 = 'server';
    else if (port2) out.ambePort2 = port2;
  } else if (c.two === SAME) {
    if (!remote && otherPort(rows, port1)) out.vocoder2 = 'same';
  } else {
    const p = portOfValue(rows, c.two);
    if (p && (remote || p !== otherPort(rows, port1))) { out.vocoder2 = 'local'; out.ambeLocal2 = p; }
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

// Two timeslots on another server are two vocoders of it, so two ports.
const twoPorts = (c: Choice): Choice => (c.one === SERVER && c.two === SERVER && c.port.trim() === c.port2.trim() ? { ...c, port2: String((Number(c.port) || FIRST_PORT) + 1) } : c);
/** Timeslot 1 (or the whole node) changes to `value`. Timeslot 2 does not end up with the same vocoder by that: it takes the one that is free now. */
export function chooseOne(c: Choice, value: string, rows: readonly EncoderRow[], both: boolean): Choice {
  if (value === NONE) return { ...c, one: NONE, two: SAME };
  const next = { ...c, one: value };
  // One menu: timeslot 2 is not in use, and goes with it.
  if (!both) return { ...next, two: value === SERVER ? SAME : valueOfPort(rows, otherPort(rows, portOfValue(rows, value))) || SAME };
  // The one it had is not handed on to timeslot 2 if it is for other computers.
  if (value !== SERVER && c.two === value) return { ...next, two: own(rows).includes(portOfValue(rows, c.one)) ? c.one : valueOfPort(rows, otherPort(rows, portOfValue(rows, value))) || SAME };
  if (c.one === NONE && value !== SERVER) return { ...next, two: valueOfPort(rows, otherPort(rows, portOfValue(rows, value))) || SAME };
  return twoPorts(next);
}
export const chooseTwo = (c: Choice, value: string): Choice => twoPorts({ ...c, two: value === c.one && value !== SERVER ? SAME : value });

/** The list changed from `before` to `after` (one was added or removed, a stick split, one shared or not): a timeslot whose vocoder is gone, or is now
 * for other computers, takes another that is this node's own, and timeslot 2 takes the second one of a list that had only one. */
export function followList(c: Choice, before: readonly EncoderRow[], after: readonly EncoderRow[], both = true): Choice {
  // What the node does by itself it goes on doing by itself.
  const keys = choiceKeys(c, before);
  if (!keys.vocoder && !keys.ambeLocal && !keys.vocoder2) { const auto = choiceOf({}, after); return { ...c, one: auto.one, two: auto.two }; }
  const theirs = (rows: readonly EncoderRow[], v: string) => !!rows.find((r) => String(r.key) === v.split(':')[0])?.share;
  const ok = (v: string) => v === SERVER || v === NONE || (!!portOfValue(after, v) && (!theirs(after, v) || theirs(before, v)));
  const free = (port: number) => valueOfPort(after, otherPort(after, port));
  let { one, two } = c;
  if (!both && !ok(one)) return chooseOne(c, free(0), after, false);
  if (!ok(one)) {
    one = free(two === SERVER || two === SAME ? 0 : portOfValue(after, two)) || (two !== SERVER && two !== SAME && ok(two) ? two : '');
    if (one === two) two = SAME;
  }
  const port = portOfValue(after, one);
  if (two === SAME) { if (port && !otherPort(before, portOfValue(before, c.one))) two = free(port) || SAME; }
  else if (!ok(two)) two = free(port) || SAME;
  return { ...c, one, two };
}
/** The choice on a list that was read again, whose rows are new ones: by port. */
export function moveChoice(c: Choice, from: readonly EncoderRow[], to: readonly EncoderRow[]): Choice {
  const m = (v: string) => (v === SERVER || v === SAME || v === NONE ? v : valueOfPort(to, portOfValue(from, v)));
  return { ...c, one: m(c.one), two: m(c.two) };
}

const badPort = (p: string) => !/^\d+$/.test(p.trim()) || Number(p) < 1 || Number(p) > 65535;
/** What keeps the choice from being saved. `both`: timeslot 2 has a menu of its own. */
export function choiceError(c: Choice, rows: readonly EncoderRow[], both: boolean): string {
  if (c.one === NONE) return '';
  const two = both && c.two !== SAME;
  // Without one of its own the node may stay without: the page says so.
  if (otherPort(rows, 0) && c.one !== SERVER && !portOfValue(rows, c.one)) return both ? 'Choose the vocoder for timeslot 1.' : 'Choose the vocoder of this node.';
  if (two && c.two !== SERVER && !portOfValue(rows, c.two)) return 'Choose the vocoder for timeslot 2.';
  if (c.one !== SERVER && c.two !== SERVER) return '';
  if (!c.host.trim()) return 'Enter the address of the AMBE server.';
  if (!validHost(c.host)) return 'The address is a host name or an IP address, without spaces or "/".';
  if (c.one === SERVER && c.port.trim() && badPort(c.port)) return both ? 'The port for timeslot 1 must be 1 to 65535.' : 'The port must be 1 to 65535.';
  if (c.two === SERVER && badPort(c.port2)) return 'The port for timeslot 2 must be 1 to 65535.';
  return '';
}

/** Which timeslots of the node use a vocoder of this computer: "This node", "This node, timeslot 1", or '' when none does. */
export function usedBy(rows: readonly EncoderRow[], row: EncoderRow, c: Choice, both: boolean): string {
  const mine = portsOf(row), has = (v: string) => mine.includes(portOfValue(rows, v));
  const one = has(c.one), two = both && (c.two === SAME ? one : has(c.two));
  if (!one && !two) return '';
  return !both || (one && two) ? 'This node' : `This node, timeslot ${one ? 1 : 2}`;
}

// ---- The quick set-up: software vocoders, one for each call this node codes at the same time.

export const vocodersNeeded = (nv: Pick<NodeVocoder, 'twoSlots'> | undefined): number => (nv?.twoSlots ? 2 : 1);

/** The list with `need` software vocoders of the node's own. The two of a new computer that nobody changed become as many; all others stay. */
export function quickRows(rows: readonly EncoderRow[], need: number): EncoderRow[] {
  const isNew = rows.length === 2 && rows.every((r, i) => r.type === 'software' && r.name === `Vocoder ${i + 1}` && r.port === FIRST_PORT + i && !r.share);
  const out = isNew && need > 0 ? rows.slice(0, need) : [...rows];
  while (out.length < MAX_ENCODERS && out.filter((r) => r.type === 'software' && !r.share).length < need) out.push(toRow(newEncoder(out, 'software'), false));
  return out;
}
/** What the quick set-up saves: a timeslot without a vocoder, or that only shares one because there was no other, gets a software one. What was chosen
 * and is there stays. */
export function quickSetUp(saved: StationAdvanced, encoders: readonly AmbeEncoder[], twoSlots: boolean): { encoders: EncoderRow[]; keys: StationAdvanced } {
  const a: StationAdvanced = saved.vocoder === 'none' ? {} : saved;
  const rows = encoders.map((e) => toRow(e)), c = choiceOf(a, rows);
  // Timeslot 2 shares the one of timeslot 1 because the owner said so, or because an AMBE server has only one.
  const both = twoSlots && a.vocoder2 !== 'same' && !(c.one === SERVER && c.two === SAME);
  const other = (v: string) => v === SERVER || rows.some((r) => r.type === 'stick' && portsOf(r).includes(portOfValue(rows, v)));
  const list = quickRows(rows, 1 + Number(both) - Number(other(c.one)) - Number(both && other(c.two)));
  const soft = list.filter((r) => r.type === 'software' && !r.share).map((r) => slotValue(r)), ok = (v: string) => v === SERVER || !!portOfValue(list, v);
  const one = ok(c.one) ? c.one : soft.find((v) => v !== c.two) ?? '';
  const two = c.two !== SAME && ok(c.two) ? c.two : (both && soft.find((v) => v !== one)) || SAME;
  return { encoders: list, keys: choiceKeys({ ...c, one, two, noVocoder: false }, list) };
}
