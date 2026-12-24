<script lang="ts">
  // The radio's timing and ID, and (collapsed) the microphone boost. Saved in station.advanced and station.id; the node applies
  // a save at once, with no restart. Empty means the default. The SA818 filters are with the other SA818 values on the Channel card.
  // The audio levels, AGC, software emphasis and PL filter are on Settings > Sound > Levels.
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { changedNames, changedPaths } from '../../lib/draft';
  import SaveBar from './SaveBar.svelte';
  import { DELAY_FIELDS, ID_FIELDS, RADIO_ADV_KEYS, TIMER_FIELDS, audioBody, audioDirty, audioError, withKeys } from '../../lib/audio';
  import type { NumField } from '../../lib/audio';
  import type { RadioLevels, Station, StationAdvanced, StationId } from '../../lib/types';

  let saved = $state<Station | null>(null), adv = $state<StationAdvanced>({}), id = $state<StationId>({});
  let lv = $state<RadioLevels | null>(null);
  let err = $state(''), busy = $state(false);
  const dirty = $derived(!!saved && audioDirty(saved, adv, id));
  const LABELS: [string, string][] = [
    ...[...TIMER_FIELDS, ...DELAY_FIELDS].map((f): [string, string] => [`advanced.${f.key}`, `${f.label} (${f.unit})`]),
    ['id.enabled', 'Identify the station'],
    ...ID_FIELDS.map((f): [string, string] => [`id.${f.key}`, `${f.label} (${f.unit})`]),
    ['id.voiceFile', 'Voice file'],
  ];
  // Compared as they would be saved, as audioDirty does.
  const changed = $derived.by(() => {
    if (!saved || !dirty) return [];
    const a = audioBody(saved, saved.advanced, saved.id), b = audioBody(saved, adv, id);
    const names = changedNames(changedPaths({ advanced: a.advanced, id: a.id }, { advanced: b.advanced, id: b.id }), LABELS);
    return names.length ? names : ['Other settings'];
  });

  function fill(s: Station) { saved = s; adv = { ...s.advanced }; id = { ...s.id }; err = ''; }
  async function load() {
    try { fill(await api.station()); } catch (e) { toastError(e); }
    try { lv = await api.radio(); } catch { /* the radio may be absent */ }
  }
  $effect(() => { load(); });

  const idOn = $derived(id.enabled !== false);

  async function boost(on: boolean) { try { lv = await api.setRadio({ rxBoost: on }); } catch (e) { toastError(e); } }
  async function save(ev: Event) {
    ev.preventDefault();
    if (!saved) return;
    err = audioError(adv, id);
    if (err) return;
    busy = true;
    try {
      // Start from the station as saved now and change only this card's keys, so the Sound > Levels settings are kept.
      const fresh = await api.station();
      await api.saveStation(audioBody(fresh, withKeys(fresh.advanced, adv, RADIO_ADV_KEYS), id));
      await refreshNode(); await load(); toast('Radio settings saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#snippet num(f: NumField, o: Record<string, unknown>, p: string)}
  <div class="set-row">
    <label class="label" for="{p}-{f.key}">{f.label} ({f.unit})</label>
    <input id="{p}-{f.key}" class="input tabular-nums" type="number" inputmode="numeric" min={f.min} max={f.max} step={f.step} bind:value={o[f.key] as number | undefined} placeholder={String(f.def)} />
    <p class="mt-1 text-xs text-muted">{f.help}</p>
  </div>
{/snippet}

<section class="card mt-4 space-y-4 p-4" aria-label="Timing and ID">
  <div class="flex flex-wrap items-center gap-2">
    <h2 class="text-base font-semibold">Timing and ID</h2>
  </div>
  {#if saved}
    <form class="space-y-4" onsubmit={save}>
      <fieldset class="space-y-4">
        <fieldset class="space-y-3">
          <legend class="text-sm font-medium">Timers</legend>
          <p class="text-xs text-muted">When the transmitter keys and unkeys, and the longest transmission.</p>
          <div class="set-rows">{#each [...TIMER_FIELDS, ...DELAY_FIELDS] as f (f.key)}{@render num(f, adv, 'at')}{/each}</div>
        </fieldset>

        <fieldset class="space-y-3">
          <legend class="text-sm font-medium">Identify</legend>
          <div class="set-rows">
          <label class="set-switch"><input type="checkbox" checked={idOn} onchange={(e) => (id.enabled = e.currentTarget.checked)} /><span>Identify the station<span class="block text-xs text-muted">Sent on the radio only, after activity. The licensee is responsible for IDing.</span></span></label>
          {#each ID_FIELDS as f (f.key)}{@render num(f, id, 'at-id')}{/each}
          <div class="set-row">
            <label class="label" for="at-voice">Voice file</label>
            <input id="at-voice" class="input font-mono" bind:value={id.voiceFile} placeholder="empty: CW" autocomplete="off" spellcheck="false" />
            <p class="mt-1 text-xs text-muted">Absolute path of an 8 kHz mono WAV played instead of CW. If it cannot be read, the node sends CW.</p>
          </div>
          </div>
        </fieldset>

        {#if lv?.BoostAvailable}
          <details class="rounded border border-line" data-testid="radio-advanced">
            <summary class="cursor-pointer px-3 py-2 text-sm font-medium">Advanced</summary>
            <div class="set-rows border-t border-line p-3">
              <label class="set-switch"><input id="rt-boost" type="checkbox" checked={!!lv.Boost} onchange={(e) => boost(e.currentTarget.checked)} /><span>Mic boost<span class="block text-xs text-muted">The sound chip's microphone boost on receive. Applies at once.</span></span></label>
            </div>
          </details>
        {/if}
      </fieldset>

      <SaveBar {changed} {busy} error={err} note="Applies at once. No restart needed. Empty fields use the default shown." ondiscard={() => saved && fill(saved)} />
    </form>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
</section>
