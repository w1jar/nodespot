<script lang="ts">
  import { api } from '../lib/api';
  import { app, refreshFavorites } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { effectiveSlot, hasSlots, modeTitle, pickerModes, targetLabel, targetValue, ysfSplit } from '../lib/modes';
  import { added } from '../lib/modeset.svelte';
  import { settings } from '../lib/settings.svelte';
  import { isSplit } from '../lib/hatsplit';
  import type { Favorite } from '../lib/types';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false), fav = null, initialMode = '', initialTarget = '' }: { open: boolean; fav?: Favorite | null; initialMode?: string; initialTarget?: string } = $props();
  let mode = $state(''), target = $state(''), label = $state(''), group = $state(''), dgid = $state<number | null>(null), slot = $state<1 | 2>(2), busy = $state(false);
  // Hidden modes are not offered, except the one an edited favorite (or the page that opened the dialog) already uses.
  const usable = $derived(pickerModes(app.modes, added.names, [fav?.mode ?? '', ...[initialMode, app.node?.active ?? ''].filter((n) => app.modes.some((m) => m.name === n && m.configured))].filter(Boolean), settings.modeOrder));
  const info = $derived(app.modes.find((m) => m.name === mode));
  // A mode that runs on both slots of the hat gives a favorite a timeslot; others have none.
  // Split timeslots: the mode has one slot, so the stored slot is ignored and the field is hidden (it is kept for Duplex).
  const slotted = $derived(!isSplit(app.node) && (hasSlots(info) || (!!fav?.slot && (fav.mode === mode))));
  const groups = $derived([...new Set(app.favorites.filter((f) => f.mode === mode).map((f) => f.group).filter(Boolean))]);
  let wasOpen = false;
  $effect(() => {
    if (open && !wasOpen) {
      mode = fav?.mode ?? (initialMode || app.node?.active || usable[0]?.name || '');
      target = fav?.target ?? initialTarget; dgid = null; label = fav?.label ?? ''; group = fav?.group ?? '';
      if (mode === 'ysf') ({ text: target, dgid } = ysfSplit(target));
      slot = effectiveSlot(fav?.slot);
    }
    wasOpen = open;
  });
  async function save(e: Event) {
    e.preventDefault();
    if (!target.trim()) { toast('Enter a target', 'error'); return; }
    // M17 and D-Star have their module in the text here; only the DG-ID has a box of its own.
    const tgt = mode === 'ysf' ? targetValue(mode, target, undefined, dgid) : target.trim();
    busy = true;
    try {
      const sl = slotted ? slot : undefined;
      if (fav) await api.updateFavorite(fav.id, { target: tgt, label: label.trim(), group: group.trim(), ...(sl ? { slot: sl } : {}) });
      else await api.addFavorite({ mode, target: tgt, label: label.trim() || undefined, group: group.trim(), slot: sl });
      await refreshFavorites();
      toast(fav ? 'Favorite updated' : 'Favorite added');
      open = false;
    } catch (x) { toastError(x); } finally { busy = false; }
  }
</script>
<Dialog bind:open title={fav ? 'Edit favorite' : 'Add favorite'}>
  <form id="favform" class="space-y-3" onsubmit={save}>
    <div>
      <label class="label" for="fmode">Mode</label>
      <select id="fmode" class="input" bind:value={mode} disabled={!!fav}>
        {#each usable as m (m.name)}<option value={m.name}>{m.title || modeTitle(m.name)}</option>{/each}
        {#if fav && !usable.some((m) => m.name === fav.mode)}<option value={fav.mode}>{modeTitle(fav.mode)}</option>{/if}
      </select>
    </div>
    <div>
      <label class="label" for="ftarget">{targetLabel(info)}</label>
      <input id="ftarget" class="input font-mono" bind:value={target} autocomplete="off" />
      {#if info?.targetHelp}<p class="mt-1 text-xs text-muted">{info.targetHelp}</p>{/if}
    </div>
    {#if mode === 'ysf'}
      <div>
        <label class="label" for="fdgid">DG-ID <span class="font-normal">(optional)</span></label>
        <input id="fdgid" type="number" min="1" max="99" step="1" class="input !w-24" bind:value={dgid} data-testid="fav-dgid" />
        <p class="mt-1 text-xs text-muted">The room on a reflector that has several (1 to 99).</p>
      </div>
    {/if}
    {#if slotted}
      <div data-testid="fav-slot">
        <span class="label" id="fslot-l">Timeslot</span>
        <div class="inline-flex overflow-hidden rounded border border-line" role="group" aria-labelledby="fslot-l">
          {#each [1, 2] as n (n)}
            <button type="button" class="min-h-10 px-4 text-sm font-medium {slot === n ? 'bg-accent/10 text-accent' : 'text-muted hover:bg-surface-2'}" aria-pressed={slot === n} data-slot={n} onclick={() => (slot = n as 1 | 2)}>TS{n}</button>
          {/each}
        </div>
        <p class="mt-1 text-xs text-muted">The DMR timeslot this favorite connects on.</p>
      </div>
    {/if}
    <div><label class="label" for="flabel">Label <span class="font-normal">(optional)</span></label><input id="flabel" class="input" bind:value={label} /></div>
    <div>
      <label class="label" for="fgroup">Group</label>
      <input id="fgroup" class="input" list="groups" bind:value={group} placeholder="No group" />
      <datalist id="groups">{#each groups as g}<option value={g}></option>{/each}</datalist>
    </div>
  </form>
  {#snippet footer()}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
    <button class="btn btn-primary" type="submit" form="favform" disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
  {/snippet}
</Dialog>
