<script lang="ts">
  import { app, clock } from '../lib/store.svelte';
  import { agoText, ariaLabel, halvesLabel, slotHalves, durationSec, durText, idleLine, mainLine, mmss, noModeNote, placeFull, qrzUrl, radioidUrl, sinceSec, sourceDetail, sourceLabel, sourceShort, stripState, who } from '../lib/nowcalling';
  import { hasSlots, perSlotActive } from '../lib/modes';
  import type { SheetRow } from '../lib/nowcalling';
  import type { NowCall } from '../lib/types';
  import NowCallingStrip from './NowCallingStrip.svelte';
  import NowCallingSheet from './NowCallingSheet.svelte';

  // Both slots of the hat in use: the source names the slot of a call (TG 91 · TS1).
  const slots = (c: NowCall) => hasSlots(app.modes.find((m) => m.name === c.kind));
  const st = $derived(stripState(app.nowcalling));
  const now = $derived(clock.now);
  // The active mode keeps a talkgroup per slot: the bar is two fixed halves, TS1 and TS2, whatever is talking.
  const split = $derived(!!app.node?.active && perSlotActive(app.modes.find((m) => m.name === app.node?.active), app.node?.mode));
  const halves = $derived(slotHalves(app.nowcalling));
  let open = $state(false);
  // The strip going away (no history) closes the sheet.
  $effect(() => { if (st.mode === 'none' && !split) open = false; });

  const recent = $derived((app.nowcalling?.recent ?? []).slice(0, 5));
  // The details show the talker, or the last one heard while idle.
  const shown = $derived(st.mode === 'none' ? null : st.call);
  // Two calls at once (one per slot): the sheet lists both, in slot order.
  const both = $derived(st.mode === 'talking' && st.calls ? st.calls : shown ? [shown] : []);
  const startedAt = (c: NowCall) => new Date(c.start).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  const lenOf = (c: NowCall) => durText(durationSec(c, now));

  function rowsOf(c: NowCall): SheetRow[] {
    const r: SheetRow[] = [{ label: 'Source', value: sourceDetail(c, slots(c)) }, { label: 'Callsign', value: who(c), cls: 'font-semibold' }];
    if (c.kind === 'allstar') {
      if (c.desc) r.push({ label: 'Description', value: c.desc });
      if (c.location) r.push({ label: 'Place', value: c.location });
    } else {
      if (c.name) r.push({ label: 'Name', value: c.name, note: c.source ? `via ${c.source}` : '' });
      const place = placeFull(c) || c.location;
      if (place) r.push({ label: 'Place', value: place });
    }
    if (c.dmrId) r.push({ label: 'DMR ID', value: c.dmrId, cls: 'font-mono' });
    r.push({ label: 'Started', value: startedAt(c) }, { label: 'Duration', value: c.active ? mmss(durationSec(c, now) ?? 0) : lenOf(c) || 'unknown', cls: 'tabular-nums' });
    return r;
  }
  function linksOf(c: NowCall): { label: string; href: string }[] {
    const l: { label: string; href: string }[] = [];
    if (qrzUrl(c.call)) l.push({ label: 'QRZ lookup', href: qrzUrl(c.call) });
    if (radioidUrl(c)) l.push({ label: 'radioid.net', href: radioidUrl(c) });
    return l;
  }
</script>

{#if split}
  <NowCallingStrip mode={halves.some((h) => h.call) ? 'talking' : 'idle'} label={halvesLabel(halves, now)} halves={halves.map((h) => ({ slot: h.slot, call: h.call ? { source: sourceLabel(h.call, true), main: mainLine(h.call), secs: mmss(durationSec(h.call, now) ?? 0) } : null, last: h.call || !h.last ? '' : idleLine(h.last, now) }))} onclick={() => (open = true)} />
{:else if st.mode === 'talking'}
  <NowCallingStrip mode="talking" label={ariaLabel(st, now)} calls={st.calls ? st.calls.map((c) => ({ source: sourceLabel(c, true), main: mainLine(c), secs: mmss(durationSec(c, now) ?? 0) })) : []} source={sourceLabel(st.call, slots(st.call))} main={mainLine(st.call)} note={noModeNote(st.call)} secs={mmss(durationSec(st.call, now) ?? 0)} onclick={() => (open = true)} />
{:else if st.mode === 'idle'}
  <NowCallingStrip mode="idle" label={ariaLabel(st, now)} idle={idleLine(st.call, now)} onclick={() => (open = true)} />
{/if}

<NowCallingSheet bind:open title={st.mode === 'talking' ? 'Now calling' : 'Last heard'} rows={both.flatMap(rowsOf)} links={both.flatMap(linksOf)}>
  {#if shown && noModeNote(shown)}<p class="badge border-warn text-warn" data-testid="nc-sheet-note">{noModeNote(shown)}</p>{/if}
  <section aria-label="Recent">
    <h3 class="mb-1 text-xs font-semibold uppercase tracking-wide text-muted">Recent</h3>
    {#if recent.length === 0}
      <p class="text-muted">Nobody else heard yet.</p>
    {:else}
      <ul class="divide-y divide-line">
        {#each recent as r, i (r.id + i)}
          <li class="flex min-h-11 items-center gap-2 py-1">
            <span class="min-w-0 flex-1">
              <span class="block truncate font-medium">{who(r)}</span>
              <span class="block truncate text-xs text-muted">{sourceShort(r, slots(r))}</span>
            </span>
            <span class="shrink-0 text-right text-xs text-muted"><span class="block">{agoText(sinceSec(r, now))}</span>{#if lenOf(r)}<span class="block">{lenOf(r)}</span>{/if}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</NowCallingSheet>
