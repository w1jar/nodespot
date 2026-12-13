// The radio tiles of the Dashboard as shared state: SlotCards draws them, the Now calling bar and the Listen keeper read the same list (lib/tiles.ts).
import { app } from './store.svelte';
import { bmShared } from './bmstate.svelte';
import { followTalker } from './callsheet.svelte';
import { reconnectSlot, unlinkMode, unlinkSlot } from './slotactions.svelte';
import { settings } from './settings.svelte';
import { tileModels, type Model } from './tiles';

const models = $derived(tileModels({ node: app.node, modes: app.modes, favorites: app.favorites, bm: bmShared.st, nowcalling: app.nowcalling, staticOrder: settings.staticOrder }, { unlinkSlot, unlinkMode, reconnectSlot, followTalker }));

export const tiles = { get list(): Model[] { return models; } };
