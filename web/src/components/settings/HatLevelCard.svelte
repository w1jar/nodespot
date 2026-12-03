<script lang="ts">
  // The "Radio level check" card of the Audio Tuning page, shown instead of the guided test when the radio is a DMR radio on a hat. The node decodes the radio's
  // frames only to measure them (nothing is changed or forwarded), so the advice is about the radio's own mic gain.
  import { HAT_EXPERIMENT_NOTE, HAT_NOTE, HAT_OTHERS_TITLE, HAT_PROMPT, HAT_VOCODER_DOWN, adviceText, framesText, gapSummaryText, levelsText, otherWho, otherText, resultText, shortText, tooShort, verdictLabel } from '../../lib/hatlevel';
  import { agoText } from '../../lib/nowcalling';
  import type { HatLevel, RxSummary } from '../../lib/types';

  let { hat, lastRx, receiving }: { hat: HatLevel; lastRx?: RxSummary; receiving: boolean } = $props();
  const latest = $derived(hat.history[0]);
  const short = $derived(tooShort(hat, lastRx));
  const tone = (v: string) => (v === 'ok' ? 'text-ok' : 'text-warn');
  const summary = $derived(gapSummaryText(hat.gapStats?.all));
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
    <p class="text-xs text-muted tabular-nums" data-testid="hat-ref">{otherText(hat)}</p>
  {/if}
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
  {#if summary || others.length}
    <div class="space-y-1 border-t border-line pt-2" data-testid="hat-experiment">
      {#if summary}<p class="text-sm tabular-nums" data-testid="hat-gap">{summary}</p>{/if}
      <p class="text-xs text-muted">{HAT_EXPERIMENT_NOTE}</p>
      {#if others.length}
        <p class="pt-1 text-xs text-muted">{HAT_OTHERS_TITLE}</p>
        <ul class="space-y-1 text-sm" data-testid="hat-others">
          {#each others as o (o.at + o.srcId)}
            <li class="tabular-nums">
              <div class="flex flex-wrap justify-between gap-x-3"><span>{otherWho(o)}</span><span>{Math.round(o.p56Db)} dBov</span></div>
              <div class="flex flex-wrap justify-between gap-x-3 text-xs text-muted"><span>{ago(o.at)}</span><span>{framesText(o)}</span></div>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
  <p class="text-xs text-muted" data-testid="hat-note">{HAT_NOTE}</p>
</div>
