<script lang="ts">
  // Split timeslots: one card per slot (TS1, TS2) with its mode, state, target (or BrandMeister statics), talker, mode picker and favorites.
  // Used by the Dashboard and the top of the Modes page. Actions, busy and the slot picker dialog live in lib/slotactions.svelte.ts.
  import { app } from '../lib/store.svelte';
  import { modeTitle, pickerModes, stateText, targetText } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { modeStatics, slotLine, staticsKnown } from '../lib/tglist';
  import { isSplit, slotCards, splitFavorites, modeOnSlot, tsName } from '../lib/hatsplit';
  import { settings } from '../lib/settings.svelte';
  import { followTalker } from '../lib/callsheet.svelte';
  import { pickMode, slotUi, tap, unlinkSlot, doTap } from '../lib/slotactions.svelte';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import Unplug from '@lucide/svelte/icons/unplug';

  const node = $derived(app.node);
  const cards = $derived(isSplit(node) ? slotCards(node, app.modes) : []);
  const FAV_CAP = 8;
  // BrandMeister on a slot shows its statics on that slot's card.
  const bmSplit = $derived(cards.some((c) => c.mode === 'bm' && c.info?.connection === 'homebrew'));
  $effect(() => { if (bmSplit) return trackBM(); });
</script>

{#if cards.length}
<div class="grid grid-cols-1 gap-2 md:grid-cols-2" data-testid="slot-cards">
  {#each cards as c (c.slot)}
  {@const st = c.status}
  {@const ours = [st?.talker, ...(st?.talkers ?? [])]}
  {@const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting')}
  {@const favs = c.mode ? splitFavorites(app.favorites, c.mode) : []}
  {@const bmCard = c.mode === 'bm' && c.info?.connection === 'homebrew'}
  {@const bmStatics = bmCard ? [...new Set(modeStatics(c.info, bmShared.st).map((x) => x.tg))].sort((a, b) => a - b) : []}
  {@const bmLine = bmCard && staticsKnown(c.info, bmShared.st) ? slotLine({ slot: 0, statics: bmStatics, tuned: linked ? st?.target : undefined, last: c.info?.last, state: st?.state }) : undefined}
  {@const choices = pickerModes(app.modes, settings.hiddenModes, c.mode ? [c.mode] : [])}
  <div class="card space-y-1 px-3 py-2 {st?.talker ? (st.talker.via === 'rf' ? 'talk-live talk-local' : 'talk-live') : ''}" data-testid="slot-card" data-slot={c.slot} data-live={st?.talker ? (st.talker.via === 'rf' ? 'local' : 'remote') : undefined}>
    <div class="flex items-baseline gap-2">
      <span class="text-xs font-semibold uppercase tracking-wide text-muted">{tsName(c.slot)}</span>
      {#if c.mode}
        <a class="min-w-0 flex-1 truncate text-base font-semibold hover:underline" href="#/modes?mode={c.mode}">{modeTitle(c.mode, app.modes)}</a>
        <span class="badge {st?.state === 'connected' ? 'text-ok' : st?.state === 'error' ? 'text-danger' : 'text-warn'}">{stateText(st?.state)}</span>
      {:else}
        <span class="min-w-0 flex-1 truncate text-base font-semibold text-muted" data-testid="slot-empty">No mode</span>
      {/if}
    </div>
    {#if c.mode}
      <div class="flex items-center gap-2">
        {#if bmLine && bmLine.kind !== 'idle'}
          <div class="min-w-0 flex-1 truncate text-sm font-mono" data-testid="slot-card-target">{bmLine.text}{#if bmLine.listening}<span class="ml-2 font-sans text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
        {:else}
          <div class="min-w-0 flex-1 truncate text-sm {st?.target ? 'font-mono' : 'text-muted'}" data-testid="slot-card-target">{st?.target ? targetText(st.target) : 'No target'}</div>
        {/if}
        {#if linked && (!bmLine || bmLine.disconnect)}<button type="button" class="btn btn-sm btn-bad-outline shrink-0" disabled={!!slotUi.busy} data-testid="slot-unlink" aria-label="Disconnect {tsName(c.slot)}" onclick={() => unlinkSlot(c.slot)}><Unplug size={12} aria-hidden="true" />{bmLine?.disconnect ?? 'Disconnect'}</button>{/if}
      </div>
      <div class="flex items-center gap-1.5 py-1 text-sm" data-testid="slot-talker" aria-live="polite">
        <Mic size={14} class="shrink-0 {st?.talker ? (st.talker.via === 'rf' ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
        {#if st?.talker}{@const t = st.talker}<span class="min-w-0 truncate"><CallerButton get={followTalker(t, c.mode, false, () => ours)}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}</span>
        {:else}<span class="text-muted">Nobody is talking</span>{/if}
      </div>
    {:else}
      <p class="text-sm text-muted">Nothing runs on {tsName(c.slot)}.</p>
    {/if}
    <label class="sr-only" for="slot-pick-{c.slot}">Mode on {tsName(c.slot)}</label>
    <select id="slot-pick-{c.slot}" class="input !min-h-9 py-1" disabled={!!slotUi.busy} value={c.mode} data-testid="slot-mode-pick" onchange={(e) => pickMode(c.slot, e.currentTarget.value, e.currentTarget, c.mode)}>
      {#if !c.mode}<option value="">Pick a mode</option>{:else}<option value="">None (stop {tsName(c.slot)})</option>{/if}
      {#each choices as m (m.name)}
        {@const other = modeOnSlot(node, c.slot === 1 ? 2 : 1) === m.name}
        <option value={m.name} disabled={other}>{m.title || modeTitle(m.name)}{other ? ` (on ${tsName(c.slot === 1 ? 2 : 1)})` : ''}</option>
      {/each}
    </select>
    {#if favs.length}
      <div class="flex flex-wrap gap-1.5 pt-1" data-testid="slot-favorites">
        {#each favs.slice(0, FAV_CAP) as f (f.id)}
          <button type="button" class="btn btn-sm max-w-full truncate" disabled={!!slotUi.busy} title="Connect {modeTitle(f.mode, app.modes)} to {f.target}" onclick={() => tap(f)}>{f.label || f.target}</button>
        {/each}
        {#if favs.length > FAV_CAP}<a class="btn btn-sm" href="#/modes?mode={c.mode}">+{favs.length - FAV_CAP} more</a>{/if}
      </div>
    {/if}
  </div>
  {/each}
</div>
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? ''} options={slotUi.pickOptions} onpick={(n) => slotUi.pickFav && doTap(slotUi.pickFav, n)} />
{/if}
