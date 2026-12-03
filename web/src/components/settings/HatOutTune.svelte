<script lang="ts">
  // "Set my outgoing level" for a DMR, YSF or NXDN radio on a hat: a short guided test. The node runs it (the state lives there, so a page
  // reload finds it where it was): it switches to the Parrot, measures each call of the radio like the level check does, and works out the
  // outgoing level (mmdvm.outLevelDb) that brings the radio to the target. Start -> Talk -> Result -> Done. The slider stays for manual changes.
  // The page asks the node once when it opens, then every second only while a test runs and the page is visible.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { OUT_TUNE_BUTTON, OUT_TUNE_INTRO, OUT_TUNE_STEPS, OUT_TUNE_TALK, outAppliedText, outApplyText, outResultLine, outTakeTitle, outTuneStep } from '../../lib/hatlevel';
  import type { HatOutTune } from '../../lib/types';

  /** onchange runs after the node saved a level or put the mode back, so the page can read them again. */
  let { onchange = () => {} }: { onchange?: () => void } = $props();
  let st = $state<HatOutTune | null>(null), intro = $state(false), busy = $state(false);
  let visible = $state(typeof document === 'undefined' || document.visibilityState !== 'hidden');
  $effect(() => { const f = () => (visible = document.visibilityState !== 'hidden'); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });
  async function poll() { try { st = await api.hatOutTune(); } catch { /* the node may be down, or too old for the test */ } }
  const running = $derived(st?.state === 'running');
  $effect(() => { untrack(poll); });
  $effect(() => { if (!running || !visible) return; const t = setInterval(poll, 1000); poll(); return () => clearInterval(t); });

  const step = $derived(outTuneStep(st));
  const open = $derived(intro || step > 0);
  async function act(f: () => Promise<HatOutTune>, done?: (s: HatOutTune) => string) {
    busy = true;
    try { st = await f(); intro = false; if (done) toast(done(st)); onchange(); } catch (e) { toastError(e); await poll(); } finally { busy = false; }
  }
  const start = () => act(() => api.hatOutStart());
  const apply = () => act(() => api.hatOutApply(), (s) => outAppliedText(s.outLevelDb));
  const end = () => act(() => api.hatOutEnd());
  const mark = (ok: boolean) => (ok ? '✓' : '✗');
</script>

<div class="space-y-2" data-testid="hat-out-tune">
  {#if !open}
    <button type="button" class="btn btn-sm btn-accent-outline" onclick={() => (intro = true)} data-testid="hat-out-open">{OUT_TUNE_BUTTON}</button>
  {:else}
    <div class="space-y-3 rounded border border-line p-3" role="group" aria-label={OUT_TUNE_BUTTON} data-testid="hat-out-stepper" data-step={step}>
      <ol class="flex flex-wrap gap-x-4 gap-y-1 text-xs" aria-label="Steps">
        {#each OUT_TUNE_STEPS as name, i (name)}
          <li class={i === step ? 'font-semibold text-accent' : i < step ? 'text-ok' : 'text-muted'} aria-current={i === step ? 'step' : undefined}>{i < step ? '✓ ' : `${i + 1}. `}{name}</li>
        {/each}
      </ol>

      {#if st && step === 1}
        <div class="space-y-2" data-testid="hat-out-talk">
          <p class="text-sm font-semibold" data-testid="hat-out-take-title">{outTakeTitle(st)}</p>
          <p class="text-sm" role="status">{OUT_TUNE_TALK}</p>
          {#if st.notice}<p class="text-xs text-warn" data-testid="hat-out-notice">{st.notice}</p>{/if}
          {#if st.takes.length}
            <ul class="space-y-1 text-sm" data-testid="hat-out-takes">
              {#each st.takes as t, i (i)}
                <li class="flex gap-2 {t.ok ? 'text-ok' : 'text-warn'}"><span aria-hidden="true">{mark(t.ok)}</span><span class="min-w-0 text-fg"><span class="sr-only">{t.ok ? 'Counted: ' : 'Not counted: '}</span>{t.message}</span></li>
              {/each}
            </ul>
          {/if}
          <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-sm" disabled={busy} onclick={end} data-testid="hat-out-cancel">Cancel</button></div>
        </div>
      {:else if st && step === 2 && st.result}
        <div class="space-y-2" data-testid="hat-out-result">
          <p class="text-sm tabular-nums text-muted" data-testid="hat-out-level">{outResultLine(st.result, st)}</p>
          <p class="text-sm font-semibold" role="status" data-testid="hat-out-message">{st.result.message}</p>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={apply} data-testid="hat-out-apply">{outApplyText(st.result)}</button>
            <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={start} data-testid="hat-out-again">Test again</button>
            <button type="button" class="btn btn-sm" disabled={busy} onclick={end} data-testid="hat-out-cancel">Cancel</button>
          </div>
        </div>
      {:else if st && step === 3}
        <div class="space-y-2" data-testid="hat-out-done">
          <p class="text-sm font-semibold text-ok" role="status">{outAppliedText(st.outLevelDb)}</p>
          <p class="text-sm">{st.message}</p>
          <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={end} data-testid="hat-out-done-btn">Done</button></div>
        </div>
      {:else}
        <div class="space-y-2" data-testid="hat-out-intro">
          <p class="text-sm">{OUT_TUNE_INTRO}</p>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={start} data-testid="hat-out-start">Start</button>
            <button type="button" class="btn btn-sm" disabled={busy} onclick={() => (intro = false)} data-testid="hat-out-cancel">Cancel</button>
          </div>
        </div>
      {/if}
    </div>
  {/if}
</div>
