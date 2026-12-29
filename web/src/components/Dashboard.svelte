<script lang="ts">
  // The Dashboard, the radio's front panel on a phone: the status bar (callsign and glyphs; it opens the Station sheet with the levels, schedules
  // and system), one-line notices (audio tuning, radio level, alerts, the vocoder install), the radio tiles (SlotCards: one per timeslot on a
  // Split or Duplex hat, else one; each with its channel strip and the tuner) and the activity timeline (Last heard across all modes).
  import { api } from '../lib/api';
  import { app, readNode, refreshNode } from '../lib/store.svelte';
  import { TUNE_HREF, showTuneBanner, showTuneRunning, tuneRunningText } from '../lib/tuning';
  import { toastError } from '../lib/toast.svelte';
  import { isDismissed, loadDismissed, saveDismissed, withDismissed } from '../lib/dismissed';
  import { hasSlots, modeTitle } from '../lib/modes';
  import { regAlertText, refusedAlertText } from '../lib/dashboard';
  import { mergeHeard, searchHeard } from '../lib/lastheard';
  import { isSplit, modeOnSlot } from '../lib/hatsplit';
  import { slotUi } from '../lib/slotactions.svelte';
  import { trackVocoder } from '../lib/vocoder.svelte';
  import ModeChips from './ModeChips.svelte';
  import SlotCards from './SlotCards.svelte';
  import StatusBar from './StatusBar.svelte';
  import AudioMeter from './AudioMeter.svelte';
  import AudioPanel from './AudioPanel.svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import { silent } from '../lib/audioprefs';
  import { audio } from '../lib/audioprefs.svelte';
  import AudioLines from '@lucide/svelte/icons/audio-lines';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import Notice from './Notice.svelte';
  import Pin from '@lucide/svelte/icons/pin';
  import VocoderBanner from './VocoderBanner.svelte';
  import HeardList from './HeardList.svelte';
  import HatHint from './HatHint.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const node = $derived(app.node);
  const hatSplit = $derived(isSplit(node));
  // Last heard: the active mode's calls (in Split, the modes on both slots) or every mode's, background ones included; remembered in this browser.
  const HEARD_KEY = 'lastHeardAll';
  const loadHeardAll = (): boolean => { try { return localStorage.getItem(HEARD_KEY) === '1'; } catch { return false; } };
  const saveHeardAll = (v: boolean): void => { try { localStorage.setItem(HEARD_KEY, v ? '1' : '0'); } catch { /* storage may be blocked */ } };
  let heardAll = $state(loadHeardAll());
  const activeModes = $derived(hatSplit ? [modeOnSlot(node, 1), modeOnSlot(node, 2)].filter(Boolean) : [node?.active ?? ''].filter(Boolean));
  // The list shows HEARD_PAGE calls; Show more adds another page each press (the node keeps 200), back to one page when the mode filter changes.
  const HEARD_PAGE = 25;
  let heardShown = $state(HEARD_PAGE);
  const heardRows = $derived(mergeHeard(app.nowcalling?.recent, app.heard, Infinity, (k) => hasSlots(app.modes.find((m) => m.name === k)), heardAll ? undefined : activeModes));
  // The search box: not remembered. It looks through every row the list could show, not only the pages already opened.
  let heardQuery = $state('');
  const heardFound = $derived(searchHeard(heardRows, heardQuery));
  const feed = $derived(heardFound.slice(0, heardShown));
  const heardMore = $derived(heardFound.length > heardShown);
  const heardSearching = $derived(!!heardQuery.trim());
  // Shown once any mode has a heard call, and kept while it holds text so it never goes away under the typing.
  const heardSearch = $derived(!!app.heard?.length || !!app.nowcalling?.recent?.length || heardQuery !== '');
  const heardChoice = (v: boolean) => { heardAll = v; saveHeardAll(v); heardShown = HEARD_PAGE; };
  $effect(() => trackVocoder());

  // Alerts: one line each with where to fix it; × hides that alert, remembered in this browser until its text changes.
  let nowMs = $state(Date.now());
  $effect(() => { const t = setInterval(() => { nowMs = Date.now(); }, 30000); return () => clearInterval(t); });
  const alerts = $derived.by(() => {
    const a: { key: string; text: string; href: string; act: string }[] = [];
    if (node && !node.running) a.push({ key: 'node', text: `The node is not running${node.error ? `: ${node.error}` : ''}`, href: '/settings/system/services', act: 'Open' });
    if (hatSplit) { const c = node?.slots?.find((x) => x.slot === 1); if (c?.active && c.mode?.state === 'error') a.push({ key: 'mode1', text: `TS1 ${modeTitle(c.active, app.modes)}: ${c.mode.error || c.mode.detail || 'error'}`, href: `/?mode=${encodeURIComponent(c.active)}`, act: 'Fix' }); }
    if (node?.mode?.state === 'error') a.push({ key: 'mode', text: `${hatSplit ? 'TS2 ' : ''}${modeTitle(node.active ?? '', app.modes)}: ${node.mode.error || node.mode.detail || 'error'}`, href: `/?mode=${encodeURIComponent(node.active ?? '')}`, act: 'Fix' });
    const reg = regAlertText(node);
    if (reg) a.push({ key: 'reg', text: reg, href: '/?mode=allstar', act: 'Fix' });
    const refused = refusedAlertText(node, nowMs);
    if (refused) a.push({ key: 'refused', text: refused, href: '/?mode=allstar', act: 'Open' });
    return a;
  });
  let hidden = $state(loadDismissed());
  const shownAlerts = $derived(alerts.filter((a) => !isDismissed(hidden, a.key, a.text)));
  function hideAlert(a: { key: string; text: string }) { hidden = withDismissed(hidden, a.key, a.text); saveDismissed(hidden); }

  const tuneBanner = $derived(showTuneBanner(node));
  async function dismissTune() {
    if (slotUi.busy) return;
    slotUi.busy = 'tune';
    try { await api.dismissTuning(); await refreshNode(); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
  }

  const tuneRunning = $derived(showTuneRunning(node));
  async function cancelTune() {
    if (slotUi.busy) return;
    slotUi.busy = 'tunecancel';
    try { await api.tuneCancel(); await refreshNode(); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
  }
  // The AMBE chip has one channel: in Split or on a duplex hat it is pinned to the timeslot of the conversation until released.
  const pinned = $derived(node?.vocoder?.pinnedSlot === 1 || node?.vocoder?.pinnedSlot === 2 ? node.vocoder.pinnedSlot : 0);
  async function releaseVoc() {
    if (slotUi.busy) return;
    slotUi.busy = 'vocrelease';
    try { await readNode(api.releaseVocoder); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
  }
  // The Audio pane: open or closed is remembered in this browser; its controls (and the mic) are there only while it is open.
  // A <details>, not a button with aria-expanded: that would stop Esc from ending Listen (ListenKeeper).
  const AUDIO_PANE_KEY = 'nodespot-audio-pane';
  const loadAudioOpen = (): boolean => { try { return localStorage.getItem(AUDIO_PANE_KEY) === '1'; } catch { return false; } };
  let audioOpen = $state(loadAudioOpen());
  function paneToggled(open: boolean) { audioOpen = open; try { localStorage.setItem(AUDIO_PANE_KEY, open ? '1' : '0'); } catch { /* storage may be blocked */ } }
  const audioState = $derived(silent(audio) ? 'Muted' : `Volume ${audio.volume}%`);
  const ACT = 'inline-flex min-h-11 items-center px-2 font-semibold underline-offset-2 hover:underline';
</script>

<div class="space-y-3">
  {#if !node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading node status…</p>
  {:else}
    <StatusBar />
    <details class="group card" data-testid="audio-pane" open={audioOpen} ontoggle={(e) => paneToggled(e.currentTarget.open)}>
      <summary class="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-md px-3 text-sm [&::-webkit-details-marker]:hidden" data-testid="audio-summary" onclick={releaseAfterPointer}>
        <AudioLines size={16} class="shrink-0 text-muted" aria-hidden="true" />
        <span class="font-semibold">Audio</span>
        <AudioMeter />
        <span class="shrink-0 text-xs tabular-nums {silent(audio) ? 'text-warn' : 'text-muted'}" data-testid="audio-state"><span class="max-sm:hidden">{audio.manual ? 'Manual level' : 'Auto level'} ·{' '}</span>{audioState}</span>
        <ChevronDown size={16} class="shrink-0 text-muted transition-transform group-open:rotate-180" aria-hidden="true" />
      </summary>
      {#if audioOpen}<div class="border-t border-line p-3"><AudioPanel idp="dash" /></div>{/if}
    </details>
    {#if tuneRunning || tuneBanner || shownAlerts.length || pinned}
      <div class="space-y-1.5" data-testid="alerts">
        {#each shownAlerts as a (a.key)}
          <Notice tone="danger" role="alert" testid="alert" clamp={a.text} ondismiss={() => hideAlert(a)} dismissLabel="Hide this alert">
            {#snippet icon()}<TriangleAlert size={16} />{/snippet}
            {a.text}
            {#snippet action()}<a class="{ACT} text-danger" href={'#' + a.href}>{a.act}</a>{/snippet}
          </Notice>
        {/each}
        {#if pinned}
          <Notice label="Vocoder pinned" testid="vocoder-pinned">
            {#snippet icon()}<Pin size={16} />{/snippet}
            Vocoder is pinned to TS{pinned}
            {#snippet action()}<button type="button" class="{ACT} text-warn" disabled={!!slotUi.busy} data-testid="vocoder-release" onclick={releaseVoc}>{slotUi.busy === 'vocrelease' ? 'Releasing…' : 'Release'}</button>{/snippet}
          </Notice>
        {/if}
        {#if tuneRunning}
          <Notice label="Guided audio test" testid="tune-running">
            {#snippet icon()}<SlidersHorizontal size={16} />{/snippet}
            {tuneRunningText(node.radio)}
            {#snippet action()}<a class="{ACT} text-warn" href={TUNE_HREF} data-testid="tune-running-open">Open</a><button type="button" class="{ACT} text-warn" disabled={!!slotUi.busy} data-testid="tune-running-cancel" onclick={cancelTune}>{slotUi.busy === 'tunecancel' ? 'Cancelling…' : 'Cancel'}</button>{/snippet}
          </Notice>
        {/if}
        {#if tuneBanner}
          <Notice label="Tune your audio" testid="tune-banner" ondismiss={dismissTune}>
            {#snippet icon()}<SlidersHorizontal size={16} />{/snippet}
            Your radio audio isn't tuned yet.
            {#snippet action()}<a class="{ACT} text-warn" href={TUNE_HREF} data-testid="tune-now">Tune now</a>{/snippet}
          </Notice>
        {/if}
      </div>
    {/if}
    <HatHint />
    <VocoderBanner />

    <ModeChips />

    <section aria-label="Radio">
      <SlotCards />
    </section>

    <section aria-label="Last heard" class="pt-1">
      <div class="mb-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 sm:flex-nowrap">
        <h2 class="mr-auto text-[11px] font-semibold uppercase tracking-[0.14em] text-muted">Last heard</h2>
        {#if heardSearch}
          <!-- Its own line on a phone, at 16px so that iOS does not zoom in on it. -->
          <input type="search" class="input order-last min-h-11 text-base sm:order-none sm:min-h-7 sm:w-48 sm:py-0.5 sm:text-sm" aria-label="Search last heard" placeholder="Search" data-testid="heard-search" autocomplete="off" autocapitalize="off" spellcheck="false" maxlength="60" bind:value={heardQuery} oninput={() => { heardShown = HEARD_PAGE; }} />
        {/if}
        {#if app.modes.length > 1}
          <div class="flex gap-2 text-[11px] text-muted" role="group" aria-label="Last heard modes">
            <button type="button" class="px-1 {heardAll ? 'hover:text-fg' : 'font-semibold text-fg underline underline-offset-2'}" aria-pressed={!heardAll} data-testid="heard-filter-active" onclick={() => heardChoice(false)}>Active mode</button>
            <button type="button" class="px-1 {heardAll ? 'font-semibold text-fg underline underline-offset-2' : 'hover:text-fg'}" aria-pressed={heardAll} data-testid="heard-filter-all" onclick={() => heardChoice(true)}>All modes</button>
          </div>
        {/if}
      </div>
      {#if feed.length === 0 && heardSearching}
        <p class="py-4 text-sm text-muted" data-testid="activity-empty">
          {#if !heardAll && activeModes.length > 0 && app.modes.length > 1}
            No match on the active {activeModes.length > 1 ? 'modes' : 'mode'}.
            <button type="button" class="px-1 py-1 font-semibold text-fg underline underline-offset-2" data-testid="heard-search-all" onclick={() => heardChoice(true)}>Search all modes</button>
          {:else}
            No match.
          {/if}
        </p>
      {:else if feed.length === 0}
        <p class="py-4 text-sm text-muted" data-testid="activity-empty">{heardAll || activeModes.length === 0 ? 'Nothing heard yet.' : 'Nothing heard on the active mode yet.'}</p>
      {:else}
        <HeardList rows={feed} testid="activity" tag={hatSplit} />
        {#if heardMore}
          <div class="flex justify-center pt-1">
            <button type="button" class="px-1 py-1 text-[11px] text-muted hover:text-fg" data-testid="heard-more" onclick={() => { heardShown += HEARD_PAGE; }}>Show more</button>
          </div>
        {/if}
      {/if}
    </section>
  {/if}
</div>
