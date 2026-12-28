<script lang="ts">
  // First-run setup of the station, shown until the node has a callsign: the callsign, the radio channel,
  // whether to ID and two optional digital IDs. The modes are set up later with Edit on the Dashboard's mode row; everything else is in Settings.
  import { api } from '../lib/api';
  import { onDestroy } from 'svelte';
  import { app, refreshNode } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { stationBody, validateStation } from '../lib/station';
  import { detectedLabel, findPreset, hasSA818, autoPreset, pinError, sa818PortError, portLabel, portName, radioBody, resolveInterface } from '../lib/radio';
  import type { RadioInfo, Station } from '../lib/types';
  import StationFields from './StationFields.svelte';
  import RadioPicker from './RadioPicker.svelte';
  import RestoreFlow from './RestoreFlow.svelte';
  import DigitalIdFields from './DigitalIdFields.svelte';
  import Radio from '@lucide/svelte/icons/radio';
  import Confirm from './Confirm.svelte';
  import { navigate } from '../lib/router.svelte';
  import { AMBE_ONLY_CONFIRM } from '../lib/ambetext';

  let askAmbe = $state(false);
  async function ambeOnly() {
    busy = true;
    try { await api.setAmbeOnly(true); await refreshNode(); navigate('/'); toast('This computer is now an AMBE server only'); } catch (e) { toastError(e); } finally { busy = false; }
  }

  let st = $state<Station | null>(null), info = $state<RadioInfo | null>(null);
  let err = $state(''), busy = $state(false), loaded = $state(false);
  // Both tabs stay mounted once shown, so switching loses nothing.
  let tab = $state<'new' | 'restore'>('new'), restoreShown = $state(false);
  onDestroy(() => (app.restoreHold = false));
  // The channel fields show only when the chosen interface programs an SA818; an old node without info keeps the old rule.
  const iface = $derived(st && info ? resolveInterface(st.radio, info.presets, autoPreset(info)) : undefined);
  const radio = $derived(info ? hasSA818(iface) : (app.node?.radio.present ?? true));
  // The board the node recognized (what Automatic picks), e.g. "SHARI PiHat"; '' when none.
  const board = $derived(info?.guess && info.guess !== 'none' ? (findPreset(info.presets, info.guess)?.title ?? '') : '');

  async function load() {
    try {
      const s = await api.station();
      st = { ...s, radio: { ...s.radio }, id: { ...s.id } };
      try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
      loaded = true;
    } catch (e) { err = e instanceof Error ? e.message : String(e); }
  }
  $effect(() => { load(); });

  async function finish(ev: Event) {
    ev.preventDefault();
    if (!st) return;
    err = validateStation(st, radio) || (info ? pinError(iface) : '') || sa818PortError(st.radio.sa818Port);
    if (err) return;
    busy = true;
    try {
      const body = stationBody(st, radio);
      if (info) body.radio = radioBody(body.radio, info.presets, autoPreset(info));
      await api.saveStation(body);
      await refreshNode();
      toast('Station saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

<main class="mx-auto w-full max-w-2xl space-y-4 px-4 py-6">
  <header class="flex items-center gap-3">
    <Radio class="size-7 text-accent" aria-hidden="true" />
    <div><h1 class="text-xl font-semibold">Set up your station</h1><p class="text-sm text-muted">For a new station the callsign is required. You set up the modes later with Edit on the Dashboard. Everything here can be changed later in Settings.</p></div>
  </header>
  <p class="text-right"><button type="button" class="text-sm text-accent underline disabled:opacity-50" disabled={busy || app.restoreHold} data-testid="setup-ambe-only" onclick={() => (askAmbe = true)}>This computer is only an AMBE server</button></p>
  <div class="grid grid-cols-2 gap-1 rounded-md border border-line bg-surface-2/40 p-1" role="tablist" aria-label="Setup choice">
    <button type="button" role="tab" aria-selected={tab === 'new'} disabled={app.restoreHold} class="btn {tab === 'new' ? 'btn-primary' : 'border-transparent bg-transparent'}" onclick={() => (tab = 'new')}>New station</button>
    <button type="button" role="tab" aria-selected={tab === 'restore'} class="btn {tab === 'restore' ? 'btn-primary' : 'border-transparent bg-transparent'}" onclick={() => { tab = 'restore'; restoreShown = true; }}>Restore from a backup</button>
  </div>
  {#if restoreShown}
    <div class="card space-y-4 p-5" hidden={tab !== 'restore'}>
      <p class="text-sm text-muted">Setting up a replacement for an existing node? Restore its backup.</p>
      <RestoreFlow onhold={(on) => (app.restoreHold = on)} />
    </div>
  {/if}
  <div hidden={tab !== 'new'}>
  {#if !loaded && !err}
    <p class="text-sm text-muted">Loading…</p>
  {:else if st}
    <form class="space-y-4" onsubmit={finish}>
      <section class="card space-y-3 p-4" aria-label="Station">
        <h2 class="text-base font-semibold">Station</h2>
        <StationFields bind:st {radio} idPrefix="setup" />
      </section>
      <section class="card space-y-3 p-4" aria-label="Digital IDs">
        <div>
          <h2 class="text-base font-semibold">Digital IDs</h2>
          <p class="text-sm text-muted">Optional. You can change both later in Settings.</p>
        </div>
        <DigitalIdFields bind:st idPrefix="setup" />
      </section>
      {#if info}
        <section class="card space-y-3 p-4" aria-label="Radio interface">
          <h2 class="text-base font-semibold">Radio interface</h2>
          <RadioPicker bind:st {info} idPrefix="setup-rp" />
        </section>
      {/if}
      <section class="card space-y-1 p-4" aria-label="Hardware">
        <h2 class="text-base font-semibold">Detected hardware</h2>
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
          <dt class="text-muted">Radio</dt><dd>{info ? (detectedLabel(info) || 'No USB radio interface found') : app.node?.radio.kind === 'mmdvm' ? 'MMDVM hat' : (app.node?.radio.present ?? true) ? 'Present' : 'None (the node runs without a radio)'}</dd>
          {#if board}<dt class="text-muted">Board</dt><dd data-testid="setup-board">{board} (SA818 radio board)</dd>{/if}
          {#if radio && (info?.sa818Device || st.radio.sa818Port)}<dt class="text-muted">SA818 port</dt><dd>{info?.sa818Device ? portName(info.sa818Device) : portLabel(st.radio.sa818Port)}</dd>{/if}
        </dl>
      </section>
      {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
      <div class="flex justify-end"><button class="btn btn-primary" type="submit" disabled={busy}>{busy ? 'Saving…' : 'Finish setup'}</button></div>
    </form>
  {:else}
    <p class="text-sm text-danger" role="alert">{err}</p>
  {/if}
  </div>
</main>
<Confirm bind:open={askAmbe} title={AMBE_ONLY_CONFIRM.title} message={AMBE_ONLY_CONFIRM.message} confirmLabel={AMBE_ONLY_CONFIRM.label} onconfirm={ambeOnly} />
