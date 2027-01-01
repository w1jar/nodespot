// The audio panel's settings (Dashboard and Now Calling map): how this browser sends and plays sound. Pure; the state is in
// audioprefs.svelte.ts. Kept in this browser only, as every device has its own microphone and speaker. The browser auto-gain switch and the
// small mic gain that are used with Auto level on are older and stay in micCheck.ts.
import { baseMode } from './modes.ts';
import { gainText, type Speech } from './micCheck.ts';
import type { StationAdvanced } from './types';

export const AUDIO_KEY = 'nodespot-audio';
/** The gain set by hand, dB. It reaches further than the mic gain used with Auto level: nothing else raises a quiet microphone. */
export const MANUAL_MIN = -12;
export const MANUAL_MAX = 30;
/** Listen volume, percent: 100 plays the audio as it comes; above that it is boosted, by BOOST_DB at VOLUME_MAX (twice the signal would be only 6 dB, hardly louder). */
export const VOLUME_MAX = 200, BOOST_DB = 15;

/** The gain set by hand is one for the digital modes and one for the analog ones, the split the node makes for its own level targets. */
export type Kind = 'digital' | 'analog';
export type Gains = Record<Kind, number>;
export const KINDS: { kind: Kind; label: string }[] = [
  { kind: 'digital', label: 'Digital (DMR, YSF, P25 and others)' },
  { kind: 'analog', label: 'Analog (ASL, EchoLink)' },
];

export interface AudioPrefs {
  /** Auto level is off: no browser auto-gain, no AGC on the node, only `gains`. */
  manual: boolean;
  /** The gains set by hand, dB. */
  gains: Gains;
  /** The microphone and the speaker: '' is the system's default. The name is kept to say which one is missing. */
  micId: string; micName: string; outId: string; outName: string;
  volume: number; muted: boolean;
  /** HD in Listen: ask the node for 48 kHz audio; off uses much less data. */
  hd: boolean;
}
export const defaultAudioPrefs = (): AudioPrefs => ({ manual: false, gains: { digital: 0, analog: 0 }, micId: '', micName: '', outId: '', outName: '', volume: 100, muted: false, hd: true });

const within = (v: unknown, lo: number, hi: number, def: number): number => (typeof v === 'number' && Number.isFinite(v) ? Math.min(hi, Math.max(lo, Math.round(v))) : def);
export const clampManual = (db: number): number => within(db, MANUAL_MIN, MANUAL_MAX, 0);
export const clampVolume = (v: number): number => within(v, 0, VOLUME_MAX, 100);

/** The stored text as settings; whatever is unusable gives its default. */
export function parseAudioPrefs(raw: string | null | undefined): AudioPrefs {
  const p = defaultAudioPrefs();
  let v: Record<string, unknown>;
  try { v = JSON.parse(raw ?? ''); } catch { return p; }
  if (!v || typeof v !== 'object' || Array.isArray(v)) return p;
  const text = (x: unknown) => (typeof x === 'string' ? x : '');
  p.manual = v.manual === true;
  const g = (v.gains && typeof v.gains === 'object' ? v.gains : {}) as Record<string, unknown>;
  for (const { kind } of KINDS) p.gains[kind] = within(g[kind], MANUAL_MIN, MANUAL_MAX, 0);
  p.micId = text(v.micId); p.micName = text(v.micName); p.outId = text(v.outId); p.outName = text(v.outName);
  p.volume = within(v.volume, 0, VOLUME_MAX, 100);
  p.muted = v.muted === true;
  p.hd = v.hd !== false; // on for settings saved before it existed
  return p;
}
export function loadAudioPrefs(): AudioPrefs {
  try { return parseAudioPrefs(localStorage.getItem(AUDIO_KEY)); } catch { return defaultAudioPrefs(); }
}
export function saveAudioPrefs(p: AudioPrefs): void {
  try { localStorage.setItem(AUDIO_KEY, JSON.stringify(p)); } catch { /* storage may be blocked */ }
}

const ANALOG = ['allstar', 'echolink'], ANALOG_CODECS = ['plain', 'gsm', 'ulaw'];
/** Which gain a mode is sent with ('' without a mode). The Parrot goes by its codec. */
export function gainKind(mode: string | undefined, parrotCodec = 'plain'): Kind | '' {
  const m = baseMode(mode);
  if (!m || m === 'rf') return '';
  return (m === 'echotest' ? ANALOG_CODECS.includes(parrotCodec) : ANALOG.includes(m)) ? 'analog' : 'digital';
}

/** The levels the node aims for, dBFS, as in internal/native/node/levels.go (LevelsFor): the target of the modes, the level set in Settings and the
 *  correction the guided test found for the codec. A fixed level replaces all three. The digital modes' codecs differ a little; AMBE (DMR, YSF,
 *  NXDN) stands for them all. */
export function levelTargets(adv: Pick<StationAdvanced, 'rxAgcTargetDb' | 'rxLevelDb' | 'levelTrimDb'> | undefined): Gains {
  const at = (v: number) => Math.min(-6, Math.max(-40, v));
  const one = (base: number, codec: string) => at(adv?.rxAgcTargetDb || base + (adv?.rxLevelDb ?? 0) + (adv?.levelTrimDb?.[codec] ?? 0));
  return { digital: one(-25, 'ambe'), analog: one(-22, 'ulaw') };
}

/** What a mic test says with the level set by hand: the gain for each kind of mode. The take is the microphone as it is, without a gain. */
export interface HandVerdict { kind: 'good' | 'set' | 'clip'; text: string; gains: Gains; /** The gains differ from the ones in use. */ change: boolean; /** A gain does not fit the slider. */ limited: boolean }
const HAND_TOLERANCE_DB = 3;
export function handVerdict(res: { speech: Speech | null; clip: boolean } | null, targets: Gains, now: Gains): HandVerdict | null {
  if (!res?.speech) return null;
  const db = res.speech.dbov, want = { digital: Math.round(targets.digital - db), analog: Math.round(targets.analog - db) };
  const gains = { digital: clampManual(want.digital), analog: clampManual(want.analog) };
  const limited = KINDS.some(({ kind }) => gains[kind] !== want[kind]);
  const near = KINDS.every(({ kind }) => Math.abs(gains[kind] - now[kind]) <= HAND_TOLERANCE_DB);
  if (res.clip) return { kind: 'clip', text: "The microphone itself is too loud: lower it in your system's sound settings and test again", gains, change: false, limited };
  if (near) return { kind: 'good', text: 'Good', gains, change: false, limited };
  return { kind: 'set', text: `Your voice needs ${gainsText(gains)}`, gains, change: true, limited };
}
export const gainsText = (g: Gains): string => `digital ${gainText(g.digital)}, analog ${gainText(g.analog)}`;

/** Listen plays nothing whatever arrives: muted, or the volume at 0. */
export const silent = (p: Pick<AudioPrefs, 'muted' | 'volume'>): boolean => p.muted || p.volume <= 0;
/** The factor Listen is played with, up to 1. */
export const playGain = (p: Pick<AudioPrefs, 'muted' | 'volume'>): number => (silent(p) ? 0 : Math.min(1, p.volume / 100));
/** The factor above 100%: it goes through the limiter (lib/listen.ts), so loud callers are not clipped. */
export const playBoost = (p: Pick<AudioPrefs, 'volume'>): number => 10 ** (BOOST_DB * Math.max(0, p.volume - 100) / (VOLUME_MAX - 100) / 20);
/** The settings that make Listen heard again: a volume of 0 goes back to 100%. */
export const unmuted = (p: Pick<AudioPrefs, 'muted' | 'volume'>): { muted: boolean; volume: number } => ({ muted: false, volume: p.volume > 0 ? p.volume : 100 });

export interface Device { id: string; name: string }
type MediaDevice = Pick<MediaDeviceInfo, 'kind' | 'deviceId' | 'label'>;
/** The devices of a kind to choose from, the system default first. A browser names and lists them only once the microphone was allowed: until then there is only the default. `chosen` stays in the list when it is not connected. */
export function deviceChoices(all: MediaDevice[], kind: 'audioinput' | 'audiooutput', chosen: Device): Device[] {
  const out: Device[] = [{ id: '', name: 'System default' }];
  for (const d of all) {
    if (d.kind !== kind || !d.deviceId || !d.label || d.deviceId === 'default' || d.deviceId === 'communications') continue;
    if (!out.some((x) => x.id === d.deviceId)) out.push({ id: d.deviceId, name: d.label });
  }
  if (chosen.id && !out.some((x) => x.id === chosen.id)) out.push({ id: chosen.id, name: `${chosen.name || 'Chosen device'} (not connected)` });
  return out;
}
/** The browser hides the device names until the microphone was allowed. */
export const devicesHidden = (all: MediaDevice[]): boolean => !all.some((d) => d.kind === 'audioinput' && !!d.label);
