<script lang="ts">
  // The "Radio level check" card of the Audio Tuning page, shown instead of the guided test when the radio is a DMR radio on a hat. The node decodes the radio's
  // frames only to measure them (nothing is changed or forwarded), so the advice is about the radio's own mic gain.
  import { HAT_NOTE, HAT_PROMPT, HAT_VOCODER_DOWN, adviceText, levelsText, otherText, resultText, shortText, tooShort, verdictLabel } from '../../lib/hatlevel';
  import { agoText } from '../../lib/nowcalling';
  import type { HatLevel, RxSummary } from '../../lib/types';

  let { hat, lastRx, receiving }: { hat: HatLevel; lastRx?: RxSummary; receiving: boolean } = $props();
  const latest = $derived(hat.history[0]);
  const short = $derived(tooShort(hat, lastRx));
  const tone = (v: string) => (v === 'ok' ? 'text-ok' : 'text-warn');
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
          <li class="grid grid-cols-3 gap-3 tabular-nums"><span class="text-muted">{ago(r.at)}</span><span class="text-center">{Math.round(r.p56Db)} dBov</span><span class="text-right {tone(r.verdict)}">{verdictLabel(r.verdict)}</span></li>
        {/each}
      </ul>
    </div>
  {/if}
  <p class="text-xs text-muted" data-testid="hat-note">{HAT_NOTE}</p>
</div>
