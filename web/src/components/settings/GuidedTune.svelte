<script lang="ts">
  // The guided test at the top of Audio Tuning. The node runs it (talk, measure every path, listen, apply); this card shows the
  // node's status and sends the user's choices. Polled only while a test runs and the tab is visible.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { barPercent, isHot } from '../../lib/levels';
  import { TUNE_STEPS, blockerText, changeLines, endedText, modesText, needsPolling, playLabel, pollMs, referenceHelp, rowText, running, stepOf, takeLine, takesHint, takesOf, talkHeadline } from '../../lib/audiotune';
  import type { TuneAction, TuneStatus } from '../../lib/types';

  let { peakDb = -90, receiving = false, onchange }: { peakDb?: number; receiving?: boolean; onchange?: () => void } = $props();

  let st = $state<TuneStatus | null>(null), busy = $state(false), volumeSet = $state(false);
  const step = $derived(stepOf(st));
  const on = $derived(running(st));
  const blocker = $derived(blockerText(st));
  const ended = $derived(st ? endedText(st) : '');
  const takes = $derived(takesOf(st));

  let visible = $state(typeof document === 'undefined' || document.visibilityState !== 'hidden');
  $effect(() => { const f = () => (visible = document.visibilityState !== 'hidden'); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });

  async function refresh() { try { st = await api.tuneStatus(); } catch { /* no radio, or the node is down */ } }
  $effect(() => { untrack(refresh); });
  // Poll while a test runs (paused when the tab is hidden; one refresh when it comes back).
  $effect(() => {
    if (!visible || !needsPolling(st)) return;
    const t = setTimeout(async () => { await refresh(); }, pollMs(st));
    return () => clearTimeout(t);
  });
  $effect(() => { if (visible) untrack(refresh); });

  async function run(f: () => Promise<TuneStatus>, after?: () => void) {
    busy = true;
    try { st = await f(); after?.(); } catch (e) { toastError(e); await refresh(); } finally { busy = false; }
  }
  const start = () => run(() => api.tuneStart());
  const cancel = () => run(() => api.tuneCancel(), () => { volumeSet = false; });
  const send = (a: TuneAction) => run(() => api.tuneStep(a));
  const apply = () => run(() => api.tuneApply(), () => { toast('Audio levels applied'); onchange?.(); });
  const undo = () => run(() => api.tuneStep({ action: 'undo' }), () => { toast('Your earlier levels are back'); onchange?.(); });
  const again = () => run(() => api.tuneCancel(), () => { volumeSet = false; });
  const answer = (verdict: 'comfortable' | 'quiet' | 'loud') => send({ action: 'answer', verdict });
</script>

<section class="space-y-3 rounded border border-line p-3" aria-label="Guided test" data-testid="gt">
  <div class="flex flex-wrap items-baseline justify-between gap-2">
    <h3 class="text-sm font-semibold">Guided test</h3>
    <ol class="flex flex-wrap gap-x-3 text-xs text-muted" aria-label="Steps" data-testid="gt-steps">
      {#each TUNE_STEPS as name, i (name)}
        <li class={i === step ? 'font-semibold text-accent' : ''} aria-current={i === step ? 'step' : undefined}>{i + 1}. {name}</li>
      {/each}
    </ol>
  </div>

  {#if !on && st?.state !== 'applied'}
    <!-- Step 1 of 5: set the volume, then start. -->
    <div class="space-y-2" data-testid="gt-volume">
      <p class="text-sm">Test the whole path in a few minutes: you talk, the node measures how loud you are on every network, and you listen to how the network sounds on your radio.</p>
      <p class="text-sm">First, turn your handheld's volume to about half. Then press Start and talk when asked.</p>
      {#if ended}<p class="text-sm text-warn" role="status" data-testid="gt-ended">{ended}</p>{/if}
      {#if blocker}<p class="text-sm text-warn" role="status" data-testid="gt-blocker">{blocker}</p>{/if}
      <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={volumeSet} /> My volume is about half</label>
      <button type="button" class="btn btn-primary" disabled={busy || !!blocker || !volumeSet} onclick={start} data-testid="gt-start">{busy ? 'Starting…' : 'Start test'}</button>
    </div>
  {:else if st && (st.state === 'taking' || st.state === 'measuring')}
    <div class="space-y-2" data-testid="gt-talk">
      <p class="text-sm font-semibold" role="status" data-testid="gt-headline">{talkHeadline(st)}</p>
      {#if st.state === 'taking'}
        <div class="relative h-4 overflow-hidden rounded bg-black/10 dark:bg-white/10" role="meter" aria-label="Radio receive level" aria-valuemin={-60} aria-valuemax={0} aria-valuenow={Math.round(peakDb)} data-testid="gt-meter">
          <div class="absolute inset-y-0 left-0 {isHot(peakDb) ? 'bg-red-500' : 'bg-accent'}" style="width: {receiving || st.recording ? barPercent(peakDb) : 0}%"></div>
        </div>
      {/if}
      {#if takes.length}
        <ul class="space-y-0.5 text-sm" data-testid="gt-takes">
          {#each takes as t (t.n)}
            <li class={t.usable ? 'text-ok' : 'text-warn'}>{takeLine(t)}</li>
          {/each}
        </ul>
        {#if takesHint(st)}<p class="text-xs text-muted">{takesHint(st)}</p>{/if}
      {/if}
      <p class="text-xs text-muted">Nothing you say is sent to a network during the test.</p>
    </div>
  {:else if st?.state === 'results'}
    <div class="space-y-2" data-testid="gt-results">
      <p class="text-sm">Here is how you sound on each kind of network. Press Play to hear yourself on your radio, as the network would send you.</p>
      <ul class="divide-y divide-[var(--line)] rounded border border-line">
        {#each st.rows ?? [] as r (r.codec)}
          <li class="flex flex-wrap items-center gap-2 p-2" data-testid="gt-row-{r.codec}">
            <div class="min-w-0 flex-1">
              <p class="text-sm font-medium">{modesText(r)}</p>
              <p class="text-xs text-muted">{rowText(r)}</p>
            </div>
            <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy || !r.available} onclick={() => send({ action: st?.playing === r.codec ? 'stop' : 'play', codec: r.codec })} data-testid="gt-play-{r.codec}">{st.playing === r.codec ? '■' : '▶'} {playLabel(r, st.playing)}</button>
          </li>
        {/each}
      </ul>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={() => send({ action: 'next' })} data-testid="gt-next">Continue</button>
        <button type="button" class="btn btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })}>Talk again</button>
        <button type="button" class="btn" disabled={busy} onclick={cancel}>Cancel</button>
      </div>
    </div>
  {:else if st?.state === 'reference'}
    <div class="space-y-2" data-testid="gt-reference">
      <p class="text-sm">Now listen to a sample voice, the way it would reach your radio from each kind of network. {referenceHelp(st)}</p>
      <div class="flex flex-wrap gap-2">
        {#each (st.rows ?? []).filter((r) => r.available) as r (r.codec)}
          <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => send({ action: st?.playing === r.codec ? 'stop' : 'reference', codec: r.codec })} data-testid="gt-ref-{r.codec}">{st.playing === r.codec ? '■ Stop' : '▶ Play'} {modesText(r)}</button>
        {/each}
      </div>
      <div class="flex flex-wrap items-center gap-2" role="group" aria-label="How did it sound?">
        <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => answer('quiet')} data-testid="gt-quiet">Too quiet</button>
        <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => answer('comfortable')} data-testid="gt-comfortable">Comfortable</button>
        <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => answer('loud')} data-testid="gt-loud">Too loud</button>
        {#if st.refComfortable}<span class="badge border-ok text-ok" role="status">Comfortable</span>{/if}
      </div>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={() => send({ action: 'next' })} data-testid="gt-next">Continue</button>
        <button type="button" class="btn btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })}>Talk again</button>
        <button type="button" class="btn" disabled={busy} onclick={cancel}>Cancel</button>
      </div>
    </div>
  {:else if st?.state === 'summary'}
    {@const lines = changeLines(st.current, st.suggested, st.clearsRxOverride, st.clearsTxOverride)}
    <div class="space-y-2" data-testid="gt-summary">
      {#if lines.length}
        <p class="text-sm">These changes will be made:</p>
        <ul class="list-disc space-y-0.5 pl-5 text-sm" data-testid="gt-changes">{#each lines as l (l)}<li>{l}</li>{/each}</ul>
      {:else}
        <p class="text-sm" data-testid="gt-nochange">Your levels are already right. Nothing needs to change.</p>
      {/if}
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={apply} data-testid="gt-apply">{busy ? 'Applying…' : 'Apply'}</button>
        <button type="button" class="btn btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })}>Talk again</button>
        <button type="button" class="btn" disabled={busy} onclick={cancel} data-testid="gt-cancel">Cancel</button>
      </div>
    </div>
  {:else if st?.state === 'applied'}
    <div class="space-y-2" data-testid="gt-applied">
      <p class="text-sm" role="status">{st.undone ? 'Your earlier levels are back.' : 'Applied. The new levels are used from the next transmission.'}</p>
      <div class="flex flex-wrap gap-2">
        {#if !st.undone}<button type="button" class="btn btn-accent-outline" disabled={busy} onclick={undo} data-testid="gt-undo">Undo</button>{/if}
        <button type="button" class="btn btn-primary" disabled={busy} onclick={again} data-testid="gt-done">Done</button>
      </div>
    </div>
  {/if}
</section>
