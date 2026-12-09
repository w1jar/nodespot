<script lang="ts">
  // The K4H818 module's settings (SHARI RevK boards; untested on hardware): frequencies, tones and STE, squelch and volume,
  // TX gain and RF drive, the six filters, and what the module reported (firmware, read-back). It edits st.radio.k4h818;
  // the page's Save saves it and programs the module when a value changed.
  import type { K4H818Config, K4H818Info, K4H818Result, Station } from '../../lib/types';
  import { api } from '../../lib/api';
  import { toastError } from '../../lib/toast.svelte';
  import { portName } from '../../lib/radio';
  import {
    K4H818_CTCSS, K4H818_DCS, K4H818_DEFAULTS, K4H818_FILTER_KEYS, K4H818_FILTER_LABELS, K4H818_MAX_GAIN, K4H818_MAX_SQUELCH, K4H818_MAX_VOLUME,
    k4h818FilterOn, lastText, settingsRows, type K4H818FilterKey,
  } from '../../lib/k4h818';
  let { st = $bindable(), refresh = 0 }: {
    st: Station;
    /** Changes after the page programmed the module, so the card reloads what the node recorded. */
    refresh?: number;
  } = $props();
  const chk = 'mt-0.5 size-4 accent-[var(--accent)]';
  // The page makes sure st.radio.k4h818 exists (k4h818Body drops it again when it is empty).
  const k = $derived(st.radio.k4h818 as K4H818Config);
  function setFilter(f: K4H818FilterKey, on: boolean) { k.filters = { ...k.filters, [f]: on }; }

  let info = $state<K4H818Info | null>(null), read = $state<K4H818Result | null>(null);
  let reading = $state(false), readErr = $state('');
  async function load() { try { info = await api.k4h818(); } catch { info = null; } }
  $effect(() => { void refresh; load(); });
  async function readModule() {
    reading = true; readErr = '';
    try { read = await api.k4h818Read(); await load(); } catch (e) { readErr = e instanceof Error ? e.message : String(e); toastError(e); } finally { reading = false; }
  }
  const last = $derived(read ?? info?.last);
  const rows = $derived(settingsRows(info?.programmed?.settings, last?.settings));
  const mismatch = $derived(last?.mismatch ?? []);
  const tones = [...K4H818_CTCSS, ...K4H818_DCS.flatMap((d) => [`D${d}N`, `D${d}I`])];
</script>

<div class="space-y-3" data-testid="k4h818-card">
  <div class="flex flex-wrap items-center gap-2">
    <h3 class="text-sm font-semibold">K4H818 radio module</h3>
    <span class="rounded border border-warn px-1.5 py-0.5 text-xs font-medium text-warn" data-testid="k4h818-untested">Untested on hardware</span>
  </div>
  <p class="text-xs text-muted">This support follows the vendor's programming tool but has not been tried on a module yet. Check the frequency and power with a meter or a second radio before you use the node on the air.</p>

  <div class="grid gap-3 sm:grid-cols-2">
    <div>
      <label class="label" for="k4-rx">Receive frequency (MHz)</label>
      <input id="k4-rx" class="input tabular-nums" type="number" inputmode="decimal" step="0.0001" min="144" max="450" bind:value={k.rxMHz} placeholder="446.1000" />
      <p class="mt-1 text-xs text-muted">144-148, 222-225 or 420-450 MHz. Empty leaves the module as it is.</p>
    </div>
    <div>
      <label class="label" for="k4-tx">Transmit frequency (MHz)</label>
      <input id="k4-tx" class="input tabular-nums" type="number" inputmode="decimal" step="0.0001" min="144" max="450" bind:value={k.txMHz} placeholder="Same as receive" />
    </div>
    <div>
      <label class="label" for="k4-rxtone">Receive tone (CTCSS / DCS)</label>
      <input id="k4-rxtone" class="input font-mono" list="k4-tones" bind:value={k.rxTone} placeholder="none" autocomplete="off" />
      <label class="mt-2 flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} bind:checked={k.rxSte} /><span>Squelch tail elimination (STE)</span></label>
    </div>
    <div>
      <label class="label" for="k4-txtone">Transmit tone (CTCSS / DCS)</label>
      <input id="k4-txtone" class="input font-mono" list="k4-tones" bind:value={k.txTone} placeholder="none" autocomplete="off" />
      <label class="mt-2 flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} bind:checked={k.txSte} /><span>Squelch tail elimination (STE)</span></label>
    </div>
  </div>
  <datalist id="k4-tones">{#each tones as t (t)}<option value={t}></option>{/each}</datalist>
  <p class="text-xs text-muted">A tone such as 100.0 or a DCS code such as D023N (I for inverted). Empty for none. STE needs a tone.</p>

  <div class="grid gap-3 sm:grid-cols-4">
    <div>
      <label class="label" for="k4-sq">Squelch (0 to {K4H818_MAX_SQUELCH})</label>
      <input id="k4-sq" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={K4H818_MAX_SQUELCH} step="1" bind:value={k.squelch} placeholder={String(K4H818_DEFAULTS.squelch)} />
    </div>
    <div>
      <label class="label" for="k4-vol">Volume (0 to {K4H818_MAX_VOLUME})</label>
      <input id="k4-vol" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={K4H818_MAX_VOLUME} step="1" bind:value={k.volume} placeholder={String(K4H818_DEFAULTS.volume)} />
    </div>
    <div>
      <label class="label" for="k4-gain">TX gain (0 to {K4H818_MAX_GAIN})</label>
      <input id="k4-gain" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={K4H818_MAX_GAIN} step="1" bind:value={k.txGain} placeholder={String(K4H818_DEFAULTS.txGain)} />
    </div>
    <div>
      <label class="label" for="k4-rf">RF drive (0 to {K4H818_MAX_GAIN})</label>
      <input id="k4-rf" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={K4H818_MAX_GAIN} step="1" bind:value={k.rfDrive} placeholder="Not sent" />
    </div>
  </div>
  <p class="text-xs text-muted">Empty boxes use the vendor's defaults. RF drive empty sends nothing, so the module keeps its factory setting.</p>

  <fieldset class="space-y-2">
    <legend class="text-sm font-medium">Filters</legend>
    <div class="grid gap-2 sm:grid-cols-3">
      {#each K4H818_FILTER_KEYS as f (f)}
        <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} checked={k4h818FilterOn(k.filters, f)} onchange={(e) => setFilter(f, e.currentTarget.checked)} /><span>{K4H818_FILTER_LABELS[f]}</span></label>
      {/each}
    </div>
    <p class="text-xs text-muted">All on by default, as the vendor ships them.</p>
  </fieldset>

  <div class="rounded-md border border-border p-3 text-sm" data-testid="k4h818-status">
    <p class="text-xs text-muted">
      {#if info?.device}Serial port in use: <span class="font-mono">{portName(info.device)}</span>{info.reset ? `, reset by ${info.reset === 'gpio19' ? 'GPIO 19' : info.reset === 'dtr' ? 'DTR' : 'automatic choice'}` : ''}.
      {:else if info?.deviceError}<span class="text-warn">K4H818 serial port: {info.deviceError}.</span>
      {:else}The node finds the module's serial port itself.{/if}
    </p>
    <p class="mt-1" data-testid="k4h818-last">{lastText(last ?? undefined)}</p>
    {#if readErr}<p class="mt-1 text-sm text-danger" role="alert" data-testid="k4h818-error">{readErr}</p>{/if}
    {#if mismatch.length}<div class="mt-1 text-sm text-warn" role="status" data-testid="k4h818-mismatch">The module read back different values: <ul class="list-disc pl-5">{#each mismatch as m (m)}<li>{m}</li>{/each}</ul></div>{/if}
    {#if info?.programmed || last}
      <table class="mt-2 w-full text-xs">
        <thead><tr class="text-left text-muted"><th class="font-medium">Setting</th><th class="font-medium">Programmed</th><th class="font-medium">Read back</th></tr></thead>
        <tbody>
          {#each rows as r (r.label)}<tr class={r.differs ? 'text-warn' : ''}><td>{r.label}</td><td class="tabular-nums">{r.sent}</td><td class="tabular-nums">{r.read}</td></tr>{/each}
        </tbody>
      </table>
    {/if}
    <button class="btn btn-sm mt-2" type="button" onclick={readModule} disabled={reading} data-testid="k4h818-read">{reading ? 'Reading…' : 'Read from the module'}</button>
    <p class="mt-1 text-xs text-muted">Reading resets the module into setup mode for a moment and changes nothing. The node does not transmit while it talks to the module.</p>
  </div>
</div>
