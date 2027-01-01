// The MMDVM modem (the mmdvm radio preset): the settings form and the status card's texts. Pure functions, tested in mmdvm.test.ts.
import { hatSplitShown } from './hatsplit.ts';
import type { MMDVMConfig, ModemFlags, ModemInfo, RFPrepareResult, Station } from './types';

export const MMDVM_PRESET = 'mmdvm';
export const MMDVM_DEFAULT_DEVICE = '/dev/serial0';
export const MMDVM_DEFAULT_BAUD = 115200;
export const MMDVM_BAUDS = [38400, 57600, 115200, 230400, 460800];
export const MMDVM_DEFAULT_COLOR_CODE = 1;

/** The Timeslots choice of a DMR hat (Settings > Radio > Interface): Simplex and Duplex are the saved `duplex` flag, Split is Duplex plus the saved `split` flag. */
export type TimeslotMode = 'simplex' | 'duplex' | 'split';
export const TIMESLOT_CHOICES: readonly { value: TimeslotMode; label: string }[] = [{ value: 'simplex', label: 'Simplex' }, { value: 'duplex', label: 'Duplex' }, { value: 'split', label: 'Split' }];
export const TIMESLOTS_HELP: Record<TimeslotMode, string> = {
  simplex: 'One timeslot (slot 2), any band.',
  duplex: 'Both slots, one mode. Needs a duplex hat.',
  split: 'A different mode on each slot. Each network sees a simplex hotspot.',
};
export const TIMESLOTS_SIMPLEX_ONLY = 'This hat has one radio chip: simplex only.';
/** The Timeslots choice the form holds. */
export const timeslotMode = (f: { duplex: boolean; split: boolean }): TimeslotMode => (!f.duplex ? 'simplex' : f.split ? 'split' : 'duplex');
/** Sets the choice on the form (Simplex: duplex off, Duplex: on, Split: on and split). */
export function setTimeslotMode<F extends { duplex: boolean; split: boolean }>(f: F, m: TimeslotMode): F {
  f.duplex = m !== 'simplex'; f.split = m === 'split';
  return f;
}
/** The control shows only for a DMR hat: the setting means nothing for the other hat modes (the saved value is kept). */
export const timeslotsShown = (f: { hatMode: string }): boolean => f.hatMode === 'dmr';
/** The board is known to be simplex: the modem answered and its board says it has one radio chip. */
export const simplexBoard = (m: Pick<ModemInfo, 'connected' | 'board' | 'duplexCapable'> | null | undefined): boolean => !!m && m.connected && !!m.board && !m.duplexCapable;
/** The form's duplex flag: a saved value wins; unset is Simplex on a board known to be simplex, else Duplex (the node's default). */
export const defaultDuplex = (saved: boolean | undefined, m: Pick<ModemInfo, 'connected' | 'board' | 'duplexCapable'> | null | undefined): boolean => saved ?? !simplexBoard(m);
/** A choice is disabled on a simplex board, unless it is the current one (so it can be seen and changed). */
export const timeslotDisabled = (m: Pick<ModemInfo, 'connected' | 'board' | 'duplexCapable'> | null | undefined, f: { duplex: boolean; split: boolean }, choice: TimeslotMode): boolean =>
  simplexBoard(m) && choice !== 'simplex' && timeslotMode(f) !== choice;
export const TIMESLOTS_CONFIRM_TITLE = 'Switch timeslots?';
export const TIMESLOTS_CONFIRM = 'Switching disconnects every mode.';
/** Saving changes the Timeslots choice: the node disconnects every mode, so the form asks first. */
export const timeslotsChanged = (form: { split: boolean; duplex: boolean; hatMode: string }, saved: MMDVMConfig | undefined): boolean =>
  (form.split && hatSplitShown(form)) !== (!!saved?.split && (saved?.duplex ?? true) && (saved?.hatMode || 'dmr') === 'dmr');

/** The radio volume choices in dB: 0 sends network calls to the radio as received; the node accepts -24 to 0. */
export const MMDVM_VOICE_LEVELS = [0, -3, -6, -9, -12, -18, -24];
export const RADIO_VOLUME_LABEL = 'Radio volume (all modes)';
export const MMDVM_VOICE_LEVEL_HELP = "Set your radio's own volume to about half, then set this once so it sounds right. Every mode is leveled to the same point, so this is the only adjustment you need.";
/** The help under the slider of the transcoded modes on a hat: a trim around "even with DMR and YSF". */
export const HAT_BRIDGE_TRIM_HELP = 'A small trim. 0 sounds even with DMR and YSF; move it only if these modes sound a little loud or quiet next to them.';
/** The same help on a P25 hat, where only P25 passes through. */
export const P25_BRIDGE_TRIM_HELP = 'A small trim. 0 sounds even with P25; move it only if these modes sound a little loud or quiet next to it.';

/** The label of a radio volume: "0 dB (as received)" or "−6 dB". */
export const voiceLevelLabel = (db: number): string => (db === 0 ? '0 dB (as received)' : `\u2212${Math.abs(db)} dB`);

/** The voice level slider has one stop for each level, the quietest first (-24 dB) and "as received" (0 dB) last. */
const VOICE_STOPS = [...MMDVM_VOICE_LEVELS].reverse();
export const VOICE_STOP_MAX = VOICE_STOPS.length - 1;
/** The stop of a saved level; one that is not on the list takes the nearest stop. */
export function voiceStopOf(db: number): number {
  let best = VOICE_STOP_MAX;
  VOICE_STOPS.forEach((v, i) => { if (Math.abs(v - db) < Math.abs(VOICE_STOPS[best]! - db)) best = i; });
  return best;
}
/** The level of a stop (limited to the list). */
export const voiceStopDb = (stop: number): number => VOICE_STOPS[Math.min(VOICE_STOP_MAX, Math.max(0, Math.round(stop)))]! + 0;

/** A receive offset field of one hat mode. */
export type HatOffsetKey = 'dmrRxOffsetHz' | 'ysfRxOffsetHz' | 'nxdnRxOffsetHz' | 'p25RxOffsetHz' | 'dstarRxOffsetHz';
/** The modes a hat can run, each with its own receive offset (empty is 0). An experimental one needs the Experimental modes setting. */
export const MMDVM_HAT_MODES: { value: string; label: string; offset: HatOffsetKey; experimental?: boolean }[] = [
  { value: 'dmr', label: 'DMR', offset: 'dmrRxOffsetHz' },
  { value: 'ysf', label: 'YSF', offset: 'ysfRxOffsetHz' },
  { value: 'nxdn', label: 'NXDN', offset: 'nxdnRxOffsetHz' },
  { value: 'p25', label: 'P25', offset: 'p25RxOffsetHz' },
  { value: 'dstar', label: 'D-Star', offset: 'dstarRxOffsetHz', experimental: true },
];
/** The hat modes the MMDVM mode list offers. */
export const hatModeChoices = (experimental: boolean) => MMDVM_HAT_MODES.filter((h) => !h.experimental || experimental);
export const MMDVM_DEFAULT_P25_NAC = 659; // 0x293

/** The hat mode with this value: DMR when there is none. */
export const hatModeOf = (value: string | undefined) => MMDVM_HAT_MODES.find((h) => h.value === value) ?? MMDVM_HAT_MODES[0]!;

/** The hat mode the node runs with these saved settings: DMR when the saved one is not known, or is experimental with Experimental modes off. */
export const savedHatMode = (c: MMDVMConfig | undefined): string => (hatModeChoices(!!c?.experimentalModes).find((h) => h.value === c?.hatMode) ?? MMDVM_HAT_MODES[0]!).value;

/** True when the radio preset is the MMDVM modem. */
export const isMMDVM = (preset: string | undefined): boolean => (preset ?? '').trim().toLowerCase() === MMDVM_PRESET;

/** A number field as the form holds it: empty means unset. */
type Num = number | '' | null | undefined;

/** The settings form: frequencies in MHz (the node keeps Hz). */
export interface MMDVMForm {
  device: string; baud: number; duplex: boolean;
  /** Timeslots on a duplex DMR hat: false is Duplex (one mode on both slots), true is Split (a mode on each). Shown with `duplex` as one choice (timeslotMode). */
  split: boolean;
  rxMHz: Num; txMHz: Num;
  rfPower: Num; colorCode: Num; resetGpio: Num;
  hatMode: string; /** Hex digits, as radios show it. */ p25Nac: string; nxdnRan: Num;
  /** Offers the experimental hat modes (D-Star). */
  experimentalModes: boolean;
  /** The receive offset in each hat mode; empty is 0. */
  dmrRxOffsetHz: Num; ysfRxOffsetHz: Num; nxdnRxOffsetHz: Num; p25RxOffsetHz: Num; dstarRxOffsetHz: Num;
  /** DMR receive level in dB, -24 to 0. */
  voiceLevelDb: number;
  /** The DMR leveler (set on the Levels page; the form keeps it). */
  levelerOn: boolean;
  /** The leveler's station memory (set on the same card; the form keeps it). */
  levelerMemoryOn: boolean;
  /** The leveler's target loudness in dBov, -44 to -30 (set on the Levels page; the form keeps it). */
  levelerTargetDb: number;
  /** The outgoing level in dB, -12 to +6 in 0.5 steps (set on the Levels page; the form keeps it). */
  outLevelDb: number;
  /** The gap between back-to-back calls on a slot, in ms (0 to 2000 in steps of 50; empty is the default). */
  callGapMs: Num;
  /** How long the radio takes to play the audio it receives, in ms (0 to 3000 in steps of 50; empty is the default). */
  radioDelayMs: Num;
  /** The modem sends the station callsign in Morse (CW ID) after the hat transmits (off by default). */
  cwId: boolean;
  /** The CW ID tone's level in percent, 0 to 100 (empty is the default, 50). */
  cwIdLevel: Num;
}

export const CWID_LEVEL_DEFAULT = 50;
export const CWID_LEVEL_HELP = "How loud the Morse ID is. Start low and raise it if the ID is hard to hear. Saving a change reopens the modem.";

export const CALL_GAP_DEFAULT = 300;
export const CALL_GAP_MAX = 2000;
export const RADIO_DELAY_DEFAULT = 500;
export const RADIO_DELAY_MAX = 3000;
export const AIR_STEP_MS = 50;
export const CALL_GAP_HELP = 'Gap between back-to-back calls. Some radios keep the previous caller on screen without it.';
export const RADIO_DELAY_HELP = 'How long your radio takes to play audio it receives. Raise it if Now calling clears before the audio ends.';
/** True when ms is 0 to max in steps of 50. */
export const validAirMs = (ms: number, max: number): boolean => Number.isInteger(ms) && ms >= 0 && ms <= max && ms % AIR_STEP_MS === 0;

const blank = (v: Num): v is '' | null | undefined => v === '' || v === null || v === undefined || Number.isNaN(v);

/** The form for saved settings (unset values show the defaults or stay empty). `modem` is what the node reports about the board, when known. */
export function mmdvmForm(c: MMDVMConfig | undefined, modem?: Pick<ModemInfo, 'connected' | 'board' | 'duplexCapable'> | null): MMDVMForm {
  const mhz = (hz?: number) => (hz ? +(hz / 1e6).toFixed(6) : '');
  return {
    device: c?.device ?? '', baud: c?.baud || MMDVM_DEFAULT_BAUD, duplex: defaultDuplex(c?.duplex, modem), split: !!c?.split,
    rxMHz: mhz(c?.rxFreqHz), txMHz: mhz(c?.txFreqHz),
    rfPower: c?.rfPower ?? '', colorCode: c?.colorCode ?? '', resetGpio: c?.resetGpio ?? '',
    hatMode: c?.hatMode || 'dmr', experimentalModes: !!c?.experimentalModes, p25Nac: c?.p25Nac === undefined ? '' : c.p25Nac.toString(16).toUpperCase().padStart(3, '0'), nxdnRan: c?.nxdnRan ?? '',
    dmrRxOffsetHz: c?.dmrRxOffsetHz ?? '', ysfRxOffsetHz: c?.ysfRxOffsetHz ?? '', nxdnRxOffsetHz: c?.nxdnRxOffsetHz ?? '', p25RxOffsetHz: c?.p25RxOffsetHz ?? '', dstarRxOffsetHz: c?.dstarRxOffsetHz ?? '',
    voiceLevelDb: c?.voiceLevelDb ?? 0,
    levelerOn: c?.levelerOn ?? true, levelerMemoryOn: c?.levelerMemoryOn ?? true, levelerTargetDb: c?.levelerTargetDb ?? LEVELER_TARGET_DEFAULT, outLevelDb: c?.outLevelDb ?? 0,
    callGapMs: c?.callGapMs ?? CALL_GAP_DEFAULT, radioDelayMs: c?.radioDelayMs ?? RADIO_DELAY_DEFAULT, cwId: !!c?.cwId, cwIdLevel: c?.cwIdLevel ?? CWID_LEVEL_DEFAULT,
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

/** The frequencies the node sends the modem (Hz, with the receive offset; transmit defaults to receive), or null with no receive frequency. */
export function mmdvmModemFreq(f: MMDVMForm): { rx: number; tx: number } | null {
  if (blank(f.rxMHz) || !+f.rxMHz) return null;
  const rx = Math.round(+f.rxMHz * 1e6);
  const tx = !blank(f.txMHz) && +f.txMHz ? Math.round(+f.txMHz * 1e6) : rx;
  const rxOff = f[hatModeOf(f.hatMode).offset];
  return { rx: rx + (blank(rxOff) ? 0 : +rxOff), tx };
}

/** An error text for the form, or ''. The node checks the same rules. */
export function mmdvmError(f: MMDVMForm): string {
  const dev = f.device.trim();
  if (dev && (!/^\/dev\/[A-Za-z0-9._-]+$/.test(dev) || dev === '/dev/.' || dev === '/dev/..')) return `The serial port must be a device in /dev, such as ${MMDVM_DEFAULT_DEVICE}`;
  if (!MMDVM_BAUDS.includes(+f.baud)) return `The baud rate must be one of ${MMDVM_BAUDS.join(', ')}`;
  for (const [name, v] of [['receive', f.rxMHz], ['transmit', f.txMHz]] as const) {
    if (!blank(v) && (+v < 100 || +v > 1000)) return `The ${name} frequency must be 100 to 1000 MHz`;
  }
  for (const [name, v] of MMDVM_HAT_MODES.map((h) => [h.label, f[h.offset]] as const)) {
    if (!blank(v) && (!Number.isInteger(+v) || Math.abs(+v) > 100000)) return `The ${name} receive offset must be a whole number from -100000 to 100000 Hz`;
  }
  if (!blank(f.rfPower) && (!Number.isInteger(+f.rfPower) || +f.rfPower < 0 || +f.rfPower > 100)) return 'RF power must be 0 to 100%';
  if (!blank(f.colorCode) && (!Number.isInteger(+f.colorCode) || +f.colorCode < 0 || +f.colorCode > 15)) return 'The color code must be 0 to 15';
  if (!blank(f.resetGpio) && (!Number.isInteger(+f.resetGpio) || +f.resetGpio < 0 || +f.resetGpio > 1023)) return 'The reset GPIO must be 0 to 1023';
  if (!MMDVM_HAT_MODES.some((h) => h.value === f.hatMode)) return 'The MMDVM mode must be DMR, YSF, NXDN, P25 or D-Star';
  if (!hatModeChoices(f.experimentalModes).some((h) => h.value === f.hatMode)) return `The ${hatModeOf(f.hatMode).label} MMDVM mode is experimental: turn on Experimental modes first`;
  if (!/^[0-9a-f]{0,3}$/i.test(f.p25Nac.trim())) return 'The P25 NAC must be hex, 000 to FFF';
  if (!blank(f.nxdnRan) && (!Number.isInteger(+f.nxdnRan) || +f.nxdnRan < 0 || +f.nxdnRan > 63)) return 'The NXDN RAN must be 0 to 63';
  if (!Number.isInteger(+f.voiceLevelDb) || +f.voiceLevelDb < -24 || +f.voiceLevelDb > 0) return 'The radio volume must be -24 to 0 dB';
  if (!validLevelerTarget(+f.levelerTargetDb)) return `The target loudness must be ${LEVELER_TARGET_MIN} to ${LEVELER_TARGET_MAX} dBov`;
  if (!validOutLevel(+f.outLevelDb)) return 'The outgoing level must be -12 to +6 dB in 0.5 steps';
  if (!blank(f.callGapMs) && !validAirMs(+f.callGapMs, CALL_GAP_MAX)) return `The gap between calls must be 0 to ${CALL_GAP_MAX} ms in steps of ${AIR_STEP_MS}`;
  if (!blank(f.radioDelayMs) && !validAirMs(+f.radioDelayMs, RADIO_DELAY_MAX)) return `The radio delay must be 0 to ${RADIO_DELAY_MAX} ms in steps of ${AIR_STEP_MS}`;
  if (!blank(f.cwIdLevel) && (!Number.isInteger(+f.cwIdLevel) || +f.cwIdLevel < 0 || +f.cwIdLevel > 100)) return 'The CW ID level must be 0 to 100%';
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
  if (f.split && hatSplitShown(f)) c.split = true; // Split needs a duplex DMR hat; left out otherwise
  if (!blank(f.rxMHz) && +f.rxMHz) c.rxFreqHz = Math.round(+f.rxMHz * 1e6);
  if (!blank(f.txMHz) && +f.txMHz) c.txFreqHz = Math.round(+f.txMHz * 1e6);
  if (!blank(f.rfPower)) c.rfPower = +f.rfPower;
  if (!blank(f.colorCode) && +f.colorCode !== MMDVM_DEFAULT_COLOR_CODE) c.colorCode = +f.colorCode;
  if (!blank(f.resetGpio)) c.resetGpio = +f.resetGpio;
  if (f.hatMode !== 'dmr') c.hatMode = f.hatMode;
  if (f.experimentalModes) c.experimentalModes = true; // off is the default and is left out
  const nac = f.p25Nac.trim();
  if (nac && parseInt(nac, 16) !== MMDVM_DEFAULT_P25_NAC) c.p25Nac = parseInt(nac, 16);
  if (!blank(f.nxdnRan) && +f.nxdnRan) c.nxdnRan = +f.nxdnRan;
  for (const { offset } of MMDVM_HAT_MODES) {
    const v = f[offset];
    if (!blank(v)) c[offset] = +v;
  }
  if (+f.voiceLevelDb) c.voiceLevelDb = +f.voiceLevelDb;
  if (!f.levelerOn) c.levelerOn = false; // on is the default and is left out
  if (!f.levelerMemoryOn) c.levelerMemoryOn = false;
  if (+f.levelerTargetDb !== LEVELER_TARGET_DEFAULT) c.levelerTargetDb = +f.levelerTargetDb; // the default is left out
  if (+f.outLevelDb) c.outLevelDb = +f.outLevelDb;
  if (!blank(f.callGapMs) && +f.callGapMs !== CALL_GAP_DEFAULT) c.callGapMs = +f.callGapMs;
  if (!blank(f.radioDelayMs) && +f.radioDelayMs !== RADIO_DELAY_DEFAULT) c.radioDelayMs = +f.radioDelayMs;
  if (f.cwId) c.cwId = true; // off is the default and is left out
  if (!blank(f.cwIdLevel) && +f.cwIdLevel !== CWID_LEVEL_DEFAULT) c.cwIdLevel = +f.cwIdLevel; // the default is left out; 0 is kept
  return c;
}

/** The received quality of an RF call: "BER 0.8 % · loss 0.0 %" (ber and loss are fractions). */
/** A BER or loss fraction as a percentage: 0.008 → "0.8 %". */
export const rfPct = (f: number): string => `${(f * 100).toFixed(1)} %`;
export const rfQualityText = (ber: number, loss: number): string => `BER ${rfPct(ber)} \u00b7 loss ${rfPct(loss)}`;

/** The last RF call line of the modem card: "Last RF call: 1234567 → 91, 4.2 s, BER 0.8 % · loss 0.0 %"; '' when there is none. The duration and quality are left out when not known. */
export function modemLastRxText(m: ModemInfo | null | undefined): string {
  const c = m?.lastRxCall;
  if (!c) return '';
  const ms = c.end ? Date.parse(c.end) - Date.parse(c.since) : NaN;
  const parts = [`${c.src} → ${c.private ? 'private ' : ''}${c.dst}`];
  if (Number.isFinite(ms) && ms >= 0) parts.push(`${(ms / 1000).toFixed(1)} s`);
  if (c.quality) parts.push(rfQualityText(c.quality.ber, c.quality.loss));
  return `Last RF call: ${parts.join(', ')}`;
}

/** The receive line of the modem card, from the node's rxState and rxCall; '' when it has nothing to say. */
export function modemRXText(m: ModemInfo | null | undefined): string {
  if (!m?.running) return '';
  switch (m.rxState) {
    case 'receiving': {
      const c = m.rxCall;
      if (!c) return 'Receiving a call';
      const q = c.quality ? `, ${rfQualityText(c.quality.ber, c.quality.loss)}` : '';
      return `Receiving a call on slot ${c.slot}: ${c.src} → ${c.private ? 'private ' : ''}${c.dst}${q}`;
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

/** The stored modem settings with only the DMR leveler changed: on (the default) leaves the field out, off stores false, every other field stays as stored. */
export function withLeveler(c: MMDVMConfig | undefined, on: boolean): MMDVMConfig {
  const { levelerOn: _old, ...rest } = c ?? {};
  return on ? rest : { ...rest, levelerOn: false };
}

/** The station to save for the DMR leveler on or off: the station as stored, with only radio.mmdvm.levelerOn changed. */
export function levelerBody(st: Station, on: boolean): Station {
  return { ...st, radio: { ...st.radio, mmdvm: withLeveler(st.radio.mmdvm, on) } };
}

/** The outgoing level's range and step, dB. */
export const OUT_LEVEL_MIN = -12;
export const OUT_LEVEL_MAX = 6;
export const OUT_LEVEL_STEP = 0.5;

/** An outgoing level the node accepts: -12 to +6 dB in 0.5 steps. */
export const validOutLevel = (db: number): boolean => Number.isFinite(db) && db >= OUT_LEVEL_MIN && db <= OUT_LEVEL_MAX && Number.isInteger(db / OUT_LEVEL_STEP);

/** db limited to -12..+6 and rounded to 0.5 dB (NaN is 0, and -0 is 0). */
export function clampOutLevel(db: number): number {
  if (!Number.isFinite(db)) return 0;
  return Math.min(OUT_LEVEL_MAX, Math.max(OUT_LEVEL_MIN, Math.round(db / OUT_LEVEL_STEP) * OUT_LEVEL_STEP)) + 0;
}

/** "Unchanged" at 0, else "+3.5 dB" or "\u22126 dB". */
export function outLevelLabel(db: number): string {
  if (!db) return 'Unchanged';
  return `${db > 0 ? '+' : '\u2212'}${Math.abs(db)} dB`;
}

/** The stored modem settings with only the outgoing level changed: 0 (the default) leaves the field out, every other field stays as stored. */
export function withOutLevel(c: MMDVMConfig | undefined, db: number): MMDVMConfig {
  const { outLevelDb: _old, ...rest } = c ?? {};
  const v = clampOutLevel(db);
  return v ? { ...rest, outLevelDb: v } : rest;
}

/** The station to save for a new outgoing level: the station as stored, with only radio.mmdvm.outLevelDb changed. */
export function outLevelBody(st: Station, db: number): Station {
  return { ...st, radio: { ...st.radio, mmdvm: withOutLevel(st.radio.mmdvm, db) } };
}

/** The stored modem settings with only the leveler's station memory changed: on (the default) leaves the field out, off stores false. */
export function withLevelerMemory(c: MMDVMConfig | undefined, on: boolean): MMDVMConfig {
  const { levelerMemoryOn: _old, ...rest } = c ?? {};
  return on ? rest : { ...rest, levelerMemoryOn: false };
}

/** The station to save for the station memory on or off: the station as stored, with only radio.mmdvm.levelerMemoryOn changed. */
export function levelerMemoryBody(st: Station, on: boolean): Station {
  return { ...st, radio: { ...st.radio, mmdvm: withLevelerMemory(st.radio.mmdvm, on) } };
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

// ---- The leveler's target loudness (mmdvm.levelerTargetDb). It sets how loud the leveler makes incoming network calls; it is not the
// radio level check's target for your own transmissions, which stays at -38 dBov.

export const LEVELER_TARGET_MIN = -44;
export const LEVELER_TARGET_MAX = -30;
export const LEVELER_TARGET_DEFAULT = -38;
export const LEVELER_TARGET_STEP = 1;

/** True when db is a whole number from -44 to -30. */
export const validLevelerTarget = (db: number): boolean => Number.isInteger(db) && db >= LEVELER_TARGET_MIN && db <= LEVELER_TARGET_MAX;

/** "-38 dBov (default)", "-34 dBov (4 dB louder)", "-41 dBov (3 dB quieter)". */
export function levelerTargetLabel(db: number): string {
  const d = db - LEVELER_TARGET_DEFAULT;
  return `\u2212${Math.abs(db)} dBov (${d === 0 ? 'default' : `${Math.abs(d)} dB ${d > 0 ? 'louder' : 'quieter'}`})`;
}

/** The stored modem settings with only the target loudness changed: the default leaves the field out, every other field stays as stored. */
export function withLevelerTarget(c: MMDVMConfig | undefined, db: number): MMDVMConfig {
  const { levelerTargetDb: _old, ...rest } = c ?? {};
  return db === LEVELER_TARGET_DEFAULT ? rest : { ...rest, levelerTargetDb: db };
}

/** The station to save for a new target loudness: the station as stored, with only radio.mmdvm.levelerTargetDb changed. */
export function levelerTargetBody(st: Station, db: number): Station {
  return { ...st, radio: { ...st.radio, mmdvm: withLevelerTarget(st.radio.mmdvm, db) } };
}
