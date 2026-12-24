// Which settings pages hold changes that are not saved. Each save bar reports its own; the sidebar shows them and the
// shell keeps such a page alive while another one is open.
import { getContext, setContext } from 'svelte';

const KEY = 'settings-unit';
let next = 0;
const bars = $state<Record<string, { unit: string; names: string[]; pages?: string[] }>>({});

export function setUnit(unit: string) { setContext(KEY, unit); }
/** Called once by a save bar; the returned function reports its changed settings, and the pages they are on when the unit is on several. */
export function reporter(): { report: (names: string[], pages?: string[]) => void; drop: () => void } {
  const unit = getContext<string | undefined>(KEY) ?? '', id = String(next++);
  return {
    report: (names, pages) => { if (names.length) bars[id] = { unit, names, pages }; else delete bars[id]; },
    drop: () => { delete bars[id]; },
  };
}
export const unitDirty = (unit: string) => Object.values(bars).some((b) => b.unit === unit);
/** A page (its id and the keys of its units) with something to save on it. */
export const pageDirty = (page: string, unitKeys: string[]) => Object.values(bars).some((b) => unitKeys.includes(b.unit) && (!b.pages || b.pages.includes(page)));
/** How many save bars have something to save; changes when one is saved or discarded. */
export const dirtyCount = () => Object.keys(bars).length;
