<script lang="ts">
  // Each live caller opens the one details sheet (NowCallingSheet).
  import { app, clock } from '../lib/store.svelte';
  import { followNow as follow } from '../lib/callsheet.svelte';
  import { ariaLabel, forModes, halfLink, halvesLabel, slotHalves, durationSec, agoShort, callerFromNow, sinceSec, modeHref, mainLine, mmss, noModeNote, sourceLabel, stripState } from '../lib/nowcalling';
  import { hasSlots, perSlotActive } from '../lib/modes';
  import { isDuplexHat, isSplit, modeOnSlot } from '../lib/hatsplit';
  import { router } from '../lib/router.svelte';
  import type { NowCall } from '../lib/types';
  import { tiles } from '../lib/tiles.svelte';
  import { listenSlots } from '../lib/tiles';
  import NowCallingStrip from './NowCallingStrip.svelte';
  import NowCallingSheet from './NowCallingSheet.svelte';

  // Both slots of the hat in use: the source names the slot of a call (TG 91 · TS1).
  // In Split timeslots the slot is the hat's: every call names it, next to its network (the source line starts with the mode).
  const hatSplit = $derived(isSplit(app.node));
  const slots = (c: NowCall) => hatSplit || hasSlots(app.modes.find((m) => m.name === c.kind));
  // Only the active mode's callers: calls heard on a background mode are not shown here (Split: the mode of each slot).
  const active = $derived((hatSplit ? [modeOnSlot(app.node, 1), modeOnSlot(app.node, 2)] : [app.node?.active ?? '']).filter(Boolean));
  const nc = $derived(forModes(app.nowcalling, active));
  const st = $derived(stripState(nc));
  const now = $derived(clock.now);
  // The active mode keeps a talkgroup per slot: the bar is two fixed halves, TS1 and TS2, whatever is talking.
  const split = $derived(!!app.node?.active && perSlotActive(app.modes.find((m) => m.name === app.node?.active), app.node?.mode));
  const halves = $derived(slotHalves(nc));
  // Split timeslots: the same two halves, each with its own mode (the source names the mode and network, the link goes to the slot's mode).
  const twoHalves = $derived(hatSplit || split);
  const linkOf = (h: (typeof halves)[number]) => halfLink(h, hatSplit ? modeOnSlot(app.node, h.slot) : null, app.node?.active);
  // The Dashboard's radio tiles show each slot's (or the one mode's) caller and call timer themselves: the strip stays away there while a tile has a mode.
  const cardsShown = $derived(router.path === '/' && (hatSplit || isDuplexHat(app.node, app.modes) || !!app.node?.active));
  // The Listen buttons: one per tile that can be heard (a half each on two slots, one on the single strip).
  const hear = $derived(listenSlots(tiles.list));
  // A last-heard call as the strip's two lines: the same source and main lines as when talking, the age instead of the timer.
  const lastLine = (c: NowCall, sl: boolean, cs: boolean) => ({ source: sourceLabel(c, sl), main: mainLine(c), secs: agoShort(sinceSec(c, now)), caller: () => callerFromNow(c, cs) });
  const noneText = (slot: number) => (hatSplit ? halfLink(halves[slot - 1], modeOnSlot(app.node, slot)).none : '');
</script>

{#if !cardsShown && twoHalves}
  <NowCallingStrip {hear} mode={halves.some((h) => h.call) ? 'talking' : 'idle'} label={halvesLabel(halves, now, !hatSplit, noneText)} halves={halves.map((h) => ({ slot: h.slot, call: h.call ? { source: sourceLabel(h.call, !hatSplit), main: mainLine(h.call), secs: mmss(durationSec(h.call, now) ?? 0), caller: follow(h.call, true) } : null, last: h.call || !h.last || linkOf(h).none ? null : lastLine(h.last, !hatSplit, true), href: linkOf(h).href, none: linkOf(h).none }))} />
{:else if !cardsShown && st.mode === 'talking'}
  <NowCallingStrip {hear} mode="talking" label={ariaLabel(st, now)} calls={st.calls ? st.calls.map((c) => ({ source: sourceLabel(c, true), main: mainLine(c), secs: mmss(durationSec(c, now) ?? 0), caller: follow(c, true) })) : []} source={sourceLabel(st.call, slots(st.call))} main={mainLine(st.call)} note={noModeNote(st.call)} caller={follow(st.call, slots(st.call))} secs={mmss(durationSec(st.call, now) ?? 0)} href={modeHref(st.call?.kind || app.node?.active, st.call?.slot)} />
{:else if !cardsShown && st.mode === 'idle'}
  <NowCallingStrip {hear} mode="idle" label={ariaLabel(st, now)} {...lastLine(st.call, slots(st.call), slots(st.call))} href={modeHref(st.call?.kind || app.node?.active, st.call?.slot)} />
{/if}


<NowCallingSheet />
