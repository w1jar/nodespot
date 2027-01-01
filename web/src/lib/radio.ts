// The radio interface: presets, pin overrides and what the forms show. Pure functions, tested in radio.test.ts.
import type { RadioInfo, RadioInterface, RadioPreset, Sa818SerialCheck, Station } from './types';

type RadioSettings = Station['radio'];

/** Carrier and tone sources the USB chip's input pins offer. */
export const COS_SOURCES: { value: string; label: string }[] = [
  { value: 'none', label: 'None (squelch is not read)' },
  { value: 'always', label: 'Always open' },
  { value: 'gpio1', label: 'GPIO 1 (volume up)' },
  { value: 'gpio2', label: 'GPIO 2 (volume down)' },
  { value: 'gpio3', label: 'GPIO 3 (mute playback)' },
  { value: 'gpio4', label: 'GPIO 4 (mute record)' },
];
export const CTCSS_SOURCES: { value: string; label: string }[] = [
  { value: 'none', label: 'None (no tone input)' },
  ...COS_SOURCES.filter((s) => s.value.startsWith('gpio')),
];
export const PTT_PINS = [1, 2, 3, 4];

/** The override fields of the station's radio settings, which an empty value leaves to the preset. */
const OVERRIDE_KEYS = ['pttGpio', 'pttActiveLow', 'cosSource', 'cosActiveLow', 'ctcssSource', 'ctcssActiveLow', 'sa818', 'sa818Port'] as const;

/** The picker group of the SA818 radio board presets (the node sends it as the presets' group). */
export const SA818_GROUP = 'SA818 radio board';
const SA818_BOARDS = ['shari-usb', 'shari-pihat', 'sa818'];

/** The picker group of the K4H818 radio board presets (SHARI RevK boards with a Kits 4 Hams K4H818). */
export const K4H818_GROUP = 'K4H818 (Experimental)';
const K4H818_BOARDS = ['k4h818-usb', 'k4h818-pihat'];

/** True for the K4H818 radio board presets. */
export const isK4H818Board = (name: string | undefined): boolean => K4H818_BOARDS.includes(canonicalPreset(name));

/** How the node resets a K4H818 into its setup mode. */
export const K4H818_RESETS: { value: string; label: string }[] = [
  { value: 'auto', label: 'Automatic (DTR on USB, GPIO 19 on the Pi serial port)' },
  { value: 'dtr', label: 'DTR line of the USB serial bridge' },
  { value: 'gpio19', label: 'Raspberry Pi GPIO 19' },
];

/** The current name of a preset: the old "shari" is the SHARI USB. Other names are trimmed and kept. */
export function canonicalPreset(name: string | undefined): string {
  const n = (name ?? '').trim();
  return n === 'shari' ? 'shari-usb' : n;
}

/** True for the SA818 radio board presets (SHARI USB, SHARI PiHat, generic SA818), the old "shari" included. */
export const isSA818Board = (name: string | undefined): boolean => SA818_BOARDS.includes(canonicalPreset(name));

/** What automatic means on this node: the node's guess, else the SHARI USB when a SHARI was found, else none. */
export function autoPreset(info: Pick<RadioInfo, 'shari' | 'guess'> | null | undefined): string {
  if (info?.guess) return canonicalPreset(info.guess);
  return info?.shari ? 'shari-usb' : 'none';
}

/** The preset a saved name stands for: "" is automatic. auto is autoPreset(info), or true for an old node's SHARI flag. */
export function presetName(name: string | undefined, auto: boolean | string): string {
  const n = canonicalPreset(name);
  if (n) return n;
  if (typeof auto === 'string') return canonicalPreset(auto) || 'none';
  return auto ? 'shari-usb' : 'none';
}

export function findPreset(presets: RadioPreset[], name: string): RadioPreset | undefined {
  const n = canonicalPreset(name);
  return presets.find((p) => canonicalPreset(p.name) === n);
}

/** The presets in picker order, split into groups: ungrouped presets get group ''. Groups keep the order of their first preset. */
export function groupPresets(presets: RadioPreset[]): { group: string; presets: RadioPreset[] }[] {
  const out: { group: string; presets: RadioPreset[] }[] = [];
  for (const p of presets) {
    const g = p.group ?? '';
    // A named group collects its presets wherever they are; ungrouped presets stay in runs between groups.
    const hit = g ? out.find((o) => o.group === g) : out[out.length - 1]?.group === '' ? out[out.length - 1] : undefined;
    if (hit) hit.presets.push(p); else out.push({ group: g, presets: [p] });
  }
  return out;
}

/** The SA818 serial port choices of the picker. A device path is also accepted (shown as its own choice). */
export const SA818_PORTS: { value: string; label: string }[] = [
  { value: 'auto', label: 'Automatic (USB serial bridge, else the Pi serial port)' },
  { value: 'usb', label: 'USB serial bridge (CH340)' },
  { value: 'uart', label: 'Raspberry Pi serial port (GPIO header)' },
];

/** A label for an SA818 port choice: the keyword's wording, the path as is, or the automatic wording for an empty one. */
export function portLabel(choice: string | undefined): string {
  const c = (choice ?? '').trim();
  const k = c.toLowerCase();
  const hit = SA818_PORTS.find((p) => p.value === k);
  if (hit) return hit.label;
  return c || 'USB serial bridge (CH340)';
}

/** An error text for an SA818 port choice, or ''. The node checks the same rules: a keyword, or a clean /dev path of at most 64 characters. */
export function sa818PortError(choice: string | undefined): string {
  const c = (choice ?? '').trim();
  if (!c || ['auto', 'usb', 'uart'].includes(c.toLowerCase())) return '';
  if (!c.startsWith('/dev/') || c.endsWith('/') || c.split('/').some((x) => x === '.' || x === '..') || c.includes('//')) return 'The device must be a plain path under /dev, such as /dev/ttyUSB1.';
  if (c.length > 64) return 'The device path can be at most 64 characters.';
  return '';
}

/** True when the port choice can use the Pi's UART, so its readiness matters. */
export function usesUART(choice: string | undefined): boolean {
  const c = (choice ?? '').trim().toLowerCase();
  return c === 'uart' || c === 'auto' || /^\/dev\/(serial|ttyama|ttys)\d+$/.test(c);
}

/** The carrier polarity choices in the AllStar carrierfrom wording, at the sound chip's pin: usb is carrier when the
 * pin is low (the node's "Invert COS"), usbinvert is carrier when the pin is high. */
export const CARRIER_FROM: { value: 'usb' | 'usbinvert'; label: string }[] = [
  { value: 'usb', label: 'usb: carrier when the pin is low' },
  { value: 'usbinvert', label: 'usbinvert: carrier when the pin is high' },
];
export const carrierFrom = (cosActiveLow: boolean): 'usb' | 'usbinvert' => (cosActiveLow ? 'usb' : 'usbinvert');
export const cosActiveLowFrom = (v: string): boolean => v !== 'usbinvert';

/** The settings the radio section shows: the preset's with the saved overrides on top. Undefined while the presets are unknown. */
export function resolveInterface(r: RadioSettings, presets: RadioPreset[], auto: boolean | string): RadioInterface | undefined {
  const p = findPreset(presets, presetName(r.preset, auto));
  if (!p) return undefined;
  const d = p.defaults;
  if (!d.audio) return { ...d };
  return {
    ...d,
    pttPin: r.pttGpio || d.pttPin,
    pttActiveLow: r.pttActiveLow ?? d.pttActiveLow,
    cos: r.cosSource || d.cos,
    cosActiveLow: r.cosActiveLow ?? d.cosActiveLow,
    ctcss: r.ctcssSource || d.ctcss,
    ctcssActiveLow: r.ctcssActiveLow ?? d.ctcssActiveLow,
    sa818: r.sa818 ?? d.sa818,
    sa818Port: r.sa818Port && r.sa818Port !== 'auto' ? r.sa818Port : d.sa818Port,
    ...(d.k4h818 && {
      k4h818Port: r.k4h818?.port && r.k4h818.port !== 'auto' ? r.k4h818.port : d.k4h818Port,
      k4h818Reset: r.k4h818?.reset && r.k4h818.reset !== 'auto' ? r.k4h818.reset : d.k4h818Reset,
    }),
  };
}

/** True when the node programs a K4H818 itself, so its card belongs on this page. */
export const hasK4H818 = (i: RadioInterface | undefined): boolean => !!i && i.audio && !!i.k4h818;

/** True when the node programs an SA818 itself, so the frequency, tone and squelch belong on this page. */
export const hasSA818 = (i: RadioInterface | undefined): boolean => !!i && i.audio && i.sa818;

/** Picks a preset and drops the overrides, so the preset's own settings apply. */
export function pickPreset(r: RadioSettings, name: string): void {
  r.preset = name;
  for (const k of OVERRIDE_KEYS) delete r[k];
}

/** The picker's entry for a USB sound device with no radio behind it. The node knows it as the uri preset with advanced.wideAudio, which older versions load too. */
export const NO_RADIO = 'uri-no-radio';
export const NO_RADIO_TITLE = 'USB sound device (no radio)';
export const NO_RADIO_TEXT = "A headset, a speaker with a microphone or a similar device on a CM108 or CM119 sound chip. AllStar calls with Opus play and are sent at 48 kHz, their full bandwidth. The node never transmits with it: it does not key the device's PTT line.";

/** Whether the settings are those of a USB sound device with no radio. As on the node, never with an SA818. */
export function noRadio(iface: { preset?: string; sa818?: boolean } | undefined, adv: { wideAudio?: boolean } | undefined): boolean {
  return iface?.preset === 'uri' && !iface.sa818 && adv?.wideAudio === true;
}

/** Picks an entry of the interface picker: a preset, or NO_RADIO. */
export function pickInterface(st: Pick<Station, 'radio' | 'advanced'>, value: string): void {
  pickPreset(st.radio, value === NO_RADIO ? 'uri' : value);
  const { wideAudio: _, ...adv } = st.advanced ?? {};
  st.advanced = value === NO_RADIO ? { ...adv, wideAudio: true } : adv;
}

/** The channel width of an SA818. A K4H818 has 25 kHz channels only, so it has no such choice. */
export const FM_BANDWIDTHS: { value: string; label: string }[] = [
  { value: 'narrow', label: 'Narrow (12.5 kHz)' },
  { value: 'wide', label: 'Wide (25 kHz)' },
];
/** The highest sound of an Opus call the module transmits, on a 25 kHz channel. */
export const TX_AUDIO: { value: string; label: string }[] = [
  { value: '', label: 'Standard (3.4 kHz)' },
  { value: '5000', label: '5 kHz' },
  { value: '5500', label: '5.5 kHz' },
  { value: '6000', label: '6 kHz' },
];
export const TX_AUDIO_HELP = 'How much treble of AllStar calls with Opus goes out to your radio. More than standard takes more spectrum: check your local channel spacing first.';

/** Sets the channel width. TX audio above standard is for a 25 kHz channel, so narrow drops it. */
export function setNarrow(r: RadioSettings, narrow: boolean): void {
  if (narrow) { r.narrow = true; delete r.fmAudioHz; } else delete r.narrow;
}
/** The TX audio in effect, 0 for standard: as on the node, narrow wins, but means nothing on a K4H818. */
export function txAudio(r: RadioSettings, k4h818 = false): number {
  return r.narrow && !k4h818 ? 0 : (r.fmAudioHz ?? 0);
}
export function setTxAudio(r: RadioSettings, v: string): void {
  if (Number(v)) r.fmAudioHz = Number(v); else delete r.fmAudioHz;
}
/** Why the module's own low-pass switch is off and cannot be changed, or '' when it can. */
export function lowPassNote(r: RadioSettings, k4h818 = false): string {
  const hz = txAudio(r, k4h818);
  return hz ? `Off with TX audio above standard: the node filters at ${hz / 1000} kHz.` : '';
}

/** The radio settings to save: overrides equal to the preset's are dropped, and none of them are kept for the none preset. */
export function radioBody(r: RadioSettings, presets: RadioPreset[], auto: boolean | string): RadioSettings {
  const out: RadioSettings = { ...r };
  const p = findPreset(presets, presetName(r.preset, auto));
  const keep = !!p?.defaults.audio;
  const d = p?.defaults;
  if (!keep || !d) { for (const k of OVERRIDE_KEYS) delete out[k]; return out; }
  const same: Record<(typeof OVERRIDE_KEYS)[number], unknown> = {
    pttGpio: d.pttPin, pttActiveLow: d.pttActiveLow, cosSource: d.cos, cosActiveLow: d.cosActiveLow,
    ctcssSource: d.ctcss, ctcssActiveLow: d.ctcssActiveLow, sa818: d.sa818, sa818Port: d.sa818Port,
  };
  for (const k of OVERRIDE_KEYS) {
    if (out[k] === undefined || out[k] === null || (out[k] as unknown) === '' || out[k] === same[k]) delete out[k];
  }
  return out;
}

/** An error text when the pins collide, or ''. The node checks the same rules. */
export function pinError(i: RadioInterface | undefined): string {
  if (!i || !i.audio) return '';
  const pin = (s: string) => (/^gpio[1-4]$/.test(s) ? +s.slice(4) : 0);
  const c = pin(i.cos), t = pin(i.ctcss);
  if (c && c === i.pttPin) return 'The PTT pin and the squelch input cannot be the same pin';
  if (t && t === i.pttPin) return 'The PTT pin and the tone input cannot be the same pin';
  if (c && c === t) return 'The squelch and tone inputs cannot be the same pin';
  return '';
}

/** One line about the detected interface, e.g. "CM108B (0d8c:0012)". Empty when none was found. */
export function detectedLabel(i: { chip?: string; usbId?: string } | undefined): string {
  if (!i?.chip && !i?.usbId) return '';
  return [i.chip, i.usbId ? `(${i.usbId})` : ''].filter(Boolean).join(' ');
}

/** True when an SA818 radio board was found (an old node's flag; autoPreset says which board). */
export const isShari = (info: Pick<RadioInfo, 'shari'> | null | undefined): boolean => !!info?.shari;

/** The note for an SA818 radio board on a 32-bit board: the radio can still be programmed, but there is no radio audio. */
/** Under the background-modes switch on a 32-bit board, where the switch starts off. */
export const BG_32BIT_NOTE = 'On this 32-bit board it starts off: each background mode keeps a network connection open on a slow, single-core board. Turn it on if the node keeps up.';

export const SA818_32BIT_NOTE = "This Pi runs the 32-bit system. nodespot can program the radio but doesn't support radio audio on 32-bit boards. Use a Raspberry Pi Zero 2 W or newer with the 64-bit Raspberry Pi OS.";

/** The warning to show for the picked preset on a 32-bit board, or ''. Only presets with audio (an analog radio interface) are affected; "None" is fine. An SA818 board gets its own short note. */
export function audioWarning(info: Pick<RadioInfo, 'audioUnsupported' | 'audioUnsupportedReason'>, iface: RadioInterface | undefined): string {
  if (!info.audioUnsupported || !iface?.audio) return '';
  if (iface.sa818) return SA818_32BIT_NOTE;
  return info.audioUnsupportedReason || 'Analog radio interfaces are not supported on 32-bit boards.';
}

/** What the serial port card shows for a check: 'ready', 'reboot' (prepared, a reboot is needed), 'prepare' (the
 * Prepare serial port button applies) or 'na' (not a Pi: nothing to prepare). */
export function serialState(c: Pick<Sa818SerialCheck, 'pi' | 'ready' | 'prepared' | 'rebootNeeded'> | null | undefined): 'ready' | 'reboot' | 'prepare' | 'na' {
  if (!c || !c.pi) return 'na';
  if (c.ready && c.prepared) return 'ready';
  if (c.rebootNeeded) return 'reboot';
  return 'prepare';
}

/** One step of the PiHat setup checklist. */
export type StepState = 'done' | 'current' | 'todo';
export interface PihatSteps {
  /** The check found a computer that is not a Raspberry Pi: there is nothing to set up. */
  notPi: boolean;
  /** 1 Turn on the Pi's serial port, 2 Restart the Pi, 3 Program the radio. */
  prepare: StepState; restart: StepState; program: StepState;
  /** The Pi needs a restart before the port can be used. */
  restartNeeded: boolean;
  /** Every step is done: the card can collapse. */
  allDone: boolean;
}

/** The three PiHat setup steps from the serial port check, the last Prepare answer (a restart is needed until the check says the
 * port is ready) and whether the radio was programmed or answered. Step 1 counts as done once the boot settings are right, even
 * while the restart is still to do. An unknown check (null) leaves every step to do. */
export function pihatSteps(
  check: Pick<Sa818SerialCheck, 'pi' | 'ready' | 'prepared' | 'rebootNeeded' | 'answered'> | null | undefined,
  prep?: { rebootNeeded: boolean } | null,
  programmed = false,
): PihatSteps {
  if (!check) return { notPi: false, prepare: 'current', restart: 'todo', program: 'todo', restartNeeded: false, allDone: false };
  if (!check.pi) return { notPi: true, prepare: 'todo', restart: 'todo', program: 'todo', restartNeeded: false, allDone: false };
  const ready = serialState(check) === 'ready';
  const restartNeeded = !ready && (serialState(check) === 'reboot' || !!prep?.rebootNeeded);
  const programDone = check.answered || programmed;
  const prepare: StepState = ready || restartNeeded ? 'done' : 'current';
  const restart: StepState = ready ? 'done' : restartNeeded ? 'current' : 'todo';
  const program: StepState = programDone ? 'done' : ready ? 'current' : 'todo';
  return { notPi: false, prepare, restart, program, restartNeeded, allDone: ready && programDone };
}

/** What to show for an SA818 serial device: the Pi's own port by name, any other device as its path. */
export function portName(device: string): string {
  return /^\/dev\/(serial|ttyama|ttys)\d+$/i.test(device.trim()) ? "the Pi's serial port" : device;
}
