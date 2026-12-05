<script lang="ts">
  // The guided test at the top of the Audio tab (analog radio only). The node runs it (listen, talk, measure every path, apply); this card shows the
  // node's status and sends the user's choices. Polled only while a test runs and the tab is visible. Leaving the page cancels
  // the test, because the node does not pass on transmissions while it runs.
  import { onDestroy, untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { barPercent, isHot } from '../../lib/levels';
  import { TUNE_STEPS, blockerText, changeLines, endedText, modesText, needsPolling, offMicNote, playLabel, pollMs, referenceHelp, rowDetail, rowText, running, speechSoFar, stepOf, takeLine, takeTitle, takesHint, takesOf, talkHeadline } from '../../lib/audiotune';
  import type { TuneAction, TuneStatus } from '../../lib/types';

  let { peakDb = -90, receiving = false, onchange }: { peakDb?: number; receiving?: boolean; onchange?: () => void } = $props();

  let st = $state<TuneStatus | null>(null), busy = $state(false), volumeSet = $state(false);
  const step = $derived(stepOf(st));
  const on = $derived(running(st));
  const blocker = $derived(blockerText(st));
  const ended = $derived(st ? endedText(st) : '');
  const takes = $derived(takesOf(st));
  const offMic = $derived(st ? offMicNote(st) : '');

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
  // Whether a test can start depends on the mode and its link: look again when either changes.
  $effect(() => { void app.node?.active; void app.node?.mode?.state; if (!untrack(() => running(st))) untrack(refresh); });

  // Leaving the page (the card goes away, or the tab is closed or reloaded) cancels a running test.
  function leave() { if (running(st)) { api.tuneLeave(); st = null; } }
  $effect(() => { window.addEventListener('pagehide', leave); window.addEventListener('beforeunload', leave); return () => { window.removeEventListener('pagehide', leave); window.removeEventListener('beforeunload', leave); }; });
  onDestroy(leave);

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
  <div class="space-y-1">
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
      <p class="text-sm">This takes a few minutes. You listen to a sample voice, then talk twice, and the node sets your levels.</p>
      <p class="text-sm">First, turn your handheld's volume to about half. While the test runs, nothing you say is passed on to a network.</p>
      {#if ended}<p class="text-sm text-warn" role="status" data-testid="gt-ended">{ended}</p>{/if}
      {#if blocker}<p class="text-sm text-warn" role="status" data-testid="gt-blocker">{blocker}</p>{/if}
      <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={volumeSet} /> My volume is about half</label>
      <button type="button" class="btn btn-primary" disabled={busy || !!blocker || !volumeSet} onclick={start} data-testid="gt-start">{busy ? 'Starting…' : 'Start the guided test'}</button>
    </div>
  {:else if st?.state === 'reference'}
    <div class="space-y-2" data-testid="gt-reference">
      <p class="text-sm">{referenceHelp(st)}</p>
      <div class="flex flex-wrap gap-2">
        {#each st.refPaths ?? [] as r (r.codec)}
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
        <button type="button" class="btn" disabled={busy} onclick={cancel}>Cancel</button>
      </div>
    </div>
  {:else if st && (st.state === 'taking' || st.state === 'measuring')}
    <div class="space-y-2" data-testid="gt-talk">
      {#if st.state === 'taking'}<p class="text-sm font-semibold" data-testid="gt-take">{takeTitle(st)}</p>{/if}
      <p class="text-sm" role="status" data-testid="gt-headline">{talkHeadline(st)}</p>
      {#if st.state === 'taking'}
        <div class="relative h-4 overflow-hidden rounded bg-black/10 dark:bg-white/10" role="meter" aria-label="Radio receive level" aria-valuemin={-60} aria-valuemax={0} aria-valuenow={Math.round(peakDb)} data-testid="gt-meter">
          <div class="absolute inset-y-0 left-0 {isHot(peakDb) ? 'bg-red-500' : 'bg-accent'}" style="width: {receiving || st.recording ? barPercent(peakDb) : 0}%"></div>
        </div>
        {#if st.recording}<p class="text-sm tabular-nums" data-testid="gt-speech">{speechSoFar(st)}</p>{/if}
      {/if}
      {#if takes.length}
        <ul class="space-y-0.5 text-sm" data-testid="gt-takes">
          {#each takes as t (t.n)}
            <li class={t.usable ? 'text-ok' : 'text-warn'}>{takeLine(t)}</li>
          {/each}
        </ul>
        {#if takesHint(st)}<p class="text-xs text-muted">{takesHint(st)}</p>{/if}
      {/if}
      <button type="button" class="btn btn-sm" disabled={busy} onclick={cancel}>Cancel</button>
    </div>
  {:else if st?.state === 'results'}
    <div class="space-y-2" data-testid="gt-results">
      <p class="text-sm">This is how you sound on each kind of network. Press Play to hear yourself on your radio, as the network would send you.</p>
      {#if takes.length}
        <ul class="space-y-0.5 text-xs" data-testid="gt-takes">
          {#each takes as t (t.n)}
            <li class={t.usable ? 'text-ok' : 'text-warn'}>{takeLine(t)}</li>
          {/each}
        </ul>
      {/if}
      {#if offMic}
        <div class="space-y-1.5 rounded border border-warn p-2" data-testid="gt-offmic">
          <p class="text-sm text-warn" role="status">{offMic}</p>
          <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })} data-testid="gt-talk-again">Talk again</button>
        </div>
      {/if}
      <ul class="divide-y divide-[var(--line)] rounded border border-line">
        {#each st.rows ?? [] as r (r.codec)}
          <li class="flex flex-wrap items-center gap-2 p-2" data-testid="gt-row-{r.codec}">
            <div class="min-w-0 flex-1 basis-40">
              <p class="text-sm font-medium">{modesText(r)}</p>
              <p class="text-xs text-muted">{rowText(r)}</p>
            </div>
            <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy || !r.available} onclick={() => send({ action: st?.playing === r.codec ? 'stop' : 'play', codec: r.codec })} data-testid="gt-play-{r.codec}">{st.playing === r.codec ? '■' : '▶'} {playLabel(r, st.playing)}</button>
          </li>
        {/each}
      </ul>
      <details data-testid="gt-details">
        <summary class="cursor-pointer text-xs text-muted">Details</summary>
        <ul class="mt-1 space-y-1 text-xs text-muted tabular-nums">
          <li>Your voice came in at {Math.round(st.inDb)} dBov (speech level, ITU-T P.56), peak {Math.round(st.inPeakDb)} dBov.</li>
          {#each st.rows ?? [] as r (r.codec)}{#if rowDetail(r)}<li>{rowDetail(r)}</li>{/if}{/each}
        </ul>
      </details>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={() => send({ action: 'next' })} data-testid="gt-next">Continue</button>
        {#if !offMic}<button type="button" class="btn btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })}>Talk again</button>{/if}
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
