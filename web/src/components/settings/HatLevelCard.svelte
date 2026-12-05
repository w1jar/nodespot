<script lang="ts">
  // The radio level check on the Audio tab, under the live meter, for a DMR radio on a hat (there is no guided test then: it records from a
  // sound card, and a hat has none). The node decodes the radio's frames only to measure them (nothing is changed or forwarded), so the
  // advice is about the radio's own mic gain. The leveler, the outgoing level and the details are on the Audio tab itself.
  import { HAT_NOTE, HAT_PROMPT, HAT_VOCODER_DOWN, adviceText, framesText, levelerErrorText, levelsText, resultText, shortText, targetText, otherText, tooShort, verdictLabel } from '../../lib/hatlevel';
  import { agoText } from '../../lib/nowcalling';
  import type { HatLevel, RxSummary } from '../../lib/types';

  let { hat, lastRx, receiving }: { hat: HatLevel; lastRx?: RxSummary; receiving: boolean } = $props();
  const latest = $derived(hat.history[0]);
  const short = $derived(tooShort(hat, lastRx));
  const tone = (v: string) => (v === 'ok' ? 'text-ok' : 'text-warn');
  const ago = (at: string) => agoText(Math.max(0, Math.round((Date.now() - Date.parse(at)) / 1000)));
</script>

<div class="space-y-3" data-testid="hat-card" aria-label="Radio level check">
  <p class="text-sm text-muted" data-testid="hat-prompt">{HAT_PROMPT}</p>
  {#if hat.vocoder === 'down'}<p class="text-sm text-warn" role="status" data-testid="hat-down">{HAT_VOCODER_DOWN}</p>{/if}
  {#if hat.levelerError}<p class="text-sm text-warn" role="alert" data-testid="hat-leveler-error" title={hat.levelerError.reason}>{levelerErrorText(hat.levelerError, ago(hat.levelerError.at))}</p>{/if}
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
    <p class="text-xs text-muted tabular-nums" data-testid="hat-ref">{[targetText(hat), otherText(hat)].filter(Boolean).join(' · ')}</p>
  {/if}
  {#if hat.history.length > 1}
    <details data-testid="hat-history">
      <summary class="cursor-pointer text-xs text-muted">Recent transmissions</summary>
      <ul class="mt-1 space-y-0.5 text-sm">
        {#each hat.history as r (r.at)}
          <li class="tabular-nums">
            <div class="grid grid-cols-3 gap-3"><span class="text-muted">{ago(r.at)}</span><span class="text-center">{Math.round(r.p56Db)} dBov</span><span class="text-right {tone(r.verdict)}">{verdictLabel(r.verdict)}</span></div>
            {#if framesText(r)}<div class="text-xs text-muted" data-testid="hat-frames">{framesText(r)}</div>{/if}
          </li>
        {/each}
      </ul>
    </details>
  {/if}
  <p class="text-xs text-muted" data-testid="hat-note">{HAT_NOTE}</p>
</div>
