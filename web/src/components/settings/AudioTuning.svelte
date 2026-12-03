<script lang="ts">
  // The Audio Tuning page: the guided test first, a box with the levels in use now (and a way back to the defaults), then
  // one slider per direction for adjusting by hand. Each is an offset, -6 to +6 dB, on the target the node picks by mode. The Audio tab
  // is unchanged and still works as before; a target set there overrides the pick for its direction until it is cleared here.
  // Saved in station.advanced (rxLevelDb, txLevelDb, levelTrimDb, levelTunedAt), no restart.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { audioBody } from '../../lib/audio';
  import { DIRECTIONS, FIXED_LEVEL_HINT, LEVEL_MAX, LEVEL_MIN, LEVEL_STEP, clearOverride, clearedText, linkedNotice, offsetText, offsetWord, offsetsDirty, offsetsOf, overrideNotice, overrideTarget, parrotAvailable,parseCleared, replacementText, restoreOverride, targetText, transmissionDetail, transmissionText, withOffsets, levelsNow, levelSnapshot, levelsAreDefault, resetLevels,restoreLevels, signedText, speechLevelText, tunedAtText } from '../../lib/audiolevels';
  import GuidedTune from './GuidedTune.svelte';
  import Confirm from '../Confirm.svelte';
import type { Cleared, Direction, LevelSnapshot, Offsets } from '../../lib/audiolevels';
  import { barPercent, isHot } from '../../lib/levels';
  import { linkedTargets, modeTitle, targetLine } from '../../lib/modes';
  import type { InputLevel, Station } from '../../lib/types';

  let saved = $state<Station | null>(null), edit = $state<Offsets>({ rx: 0, tx: 0 }), inp = $state<InputLevel | null>(null);
  let busy = $state(false), clearing = $state<Direction | null>(null);
  const dirty = $derived(!!saved && offsetsDirty(saved.advanced, edit));
  const present = $derived(app.node?.radio.present ?? false);
  const lastRx = $derived(inp?.lastRx ?? app.node?.radio.lastRx);
  const speech = $derived(transmissionText(lastRx));
  const speechTech = $derived([transmissionDetail(lastRx), speechLevelText(lastRx)].filter(Boolean).join(' · '));
  const now = $derived(saved ? levelsNow(saved.advanced) : null);
  const isDefault = $derived(!!saved && levelsAreDefault(saved.advanced));

  function fill(s: Station) { saved = s; edit = offsetsOf(s.advanced); }
  async function load() { try { fill(await api.station()); } catch (e) { toastError(e); } }
  async function poll() { try { inp = await api.radioInput(); } catch { /* no radio, or the node is down */ } }
  // The live bar while the node hears the radio: polled fast only then, and only while the page is visible.
  const receiving = $derived(!!(app.node?.radio.cos || inp?.cos));
  let visible = $state(typeof document === 'undefined' || document.visibilityState !== 'hidden');
  $effect(() => { const f = () => (visible = document.visibilityState !== 'hidden'); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });
  $effect(() => { untrack(load); });
  $effect(() => { if (!visible) return; poll(); const t = setInterval(poll, receiving ? 250 : 2000); return () => clearInterval(t); });

  // The Audio tab targets cleared here, kept for Undo (and in sessionStorage so a reload in the same tab keeps them).
  const KEY = 'nodespot.audioTuning.cleared';
  let cleared = $state<Cleared>(untrack(() => { try { return parseCleared(sessionStorage.getItem(KEY)); } catch { return {}; } }));
  function remember(c: Cleared) { cleared = c; try { if (Object.keys(c).length) sessionStorage.setItem(KEY, JSON.stringify(c)); else sessionStorage.removeItem(KEY); } catch { /* storage may be blocked */ } }
  const hint = FIXED_LEVEL_HINT.split('the Audio tab');

  // A linked mode: level changes reach the other end at once.
  const active = $derived(app.node?.active ?? '');
  const info = $derived(app.modes.find((m) => m.name === active));
  const link = $derived(linkedNotice(active, app.node?.mode?.state, info?.title || modeTitle(active, app.modes), linkedTargets(app.node?.mode).map((t) => targetLine(t, info))));
  const parrot = $derived(parrotAvailable(app.modes));
  let switching = $state(false);
  async function toParrot() { switching = true; try { await api.select('echotest'); toast('Parrot is active'); } catch (e) { toastError(e); } finally { switching = false; } }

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
  // Reset to defaults: clears the offsets, corrections and test date in one write; the AGC targets stay. Undo puts them back.
  let askReset = $state(false), resetting = $state(false), undoSnap = $state<LevelSnapshot | null>(null);
  async function resetAll() {
    if (!saved) return;
    resetting = true;
    const snap = levelSnapshot(saved.advanced);
    try { await put((adv) => resetLevels(adv)); undoSnap = snap; toast('Levels are back to the defaults'); } catch (e) { toastError(e); } finally { resetting = false; }
  }
  async function undoReset() {
    const snap = undoSnap;
    if (!snap) return;
    resetting = true;
    try { await put((adv) => restoreLevels(adv, snap)); undoSnap = null; toast('Your levels are back'); } catch (e) { toastError(e); } finally { resetting = false; }
  }
  async function useAutomatic(dir: Direction) {
    clearing = dir;
    const was = saved ? overrideTarget(saved.advanced, dir) : undefined;
    try { await put((adv) => clearOverride(adv, dir)); if (was !== undefined) remember({ ...cleared, [dir]: was }); toast('The Audio tab target is cleared'); } catch (e) { toastError(e); } finally { clearing = null; }
  }
  async function undo(dir: Direction) {
    const v = cleared[dir];
    if (v === undefined) return;
    clearing = dir;
    try { await put((adv) => restoreOverride(adv, dir, v)); const { [dir]: _gone, ...rest } = cleared; remember(rest); toast('The Audio tab target is back'); } catch (e) { toastError(e); } finally { clearing = null; }
  }
</script>

<section class="card space-y-4 p-4" aria-label="Audio Tuning">
  <h2 class="text-base font-semibold">Audio Tuning</h2>
  <p class="text-sm text-muted" data-testid="at-intro">Make sure you sound right on every network, and that the network sounds right on your radio. The guided test does it for you.</p>
  {#if link}
    <div class="flex flex-wrap items-center gap-2 rounded border border-warn p-2" data-testid="at-linked">
      <p class="min-w-0 flex-1 text-sm text-warn" role="status">{link}</p>
      {#if parrot}<button type="button" class="btn btn-sm btn-accent-outline" disabled={switching} onclick={toParrot} data-testid="at-parrot">{switching ? 'Switching…' : 'Switch to Parrot'}</button>{/if}
    </div>
  {/if}

  {#if present}<GuidedTune peakDb={inp?.peakDb ?? -90} {receiving} onchange={() => { load(); refreshNode(); }} />{/if}

  {#if !saved}
    <p class="text-sm text-muted">Loading…</p>
  {:else}
    {#if now}
      <div class="space-y-2 rounded border border-line p-3" data-testid="at-now">
        <h3 class="text-sm font-semibold">Your levels now</h3>
        <p class="text-xs text-muted" data-testid="at-tuned">{tunedAtText(saved.advanced.levelTunedAt)}</p>
        {#each [{ key: 'rx', title: 'Your radio on the network', rows: now.rx }, { key: 'tx', title: 'Network on your radio', rows: now.tx }] as g (g.key)}
          <div data-testid="at-now-{g.key}">
            <p class="text-xs font-medium">{g.title}</p>
            <table class="w-full text-xs tabular-nums">
              <caption class="sr-only">{g.title}, in dB</caption>
              <thead class="text-muted"><tr><th class="py-0.5 pr-1 text-left font-normal" scope="col">{g.key === 'rx' ? 'Mode' : ''}</th><th class="px-1 text-right font-normal" scope="col">Aim</th><th class="px-1 text-right font-normal" scope="col">Yours</th><th class="px-1 text-right font-normal" scope="col">Fix</th><th class="pl-1 text-right font-normal" scope="col">Total</th></tr></thead>
              <tbody>
                {#each g.rows as r (r.label)}
                  <tr class="border-t border-line" data-testid="at-now-row">
                    <th class="py-0.5 pr-1 text-left font-normal" scope="row">{r.label}</th>
                    {#if r.fixed}
                      <td class="px-1 text-right text-muted" colspan="3">fixed on the Audio tab</td>
                    {:else}
                      <td class="px-1 text-right text-muted">{r.target}</td><td class="px-1 text-right">{signedText(r.adjust)}</td><td class="px-1 text-right">{signedText(r.correction)}</td>
                    {/if}
                    <td class="pl-1 text-right font-semibold">{r.total}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/each}
        <p class="text-xs text-muted">Aim is what the node tries for. Yours is your own change. Fix is the small change the guided test adds for each kind of network. Total is the sum. All in dB.</p>
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn btn-sm btn-accent-outline" disabled={isDefault || resetting || busy} onclick={() => (askReset = true)} data-testid="at-reset">{resetting ? 'Working…' : 'Reset to defaults'}</button>
          {#if undoSnap}<button type="button" class="btn btn-sm btn-accent-outline" disabled={resetting} onclick={undoReset} data-testid="at-reset-undo">Undo</button>{/if}
        </div>
      </div>
      <Confirm bind:open={askReset} title="Reset to defaults?" message="This clears your own changes, the fixes from the guided test and the date of the test. Fixed levels set on the Audio tab are kept. You can undo it." confirmLabel="Reset" onconfirm={resetAll} />
    {/if}

    <details class="rounded border border-line p-3" data-testid="at-manual">
      <summary class="cursor-pointer text-sm font-semibold">Adjust by hand</summary>
      <p class="mt-2 text-xs text-muted">Each slider moves the level the node picks, quieter or louder. It applies from the next transmission.</p>
      <form class="mt-3 space-y-5" onsubmit={save}>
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
                <div class="min-w-0 flex-1 space-y-1">
                  <p class="text-sm text-warn" role="status">{notice}</p>
                  <p class="text-xs text-muted" data-testid="at-{d.dir}-replaced">{replacementText(saved.advanced, d.dir)}</p>
                </div>
                <button type="button" class="btn btn-sm btn-accent-outline" disabled={clearing !== null || busy} onclick={() => useAutomatic(d.dir)}>{clearing === d.dir ? 'Clearing…' : 'Use per-mode levels'}</button>
              </div>
            {:else}
              {#if cleared[d.dir] !== undefined}
                <div class="flex flex-wrap items-center gap-2 rounded border border-line p-2" data-testid="at-{d.dir}-cleared">
                  <p class="text-sm" role="status">{clearedText(cleared[d.dir] ?? 0)}</p>
                  <button type="button" class="btn btn-sm btn-accent-outline" disabled={clearing !== null || busy} onclick={() => undo(d.dir)} data-testid="at-{d.dir}-undo">{clearing === d.dir ? 'Restoring…' : 'Undo'}</button>
                </div>
              {/if}
              <p class="text-xs text-muted" data-testid="at-{d.dir}-hint">{hint[0]}<a class="text-accent underline" href="#/settings/station/audio">the Audio tab</a>{hint[1]}</p>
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
      </form>
    </details>

    {#if present}
      <div class="rounded border border-line p-3" data-testid="at-last">
        <p class="text-xs text-muted">{lastRx ? `Last transmission (${(lastRx.durationMs / 1000).toFixed(1)} s)` : 'Last transmission'}</p>
        {#if receiving}
          <div class="mt-1 space-y-1" data-testid="at-meter">
            <p class="text-sm font-semibold text-ok" role="status">Receiving now</p>
            <div class="relative h-4 overflow-hidden rounded bg-black/10 dark:bg-white/10" role="meter" aria-label="Radio receive level" aria-valuemin={-60} aria-valuemax={0} aria-valuenow={Math.round(inp?.peakDb ?? -60)}>
              <div class="absolute inset-y-0 left-0 {isHot(inp?.peakDb ?? -90) ? 'bg-red-500' : 'bg-accent'}" style="width: {barPercent(inp?.peakDb ?? -90)}%"></div>
            </div>
          </div>
        {/if}
        <p class="mt-1 text-sm tabular-nums" data-testid="at-speech">{speech || (lastRx ? 'No level was measured.' : 'Key up and talk to see your level.')}</p>
        {#if speechTech}
          <details data-testid="at-last-details">
            <summary class="cursor-pointer text-xs text-muted">Details</summary>
            <p class="mt-1 text-xs text-muted tabular-nums">{speechTech}</p>
          </details>
        {/if}
      </div>
    {/if}
  {/if}
</section>
