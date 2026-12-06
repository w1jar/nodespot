<script lang="ts">
  // Each live caller opens the one details sheet (NowCallingSheet).
  import { app, clock } from '../lib/store.svelte';
  import { followNow as follow } from '../lib/callsheet.svelte';
  import { ariaLabel, halvesLabel, slotHalves, durationSec, idleLine, modeHref, mainLine, mmss, noModeNote, sourceLabel, stripState } from '../lib/nowcalling';
  import { hasSlots, perSlotActive } from '../lib/modes';
  import { isSplit } from '../lib/hatsplit';
  import type { NowCall } from '../lib/types';
  import NowCallingStrip from './NowCallingStrip.svelte';
  import NowCallingSheet from './NowCallingSheet.svelte';

  // Both slots of the hat in use: the source names the slot of a call (TG 91 · TS1).
  // In Split timeslots the slot is the hat's: every call names it, next to its network (the source line starts with the mode).
  const hatSplit = $derived(isSplit(app.node));
  const slots = (c: NowCall) => hatSplit || hasSlots(app.modes.find((m) => m.name === c.kind));
  const st = $derived(stripState(app.nowcalling));
  const now = $derived(clock.now);
  // The active mode keeps a talkgroup per slot: the bar is two fixed halves, TS1 and TS2, whatever is talking.
  const split = $derived(!!app.node?.active && perSlotActive(app.modes.find((m) => m.name === app.node?.active), app.node?.mode));
  const halves = $derived(slotHalves(app.nowcalling));
</script>

{#if split}
  <NowCallingStrip mode={halves.some((h) => h.call) ? 'talking' : 'idle'} label={halvesLabel(halves, now)} halves={halves.map((h) => ({ slot: h.slot, call: h.call ? { source: sourceLabel(h.call, true), main: mainLine(h.call), secs: mmss(durationSec(h.call, now) ?? 0), caller: follow(h.call, true) } : null, last: h.call || !h.last ? '' : idleLine(h.last, now), href: modeHref(h.call?.kind ?? h.last?.kind ?? app.node?.active, h.slot) }))} />
{:else if st.mode === 'talking'}
  <NowCallingStrip mode="talking" label={ariaLabel(st, now)} calls={st.calls ? st.calls.map((c) => ({ source: sourceLabel(c, true), main: mainLine(c), secs: mmss(durationSec(c, now) ?? 0), caller: follow(c, true) })) : []} source={sourceLabel(st.call, slots(st.call))} main={mainLine(st.call)} note={noModeNote(st.call)} caller={follow(st.call, slots(st.call))} secs={mmss(durationSec(st.call, now) ?? 0)} href={modeHref(st.call?.kind || app.node?.active, st.call?.slot)} />
{:else if st.mode === 'idle'}
  <NowCallingStrip mode="idle" label={ariaLabel(st, now)} idle={idleLine(st.call, now)} href={modeHref(st.call?.kind || app.node?.active, st.call?.slot)} />
{/if}


<NowCallingSheet />
