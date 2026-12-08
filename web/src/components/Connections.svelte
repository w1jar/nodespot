<script lang="ts">
  // Connections: setting the modes up. One row of buttons for every mode (AllStar, EchoLink, BM, DMR+, TGIF, Beacon, YSF, P25, NXDN, M17, echo
  // test) with Add connection, the hidden modes and Edit (show or hide modes); below, the picked mode's status (read only: the radio is
  // operated on the Dashboard) and its settings (rename or delete a connection, hide it, the mode's fields).
  // #/connections?mode=ysf picks that mode and opens and scrolls to its settings (the gear of a Dashboard card).
  import { tick } from 'svelte';
  import { api } from '../lib/api';
  import { router } from '../lib/router.svelte';
  import { app, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { hiddenModes, modeTitle, needsVocoder, orderModes, rfNotPassedText, toggleHidden, visibleModes, vocoderBusy } from '../lib/modes';
  import { settings } from '../lib/settings.svelte';
  import { hostSlot, isSplit } from '../lib/hatsplit';
  import { bmKey } from '../lib/bmkey.svelte';
  import { setVocoder, trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import AddConnection from './AddConnection.svelte';
  import Footer from './Footer.svelte';
  import Reorder from './Reorder.svelte';
  import Menu from './Menu.svelte';
  import ModeButton from './ModeButton.svelte';
  import ModeSettings from './ModeSettings.svelte';
  import Toggle from './Toggle.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';

  const list = $derived(orderModes(app.modes, settings.modeOrder));
  const active = $derived(app.node?.active ?? '');
  // Split timeslots: a mode on either slot is active (`active` mirrors TS2 only), and "on TS1" / "on TS2" says where.
  const hatSplit = $derived(isSplit(app.node));
  const onHat = (name: string) => (hatSplit ? hostSlot(app.node, name) > 0 : !!name && name === active);
  const activeAll = $derived(hatSplit ? (app.node?.slots ?? []).map((x) => x.active ?? '').filter(Boolean) : active);
  // Hidden modes (Settings.hiddenModes) leave the row unless active; "Edit" shows them all with a show/hide checkbox.
  const hidden = $derived(settings.hiddenModes ?? []);
  const shown = $derived(visibleModes(list, hidden, activeAll));
  const hiddenList = $derived(hiddenModes(list, hidden, activeAll));
  let editRow = $state(false), hideBusy = $state(false);
  async function setHidden(name: string, hide: boolean) {
    if (hideBusy) return;
    hideBusy = true;
    try {
      const s = await api.setHiddenModes(toggleHidden(hidden, name, hide));
      settings.hiddenModes = s.hiddenModes ?? [];
      toast(`${modeTitle(name, app.modes)} ${hide ? 'hidden' : 'shown'}`);
    } catch (e) { toastError(e); } finally { hideBusy = false; }
  }
  const rowModes = $derived(shown);
  // Re-order (Edit): the Reorder component hands back the whole list in its new order; it is saved at once, like show/hide in this row (one
  // request per drop or key press, the server tells every client). The saved list names every mode, so the order stays whatever modes come later.
  async function setOrder(next: typeof list) {
    const prev = settings.modeOrder ?? [];
    settings.modeOrder = next.map((m) => m.name);
    try {
      const s = await api.setModeOrder(settings.modeOrder);
      settings.modeOrder = s.modeOrder ?? [];
    } catch (e) { settings.modeOrder = prev; toastError(e); }
  }

  // The mode being looked at: #/connections?mode=ysf, else the active one, else the first ready one, until a button is pressed.
  let picked = $state('');
  let openFor = $state<Record<string, boolean>>({});
  const reduce = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
  const scrollToSettings = () => tick().then(() => document.getElementById('mode-settings-card')?.scrollIntoView({ block: 'start', behavior: reduce() ? 'auto' : 'smooth' }));
  $effect(() => {
    const m = new URLSearchParams(router.query).get('mode');
    if (!m || router.path !== '/connections') return;
    picked = m;
    openFor[m] = true;
    void scrollToSettings();
  });
  const sel = $derived(picked && list.some((m) => m.name === picked) ? picked : active || shown.find((m) => m.configured)?.name || shown[0]?.name || list[0]?.name || '');
  const info = $derived(list.find((m) => m.name === sel));
  const title = $derived(info?.title || modeTitle(sel));
  const isActive = $derived(!!sel && onHat(sel));
  const voc = $derived(vocoder.status);
  const preset = $derived(app.node?.radio.preset);
  const hat = $derived(app.node?.radio.hatMode);
  const vocNeeded = $derived(needsVocoder(info, voc, preset));
  // The settings open by default; a deep link or the BrandMeister "Set API key" link opens them and scrolls to them.
  $effect(() => {
    bmKey.reveal;
    if (!bmKey.pending) return;
    openFor.bm = true;
    if (sel === 'bm') void scrollToSettings();
  });
  const settingsOpen = $derived(openFor[sel] ?? true);
  $effect(() => trackVocoder());
  $effect(() => { if (!app.modes.length) refreshModes().catch(() => {}); });
</script>

<div class="space-y-3">
  {#if !app.node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading…</p>
  {:else}
    <section class="card space-y-3 p-3" aria-label="Connections" data-testid="modes">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
        <h2 class="text-base font-semibold">Connections</h2>
        <button type="button" class="btn btn-sm ml-auto {editRow ? 'btn-accent-outline' : ''}" aria-pressed={editRow} data-testid="modes-edit" title="Show, hide or re-order modes (drag the handle, or use the arrow keys on it)" onclick={() => (editRow = !editRow)}>{editRow ? 'Done' : 'Edit'}</button>
      </div>
      {#if editRow}<p class="text-xs text-muted" data-testid="modes-edit-help">Drag a mode by its handle (or press an arrow key on it) to re-order it; the order is used here, on the Dashboard's mode switch and in the favorite and schedule pickers. Untick a mode to hide it from them. Settings, favorites and schedules stay.</p>{/if}
      <div class="flex flex-wrap gap-1.5" role="group" aria-label="Choose a connection" data-testid="mode-buttons">
        {#if editRow}
          <Reorder bind:items={() => list, setOrder} itemKey={(m) => m.name} name={(m) => m.title || modeTitle(m.name)} label="Modes, in order" containerClass="flex w-full flex-wrap gap-1.5" cellClass="rounded border border-line bg-surface-2 pr-1">
            {#snippet children(m)}
              {@const vis = !hidden.includes(m.name)}
              <label class="flex min-h-10 min-w-0 cursor-pointer items-center gap-1.5 pr-2 text-sm {vis ? '' : 'opacity-60'}" data-mode={m.name} data-testid="mode-edit-item">
                <input type="checkbox" class="size-4 accent-[var(--accent)]" checked={vis} disabled={hideBusy} aria-label="Show {m.title || modeTitle(m.name)}" onchange={(e) => setHidden(m.name, !e.currentTarget.checked)} />
                <span class="font-medium">{m.title || modeTitle(m.name)}</span>
                {#if !vis}<span class="text-xs text-muted">Hidden</span>{/if}
              </label>
            {/snippet}
          </Reorder>
        {:else}
          {#each rowModes as m (m.name)}
            <ModeButton {m} pressed={m.name === sel} onclick={() => (picked = m.name)} />
          {/each}
        {/if}
        {#if !editRow}<AddConnection onadded={(id) => { picked = id; openFor[id] = true; }} />{/if}
        {#if !editRow && hiddenList.length}
          <Menu label="{hiddenList.length} hidden {hiddenList.length === 1 ? 'mode' : 'modes'}" align="auto" btnClass="btn !min-h-10 gap-1 !px-2.5 text-xs text-muted" items={hiddenMenu}>
            {#snippet trigger()}<EyeOff size={13} aria-hidden="true" /><span data-testid="hidden-chip">+{hiddenList.length} hidden</span>{/snippet}
          </Menu>
          {#snippet hiddenMenu(close: () => void)}
            <div class="px-2 py-1 text-[11px] font-semibold uppercase tracking-wide text-muted">Hidden modes</div>
            {#each hiddenList as h (h.name)}
              <div class="flex items-center gap-2 rounded px-2 py-1 text-sm" data-testid="hidden-item" data-mode={h.name}>
                <span class="min-w-0 flex-1 truncate">{h.title || modeTitle(h.name)}</span>
                <button type="button" role="menuitem" class="btn btn-sm btn-accent-outline" disabled={hideBusy} onclick={() => { if (hiddenList.length === 1) close(); void setHidden(h.name, false); }}>Show</button>
              </div>
            {/each}
          {/snippet}
        {/if}
      </div>
    </section>

    {#if info}
      <VocoderBanner />
      <section id="mode-settings-card" class="card scroll-mt-16 p-0" aria-label="{title} settings" data-testid="settings-section" data-mode={sel}>
        <button type="button" class="flex min-h-11 w-full items-center gap-2 px-3 text-left text-sm font-medium" aria-expanded={settingsOpen} aria-controls={settingsOpen ? 'mode-settings' : undefined} data-testid="settings-toggle" onclick={() => (openFor[sel] = !settingsOpen)}>
          {#if settingsOpen}<ChevronDown size={16} aria-hidden="true" />{:else}<ChevronRight size={16} aria-hidden="true" />{/if}
          <span>{title} settings</span>
          {#if hidden.includes(sel)}<span class="badge text-muted" data-testid="hidden-badge">Hidden</span>{/if}
          {#if !info.configured}<span class="badge text-muted">Set up</span>{:else if rfNotPassedText(info, preset, hat)}<span class="badge text-muted" data-testid="rf-badge">{rfNotPassedText(info, preset, hat)}</span>{:else if vocNeeded}<span class="badge border-warn text-warn">{vocoderBusy(voc) ? 'Installing vocoder…' : 'Needs vocoder'}</span>{/if}
        </button>
        {#if settingsOpen}
          <div id="mode-settings" class="border-t border-line p-3">
            <div class="mb-3 flex items-center gap-2 text-sm" data-testid="hide-switch">
              <Toggle checked={hidden.includes(sel)} disabled={hideBusy} label="Hide {title}" onchange={(v) => setHidden(sel, v)} />
              <span>Hide this mode<span class="block text-xs text-muted">{hidden.includes(sel) ? `${title} is hidden from the mode row, the Dashboard's mode switch and the pickers${isActive ? ' (it shows while active)' : ''}.` : "Remove it from the mode row, the Dashboard's mode switch and the pickers. Settings, favorites and schedules stay."}</span></span>
            </div>
            {#if sel === 'echotest'}
              <p class="text-xs text-muted">The echo test has no settings of its own. Its codec is picked in its sheet on the Dashboard.</p>
            {:else}
              {#key sel}<ModeSettings {info} vocoder={voc} {preset} onvocoder={setVocoder} />{/key}
            {/if}
          </div>
        {/if}
      </section>
    {/if}
  {/if}
  <Footer />
</div>
