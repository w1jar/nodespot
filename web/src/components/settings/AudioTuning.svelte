<script lang="ts">
  // The Audio Tuning page (being tried out): one level control per direction. Each is an offset, -6 to +6 dB, on the target the
  // node picks by mode (vocoder, analog or EchoLink path). The Audio tab is unchanged and still works as before; a target set there
  // overrides the pick for its direction until it is cleared here. Saved in station.advanced (rxLevelDb, txLevelDb), no restart.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { audioBody } from '../../lib/audio';
  import { DIRECTIONS, LEVEL_MAX, LEVEL_MIN, LEVEL_STEP, clearOverride, offsetText, offsetWord, offsetsDirty, offsetsOf, overrideNotice, speechLevelText, targetText, withOffsets } from '../../lib/audiolevels';
  import type { Direction, Offsets } from '../../lib/audiolevels';
  import type { InputLevel, Station } from '../../lib/types';

  let saved = $state<Station | null>(null), edit = $state<Offsets>({ rx: 0, tx: 0 }), inp = $state<InputLevel | null>(null);
  let busy = $state(false), clearing = $state<Direction | null>(null);
  const dirty = $derived(!!saved && offsetsDirty(saved.advanced, edit));
  const present = $derived(app.node?.radio.present ?? false);
  const lastRx = $derived(inp?.lastRx ?? app.node?.radio.lastRx);
  const speech = $derived(speechLevelText(lastRx));

  function fill(s: Station) { saved = s; edit = offsetsOf(s.advanced); }
  async function load() { try { fill(await api.station()); } catch (e) { toastError(e); } }
  async function poll() { try { inp = await api.radioInput(); } catch { /* no radio, or the node is down */ } }
  $effect(() => { untrack(load); poll(); const t = setInterval(poll, 2000); return () => clearInterval(t); });

  // Only these keys change, over the station as saved now, so a change made on the Audio tab meanwhile is kept.
  async function put(change: (adv: Station['advanced']) => Station['advanced']) {
    const fresh = await api.station();
    await api.saveStation(audioBody(fresh, change(fresh.advanced), fresh.id));
    await refreshNode(); await load(); await poll();
  }
  async function save(ev: Event) {
    ev.preventDefault();
    busy = true;
    try { await put((adv) => withOffsets(adv, edit)); toast('Audio levels saved'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  async function useAutomatic(dir: Direction) {
    clearing = dir;
    try { await put((adv) => clearOverride(adv, dir)); toast('The Audio tab target is cleared'); } catch (e) { toastError(e); } finally { clearing = null; }
  }
</script>

<section class="card space-y-4 p-4" aria-label="Audio Tuning">
  <h2 class="text-base font-semibold">Audio Tuning</h2>
  <p class="text-sm text-muted" data-testid="at-intro">This page is being tried out. The node now picks how loud the audio is by mode, and you nudge it here. The Audio tab still works as before.</p>

  {#if !saved}
    <p class="text-sm text-muted">Loading…</p>
  {:else}
    <form class="space-y-5" onsubmit={save}>
      {#each DIRECTIONS as d (d.dir)}
        {@const notice = overrideNotice(saved.advanced, d.dir)}
        <div class="space-y-1.5" data-testid="at-{d.dir}">
          <div class="flex flex-wrap items-baseline justify-between gap-x-3">
            <label class="label !mb-0" for="at-{d.dir}-range">{d.label}</label>
            <span class="text-xs text-muted tabular-nums" data-testid="at-{d.dir}-value">{offsetWord(edit[d.dir])}, {offsetText(edit[d.dir])}</span>
          </div>
          <p class="text-xs text-muted">{d.help}</p>
          <input id="at-{d.dir}-range" class="w-full accent-[var(--accent)]" type="range" min={LEVEL_MIN} max={LEVEL_MAX} step={LEVEL_STEP} bind:value={edit[d.dir]} disabled={!!notice} aria-valuetext="{offsetWord(edit[d.dir])}, {offsetText(edit[d.dir])}" />
          <div class="flex justify-between text-xs text-muted" aria-hidden="true"><span>Quieter</span><span>Normal</span><span>Louder</span></div>
          {#if notice}
            <div class="flex flex-wrap items-center gap-2 rounded border border-line p-2" data-testid="at-{d.dir}-override">
              <p class="text-sm text-warn" role="status">{notice}</p>
              <button type="button" class="btn btn-sm btn-accent-outline" disabled={clearing !== null || busy} onclick={() => useAutomatic(d.dir)}>{clearing === d.dir ? 'Clearing…' : 'Use automatic levels'}</button>
            </div>
          {/if}
          {#if targetText(inp?.levels, d.dir)}
            <details data-testid="at-{d.dir}-details">
              <summary class="cursor-pointer text-xs text-muted">Details</summary>
              <p class="mt-1 text-xs text-muted tabular-nums">{targetText(inp?.levels, d.dir)}</p>
            </details>
          {/if}
        </div>
      {/each}

      <div class="flex flex-wrap items-center gap-2">
        <button class="btn btn-primary" type="submit" disabled={busy || !dirty}>{busy ? 'Saving…' : 'Save'}</button>
        <button class="btn btn-accent-outline" type="button" disabled={busy || !dirty} onclick={() => saved && fill(saved)}>Revert</button>
        {#if dirty}<span class="badge" role="status">Unsaved changes</span>{/if}
      </div>
      <p class="text-xs text-muted">Applies from the next transmission. No restart needed.</p>
    </form>

    {#if present}
      <div class="rounded border border-line p-3" data-testid="at-last">
        <p class="text-xs text-muted">{lastRx ? `Last transmission (${(lastRx.durationMs / 1000).toFixed(1)} s)` : 'Last transmission'}</p>
        <p class="mt-1 text-sm tabular-nums" data-testid="at-speech">{speech || (lastRx ? 'No speech level was measured.' : 'Key up and talk to see your level.')}</p>
      </div>
    {/if}
  {/if}
</section>
