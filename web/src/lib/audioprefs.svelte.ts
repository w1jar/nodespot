// The audio panel's settings as shared state (lib/audioprefs.ts): push-to-talk, Listen and the panel read the same object. The device lists
// are here too.
import { api } from './api';
import { AGC_DEFAULTS } from './audio';
import { clampManual, clampVolume, levelTargets, loadAudioPrefs, saveAudioPrefs, unmuted, type Gains, type Kind } from './audioprefs';

export const audio = $state(loadAudioPrefs());
const save = () => saveAudioPrefs($state.snapshot(audio));

export function setManual(on: boolean): void { audio.manual = on; save(); }
export function setManualGain(kind: Kind, db: number): void { audio.gains[kind] = clampManual(db); save(); }
export function setManualGains(g: Gains): void { audio.gains.digital = clampManual(g.digital); audio.gains.analog = clampManual(g.analog); save(); }
export function setMicDevice(id: string, name: string): void { audio.micId = id; audio.micName = id ? name : ''; save(); }
export function setOutDevice(id: string, name: string): void { audio.outId = id; audio.outName = id ? name : ''; save(); }
/** Moving the slider also ends a mute: whoever moves it wants to hear something. */
export function setVolume(v: number): void { audio.volume = clampVolume(v); audio.muted = false; save(); }
export function setListenHD(on: boolean): void { audio.hd = on; save(); }
export function setMuted(on: boolean): void { if (on) audio.muted = true; else Object.assign(audio, unmuted(audio)); save(); }

/** The node's side of it: the levels it aims for, and whether its AGC levels each transmission (Settings, Sound, Levels). */
export const leveling = $state({ targets: levelTargets(undefined), agcOn: AGC_DEFAULTS.radioAgc as boolean, known: false });
export async function loadLeveling(): Promise<void> {
  try {
    const adv = (await api.station()).advanced;
    leveling.targets = levelTargets(adv); leveling.agcOn = adv?.radioAgc ?? AGC_DEFAULTS.radioAgc; leveling.known = true;
  } catch { /* the defaults then */ }
}

/** The browser can send the page's sound to a chosen speaker (Chrome and Edge on a secure page). */
export const canPickSpeaker = (): boolean => typeof AudioContext !== 'undefined' && 'setSinkId' in AudioContext.prototype && !!navigator.mediaDevices?.enumerateDevices;

export const devices = $state({ all: [] as Pick<MediaDeviceInfo, 'kind' | 'deviceId' | 'label'>[] });
export async function loadDevices(): Promise<void> {
  try { devices.all = (await navigator.mediaDevices?.enumerateDevices?.() ?? []).map((d) => ({ kind: d.kind, deviceId: d.deviceId, label: d.label })); } catch { /* only the default then */ }
}
/** Keeps the lists current while something shows them. Returns the stop. */
export function watchDevices(): () => void {
  void loadDevices();
  const md = navigator.mediaDevices;
  md?.addEventListener?.('devicechange', loadDevices);
  return () => md?.removeEventListener?.('devicechange', loadDevices);
}
