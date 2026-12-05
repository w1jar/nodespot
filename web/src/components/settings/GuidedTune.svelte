<script lang="ts">
  // The guided test at the top of the Audio tab. On a sound chip the node runs set volume, listen, talk, results and summary (it measures
  // every path); on a DMR hat (hat) it runs the same steps: the sample plays on the radio as a DMR call and the answers set
  // the leveler's target loudness and the Radio volume, and the takes of Talk are measured by the hat and set the outgoing level. This card shows the node's status and sends the user's choices. Polled only while a test runs and the tab is visible. Leaving the page cancels
  // the test, because the node does not pass on transmissions while it runs.
  import { onDestroy, untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { barPercent, isHot } from '../../lib/levels';
  import StepList from './StepList.svelte';
  import SampleButton from './SampleButton.svelte';
  import ListenAnswers from './ListenAnswers.svelte';
  import { appliedText, edgeText, hatOutLines, hatTrialText, introText, summaryLines, TUNE_STEPS, blockerText, endedText, modesText, needsPolling, offMicNote, playLabel, pollMs, referenceHelp, rowDetail, rowText, running, speechSoFar, stepOf, takeLine, takeTitle, takesHint, takesOf, talkHeadline } from '../../lib/audiotune';
  import type { TuneAction, TuneStatus } from '../../lib/types';

  let { peakDb = -90, receiving = false, hat = false, onchange }: { peakDb?: number; receiving?: boolean; hat?: boolean; onchange?: () => void } = $props();

  let st = $state<TuneStatus | null>(null), busy = $state(false), volumeSet = $state(false);
  const step = $derived(stepOf(st));
  const isHat = $derived(hat || !!st?.hat);
  const intro = $derived(introText(isHat));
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
    <StepList steps={TUNE_STEPS} {step} testid="gt-steps" />
  </div>

  {#if !on && st?.state !== 'applied'}
    <!-- Step 1: set the volume, then start. -->
    <div class="space-y-2" data-testid="gt-volume">
      <p class="text-sm">{intro[0]}</p>
      <p class="text-sm">{intro[1]}</p>
      {#if ended}<p class="text-sm text-warn" role="status" data-testid="gt-ended">{ended}</p>{/if}
      {#if blocker}<p class="text-sm text-warn" role="status" data-testid="gt-blocker">{blocker}</p>{/if}
      <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={volumeSet} /> My volume is about half</label>
      <button type="button" class="btn btn-primary" disabled={busy || !!blocker || !volumeSet} onclick={start} data-testid="gt-start">{busy ? 'Starting…' : 'Start the guided test'}</button>
    </div>
  {:else if st?.state === 'reference'}
    <div class="space-y-2" data-testid="gt-reference">
      <p class="text-sm">{referenceHelp(st)}</p>
      <div class="flex flex-wrap gap-2">
        {#if st.hat}
          <SampleButton label="Play sample" playing={!!st.playing} {busy} testid="gt-ref-sample" onplay={() => send({ action: 'reference' })} onstop={() => send({ action: 'stop' })} />
        {:else}
          {#each st.refPaths ?? [] as r (r.codec)}
            <SampleButton label="Play {modesText(r)}" playing={st.playing === r.codec} {busy} testid="gt-ref-{r.codec}" onplay={() => send({ action: 'reference', codec: r.codec })} onstop={() => send({ action: 'stop' })} />
          {/each}
        {/if}
      </div>
      {#if st.hat && st.hatSuggested}<p class="text-xs text-muted tabular-nums" data-testid="gt-trial">Now: {hatTrialText(st.hatSuggested)}</p>{/if}
      {#if st.playError}<p class="text-sm text-warn" role="status" data-testid="gt-play-error">{st.playError}</p>{/if}
      <ListenAnswers {busy} comfortable={st.refComfortable} onanswer={answer} />
      {#if edgeText(st)}<p class="text-sm text-warn" role="status" data-testid="gt-edge">{edgeText(st)}</p>{/if}
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={() => send({ action: 'next' })} data-testid="gt-next">Continue</button>
        <button type="button" class="btn" disabled={busy} onclick={cancel}>Cancel</button>
      </div>
    </div>
  {:else if st && (st.state === 'taking' || st.state === 'measuring')}
    <div class="space-y-2" data-testid="gt-talk">
      {#if st.state === 'taking'}<p class="text-sm font-semibold" data-testid="gt-take">{takeTitle(st)}</p>{/if}
      <p class="text-sm" role="status" data-testid="gt-headline">{talkHeadline(st)}</p>
      {#if st.hat && st.notice}<p class="text-xs text-warn" role="status" data-testid="gt-notice">{st.notice}</p>{/if}
      {#if st.state === 'taking' && !st.hat}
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
      {#if st.hat}
        <p class="text-sm">This is how your radio sounds to the node. Your voice was played back on your radio by the Parrot while you talked.</p>
      {:else}
        <p class="text-sm">This is how you sound on each kind of network. Press Play to hear yourself on your radio, as the network would send you.</p>
      {/if}
      {#if takes.length}
        <ul class="space-y-0.5 text-xs" data-testid="gt-takes">
          {#each takes as t (t.n)}
            <li class={t.usable ? 'text-ok' : 'text-warn'}>{takeLine(t)}</li>
          {/each}
        </ul>
      {/if}
      {#if st.hat && st.hatOut}
        <div class="space-y-1" data-testid="gt-hat-out">
          {#each hatOutLines(st) as l, i (l)}<p class="text-sm tabular-nums {i === 0 ? 'text-muted' : ''}" data-testid={i === 0 ? 'gt-hat-level' : 'gt-hat-outlevel'}>{l}</p>{/each}
          {#if st.hatOut.tooFar}
            <div class="space-y-1.5 rounded border border-warn p-2" data-testid="gt-hat-advice">
              <p class="text-sm text-warn" role="status">{st.hatOut.message}</p>
              <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })} data-testid="gt-talk-again">Talk again</button>
            </div>
          {:else}
            <p class="text-sm font-semibold" role="status" data-testid="gt-hat-message">{st.hatOut.message}</p>
          {/if}
        </div>
      {/if}
      {#if offMic}
        <div class="space-y-1.5 rounded border border-warn p-2" data-testid="gt-offmic">
          <p class="text-sm text-warn" role="status">{offMic}</p>
          <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })} data-testid="gt-talk-again">Talk again</button>
        </div>
      {/if}
      {#if !st.hat}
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
      {/if}
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={() => send({ action: 'next' })} data-testid="gt-next">Continue</button>
        {#if !offMic && !(st.hat && st.hatOut?.tooFar)}<button type="button" class="btn btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })}>Talk again</button>{/if}
        <button type="button" class="btn" disabled={busy} onclick={cancel}>Cancel</button>
      </div>
    </div>
  {:else if st?.state === 'summary'}
    {@const lines = summaryLines(st)}
    <div class="space-y-2" data-testid="gt-summary">
      {#if lines.length}
        <p class="text-sm">These changes will be made:</p>
        <ul class="list-disc space-y-0.5 pl-5 text-sm" data-testid="gt-changes">{#each lines as l (l)}<li>{l}</li>{/each}</ul>
      {:else}
        <p class="text-sm" data-testid="gt-nochange">Your levels are already right. Nothing needs to change.</p>
      {/if}
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" disabled={busy} onclick={apply} data-testid="gt-apply">{busy ? 'Applying…' : 'Apply'}</button>
        <button type="button" class="btn btn-accent-outline" disabled={busy} onclick={() => send({ action: 'redo' })} data-testid="gt-redo">Talk again</button>
        <button type="button" class="btn" disabled={busy} onclick={cancel} data-testid="gt-cancel">Cancel</button>
      </div>
    </div>
  {:else if st?.state === 'applied'}
    <div class="space-y-2" data-testid="gt-applied">
      <p class="text-sm" role="status">{appliedText(st)}</p>
      <div class="flex flex-wrap gap-2">
        {#if !st.undone}<button type="button" class="btn btn-accent-outline" disabled={busy} onclick={undo} data-testid="gt-undo">Undo</button>{/if}
        <button type="button" class="btn btn-primary" disabled={busy} onclick={again} data-testid="gt-done">Done</button>
      </div>
    </div>
  {/if}
</section>
