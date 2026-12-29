// The audio panel's settings (Dashboard and Now Calling map): how this browser sends and plays sound. Pure; the state is in
// audioprefs.svelte.ts. Kept in this browser only, as every device has its own microphone and speaker. The browser auto-gain switch and the
// small mic gain that are used with Auto level on are older and stay in micCheck.ts.
import { baseMode, modeTitle } from './modes.ts';
import type { ModeInfo } from './types';

export const AUDIO_KEY = 'nodespot-audio';
/** The gain set by hand, dB. It reaches further than the mic gain used with Auto level: nothing else raises a quiet microphone. */
export const MANUAL_MIN = -12;
export const MANUAL_MAX = 30;
/** Listen volume, percent: 100 plays the audio as it comes. */
export const VOLUME_MAX = 200;

export interface AudioPrefs {
  /** Auto level is off: no browser auto-gain, no AGC on the node, only `gains`. */
  manual: boolean;
  /** The gain by network (netKey), dB; one that is missing is 0. */
  gains: Record<string, number>;
  /** The microphone and the speaker: '' is the system's default. The name is kept to say which one is missing. */
  micId: string; micName: string; outId: string; outName: string;
  volume: number; muted: boolean;
}
export const defaultAudioPrefs = (): AudioPrefs => ({ manual: false, gains: {}, micId: '', micName: '', outId: '', outName: '', volume: 100, muted: false });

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
  if (v.gains && typeof v.gains === 'object' && !Array.isArray(v.gains)) for (const [k, db] of Object.entries(v.gains)) if (typeof db === 'number' && clampManual(db)) p.gains[k] = clampManual(db);
  p.micId = text(v.micId); p.micName = text(v.micName); p.outId = text(v.outId); p.outName = text(v.outName);
  p.volume = within(v.volume, 0, VOLUME_MAX, 100);
  p.muted = v.muted === true;
  return p;
}
export function loadAudioPrefs(): AudioPrefs {
  try { return parseAudioPrefs(localStorage.getItem(AUDIO_KEY)); } catch { return defaultAudioPrefs(); }
}
export function saveAudioPrefs(p: AudioPrefs): void {
  try { localStorage.setItem(AUDIO_KEY, JSON.stringify(p)); } catch { /* storage may be blocked */ }
}

const DMR_NETS = ['bm', 'dmr', 'tgif', 'beacon'];
/** The network a gain is kept for: every DMR network shares one, each other mode has its own ('' without a mode). */
export function netKey(mode: string | undefined): string {
  const m = baseMode(mode);
  return DMR_NETS.includes(m) ? 'dmr' : m;
}
/** What that gain is called: "DMR", "ASL", "D-Star". */
export const netLabel = (mode: string | undefined, modes: ModeInfo[] = []): string => (netKey(mode) === 'dmr' ? 'DMR' : mode ? modeTitle(mode, modes) : '');

/** Listen plays nothing whatever arrives: muted, or the volume at 0. */
export const silent = (p: Pick<AudioPrefs, 'muted' | 'volume'>): boolean => p.muted || p.volume <= 0;
/** The factor Listen is played with. */
export const playGain = (p: Pick<AudioPrefs, 'muted' | 'volume'>): number => (silent(p) ? 0 : p.volume / 100);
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
