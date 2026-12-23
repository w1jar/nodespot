// The short values beside the pages in the Settings sidebar. Empty: nothing to say.
import { savedHatMode, hatModeOf } from './mmdvm.ts';
import type { NodeJSON, Station } from './types';

const mhz = (v: number) => (Number.isInteger(v) ? v.toFixed(1) : String(+v.toFixed(4))) + ' MHz';
type NodeRadio = { radio: Pick<NodeJSON['radio'], 'kind' | 'sa818' | 'present' | 'preset'> } | null;

export function interfaceValue(st: Pick<Station, 'radio'> | null, node: NodeRadio): string {
  const r = node?.radio;
  if (!r) return '';
  if (r.kind === 'mmdvm') return 'MMDVM hat';
  if ((r.preset ?? st?.radio.preset ?? '').startsWith('k4h818')) return 'K4H818';
  if (r.sa818) return 'SA818';
  return r.present ? 'Sound chip' : 'None';
}

export function channelValue(st: Pick<Station, 'radio'> | null, node: NodeRadio): string {
  const r = node?.radio, s = st?.radio;
  if (!r || !s) return '';
  if (r.kind === 'mmdvm') return s.mmdvm?.txFreqHz ? `${hatModeOf(savedHatMode(s.mmdvm)).label}, ${mhz(s.mmdvm.txFreqHz / 1e6)}` : '';
  if ((r.preset ?? s.preset ?? '').startsWith('k4h818')) return s.k4h818?.rxMHz ? mhz(s.k4h818.rxMHz) : '';
  return r.sa818 && s.frequencyMHz ? mhz(s.frequencyMHz) : '';
}

export function displayValue(st: Pick<Station, 'display'> | null): string {
  if (!st) return '';
  return !st.display?.enabled ? 'Off' : st.display.type === 'nextion' ? 'Nextion' : 'OLED';
}
