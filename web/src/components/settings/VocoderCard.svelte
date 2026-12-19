<script lang="ts">
  // The AMBE vocoder: the software one (md380-emu) or a DVSI AMBE-3000 chip, on a USB stick or in an AMBEserver on the network (experimental).
  // Saved in station.advanced (vocoder, ambeDevice, ambeBaud, ambeServer, noVocoder); only this card's keys change. The node checks the values
  // and refuses a bad one, and the error shows as a toast.
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { VOCODER_ADV_KEYS, withKeys } from '../../lib/audio';
  import type { Station, StationAdvanced } from '../../lib/types';
  import SwitchRow from './SwitchRow.svelte';

  const BAUDS = [230400, 460800, 921600];
  let saved = $state<Station | null>(null), adv = $state<StationAdvanced>({});
  let busy = $state(false);

  /** This card's keys as they would be saved: only what the chosen kind uses, empty values left out. */
  function clean(a: StationAdvanced): StationAdvanced {
    const o: StationAdvanced = {};
    if (a.vocoder === 'usb') {
      o.vocoder = 'usb';
      const d = (a.ambeDevice ?? '').trim(); if (d) o.ambeDevice = d;
      if (a.ambeBaud && a.ambeBaud !== 460800) o.ambeBaud = a.ambeBaud;
    } else if (a.vocoder === 'server') {
      o.vocoder = 'server';
      const s = (a.ambeServer ?? '').trim(); if (s) o.ambeServer = s;
    } else if (a.noVocoder) o.noVocoder = true;
    return o;
  }
  const kind = $derived(adv.vocoder === 'usb' || adv.vocoder === 'server' ? adv.vocoder : '');
  const dirty = $derived(!!saved && JSON.stringify(clean(adv)) !== JSON.stringify(clean(saved.advanced)));
  const missing = $derived(kind === 'usb' && !(adv.ambeDevice ?? '').trim() ? 'Enter the device of the stick.' : kind === 'server' && !(adv.ambeServer ?? '').trim() ? 'Enter the address of the AMBEserver.' : '');

  function fill(s: Station) { saved = s; adv = { ...s.advanced }; }
  async function load() { try { fill(await api.station()); } catch (e) { toastError(e); } }
  $effect(() => { load(); });

  function choose(v: '' | 'usb' | 'server') { adv.vocoder = v; }
  const v = $derived(app.node?.vocoder);
  const status = $derived(!v?.kind ? '' : v.down ? 'Not answering' : v.chip ? [v.chip, v.version].filter(Boolean).join(' ') : 'Starting…');

  async function save(ev: Event) {
    ev.preventDefault();
    if (!saved || missing) return;
    busy = true;
    try {
      const fresh = await api.station();
      await api.saveStation({ ...fresh, advanced: withKeys(fresh.advanced, clean(adv), VOCODER_ADV_KEYS) });
      await refreshNode(); await load(); toast('Vocoder settings saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  const CHOICES: { v: '' | 'usb' | 'server'; label: string }[] = [
    { v: '', label: 'Software (md380-emu)' }, { v: 'usb', label: 'AMBE USB stick' }, { v: 'server', label: 'AMBEserver' },
  ];
</script>

<section class="card mt-4 space-y-4 p-4" aria-label="AMBE vocoder" data-testid="vocoder-card">
  <div class="flex flex-wrap items-center gap-2">
    <h2 class="text-base font-semibold">AMBE vocoder</h2>
    <span class="badge">Experimental</span>
    {#if dirty}<span class="badge" role="status">Unsaved changes</span>{/if}
  </div>
  {#if saved}
    <form class="space-y-4" onsubmit={save}>
      <p class="text-xs text-muted">Digital voice (DMR, YSF, NXDN) needs a vocoder. Use the software one, or a DVSI AMBE-3000 chip on a USB stick or in an AMBEserver.</p>
      <fieldset class="space-y-2">
        <legend class="text-sm font-medium">Vocoder</legend>
        {#each CHOICES as c (c.v)}
          <label class="flex cursor-pointer items-center gap-2 text-sm"><input type="radio" name="vc-kind" class="size-4 accent-[var(--accent)]" checked={kind === c.v} onchange={() => choose(c.v)} data-testid="vc-kind-{c.v || 'software'}" />{c.label}</label>
        {/each}
      </fieldset>

      {#if kind === 'usb'}
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label class="label" for="vc-device">Device</label>
            <input id="vc-device" class="input font-mono" bind:value={adv.ambeDevice} placeholder="/dev/ttyUSB0" autocomplete="off" spellcheck="false" />
          </div>
          <div>
            <label class="label" for="vc-baud">Speed (baud)</label>
            <select id="vc-baud" class="input" value={adv.ambeBaud || 460800} onchange={(e) => (adv.ambeBaud = Number(e.currentTarget.value))}>
              {#each BAUDS as b (b)}<option value={b}>{b}{b === 460800 ? ' (default)' : ''}</option>{/each}
            </select>
          </div>
        </div>
        <p class="text-xs text-muted">A ThumbDV runs at 460800. If the stick does not answer, try 230400.</p>
      {:else if kind === 'server'}
        <div>
          <label class="label" for="vc-server">AMBEserver address</label>
          <input id="vc-server" class="input font-mono" bind:value={adv.ambeServer} placeholder="192.0.2.10:2460" autocomplete="off" spellcheck="false" />
          <p class="mt-1 text-xs text-muted">Host or host:port. The port is 2460 when left out.</p>
        </div>
      {/if}

      {#if kind}
        {#if v?.kind === kind}<p class="text-sm" data-testid="vocoder-status">Chip: <span class={v?.down ? 'text-warn' : ''}>{status}</span></p>{/if}
        <p class="text-xs text-muted">The chip has one channel. In Split, or on a duplex hat, it follows the conversation: it is pinned to the timeslot in use, and the other timeslot has no vocoder until it is released (15 minutes after the last use).</p>
      {:else}
        <SwitchRow label="Never suggest installing a vocoder" checked={!!adv.noVocoder} testid="vc-novocoder" help="Hides the install prompts. Listen, the hat leveler and the cross-mode bridges still need a vocoder." onchange={(on) => (adv.noVocoder = on)} />
      {/if}

      {#if dirty && missing}<p class="text-sm text-danger" role="alert">{missing}</p>{/if}
      <div class="flex flex-wrap items-center gap-2">
        <button class="btn btn-primary" type="submit" disabled={busy || !dirty || !!missing}>{busy ? 'Saving…' : 'Save'}</button>
        <button class="btn btn-accent-outline" type="button" disabled={busy || !dirty} onclick={() => saved && fill(saved)}>Revert</button>
        <p class="text-xs text-muted">The node applies a save at once.</p>
      </div>
    </form>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
</section>
