<script lang="ts">
  // The auto-leveler's details on the Audio tab, folded under the box for DMR, YSF and NXDN: whether it remembers each station's level
  // (and forgetting them), where your own calls stand (calibration), and the last calls of other stations. The switch is saved on its
  // own, over the station as stored now, and applies from the next call.
  import { HAT_EXPERIMENT_NOTE, HAT_HOLD_HELP, HAT_HOLD_LABEL, HAT_MEMORY_HELP, HAT_MEMORY_LABEL, HAT_OTHERS_TITLE, framesText, gapSummaryText, leveledText, medianGapText, memoryText, otherWho, ownText } from '../../lib/hatlevel';
  import { agoText } from '../../lib/nowcalling';
  import { api } from '../../lib/api';
  import { levelerHoldBody, levelerMemoryBody, recorderBody } from '../../lib/mmdvm';
  import { REC_DAYS_LABEL, REC_DAYS_MAX, REC_DAYS_MIN, REC_HELP, REC_LABEL, REC_MAX_LABEL, REC_MAX_MAX, REC_MAX_MIN, clampRecord, recorderText } from '../../lib/levelreview';
  import { stationBody } from '../../lib/station';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import type { HatLevel } from '../../lib/types';

  let { hat, onchange }: { hat: HatLevel; onchange?: () => void } = $props();
  let busy = $state(false);
  async function toggleMemory(ev: Event) {
    const box = ev.currentTarget as HTMLInputElement, on = box.checked;
    busy = true;
    try {
      await api.saveStation(stationBody(levelerMemoryBody(await api.station(), on), false));
      await refreshNode(); onchange?.(); toast(on ? 'Remembering stations' : 'Not remembering stations');
    } catch (e) { toastError(e); box.checked = hat.memoryOn ?? true; } finally { busy = false; }
  }
  async function toggleHold(ev: Event) {
    const box = ev.currentTarget as HTMLInputElement, on = box.checked;
    busy = true;
    try {
      await api.saveStation(stationBody(levelerHoldBody(await api.station(), on), false));
      await refreshNode(); onchange?.(); toast(on ? 'Holding new stations' : 'Not holding new stations');
    } catch (e) { toastError(e); box.checked = hat.holdOn ?? true; } finally { busy = false; }
  }
  async function forget() {
    busy = true;
    try { await api.hatForget(); await refreshNode(); onchange?.(); toast('Station memory cleared'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  // The call recorder for the level review: saved on its own like the memory switch, from the next call.
  const rec = $derived(hat.recorder);
  let maxMb = $state(200), days = $state(7);
  $effect(() => { if (rec) { maxMb = rec.maxMb; days = rec.days; } });
  async function saveRecorder(on: boolean, box?: HTMLInputElement) {
    busy = true;
    try {
      const mb = clampRecord(maxMb, REC_MAX_MIN, REC_MAX_MAX, rec?.maxMb ?? 200), d = clampRecord(days, REC_DAYS_MIN, REC_DAYS_MAX, rec?.days ?? 7);
      maxMb = mb; days = d;
      await api.saveStation(stationBody(recorderBody(await api.station(), on, mb, d), false));
      await refreshNode(); onchange?.(); toast(on ? 'Recording network calls' : 'Not recording');
    } catch (e) { toastError(e); if (box) box.checked = rec?.on ?? false; } finally { busy = false; }
  }
  const toggleRecorder = (ev: Event) => { const box = ev.currentTarget as HTMLInputElement; return saveRecorder(box.checked, box); };
  const summary = $derived(gapSummaryText(hat.gapStats?.all));
  const medianSummary = $derived(medianGapText(hat.medianGapStats?.all));
  const others = $derived(hat.others ?? []);
  const ago = (at: string) => agoText(Math.max(0, Math.round((Date.now() - Date.parse(at)) / 1000)));
</script>

<div class="space-y-3" data-testid="hat-details">
  <div class="space-y-1">
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" class="size-4 accent-[var(--accent)]" checked={hat.memoryOn ?? true} disabled={busy || !hat.levelerOn} onchange={toggleMemory} data-testid="hat-memory-toggle" />{HAT_MEMORY_LABEL}</label>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
      <span data-testid="hat-memory-count">{memoryText(hat.memoryStations)}</span>
      <button type="button" class="rounded border border-line px-2 py-0.5 text-text disabled:opacity-50" disabled={busy || !hat.memoryStations} onclick={forget} data-testid="hat-memory-clear">Forget</button>
    </div>
    <p class="text-xs text-muted">{HAT_MEMORY_HELP}</p>
  </div>
  <div class="space-y-1 border-t border-line pt-2">
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" class="size-4 accent-[var(--accent)]" checked={hat.holdOn ?? true} disabled={busy || !hat.levelerOn} onchange={toggleHold} data-testid="hat-hold-toggle" />{HAT_HOLD_LABEL}</label>
    <p class="text-xs text-muted">{HAT_HOLD_HELP}</p>
  </div>
  {#if rec?.available}
    <div class="space-y-1 border-t border-line pt-2" data-testid="hat-recorder">
      <label class="flex items-center gap-2 text-sm"><input type="checkbox" class="size-4 accent-[var(--accent)]" checked={rec.on} disabled={busy} onchange={toggleRecorder} data-testid="hat-rec-toggle" />{REC_LABEL}</label>
      <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted">
        <label class="flex items-center gap-1">{REC_MAX_LABEL}<input class="w-20 rounded border border-line bg-bg px-1 py-0.5 text-text tabular-nums" type="number" min={REC_MAX_MIN} max={REC_MAX_MAX} bind:value={maxMb} disabled={busy} onchange={() => saveRecorder(rec.on)} data-testid="hat-rec-max" /></label>
        <label class="flex items-center gap-1">{REC_DAYS_LABEL}<input class="w-16 rounded border border-line bg-bg px-1 py-0.5 text-text tabular-nums" type="number" min={REC_DAYS_MIN} max={REC_DAYS_MAX} bind:value={days} disabled={busy} onchange={() => saveRecorder(rec.on)} data-testid="hat-rec-days" /></label>
      </div>
      <p class="text-xs text-muted tabular-nums" data-testid="hat-rec-status">{recorderText(rec)}</p>
      <p class="text-xs text-muted">{REC_HELP} <a class="underline" href="#/settings/station/level-review">Open the level review</a>.</p>
    </div>
  {/if}
  <p class="text-xs text-muted tabular-nums" data-testid="hat-own">{ownText(hat)}</p>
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
</div>
