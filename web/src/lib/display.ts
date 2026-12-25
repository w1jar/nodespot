// The display (station.display): a small I2C OLED or a Nextion screen: the settings form, what to save, and the words for its status. Pure functions;
// DisplayCard.svelte and NextionPages.svelte use them.
import { isMMDVM, mmdvmForm } from './mmdvm.ts';
import type { DisplayConfig, DisplayStatus, I2CDeviceCheck, I2CPrepareResult, ModemInfo, NextionConfig, NextionPage, Station } from './types';

export interface Choice { value: string; label: string; help?: string }

export const DISPLAY_CONTROLLERS: Choice[] = [
  { value: 'ssd1306', label: 'SSD1306', help: 'The 0.96 inch display (128x64), on most MMDVM hats.' },
  { value: 'sh1106', label: 'SH1106', help: 'The 1.3 inch display. If the picture is shifted by two pixels or garbled, switch the chip.' },
];
export const DISPLAY_ADDRESSES = ['0x3c', '0x3d'];
export const DISPLAY_BRIGHTNESS: Choice[] = [
  { value: 'low', label: 'Low' }, { value: 'medium', label: 'Medium' }, { value: 'high', label: 'High' },
];
export const DISPLAY_IDLE_ACTIONS: Choice[] = [
  { value: 'dim', label: 'Dim' }, { value: 'blank', label: 'Turn off' },
];
export const DISPLAY_TYPES: Choice[] = [
  { value: 'oled', label: 'Small OLED (I2C)', help: 'The 128x64 display on many MMDVM hats.' },
  { value: 'nextion', label: 'Nextion screen (serial)', help: 'A color touch screen with a layout you flash yourself. Not tested on hardware yet.' },
];
export const NEXTION_LAYOUTS: Choice[] = [
  { value: 'standard', label: 'G4KLX', help: "MMDVMHost's original layout." },
  { value: 'l2', label: 'ON7LDS L2', help: "Also shows the caller's name (talker alias)." },
  { value: 'l3', label: 'ON7LDS L3', help: "Also shows the caller's details, and sends the status numbers the screen's scripts use. Most DIY screens are made for it." },
  { value: 'l3hs', label: 'ON7LDS L3 HS', help: 'The L3 layout at 115200 baud.' },
  { value: 'n5nzz', label: 'N5NZZ', help: "N5NZZ's L3 screen." },
];
/** The speed the L3 HS layout always runs at, whatever the baud setting. */
export const NEXTION_L3HS_BAUD = 115200;
/** True for the layouts driven as ON7LDS L3. */
export const isL3 = (layout: string | undefined): boolean => layout === 'l3' || layout === 'l3hs' || layout === 'n5nzz';
/** A saved layout as the node reads it (trimmed, lower case); 'standard' when unknown or unset. */
export const nextionLayoutOf = (v: string | undefined): string => {
  const t = (v ?? '').trim().toLowerCase();
  return NEXTION_LAYOUTS.some((c) => c.value === t) ? t : 'standard';
};
/** A layout's name; the value itself when unknown. */
export const nextionLayoutLabel = (value: string | undefined): string => NEXTION_LAYOUTS.find((c) => c.value === value)?.label ?? value ?? '';
export const NEXTION_BAUDS = [2400, 4800, 9600, 19200, 38400, 57600, 115200];
export const NEXTION_PORTS = ['/dev/ttyAMA0', '/dev/ttyS0', '/dev/serial0', '/dev/ttyUSB0'];
export const NEXTION_MODEM_PORT = 'modem';
export const DEFAULT_NEXTION_BAUD = 9600;
export const DEFAULT_NEXTION_BRIGHTNESS = 50;
export const DEFAULT_NEXTION_IDLE_BRIGHTNESS = 20;
export const DEFAULT_NEXTION_HANG_SECONDS = 20;
export const DEFAULT_DISPLAY_BUS = 1;
export const MAX_DISPLAY_BUS = 31;
export const MAX_IDLE_MINUTES = 1440;

/** The settings as the form edits them: every field has a value; bus and idle minutes are empty while typing. */
export interface NextionForm {
  port: string; baud: number; brightness: number | ''; idleBrightness: number | ''; hangSeconds: number | ''; clock: boolean;
}
export interface DisplayForm {
  type: string; nextion: NextionForm;
  enabled: boolean; controller: string; bus: number | ''; address: string; rotate180: boolean;
  brightness: string; invert: boolean; idleMinutes: number | ''; idleAction: string;
}

const oneOf = (v: string | undefined, list: string[], def: string) => {
  const t = (v ?? '').trim().toLowerCase();
  return list.includes(t) ? t : def;
};
const values = (c: Choice[]) => c.map((x) => x.value);

/** The Nextion form for a saved config. */
export function nextionForm(n: NextionConfig | undefined): NextionForm {
  return {
    port: (n?.port ?? '').trim(),
    baud: NEXTION_BAUDS.includes(n?.baud ?? 0) ? n!.baud! : DEFAULT_NEXTION_BAUD,
    brightness: n?.brightness ?? DEFAULT_NEXTION_BRIGHTNESS,
    idleBrightness: n?.idleBrightness ?? DEFAULT_NEXTION_IDLE_BRIGHTNESS,
    hangSeconds: n?.hangSeconds ?? DEFAULT_NEXTION_HANG_SECONDS,
    clock: n?.clock ?? true,
  };
}

/** The form for a saved config; unset values show their defaults. */
export function displayForm(c: DisplayConfig | undefined): DisplayForm {
  return {
    type: oneOf(c?.type, values(DISPLAY_TYPES), 'oled'),
    nextion: nextionForm(c?.nextion),
    enabled: !!c?.enabled,
    controller: oneOf(c?.controller, values(DISPLAY_CONTROLLERS), 'ssd1306'),
    bus: c?.bus ?? DEFAULT_DISPLAY_BUS,
    address: oneOf(c?.address, DISPLAY_ADDRESSES, '0x3c'),
    rotate180: !!c?.rotate180,
    brightness: oneOf(c?.brightness, values(DISPLAY_BRIGHTNESS), 'medium'),
    invert: !!c?.invert,
    idleMinutes: c?.idleMinutes ?? 0,
    idleAction: oneOf(c?.idleAction, values(DISPLAY_IDLE_ACTIONS), 'dim'),
  };
}

/** What is wrong with the form, in plain words; empty when it can be saved. */
export function displayError(f: DisplayForm): string {
  if (f.type === 'nextion') return nextionError(f);
  if (f.bus === '' || !Number.isInteger(f.bus) || f.bus < 0 || f.bus > MAX_DISPLAY_BUS) return `The I2C bus must be a whole number from 0 to ${MAX_DISPLAY_BUS} (1 on most Pis).`;
  if (!values(DISPLAY_CONTROLLERS).includes(f.controller)) return 'Pick the display chip.';
  if (!DISPLAY_ADDRESSES.includes(f.address)) return 'The address must be 0x3c or 0x3d.';
  if (f.idleMinutes !== '' && (!Number.isInteger(f.idleMinutes) || f.idleMinutes < 0 || f.idleMinutes > MAX_IDLE_MINUTES)) return `The idle time must be a whole number of minutes from 0 to ${MAX_IDLE_MINUTES}.`;
  return '';
}

/** What is wrong with the Nextion settings; checked when the Nextion screen is chosen. */
export function nextionError(f: DisplayForm): string {
  const n = f.nextion;
  const port = n.port.trim();
  if (f.enabled && !port) return 'Choose the port of the Nextion screen.';
  if (port && port !== NEXTION_MODEM_PORT && !/^\/dev\/[^/\s]+$/.test(port)) return `The port must be "${NEXTION_MODEM_PORT}" or a device in /dev, such as /dev/ttyAMA0.`;
  if (!NEXTION_BAUDS.includes(n.baud)) return 'Pick the speed of the screen (9600 unless you changed it).';
  for (const [name, v] of [['brightness', n.brightness], ['idle brightness', n.idleBrightness]] as const) {
    if (v !== '' && (!Number.isInteger(v) || v < 0 || v > 100)) return `The ${name} must be a whole number from 0 to 100.`;
  }
  if (n.hangSeconds !== '' && (!Number.isInteger(n.hangSeconds) || n.hangSeconds < 1 || n.hangSeconds > 600)) return 'The listening hang must be a whole number of seconds from 1 to 600.';
  return '';
}

/** The Nextion config to save: only what differs from the defaults. Undefined when nothing does. */
export function nextionConfig(n: NextionForm): NextionConfig | undefined {
  const c: NextionConfig = {};
  if (n.port.trim()) c.port = n.port.trim();
  if (n.baud !== DEFAULT_NEXTION_BAUD) c.baud = n.baud;
  if (n.brightness !== '' && n.brightness !== DEFAULT_NEXTION_BRIGHTNESS) c.brightness = n.brightness;
  if (n.idleBrightness !== '' && n.idleBrightness !== DEFAULT_NEXTION_IDLE_BRIGHTNESS) c.idleBrightness = n.idleBrightness;
  if (n.hangSeconds !== '' && n.hangSeconds !== DEFAULT_NEXTION_HANG_SECONDS) c.hangSeconds = n.hangSeconds;
  if (!n.clock) c.clock = false;
  return Object.keys(c).length ? c : undefined;
}

/** The config to save: only what differs from the defaults, so unset values stay unset. Undefined when nothing does. */
export function displayConfig(f: DisplayForm): DisplayConfig | undefined {
  const c: DisplayConfig = {};
  if (f.enabled) c.enabled = true;
  if (f.type !== 'oled') c.type = f.type;
  const nx = nextionConfig(f.nextion);
  if (nx) c.nextion = nx;
  if (f.controller !== 'ssd1306') c.controller = f.controller;
  if (f.bus !== '' && f.bus !== DEFAULT_DISPLAY_BUS) c.bus = f.bus;
  if (f.address !== '0x3c') c.address = f.address;
  if (f.rotate180) c.rotate180 = true;
  if (f.brightness !== 'medium') c.brightness = f.brightness;
  if (f.invert) c.invert = true;
  if (f.idleMinutes !== '' && f.idleMinutes > 0) c.idleMinutes = f.idleMinutes;
  if (f.idleAction !== 'dim') c.idleAction = f.idleAction;
  return Object.keys(c).length ? c : undefined;
}

/** True when the form differs from the saved config. */
export function displayDirty(saved: DisplayConfig | undefined, f: DisplayForm): boolean {
  return JSON.stringify(displayConfig(displayForm(saved)) ?? null) !== JSON.stringify(displayConfig(f) ?? null);
}

/** The station with its display set to c (removed when undefined); everything else is kept. */
export function withDisplay(st: Station, c: DisplayConfig | undefined): Station {
  const { display: _d, ...rest } = st;
  return c ? { ...rest, display: c } : rest;
}

/** The saved display with the Nextion layout and pages of `from` carried over: the Display card does not edit them, so saving it keeps them. */
export function keepNextionMap(c: DisplayConfig | undefined, from: DisplayConfig | undefined): DisplayConfig | undefined {
  const { layout, pages } = from?.nextion ?? {};
  const keep: NextionConfig = {};
  if (layout) keep.layout = layout;
  if (pages && Object.keys(pages).length) keep.pages = pages;
  return Object.keys(keep).length ? { ...c, nextion: { ...c?.nextion, ...keep } } : c;
}

// ---- The Nextion map: which page and boxes each mode's calls go to (station.display.nextion.pages). ----

export const NEXTION_MAP_MODES: { key: string; label: string }[] = [
  { key: 'dstar', label: 'D-Star' }, { key: 'dmr', label: 'DMR' }, { key: 'ysf', label: 'YSF' },
  { key: 'p25', label: 'P25' }, { key: 'nxdn', label: 'NXDN' }, { key: 'm17', label: 'M17' },
  { key: 'allstar', label: 'AllStar' }, { key: 'echolink', label: 'EchoLink' }, { key: 'other', label: 'Other modes' },
];
/** The defaults of the standard layout; see defaultNextionPages for the other layouts' boxes. Mirrors the node. */
export const DEFAULT_NEXTION_PAGES: Record<string, NextionPage> = {
  dstar: { page: 'DStar', caller: 't0' },
  dmr: { page: 'DMR', caller: 't2', dest: 't3', caller1: 't0', dest1: 't1' },
  ysf: { page: 'YSF', caller: 't0' },
  p25: { page: 'P25', caller: 't0', dest: 't1' },
  nxdn: { page: 'NXDN', caller: 't0', dest: 't1' },
  m17: { page: 'M17', caller: 't0', dest: 't1' },
  allstar: { page: 'ASL', caller: 't0', dest: 't1' },
  echolink: { page: 'ECL', caller: 't0', dest: 't1' },
  other: { page: 'YSF', caller: 't0', mode: 't1' },
};

/**
 * The default pages of a layout: L2 adds DMR's talker alias boxes, L3 also DMR's caller details and NXDN's callsign and name.
 * L3 HS is L3; N5NZZ is L3 without DMR's callsign box, and with one set of boxes on the other digital modes' pages. Mirrors the node.
 */
export function defaultNextionPages(layout: string | undefined): Record<string, NextionPage> {
  const out: Record<string, NextionPage> = {};
  for (const [k, p] of Object.entries(DEFAULT_NEXTION_PAGES)) out[k] = { ...p };
  if (layout !== 'l2' && !isL3(layout)) return out;
  out.dmr = { ...out.dmr, alias: 't9', alias1: 't8' };
  if (isL3(layout)) {
    out.dmr = { ...out.dmr, callsign: 't13', first: 't14', first1: 't19', city: 't15', state: 't16', country: 't17', countryCode: 't202', tgName: 't11',
      city1: 't20', state1: 't21', country1: 't22', countryCode1: 't200', tgName1: 't10' };
    out.nxdn = { ...out.nxdn, callsign: 't18', name: 't19' };
  }
  if (layout === 'n5nzz') {
    const { callsign: _c, ...dmr } = out.dmr;
    out.dmr = dmr;
    for (const k of ['dstar', 'ysf', 'p25', 'nxdn', 'm17']) {
      out[k] = { page: out[k].page, caller: 't0', dest: 't1', first: 't2', city: 't3', state: 't4', country: 't5' };
    }
  }
  return out;
}
export const NEXTION_MAX_NAME = 29;

/** The fields of a row, in the order the node writes them, with their labels. ts1 is DMR's alone; the talker alias goes on any mode's page. */
export const NEXTION_FIELDS = [
  { key: 'caller', label: 'Caller line', help: 'R N0CALL' }, { key: 'callsign', label: 'Callsign', help: 'N0CALL' },
  { key: 'name', label: 'Name', help: 'Pat Doe' }, { key: 'first', label: 'First name', help: 'Pat' },
  { key: 'place', label: 'Address', help: 'City, ST' }, { key: 'city', label: 'City', help: 'Springfield' },
  { key: 'state', label: 'State', help: 'Illinois' }, { key: 'country', label: 'Country', help: 'United States' },
  { key: 'countryCode', label: 'Country code', help: 'USA' }, { key: 'dest', label: 'Destination', help: 'TG91, node' },
  { key: 'tgName', label: 'Talk group name', help: 'Worldwide' }, { key: 'mode', label: 'Mode name', help: 'EchoLink' },
  { key: 'alias', label: 'Talker alias', help: 'R N0CALL Pat' },
  { key: 'caller1', label: 'Caller line', help: 'R N0CALL', ts1: true }, { key: 'callsign1', label: 'Callsign', help: 'N0CALL', ts1: true },
  { key: 'name1', label: 'Name', help: 'Pat Doe', ts1: true }, { key: 'first1', label: 'First name', help: 'Pat', ts1: true },
  { key: 'place1', label: 'Address', help: 'City, ST', ts1: true }, { key: 'city1', label: 'City', help: 'Springfield', ts1: true },
  { key: 'state1', label: 'State', help: 'Illinois', ts1: true }, { key: 'country1', label: 'Country', help: 'United States', ts1: true },
  { key: 'countryCode1', label: 'Country code', help: 'USA', ts1: true }, { key: 'dest1', label: 'Destination', help: 'TG91, node', ts1: true },
  { key: 'tgName1', label: 'Talk group name', help: 'Worldwide', ts1: true }, { key: 'alias1', label: 'Talker alias', help: 'R N0CALL Pat', ts1: true },
] as const satisfies readonly { key: keyof NextionPage; label: string; help: string; ts1?: boolean }[];

export type NextionField = (typeof NEXTION_FIELDS)[number]['key'];
/** A row of the form: every field a string, empty for "no such box". */
export type NextionPageForm = { page: string } & Record<NextionField, string>;
export type NextionPagesForm = Record<string, NextionPageForm>;

const pageRow = (p: NextionPage | undefined): NextionPageForm => {
  const r = { page: (p?.page ?? '').trim() } as NextionPageForm;
  for (const f of NEXTION_FIELDS) r[f.key] = (p?.[f.key] ?? '').trim();
  return r;
};

/** The form for the saved pages: every mode, the saved row where there is one (taken whole), else the layout's default. */
export function nextionPagesForm(saved: Record<string, NextionPage> | undefined, layout?: string): NextionPagesForm {
  const d = defaultNextionPages(layout), f: NextionPagesForm = {};
  for (const m of NEXTION_MAP_MODES) f[m.key] = pageRow(saved?.[m.key] ?? d[m.key]);
  return f;
}

const fieldName = (f: (typeof NEXTION_FIELDS)[number]) => ('ts1' in f ? `TS1 ${f.label}` : f.label).toLowerCase();

/** What is wrong with one mode's row, in plain words (the first problem, named by the mode); empty when it can be saved. Mirrors the node's check. */
export function nextionPageError(key: string, row: NextionPageForm | undefined): string {
  const p = pageRow(row), l = NEXTION_MAP_MODES.find((m) => m.key === key)?.label ?? key;
  if (!p.page) return `${l}: the page is missing.`;
  if (p.page.length > NEXTION_MAX_NAME || !/^[A-Za-z0-9_]+$/.test(p.page)) return `${l}: the page "${p.page}" must be up to ${NEXTION_MAX_NAME} letters, digits or _.`;
  if (!p.caller) return `${l}: the caller line box is missing.`;
  const ts1 = NEXTION_FIELDS.some((fd) => 'ts1' in fd && p[fd.key]);
  if (key !== 'dmr' && ts1) return `${l}: only DMR has the TS1 boxes.`;
  if (!p.caller1 && ts1) return `${l}: the TS1 boxes need a TS1 caller line box.`;
  const seen = new Map<string, string>();
  for (const fd of NEXTION_FIELDS) {
    const box = p[fd.key];
    if (!box) continue;
    if (box.length > NEXTION_MAX_NAME || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(box)) return `${l}: the ${fieldName(fd)} box "${box}" must be up to ${NEXTION_MAX_NAME} letters, digits or _, starting with a letter.`;
    const other = seen.get(box);
    if (other) return `${l}: the box ${box} is both the ${other} and the ${fieldName(fd)} box.`;
    seen.set(box, fieldName(fd));
  }
  return '';
}

/** What is wrong with the pages (the first mode's problem); empty when they can be saved. */
export function nextionPagesError(f: NextionPagesForm): string {
  for (const m of NEXTION_MAP_MODES) {
    const e = nextionPageError(m.key, f[m.key]);
    if (e) return e;
  }
  return '';
}

/** A row as saved: page and caller always, the other boxes only when set (as the node omits empty ones). */
function pageSaved(row: NextionPageForm): NextionPage {
  const p = pageRow(row);
  const r: NextionPage = { page: p.page, caller: p.caller };
  for (const f of NEXTION_FIELDS) if (f.key !== 'caller' && p[f.key]) r[f.key] = p[f.key];
  return r;
}

/** The pages to save: only the rows that differ from the layout's default. Undefined when none does. */
export function nextionPagesConfig(f: NextionPagesForm, layout?: string): Record<string, NextionPage> | undefined {
  const d = defaultNextionPages(layout), out: Record<string, NextionPage> = {};
  for (const m of NEXTION_MAP_MODES) {
    const row = pageSaved(f[m.key] ?? pageRow(undefined));
    if (JSON.stringify(row) !== JSON.stringify(pageSaved(pageRow(d[m.key])))) out[m.key] = row;
  }
  return Object.keys(out).length ? out : undefined;
}

/** The form after changing layout: a row still at `from`'s default moves to `to`'s default; a row the owner changed is kept. */
export function relayoutPages(f: NextionPagesForm, from: string | undefined, to: string | undefined): NextionPagesForm {
  const a = defaultNextionPages(from), b = defaultNextionPages(to), out: NextionPagesForm = {};
  for (const m of NEXTION_MAP_MODES) {
    const row = f[m.key] ?? pageRow(undefined);
    out[m.key] = JSON.stringify(pageSaved(row)) === JSON.stringify(pageSaved(pageRow(a[m.key]))) ? pageRow(b[m.key]) : { ...row };
  }
  return out;
}

/** True when the form differs from the saved pages. */
export function nextionPagesDirty(saved: Record<string, NextionPage> | undefined, f: NextionPagesForm, layout?: string): boolean {
  return JSON.stringify(nextionPagesConfig(nextionPagesForm(saved, layout), layout) ?? null) !== JSON.stringify(nextionPagesConfig(f, layout) ?? null);
}

/** True when the radio is a hat on both timeslots, so DMR calls also use the TS1 boxes. A simplex hat, and a node without a hat, uses TS2 only. */
export const nextionTS1Shown = (st: Pick<Station, 'radio'>, modem?: Pick<ModemInfo, 'connected' | 'board' | 'duplexCapable'> | null): boolean =>
  isMMDVM(st.radio.preset) && mmdvmForm(st.radio.mmdvm, modem).duplex;

/** The form for a hat whose TS1 boxes are not shown: they are kept, unless a box now used for something else is one of them. Then DMR has no TS1 boxes, as the owner could not see what clashes. */
export function withoutTS1Clash(f: NextionPagesForm): NextionPagesForm {
  const row = pageRow(f.dmr);
  const ts1 = NEXTION_FIELDS.filter((fd) => 'ts1' in fd), ts2 = NEXTION_FIELDS.filter((fd) => !('ts1' in fd));
  if (!ts1.some((a) => row[a.key] && ts2.some((b) => row[b.key] === row[a.key]))) return f;
  for (const a of ts1) row[a.key] = '';
  return { ...f, dmr: row };
}

/** The station with the Nextion layout and pages set (removed when 'standard' or undefined); the rest of the display is kept, and empty objects are not left behind. */
export function withNextionPages(st: Station, pages: Record<string, NextionPage> | undefined, layout: string | undefined): Station {
  const d: DisplayConfig = { ...(st.display ?? {}) };
  const { pages: _p, layout: _l, ...nx } = d.nextion ?? {};
  const n: NextionConfig = nx;
  if (layout && layout !== 'standard') n.layout = layout;
  if (pages) n.pages = pages;
  if (Object.keys(n).length) d.nextion = n; else delete d.nextion;
  return withDisplay(st, Object.keys(d).length ? d : undefined);
}

export type Tone = 'ok' | 'warn' | 'bad' | 'muted';
export interface StatusLine { text: string; tone: Tone }

/** The I2C bus alone, from the device check. */
export function i2cStatus(c: I2CDeviceCheck | null | undefined): StatusLine {
  if (!c) return { text: 'The I2C bus cannot be checked here (not installed from a package).', tone: 'muted' };
  if (!c.pi) return { text: 'This is not a Raspberry Pi, so I2C is not set up here.', tone: 'muted' };
  if (!c.exists && !c.configEnabled) return { text: `I2C is off (${c.device} is missing). Use Prepare I2C, then reboot the Pi.`, tone: 'warn' };
  if (!c.exists) return { text: `I2C is on in the boot settings but ${c.device} is not there yet. Reboot the Pi.`, tone: 'warn' };
  if (!c.nodeAccess) return { text: `The node cannot open ${c.device} (group ${c.group || 'unknown'}). Reinstall or add the node user to that group.`, tone: 'bad' };
  if (!c.found) return { text: `${c.device} is there, but nothing answers at ${c.address}. Check the wiring and the address.`, tone: 'warn' };
  return { text: `Found at ${c.address} on ${c.device}.`, tone: 'ok' };
}

/** The status line for a Nextion screen. The node sees its port, not the screen: a screen that is not there still takes the bytes. */
export function nextionStatusLine(s: DisplayStatus): StatusLine {
  const port = s.port === NEXTION_MODEM_PORT ? 'the hat\'s port (through the modem)' : s.port || 'no port';
  if (!s.enabled) return { text: 'Off.', tone: 'muted' };
  if (s.found) {
    const speed = s.port === NEXTION_MODEM_PORT ? '' : ` at ${s.baud} baud`;
    return { text: `Sending to ${port}${speed}, layout ${nextionLayoutLabel(s.layout)}.${s.testing ? ' Showing the test message.' : ''} The node cannot tell whether a screen is attached: use the test message.`, tone: 'ok' };
  }
  const why = s.nextion?.problem || s.error;
  return { text: `Cannot reach ${port}${why ? `: ${why}` : ''} The node tries again every 30 seconds.`, tone: 'warn' };
}

/** The status line of the card: the node's view of the display first, then, when it is not running, why. */
export function displayStatusLine(s: DisplayStatus | null | undefined, c: I2CDeviceCheck | null | undefined): StatusLine {
  if (!s) return { text: 'Loading…', tone: 'muted' };
  if (s.type === 'nextion') return nextionStatusLine(s);
  if (!s.enabled) {
    // Off: still say whether the bus is ready, so the operator can wire it up first.
    const b = i2cStatus(c);
    return { text: `Off. ${b.text}`, tone: b.tone === 'ok' ? 'muted' : b.tone };
  }
  if (s.found) return { text: `Found at ${s.address} on bus ${s.bus} (${(s.controller ?? '').toUpperCase()}).${s.testing ? ' Showing the test pattern.' : ''}`, tone: 'ok' };
  if (c && (!c.exists || !c.nodeAccess)) return i2cStatus(c);
  const why = s.error ? ` (${s.error})` : '';
  return { text: `Not found at ${s.address} on bus ${s.bus}${why}. The node tries again every 30 seconds.`, tone: 'warn' };
}

/** What Prepare I2C did, for a toast. */
export function i2cPrepareText(r: I2CPrepareResult): string {
  const did = r.changes.length ? `I2C prepared (${r.changes.length} change${r.changes.length === 1 ? '' : 's'}).` : 'I2C was already prepared.';
  return r.rebootNeeded ? `${did} Reboot the Pi to finish.` : did;
}
