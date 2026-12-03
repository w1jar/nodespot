<script lang="ts">
  // The "Radio level check" card of the Audio Tuning page, shown instead of the guided test when the radio is a DMR radio on a hat. The node decodes the radio's
  // frames only to measure them (nothing is changed or forwarded), so the advice is about the radio's own mic gain.
  import { HAT_EXPERIMENT_NOTE, HAT_LEVELER_HELP, HAT_LEVELER_LABEL, HAT_MEMORY_HELP, HAT_MEMORY_LABEL, HAT_NOTE, HAT_OTHERS_TITLE, HAT_OUT_HELP, HAT_OUT_LABEL, HAT_PROMPT, HAT_VOCODER_DOWN, adviceText, framesText, gapSummaryText, leveledText, levelsText, medianGapText, memoryText, otherWho, otherText, outSuggestText, outSuggestion, resultText, shortText, targetText, tooShort, verdictLabel } from '../../lib/hatlevel';
  import { agoText } from '../../lib/nowcalling';
  import { api } from '../../lib/api';
  import { OUT_LEVEL_MAX, OUT_LEVEL_MIN, OUT_LEVEL_STEP, levelerBody, levelerMemoryBody, outLevelBody, outLevelLabel } from '../../lib/mmdvm';
  import { stationBody } from '../../lib/station';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import type { HatLevel, RxSummary } from '../../lib/types';

  let { hat, lastRx, receiving, onchange }: { hat: HatLevel; lastRx?: RxSummary; receiving: boolean; onchange?: () => void } = $props();
  // The leveler is saved on its own, over the station as stored now, and applies from the next call.
  let busy = $state(false);
  async function toggleLeveler(ev: Event) {
    const on = (ev.currentTarget as HTMLInputElement).checked;
    busy = true;
    try {
      await api.saveStation(stationBody(levelerBody(await api.station(), on), false));
      await refreshNode(); onchange?.(); toast(on ? 'Leveler on' : 'Leveler off');
    } catch (e) { toastError(e); (ev.currentTarget as HTMLInputElement).checked = hat.levelerOn; } finally { busy = false; }
  }
  async function toggleMemory(ev: Event) {
    const on = (ev.currentTarget as HTMLInputElement).checked;
    busy = true;
    try {
      await api.saveStation(stationBody(levelerMemoryBody(await api.station(), on), false));
      await refreshNode(); onchange?.(); toast(on ? 'Remembering stations' : 'Not remembering stations');
    } catch (e) { toastError(e); (ev.currentTarget as HTMLInputElement).checked = hat.memoryOn ?? true; } finally { busy = false; }
  }
  // The outgoing level is saved when the slider is let go (or the button is pressed), and applies from the next transmission.
  let out = $state(0);
  $effect(() => { out = hat.outLevelDb ?? 0; });
  async function saveOut(db: number) {
    busy = true;
    try {
      await api.saveStation(stationBody(outLevelBody(await api.station(), db), false));
      await refreshNode(); onchange?.(); toast(db ? `Outgoing level ${outLevelLabel(db)}` : 'Outgoing level unchanged');
    } catch (e) { toastError(e); out = hat.outLevelDb ?? 0; } finally { busy = false; }
  }
  const suggested = $derived(outSuggestion(hat));
  function useSuggestion() { if (suggested === undefined) return; out = suggested; void saveOut(suggested); }
  async function forget() {
    busy = true;
    try { await api.hatForget(); await refreshNode(); onchange?.(); toast('Station memory cleared'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  const latest = $derived(hat.history[0]);
  const short = $derived(tooShort(hat, lastRx));
  const tone = (v: string) => (v === 'ok' ? 'text-ok' : 'text-warn');
  const summary = $derived(gapSummaryText(hat.gapStats?.all));
  const medianSummary = $derived(medianGapText(hat.medianGapStats?.all));
  const others = $derived(hat.others ?? []);
  const ago = (at: string) => agoText(Math.max(0, Math.round((Date.now() - Date.parse(at)) / 1000)));
</script>

<div class="space-y-3 rounded border border-line p-3" data-testid="hat-card" aria-label="Radio level check">
  <h3 class="text-sm font-semibold">Radio level check</h3>
  <p class="text-sm text-muted" data-testid="hat-prompt">{HAT_PROMPT}</p>
  {#if hat.vocoder === 'down'}<p class="text-sm text-warn" role="status" data-testid="hat-down">{HAT_VOCODER_DOWN}</p>{/if}
  {#if receiving}<p class="text-sm font-semibold text-ok" role="status">Receiving now</p>{/if}
  {#if short}
    <p class="text-sm text-muted" role="status" data-testid="hat-short">{shortText(hat)}</p>
  {:else if latest}
    <div class="space-y-1" data-testid="hat-result">
      <p class="text-sm font-semibold {tone(latest.verdict)}" data-testid="hat-verdict">{verdictLabel(latest.verdict)}</p>
      <p class="text-sm" data-testid="hat-advice">{adviceText(latest)}</p>
      <p class="text-xs text-muted tabular-nums" data-testid="hat-levels">{levelsText(latest, hat)}</p>
      <p class="text-xs text-muted tabular-nums">{resultText(latest)}.</p>
    </div>
  {:else}
    <p class="text-xs text-muted tabular-nums" data-testid="hat-ref">{[targetText(hat), otherText(hat)].filter(Boolean).join(' \u00b7 ')}</p>
  {/if}
  <div class="space-y-1" data-testid="hat-leveler">
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" checked={hat.levelerOn} disabled={busy} onchange={toggleLeveler} data-testid="hat-leveler-toggle" />{HAT_LEVELER_LABEL}</label>
    <p class="text-xs text-muted">{HAT_LEVELER_HELP}</p>
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" checked={hat.memoryOn ?? true} disabled={busy || !hat.levelerOn} onchange={toggleMemory} data-testid="hat-memory-toggle" />{HAT_MEMORY_LABEL}</label>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
      <span data-testid="hat-memory-count">{memoryText(hat.memoryStations)}</span>
      <button type="button" class="rounded border border-line px-2 py-0.5 text-text disabled:opacity-50" disabled={busy || !hat.memoryStations} onclick={forget} data-testid="hat-memory-clear">Clear memory</button>
    </div>
    <p class="text-xs text-muted">{HAT_MEMORY_HELP}</p>
  </div>
  <div class="space-y-1" data-testid="hat-out">
    <div class="flex items-center justify-between gap-2 text-sm"><label for="hat-out-level">{HAT_OUT_LABEL}</label><span class="tabular-nums" data-testid="hat-out-value">{outLevelLabel(out)}</span></div>
    <input id="hat-out-level" type="range" class="w-full" min={OUT_LEVEL_MIN} max={OUT_LEVEL_MAX} step={OUT_LEVEL_STEP} bind:value={out} disabled={busy} onchange={() => saveOut(out)} data-testid="hat-out-slider" />
    <p class="text-xs text-muted">{HAT_OUT_HELP}</p>
    <button type="button" class="rounded border border-line px-2 py-0.5 text-xs text-text disabled:opacity-50" disabled={busy || suggested === undefined} onclick={useSuggestion} data-testid="hat-out-suggest">{outSuggestText(hat)}</button>
  </div>
  {#if hat.history.length > 1}
    <div data-testid="hat-history">
      <p class="text-xs text-muted">Recent transmissions</p>
      <ul class="mt-1 space-y-0.5 text-sm">
        {#each hat.history as r (r.at)}
          <li class="tabular-nums">
            <div class="grid grid-cols-3 gap-3"><span class="text-muted">{ago(r.at)}</span><span class="text-center">{Math.round(r.p56Db)} dBov</span><span class="text-right {tone(r.verdict)}">{verdictLabel(r.verdict)}</span></div>
            {#if framesText(r)}<div class="text-xs text-muted" data-testid="hat-frames">{framesText(r)}</div>{/if}
          </li>
        {/each}
      </ul>
    </div>
  {/if}
  {#if summary || medianSummary || others.length}
    <div class="space-y-1 border-t border-line pt-2" data-testid="hat-experiment">
      {#if summary}<p class="text-sm tabular-nums" data-testid="hat-gap">{summary}</p>{/if}
      {#if medianSummary}<p class="text-sm tabular-nums" data-testid="hat-median-gap">{medianSummary}</p>{/if}
      <p class="text-xs text-muted">{HAT_EXPERIMENT_NOTE}</p>
      {#if others.length}
        <p class="pt-1 text-xs text-muted">{HAT_OTHERS_TITLE}</p>
        <ul class="space-y-1 text-sm" data-testid="hat-others">
          {#each others as o (o.at + o.srcId + (o.src ?? ''))}
            <li class="tabular-nums">
              <div class="flex flex-wrap justify-between gap-x-3"><span>{otherWho(o)}</span><span>{Math.round(o.p56Db)} dBov</span></div>
              <div class="flex flex-wrap justify-between gap-x-3 text-xs text-muted"><span>{ago(o.at)}{#if leveledText(o)} · <span data-testid="hat-leveled">{leveledText(o)}</span>{/if}</span><span>{framesText(o)}</span></div>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
  <p class="text-xs text-muted" data-testid="hat-note">{HAT_NOTE}</p>
</div>
