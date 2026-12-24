// The Pinned row, shared by the Dashboard (SlotCards) and the Now Calling map: which pinned favorites show, and what each one says about its link.
import { app } from './store.svelte';
import { added } from './modeset.svelte';
import { tiles } from './tiles.svelte';
import { bmShared } from './bmstate.svelte';
import { modeTitle, pinnedFavorites, rowModes } from './modes';
import { isSplit, modeOnSlot } from './hatsplit';
import { backgroundPinTiles, shownPins, type PinTile } from './dashboard';
import type { Favorite } from './types';

/** The modes the radio runs now: one per timeslot in Split, else the active one. */
const running = (): string[] => (isSplit(app.node) ? [modeOnSlot(app.node, 1), modeOnSlot(app.node, 2)] : [app.node?.active ?? '']).filter(Boolean);

export const pinRow = {
  get running(): string[] { return running(); },
  /** The pinned favorites of the modes in the mode row (added, or running), including those of the mode(s) a tile runs. The pins of other modes are
   * only hidden: they stay stored in place and return when the mode is added. */
  get shown(): Favorite[] { return shownPins(pinnedFavorites(app.favorites), rowModes(app.modes, added.names, running()).map((m) => m.name)); },
  /** BrandMeister in the background: its statics (GET /api/bm, trackBM) make its pins' dots green, and red while a call comes in on one. */
  get needsBM(): boolean { return !!app.node?.background?.some((b) => b.mode === 'bm' && app.modes.find((m) => m.name === 'bm')?.connection === 'homebrew'); },
  /** What the pins are matched against: the tiles (red while they transmit a network call) and the modes running in the background. */
  get sources(): PinTile[] {
    return [...tiles.list.map((c) => ({ ...c, tx: c.live === 'remote', statics: c.statics, liveTg: c.liveTg })), ...backgroundPinTiles(app.node, app.modes, pinRow.needsBM ? bmShared.st : null)];
  },
};

/** What a tap on a pin does, for its title and screen readers. */
export function pinTitle(f: Favorite): string {
  const runs = running().includes(f.mode);
  return `${runs ? 'Connect' : 'Switch to'} ${modeTitle(f.mode, app.modes)} ${runs ? 'to' : 'and connect to'} ${f.label || f.target}`;
}
