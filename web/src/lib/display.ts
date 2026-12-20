// The display (station.display): a small I2C OLED or a Nextion screen: the settings form, what to save, and the words for its status. Pure functions;
// DisplayCard.svelte uses them.
import type { DisplayConfig, DisplayStatus, I2CDeviceCheck, I2CPrepareResult, NextionConfig, Station } from './types';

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
  { value: 'standard', label: 'Standard' },
  { value: 'l2', label: "L2 (shows the caller's name)", help: 'Also shows the caller name.' },
  { value: 'l3', label: 'L3 (DIY screens)', help: 'Also shows the caller name, and sends the status numbers the DIY screens use.' },
];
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
  port: string; baud: number; layout: string; brightness: number | ''; idleBrightness: number | ''; hangSeconds: number | ''; clock: boolean;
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
    layout: oneOf(n?.layout, values(NEXTION_LAYOUTS), 'standard'),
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
  if (!values(NEXTION_LAYOUTS).includes(n.layout)) return 'Pick the layout flashed on the screen.';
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
  if (n.layout !== 'standard') c.layout = n.layout;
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
    return { text: `Sending to ${port}${speed}, layout ${s.layout}.${s.testing ? ' Showing the test message.' : ''} The node cannot tell whether a screen is attached: use the test message.`, tone: 'ok' };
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
