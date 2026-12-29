// The audio panel's settings as shared state (lib/audioprefs.ts): push-to-talk, Listen and the panel read the same object. The device lists
// are here too.
import { clampManual, clampVolume, loadAudioPrefs, saveAudioPrefs, unmuted } from './audioprefs';

export const audio = $state(loadAudioPrefs());
const save = () => saveAudioPrefs($state.snapshot(audio));

export function setManual(on: boolean): void { audio.manual = on; save(); }
export const manualGain = (net: string): number => audio.gains[net] ?? 0;
export function setManualGain(net: string, db: number): void {
  if (!net) return;
  const v = clampManual(db);
  if (v) audio.gains[net] = v; else delete audio.gains[net];
  save();
}
export function setMicDevice(id: string, name: string): void { audio.micId = id; audio.micName = id ? name : ''; save(); }
export function setOutDevice(id: string, name: string): void { audio.outId = id; audio.outName = id ? name : ''; save(); }
/** Moving the slider also ends a mute: whoever moves it wants to hear something. */
export function setVolume(v: number): void { audio.volume = clampVolume(v); audio.muted = false; save(); }
export function setMuted(on: boolean): void { if (on) audio.muted = true; else Object.assign(audio, unmuted(audio)); save(); }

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
