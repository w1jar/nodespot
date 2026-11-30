// The MMDVM modem (the mmdvm radio preset): the settings form and the status card's texts. Pure functions, tested in mmdvm.test.ts.
import type { MMDVMConfig, MMDVMSlot, ModemFlags, ModemInfo, ModemSlot, RFPrepareResult, Station } from './types';

export const MMDVM_PRESET = 'mmdvm';
export const MMDVM_DEFAULT_DEVICE = '/dev/serial0';
export const MMDVM_DEFAULT_BAUD = 115200;
export const MMDVM_BAUDS = [38400, 57600, 115200, 230400, 460800];
export const MMDVM_DEFAULT_COLOR_CODE = 1;

/** The DMR receive level choices in dB: 0 sends network calls to the radio as received; the node accepts -24 to 0. */
export const MMDVM_VOICE_LEVELS = [0, -3, -6, -9, -12, -18, -24];
export const MMDVM_VOICE_LEVEL_HELP = 'Lowers network calls sent to your radio, for radios that are too loud even at the lowest volume. Only the hat\'s audio changes; your other channels stay as they are.';

/** The label of a DMR receive level: "0 dB (as received)" or "−6 dB". */
export const voiceLevelLabel = (db: number): string => (db === 0 ? '0 dB (as received)' : `\u2212${Math.abs(db)} dB`);

/** The modes a hat can run. YSF, NXDN and P25 are implemented but not tested on the air: they show NOT_TESTED, cannot be selected and are refused on save. */
export const MMDVM_HAT_MODES: { value: string; label: string; tested: boolean }[] = [
  { value: 'dmr', label: 'DMR', tested: true },
  { value: 'ysf', label: 'YSF', tested: false },
  { value: 'nxdn', label: 'NXDN', tested: false },
  { value: 'p25', label: 'P25', tested: false },
];
export const MMDVM_HAT_NOT_TESTED = 'Not tested yet';
export const MMDVM_DEFAULT_P25_NAC = 659; // 0x293

/** The label of a hat mode in the picker: the untested ones say so. */
export const hatLabel = (h: { label: string; tested: boolean }): string => (h.tested ? h.label : `${h.label} (${MMDVM_HAT_NOT_TESTED})`);

/** True when a hat mode can be picked: tested, or experimental modes are on in the saved settings. */
export const hatSelectable = (value: string, experimental: boolean): boolean => !!MMDVM_HAT_MODES.find((h) => h.value === value && (h.tested || experimental));

/** True when the radio preset is the MMDVM modem. */
export const isMMDVM = (preset: string | undefined): boolean => (preset ?? '').trim().toLowerCase() === MMDVM_PRESET;

/** A number field as the form holds it: empty means unset. */
type Num = number | '' | null | undefined;

/** The settings form: frequencies in MHz (the node keeps Hz). */
export interface MMDVMForm {
  device: string; baud: number; duplex: boolean;
  rxMHz: Num; txMHz: Num; rxOffsetHz: Num; txOffsetHz: Num;
  rfPower: Num; colorCode: Num; allowTx: boolean; resetGpio: Num;
  hatMode: string; experimental: boolean; p25Nac: Num; nxdnRan: Num;
  /** DMR receive level in dB, -24 to 0. */
  voiceLevelDb: number;
  /** Slots 1 and 2. A simplex hat uses only slot 2. */
  slots: [SlotForm, SlotForm];
}

/** One slot in the form: empty numbers take the defaults. */
export interface SlotForm {
  dest: string; reflectorMode: string; reflector: string;
  reflectorTg: Num; dialPrefix: Num; unlinkTg: Num; stickS: Num;
}

export const SLOT_DEFAULT_REFLECTOR_TG = 7;
export const SLOT_DEFAULT_DIAL_PREFIX = 7;
export const SLOT_DEFAULT_UNLINK_TG = 4000;
export const SLOT_DEFAULT_STICK_S = 15;
const MAX_TG = 0xffffff;
const MAX_DIAL_PREFIX = 166;
const MAX_STICK_S = 300;
const MAX_NXDN_TG = 65535;

/** The slot destinations, in plain words. */
export const SLOT_DESTS: { value: string; label: string }[] = [
  { value: 'selected', label: 'The selected mode' },
  { value: 'none', label: 'Nothing (the slot is ignored)' },
  { value: 'bm', label: 'BrandMeister' },
  { value: 'tgif', label: 'TGIF' },
  { value: 'dmr', label: 'Other DMR network' },
  { value: 'ysf', label: 'YSF reflector' },
  { value: 'nxdn', label: 'NXDN reflector' },
];
/** The reflector modes a DMR network slot can reach. */
export const SLOT_REFLECTOR_MODES: { value: string; label: string }[] = [
  { value: '', label: 'None' },
  { value: 'ysf', label: 'YSF' },
  { value: 'nxdn', label: 'NXDN' },
];

/** The default destination of slot n: slot 2 follows the selected mode, slot 1 is ignored. */
export const slotDefaultDest = (n: 1 | 2): string => (n === 2 ? 'selected' : 'none');
const isDMRNet = (d: string) => d === 'bm' || d === 'tgif' || d === 'dmr';
const isReflMode = (d: string) => d === 'ysf' || d === 'nxdn';

/** True when the slot's calls can reach reflectors by talkgroup: a DMR network (or the selected mode) with a reflector mode. */
export const slotReachesReflectors = (s: SlotForm): boolean => (isDMRNet(s.dest) || s.dest === 'selected') && isReflMode(s.reflectorMode);

/** The reflector mode of a slot ('' none): its destination on a reflector slot. */
export const slotReflectorMode = (s: SlotForm): string => (isReflMode(s.dest) ? s.dest : slotReachesReflectors(s) ? s.reflectorMode : '');

function slotForm(c: MMDVMSlot | undefined, n: 1 | 2): SlotForm {
  return {
    dest: c?.dest || slotDefaultDest(n), reflectorMode: c?.reflectorMode ?? '', reflector: c?.reflector ?? '',
    reflectorTg: c?.reflectorTg ?? '', dialPrefix: c?.dialPrefix ?? '', unlinkTg: c?.unlinkTg ?? '', stickS: c?.stickS ?? '',
  };
}

/** A slot's numbers with the defaults filled in. */
export function slotNumbers(s: SlotForm): { reflectorTg: number; dialPrefix: number; unlinkTg: number; stickS: number } {
  const or = (v: Num, d: number) => (blank(v) ? d : +v);
  return {
    reflectorTg: or(s.reflectorTg, SLOT_DEFAULT_REFLECTOR_TG), dialPrefix: or(s.dialPrefix, SLOT_DEFAULT_DIAL_PREFIX),
    unlinkTg: or(s.unlinkTg, SLOT_DEFAULT_UNLINK_TG), stickS: or(s.stickS, SLOT_DEFAULT_STICK_S),
  };
}

/** The talkgroup that links reflector ref with prefix: the prefix, then the number as five digits (7 and 12345 is 712345). 0 when it does not fit. */
export function dialTG(prefix: number, ref: string | number): number {
  const n = +ref;
  if (!prefix || !Number.isInteger(n) || n <= 0 || n > 99999) return 0;
  const tg = prefix * 100000 + n;
  return tg <= MAX_TG ? tg : 0;
}

/** The reflector a talkgroup dials with prefix, or ''. */
export function dialedRef(prefix: number, tg: number): string {
  if (!prefix || Math.floor(tg / 100000) !== prefix || tg % 100000 === 0) return '';
  return String(tg % 100000);
}

/** How to use a slot's reflector talkgroups, in plain words; '' when the slot reaches no reflectors. */
export function slotDialText(s: SlotForm): string {
  const m = slotReflectorMode(s);
  if (!m) return '';
  const name = m.toUpperCase();
  if (isReflMode(s.dest)) return `Every call on this slot goes to the ${name} reflector${s.reflector ? ` ${s.reflector}` : ''}.`;
  const n = slotNumbers(s);
  const parts: string[] = [];
  if (n.reflectorTg) parts.push(`Call talkgroup ${n.reflectorTg} to talk on ${s.reflector ? `${name} reflector ${s.reflector}` : `the ${name} reflector you link`}.`);
  if (n.dialPrefix) {
    const ex = m === 'nxdn' ? 10 : 12345;
    parts.push(`To link another ${name} reflector, call ${n.dialPrefix} followed by its number as five digits: ${dialTG(n.dialPrefix, ex)} links ${ex}.`);
  }
  if (n.unlinkTg) parts.push(`Call talkgroup ${n.unlinkTg} to drop the link.`);
  parts.push('The link stays until you drop or change it. The echo test (9990) and private calls always go to the network.');
  return parts.join(' ');
}

/** Why the slot settings would be refused, or ''. Mirrors validate in internal/native/node/mmdvmslot.go. */
export function slotError(s: SlotForm, n: 1 | 2): string {
  const p = `Slot ${n}: `;
  if (!SLOT_DESTS.some((d) => d.value === s.dest)) return `${p}pick where its calls go`;
  if (s.reflectorMode && !isReflMode(s.reflectorMode)) return `${p}reflectors can be YSF or NXDN`;
  const ref = s.reflector.trim();
  if (ref) {
    const v = +ref;
    if (!/^\d{1,5}$/.test(ref) || v <= 0) return `${p}the reflector must be a number of up to 5 digits, such as 12345`;
    if (slotReflectorMode(s) === 'nxdn' && v > MAX_NXDN_TG) return `${p}an NXDN reflector is a talkgroup of 1 to ${MAX_NXDN_TG}`;
  }
  for (const [name, v] of [['reflector talkgroup', s.reflectorTg], ['unlink talkgroup', s.unlinkTg]] as const) {
    if (!blank(v) && (!Number.isInteger(+v) || +v < 0 || +v > MAX_TG)) return `${p}the ${name} must be 0 to ${MAX_TG}`;
  }
  if (!blank(s.dialPrefix) && (!Number.isInteger(+s.dialPrefix) || +s.dialPrefix < 0 || +s.dialPrefix > MAX_DIAL_PREFIX)) return `${p}the dial prefix must be 0 to ${MAX_DIAL_PREFIX}, so that it and a 5-digit reflector number fit in a talkgroup`;
  if (!blank(s.stickS) && (!Number.isInteger(+s.stickS) || +s.stickS < 1 || +s.stickS > MAX_STICK_S)) return `${p}the stick time must be 1 to ${MAX_STICK_S} seconds`;
  const x = slotNumbers(s);
  if (x.reflectorTg && x.reflectorTg === x.unlinkTg) return `${p}the reflector talkgroup and the unlink talkgroup must differ`;
  if (x.reflectorTg && dialedRef(x.dialPrefix, x.reflectorTg)) return `${p}the reflector talkgroup ${x.reflectorTg} is in the dial range of prefix ${x.dialPrefix}`;
  if (x.unlinkTg && dialedRef(x.dialPrefix, x.unlinkTg)) return `${p}the unlink talkgroup ${x.unlinkTg} is in the dial range of prefix ${x.dialPrefix}`;
  return '';
}

/**
 * Warnings for a slot whose reserved talkgroups may hide real ones; dest is the slot's network ('selected' resolved by the caller).
 * Mirrors SlotWarnings in internal/native/node/mmdvmslot.go. They do not block saving.
 */
export function slotWarnings(s: SlotForm, dest: string): string[] {
  const x = slotNumbers(s);
  if (!isDMRNet(dest) || !isReflMode(s.reflectorMode)) {
    return dest === 'bm' && x.unlinkTg === 9 ? ["The unlink talkgroup 9 is BrandMeister's local talkgroup."] : [];
  }
  const out: string[] = [];
  const lo = x.dialPrefix * 100000 + 1, hi = x.dialPrefix * 100000 + 99999;
  if (dest === 'bm') {
    for (const [name, v] of [['reflector', x.reflectorTg], ['unlink', x.unlinkTg]] as const) {
      if (v === 9) out.push(`The ${name} talkgroup 9 is BrandMeister's local talkgroup: calls to it no longer reach BrandMeister.`);
    }
    if (x.dialPrefix) out.push(`Talkgroups ${lo} to ${hi} link reflectors, so BrandMeister talkgroups in that range cannot be reached from this slot.`);
  } else if (dest === 'tgif') {
    const nums: string[] = [];
    if (x.reflectorTg) nums.push(`TG ${x.reflectorTg}`);
    if (x.dialPrefix) nums.push(`${lo} to ${hi}`);
    if (nums.length) out.push(`TGIF talkgroups have up to 7 digits: ${nums.join(' and ')} may be real TGIF talkgroups this slot can no longer reach.`);
  }
  return out;
}

/** The slot settings to save: defaults are left out (undefined when all are defaults). */
export function slotConfig(s: SlotForm, n: 1 | 2): MMDVMSlot | undefined {
  const c: MMDVMSlot = {};
  if (s.dest && s.dest !== slotDefaultDest(n)) c.dest = s.dest;
  if (s.reflectorMode) c.reflectorMode = s.reflectorMode;
  if (s.reflector.trim()) c.reflector = s.reflector.trim();
  if (!blank(s.reflectorTg) && +s.reflectorTg !== SLOT_DEFAULT_REFLECTOR_TG) c.reflectorTg = +s.reflectorTg;
  if (!blank(s.dialPrefix) && +s.dialPrefix !== SLOT_DEFAULT_DIAL_PREFIX) c.dialPrefix = +s.dialPrefix;
  if (!blank(s.unlinkTg) && +s.unlinkTg !== SLOT_DEFAULT_UNLINK_TG) c.unlinkTg = +s.unlinkTg;
  if (!blank(s.stickS) && +s.stickS !== SLOT_DEFAULT_STICK_S) c.stickS = +s.stickS;
  return Object.keys(c).length ? c : undefined;
}

/** The card line of one RF slot: where its calls go, the reflector link and who has it. */
export function modemSlotText(s: ModemSlot): string {
  const name = (m?: string) => (m ? (SLOT_DESTS.find((d) => d.value === m)?.label.replace(/ reflector$/, '') ?? m) : '');
  let t = `Slot ${s.slot}: ${s.dest ? name(s.dest) : 'not used'}`;
  if (s.dest && !s.live) t += ' (not active)';
  if (s.reflector) t += `, linked to ${(s.reflectorMode ?? '').toUpperCase()} reflector ${s.reflector}${s.linkTg ? ` on talkgroup ${s.linkTg}` : ''}`;
  if (s.owner) t += `; busy with ${name(s.owner)}`;
  return t;
}

const blank = (v: Num): v is '' | null | undefined => v === '' || v === null || v === undefined || Number.isNaN(v);

/** The form for saved settings (unset values show the defaults or stay empty). */
export function mmdvmForm(c: MMDVMConfig | undefined): MMDVMForm {
  const mhz = (hz?: number) => (hz ? +(hz / 1e6).toFixed(6) : '');
  return {
    device: c?.device ?? '', baud: c?.baud || MMDVM_DEFAULT_BAUD, duplex: c?.duplex ?? true,
    rxMHz: mhz(c?.rxFreqHz), txMHz: mhz(c?.txFreqHz), rxOffsetHz: c?.rxOffsetHz ?? '', txOffsetHz: c?.txOffsetHz ?? '',
    rfPower: c?.rfPower ?? '', colorCode: c?.colorCode ?? '', allowTx: !!c?.allowTx, resetGpio: c?.resetGpio ?? '',
    hatMode: c?.hatMode || 'dmr', experimental: !!c?.experimentalModes, p25Nac: c?.p25Nac ?? '', nxdnRan: c?.nxdnRan ?? '', voiceLevelDb: c?.voiceLevelDb ?? 0,
    slots: [slotForm(c?.slot1, 1), slotForm(c?.slot2, 2)],
  };
}

const inBand = (f: number) => (f >= 144e6 && f < 148e6) || (f >= 219e6 && f < 225e6) || (f >= 420e6 && f < 475e6) || (f >= 842e6 && f < 950e6);
const banned = (f: number) => (f >= 145.8e6 && f <= 146e6) || (f >= 435e6 && f <= 438e6);

/** MHz as the node's messages print it: up to six decimals, no trailing zeros. */
const mhz = (hz: number) => `${+(hz / 1e6).toFixed(6)} MHz`;

/**
 * Why the modem would refuse these frequencies (Hz, offsets already applied), or ''. Mirrors CheckFreq in
 * internal/native/radio/mmdvm/freqcheck.go: the MMDVM_HS firmware's SET_FREQ limits. Bands are 144 to 148, 219 to 225, 420 to 475
 * and 842 to 950 MHz; 145.8 to 146.0 and 435 to 438 MHz are banned; a dual-chip duplex hat (duplex on, the default) takes only UHF.
 */
export function mmdvmFreqError(rxHz: number, txHz: number, duplex: boolean): string {
  for (const [name, f] of [['receive', rxHz], ['transmit', txHz]] as const) {
    if (banned(f)) return `The ${name} frequency ${mhz(f)} is in a range the modem bans (145.8 to 146.0 and 435 to 438 MHz)`;
    if (duplex && f < 420e6) return `The ${name} frequency ${mhz(f)} is below 420 MHz, and a dual-chip duplex hat takes only UHF`;
  }
  if (!inBand(txHz)) return `The transmit frequency ${mhz(txHz)} is in none of the bands the modem takes (144 to 148, 219 to 225, 420 to 475, 842 to 950 MHz)`;
  return '';
}

/** The frequencies the node sends the modem (Hz, with the trim offsets; transmit defaults to receive), or null with no receive frequency. */
export function mmdvmModemFreq(f: MMDVMForm): { rx: number; tx: number } | null {
  if (blank(f.rxMHz) || !+f.rxMHz) return null;
  const rx = Math.round(+f.rxMHz * 1e6);
  const tx = !blank(f.txMHz) && +f.txMHz ? Math.round(+f.txMHz * 1e6) : rx;
  return { rx: rx + (blank(f.rxOffsetHz) ? 0 : +f.rxOffsetHz), tx: tx + (blank(f.txOffsetHz) ? 0 : +f.txOffsetHz) };
}

/** An error text for the form, or ''. The node checks the same rules. */
export function mmdvmError(f: MMDVMForm): string {
  const dev = f.device.trim();
  if (dev && (!/^\/dev\/[A-Za-z0-9._-]+$/.test(dev) || dev === '/dev/.' || dev === '/dev/..')) return `The serial port must be a device in /dev, such as ${MMDVM_DEFAULT_DEVICE}`;
  if (!MMDVM_BAUDS.includes(+f.baud)) return `The baud rate must be one of ${MMDVM_BAUDS.join(', ')}`;
  for (const [name, v] of [['receive', f.rxMHz], ['transmit', f.txMHz]] as const) {
    if (!blank(v) && (+v < 100 || +v > 1000)) return `The ${name} frequency must be 100 to 1000 MHz`;
  }
  for (const [name, v] of [['receive', f.rxOffsetHz], ['transmit', f.txOffsetHz]] as const) {
    if (!blank(v) && (!Number.isInteger(+v) || Math.abs(+v) > 100000)) return `The ${name} offset must be a whole number from -100000 to 100000 Hz`;
  }
  if (!blank(f.rfPower) && (!Number.isInteger(+f.rfPower) || +f.rfPower < 0 || +f.rfPower > 100)) return 'RF power must be 0 to 100%';
  if (!blank(f.colorCode) && (!Number.isInteger(+f.colorCode) || +f.colorCode < 0 || +f.colorCode > 15)) return 'The color code must be 0 to 15';
  if (!blank(f.resetGpio) && (!Number.isInteger(+f.resetGpio) || +f.resetGpio < 0 || +f.resetGpio > 1023)) return 'The reset GPIO must be 0 to 1023';
  if (!MMDVM_HAT_MODES.some((h) => h.value === f.hatMode)) return 'The hat mode must be DMR, YSF, NXDN or P25';
  if (!hatSelectable(f.hatMode, f.experimental)) return `${MMDVM_HAT_MODES.find((h) => h.value === f.hatMode)!.label} is ${MMDVM_HAT_NOT_TESTED.toLowerCase()} and cannot be saved`;
  if (!blank(f.p25Nac) && (!Number.isInteger(+f.p25Nac) || +f.p25Nac < 0 || +f.p25Nac > 4095)) return 'The P25 NAC must be 0 to 4095';
  if (!blank(f.nxdnRan) && (!Number.isInteger(+f.nxdnRan) || +f.nxdnRan < 0 || +f.nxdnRan > 63)) return 'The NXDN RAN must be 0 to 63';
  if (!Number.isInteger(+f.voiceLevelDb) || +f.voiceLevelDb < -24 || +f.voiceLevelDb > 0) return 'The DMR receive level must be -24 to 0 dB';
  for (const n of [1, 2] as const) {
    const e = slotError(f.slots[n - 1], n);
    if (e) return e;
  }
  if (f.duplex) {
    const a = slotReflectorMode(f.slots[0]), b = slotReflectorMode(f.slots[1]);
    if (a && a === b) {
      return `Only one slot can reach ${a.toUpperCase()} reflectors (each mode has one link)`;
    }
  }
  const hz = mmdvmModemFreq(f);
  return hz ? mmdvmFreqError(hz.rx, hz.tx, f.duplex) : '';
}

/** The settings to save: empty fields and defaults are left out. */
export function mmdvmConfig(f: MMDVMForm): MMDVMConfig {
  const c: MMDVMConfig = {};
  const dev = f.device.trim();
  if (dev && dev !== MMDVM_DEFAULT_DEVICE) c.device = dev;
  if (+f.baud && +f.baud !== MMDVM_DEFAULT_BAUD) c.baud = +f.baud;
  if (!f.duplex) c.duplex = false;
  if (!blank(f.rxMHz) && +f.rxMHz) c.rxFreqHz = Math.round(+f.rxMHz * 1e6);
  if (!blank(f.txMHz) && +f.txMHz) c.txFreqHz = Math.round(+f.txMHz * 1e6);
  if (!blank(f.rxOffsetHz) && +f.rxOffsetHz) c.rxOffsetHz = +f.rxOffsetHz;
  if (!blank(f.txOffsetHz) && +f.txOffsetHz) c.txOffsetHz = +f.txOffsetHz;
  if (!blank(f.rfPower)) c.rfPower = +f.rfPower;
  if (!blank(f.colorCode) && +f.colorCode !== MMDVM_DEFAULT_COLOR_CODE) c.colorCode = +f.colorCode;
  if (f.allowTx) c.allowTx = true;
  if (!blank(f.resetGpio)) c.resetGpio = +f.resetGpio;
  // The hat mode and the experimental setting are kept as saved: only a tested mode (or one the saved settings already allow) is written.
  if (f.hatMode !== 'dmr' && hatSelectable(f.hatMode, f.experimental)) c.hatMode = f.hatMode;
  if (f.experimental) c.experimentalModes = true;
  if (!blank(f.p25Nac) && +f.p25Nac !== MMDVM_DEFAULT_P25_NAC) c.p25Nac = +f.p25Nac;
  if (!blank(f.nxdnRan) && +f.nxdnRan) c.nxdnRan = +f.nxdnRan;
  if (+f.voiceLevelDb) c.voiceLevelDb = +f.voiceLevelDb;
  const s1 = slotConfig(f.slots[0], 1), s2 = slotConfig(f.slots[1], 2);
  if (s1) c.slot1 = s1;
  if (s2) c.slot2 = s2;
  return c;
}

/** The receive line of the modem card, from the node's rxState and rxCall; '' when it has nothing to say. */
export function modemRXText(m: ModemInfo | null | undefined): string {
  if (!m?.running) return '';
  switch (m.rxState) {
    case 'receiving': {
      const c = m.rxCall;
      return c ? `Receiving a call on slot ${c.slot}: ${c.src} → ${c.private ? 'private ' : ''}${c.dst}` : 'Receiving a call';
    }
    case 'listening': return 'Listening';
    case 'configured': return 'Configured, starting to listen';
    case 'detect': return 'Not receiving: no receive frequency is set';
    default: return '';
  }
}

/** The stored modem settings with only the DMR receive level changed: 0 leaves the field out, every other field stays as stored. */
export function withVoiceLevel(c: MMDVMConfig | undefined, db: number): MMDVMConfig {
  const { voiceLevelDb: _old, ...rest } = c ?? {};
  return db ? { ...rest, voiceLevelDb: db } : rest;
}

/** The station to save for a new DMR receive level: the station as stored, with only radio.mmdvm.voiceLevelDb changed. */
export function voiceLevelBody(st: Station, db: number): Station {
  return { ...st, radio: { ...st.radio, mmdvm: withVoiceLevel(st.radio.mmdvm, db) } };
}

/** The status line of the modem card. */
export function modemStateText(m: ModemInfo | null | undefined): string {
  if (!m) return 'Unknown';
  if (!m.configured) return 'Not in use';
  if (!m.running) return 'Starting (the node restarts to use the modem)';
  if (!m.connected) return `Not answering on ${m.device}`;
  return m.state ? `Connected, ${m.state}` : 'Connected';
}

const FLAG_NAMES: [keyof ModemFlags, string][] = [
  ['tx', 'Transmitting'], ['rxOverflow', 'RX buffer overflow'], ['txOverflow', 'TX buffer overflow'],
  ['adcOverflow', 'ADC overflow'], ['dacOverflow', 'DAC overflow'], ['lockout', 'Lockout'], ['carrierDetect', 'Carrier detect'],
];

/** The flags the modem last reported, in words. */
export function modemFlagList(f: ModemFlags | undefined): string[] {
  if (!f) return [];
  return FLAG_NAMES.filter(([k]) => f[k]).map(([, n]) => n);
}

/** "MMDVM_HS, dual (duplex capable)" and the like. */
export function modemBoardText(m: ModemInfo): string {
  if (!m.board) return m.connected ? 'Unrecognized board' : '';
  return m.board + (m.duplexCapable ? ' (duplex capable)' : ' (simplex)');
}

/** What Prepare the Pi did, for a toast. */
export function prepareText(r: RFPrepareResult): string {
  const did = r.changes.length ? `Prepared the Pi (${r.changes.length} change${r.changes.length === 1 ? '' : 's'}).` : 'The Pi was already prepared.';
  return r.rebootNeeded ? `${did} Reboot the Pi to finish.` : did;
}
