// Pure helpers of the Dashboard: the compact status line (schedule summary, when it opens by itself), the choices of the mode switch
// sheet, and the call timer in a mode card's header.
import { evLabel, nodeParts } from './schedules.ts';
import { sortModes, visibleModes, hiddenModes } from './modes.ts';
import { durationSec, mmss } from './nowcalling.ts';
import type { ModeInfo, NowCall, SchedulesSnapshot } from './types';

/** The status line's short schedule text, '' with no schedules: "Running: Net until 20:30", "Paused", "Next 07:00". */
export function scheduleBrief(snap: SchedulesSnapshot | null | undefined): { text: string; tone: 'ok' | 'warn' | 'muted' } {
  if (!snap || snap.schedules.length === 0) return { text: '', tone: 'muted' };
  const run = snap.active.map((a) => ({ a, s: snap.schedules.find((x) => x.id === a.id) })).find((r) => r.s);
  if (run?.s) return { text: `Running: ${run.s.name || evLabel({ ...run.s, action: 'connect' })} until ${nodeParts(run.a.end).time}`, tone: 'ok' };
  if (!snap.enabled) return { text: 'Schedules paused', tone: 'warn' };
  const next = snap.upcoming[0];
  return next ? { text: `Next ${nodeParts(next.at).time}`, tone: 'muted' } : { text: 'No schedule upcoming', tone: 'muted' };
}

/** Whether the status line opens its details by itself: a schedule runs, schedules are paused or a window was cancelled, the node is down. */
export function statusOpen(o: { snap?: SchedulesSnapshot | null; nodeDown?: boolean; levelsWarn?: boolean }): boolean {
  const s = o.snap;
  return !!o.nodeDown || !!o.levelsWarn || (!!s && s.schedules.length > 0 && (s.active.length > 0 || !s.enabled || !!s.lastCancel));
}

/** One line of the mode switch sheet. `other`: Split, the mode runs on the other slot (it cannot run on both). */
export interface SwitchOption { m: ModeInfo; current: boolean; other: boolean }

/**
 * The modes the switch sheet lists, as the Connections page's mode row does: every mode in its order, the hidden ones left out unless running.
 * `slot` 1 or 2: Split timeslots, `current` is that slot's mode and `otherMode` the other slot's. Returns the lines and the number of hidden modes.
 */
export function switchOptions(modes: ModeInfo[], hidden: readonly string[] | undefined, current: string, otherMode = ''): { lines: SwitchOption[]; hidden: number } {
  const list = sortModes(modes), running = [current, otherMode].filter(Boolean);
  return {
    lines: visibleModes(list, hidden, running).map((m) => ({ m, current: !!current && m.name === current, other: !!otherMode && m.name === otherMode })),
    hidden: hiddenModes(list, hidden, running).length,
  };
}

/** The elapsed "mm:ss" of the call on a card, '' when nobody talks. */
export const cardTimer = (call: NowCall | null | undefined, now: number): string => (call?.active ? mmss(durationSec(call, now) ?? 0) : '');

/** The settings of a connection on the Connections page (the card's gear). */
export const connectionHref = (mode: string): string => `#/connections?mode=${encodeURIComponent(mode)}`;
