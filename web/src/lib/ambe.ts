// The AMBE card's logic: the encoder list as it is edited and saved, the next free port and name, which ports the two
// timeslots use, the status of a row, and the address of another AMBE server.
import type { AmbeDevice, AmbeEncoder, AmbeEncoderStatus, AmbeSettings, StationAdvanced } from './types';

export const FIRST_PORT = 2460, MIN_PORT = 1024, MAX_ENCODERS = 16, MAX_IDLE = 3600, CHANNELS = 3;
export const AMBE_BAUDS = [230400, 460800, 921600];
export const AUTO_DEVICE = 'auto';

/** A row of the list being edited. `key` keeps the row apart from the others and `was` is its saved name (its status is found by it). */
export type EncoderRow = AmbeEncoder & { key: number; was?: string };

let keys = 0;
export const toRow = (e: AmbeEncoder, saved = true): EncoderRow => ({ ...e, key: ++keys, ...(saved ? { was: e.name } : {}) });

/** The settings as they are saved: only what the type of each encoder uses, empty values left out. */
export function toSettings(share: boolean, idle: number, rows: readonly AmbeEncoder[]): AmbeSettings {
  return {
    share: !!share, idle,
    encoders: rows.map((r) => ({
      name: r.name.trim(), type: r.type, port: r.port,
      ...(r.type === 'stick' ? { device: r.device ?? '', ...(r.baud ? { baud: r.baud } : {}), ...(r.split ? { split: true } : {}) } : {}),
    })),
  };
}
const same = (a: AmbeSettings) => JSON.stringify(toSettings(a.share, a.idle, a.encoders ?? []));
export const sameSettings = (a: AmbeSettings, b: AmbeSettings) => same(a) === same(b);

/** The UDP ports of one encoder: a split stick takes three. */
export const portsOf = (e: Pick<AmbeEncoder, 'port' | 'split' | 'type'>): number[] =>
  e.type === 'stick' && e.split ? Array.from({ length: CHANNELS }, (_, i) => e.port + i) : [e.port];

/** The ports of all encoders, each once, in the order of the list (as the node takes them: the first two are its timeslots'). */
export const channels = (list: readonly AmbeEncoder[]): number[] => [...new Set(list.flatMap(portsOf))];

/** "Timeslot 1", "Timeslot 2", both, or '' for an encoder the node does not use by itself. */
export function timeslotLabel(list: readonly AmbeEncoder[], index: number): string {
  const ch = channels(list), e = list[index];
  if (!e) return '';
  const mine = portsOf(e);
  if (ch.length === 1) return mine.includes(ch[0]!) ? 'Timeslots 1 and 2' : '';
  // Encoders on one port share its clients: each of them serves that timeslot.
  const slots = [1, 2].filter((n) => mine.includes(ch[n - 1]!));
  return slots.length === 2 ? 'Timeslots 1 and 2' : slots.length ? `Timeslot ${slots[0]}` : '';
}

export function nextPort(list: readonly AmbeEncoder[]): number {
  const used = new Set(list.flatMap(portsOf));
  let p = FIRST_PORT;
  while (used.has(p)) p++;
  return p;
}

export function nextName(list: readonly AmbeEncoder[], type: AmbeEncoder['type']): string {
  const word = type === 'stick' ? 'Stick' : 'Encoder', names = new Set(list.map((e) => e.name.trim()));
  let n = 1;
  while (names.has(`${word} ${n}`)) n++;
  return `${word} ${n}`;
}

/** The port a new stick starts with: the first free stick, else "find it" where that is allowed, else none chosen. */
export function freeDevice(list: readonly AmbeEncoder[], devices: readonly AmbeDevice[], uses: Record<string, string>, mayFind: boolean): string {
  const taken = new Set(list.map((e) => e.device));
  return devices.find((d) => d.stick && !uses[d.path] && !taken.has(d.path))?.path ?? (mayFind ? AUTO_DEVICE : '');
}

export function newEncoder(list: readonly AmbeEncoder[], type: AmbeEncoder['type'], device = ''): AmbeEncoder {
  return { name: nextName(list, type), type, port: nextPort(list), ...(type === 'stick' ? { device } : {}) };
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
export function settingsError(idle: number, rows: readonly AmbeEncoder[]): string {
  if (!Number.isInteger(idle) || idle < 1 || idle > MAX_IDLE) return `The idle time must be 1 to ${MAX_IDLE} seconds.`;
  const names = new Set<string>();
  for (const [i, r] of rows.entries()) {
    const name = r.name.trim();
    if (!name) return `Encoder ${i + 1} needs a name.`;
    if (names.has(name)) return `Two encoders are called "${name}".`;
    names.add(name);
    if (!Number.isInteger(r.port) || r.port < MIN_PORT || portsOf(r).some((p) => p > 65535)) return `${name}: the port must be ${MIN_PORT} to 65535.`;
    if (r.type === 'stick' && !r.device) return `Choose the serial port of ${name}.`;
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

export interface Choice { kind: '' | 'server'; host: string; port: string; port2: string; noVocoder: boolean }

/** The saved station's choice; "usb" (old versions) is this computer. */
export function choiceOf(a: StationAdvanced): Choice {
  const kind = a.vocoder === 'server' ? 'server' : '';
  const s = parseServer(a.ambeServer);
  return { kind, host: kind ? s.host : '', port: (kind && s.port) || String(FIRST_PORT), port2: kind && a.ambePort2 ? String(a.ambePort2) : '', noVocoder: !!a.noVocoder };
}
/** The choice changes to `kind`; a server chosen anew starts with a port for each timeslot. */
export function chooseKind(c: Choice, kind: Choice['kind'], saved: Choice): Choice {
  const fresh = kind === 'server' && saved.kind !== 'server' && !c.host && !c.port2;
  return { ...c, kind, ...(fresh ? { port2: String(FIRST_PORT + 1) } : {}) };
}
/** The station.advanced keys of a choice. */
export function choiceKeys(c: Choice): StationAdvanced {
  if (c.kind !== 'server') return c.noVocoder ? { noVocoder: true } : {};
  const port2 = Number(c.port2.trim() || 0);
  return { vocoder: 'server', ...(c.host.trim() ? { ambeServer: formatServer(c.host, c.port) } : {}), ...(port2 ? { ambePort2: port2 } : {}) };
}
export const sameChoice = (a: Choice, b: Choice) => JSON.stringify(choiceKeys(a)) === JSON.stringify(choiceKeys(b));

const badPort = (p: string) => !/^\d+$/.test(p.trim()) || Number(p) < 1 || Number(p) > 65535;
export function choiceError(c: Choice): string {
  if (c.kind !== 'server') return '';
  if (!c.host.trim()) return 'Enter the address of the AMBE server.';
  if (!validHost(c.host)) return 'The address is a host name or an IP address, without spaces or "/".';
  if (c.port.trim() && badPort(c.port)) return 'The port for timeslot 1 must be 1 to 65535.';
  if (c.port2.trim() && badPort(c.port2)) return 'The port for timeslot 2 must be 1 to 65535, or empty.';
  return '';
}
