// The Dashboard's added modes (Settings.addedModes), shared by the mode row, the pickers and the tuner. See addedModeNames for the upgrade rule.
import { api } from './api';
import { app } from './store.svelte';
import { settings } from './settings.svelte';
import { addedModeNames, withAdded } from './modes';

export const added = {
  /** The added modes' names, in the user's order (every mode not hidden on a node that never saved the list). */
  get names(): string[] { return addedModeNames(app.modes, settings.hiddenModes, settings.addedModes, settings.modeOrder); },
};

/** Add one mode to the row (on) or take it off. Settings, favorites and schedules stay. The server tells every client. */
export async function setModeAdded(name: string, on: boolean): Promise<void> {
  const next = withAdded(added.names, name, on);
  const s = await api.setAddedModes(next);
  settings.addedModes = s.addedModes ?? next;
}
