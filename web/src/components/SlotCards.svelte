<script lang="ts">
  // The Dashboard's radio tiles, the front panel of the radio. A Split or Duplex hat has one tile per timeslot; every other radio one tile for the
  // active mode. A tile: the status ("● BrandMeister Linked", with "TS2 ·" in front on a hat; plain text), the call timer in small type after it, and at the right the mode's settings gear and the power button, the target (TG number and
  // name) in a medium size with a quiet × to disconnect or Reconnect, the live talker as the largest line with activity bars and TX/RX (or "Last heard …" when idle), and the
  // channel strip: on a computer the mode's favorites as wrapping pills (hidden on a phone), one tap connects, then "Connect" (the tuner; full width on a phone). Every pinned favorite, the
  // running mode's too, sits in one PINNED row under the tiles; a tap connects it (or switches the mode first; Split asks which timeslot unless the mode runs on one).
  // Split: each slot runs its own mode and its tuner changes that slot. Duplex: one mode on both slots, each tile its own talkgroup. Actions live in lib/slotactions.svelte.ts.
  import { app, clock, refreshFavorites } from '../lib/store.svelte';
  import { api } from '../lib/api';
  import { pastCount } from '../lib/pastqsos.svelte';
  import { pastAria } from '../lib/pastqsos';
  import { toastError } from '../lib/toast.svelte';
  import { sameOrder } from '../lib/reorder';
  import Reorder from './Reorder.svelte';
  import { hasModule, pinnedFavorites, rowModes, modeTitle, stateText } from '../lib/modes';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import { tgName } from '../lib/hostlists';
    import { hangText, rowIsTarget, staticsHead, tileState } from '../lib/tglist';
  import { hostSlot, isSplit, modeOnSlot, tsName } from '../lib/hatsplit';
  import { router, navigate } from '../lib/router.svelte';
  import { favStatusDot, backgroundPinTiles, cardTimer, pinLinked, pinTx, pinDotLinked, pinDotTx, favDot, shownPins, mergePinOrder, tileTitle, tileTone, toneText } from '../lib/dashboard';
  import { utcClock } from '../lib/qso';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { followNow } from '../lib/callsheet.svelte';
  import { startQso } from '../lib/qso.svelte';
  import NotebookPen from '@lucide/svelte/icons/notebook-pen';
  import History from '@lucide/svelte/icons/history';
  import PastQsos from './PastQsos.svelte';
  import type { Caller } from '../lib/nowcalling';
  import { agoShort, callerFromNow, hasCaller, who, noModeNote, placeFull, sinceSec, slotHalves, stripState } from '../lib/nowcalling';
  import { chipOnSlot, slotUi, switchMode, tap, doTap } from '../lib/slotactions.svelte';
  import { hideHeard, noteTarget, tileKey, tileLast, type TileMemory } from '../lib/tilelast';
  import Flag from './Flag.svelte';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import Tuner from './Tuner.svelte';
  import Plug from '@lucide/svelte/icons/plug';
  import { onDestroy, untrack } from 'svelte';
  import StaticsTitle from './StaticsTitle.svelte';
  import { listen, pttArmed, toggleListen } from '../lib/listen.svelte';
  import { hearText, novocPopover } from '../lib/listen';
  import { installVocoder, vocoder } from '../lib/vocoder.svelte';
  import { loadHttps, mic, ptt, pttDown, pttToggle, pttUp, secureNow, stateFor } from '../lib/ptt.svelte';
  import { MIC_HREF } from '../lib/tuning';
  import { rfPct } from '../lib/mmdvm';
  import { tiles } from '../lib/tiles.svelte';
  import { dropsText, localTxText, type Model } from '../lib/tiles';
  import { countdown, keyIgnored, listenKeyTarget, spaceTarget } from '../lib/ptt';
  import { releaseAfterPointer } from '../lib/focusmode';
  import EchoCodec from './EchoCodec.svelte';
  import DStarRecord from './DStarRecord.svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import X from '@lucide/svelte/icons/x';
  import Power from '@lucide/svelte/icons/power';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import { added } from '../lib/modeset.svelte';
  import type { Favorite, ModeInfo, ModeState, NowCall, RFQuality, Talker, Target } from '../lib/types';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const FAV_CAP = 8;
  // Hear in browser: the control in the talker row. One tile at a time.
  // On a DMR, YSF or NXDN hat without the software vocoder digital voice cannot be played; the control stays and explains it (same install action as the vocoder banner).
  const noVoc = $derived(!!node?.radio.vocoderMissing);
  const pop = $derived(novocPopover(node?.vocoder, vocoder.status?.supported !== false));
  let warnOpen = $state(false);
  let pastCall = $state(''), pastOpen = $state(false); // the call whose past QSOs the dialog lists
  async function installVoc() { try { await installVocoder(); } catch (e) { toastError(e); } }
  onDestroy(() => pttUp()); // a transmission stops when you leave; Listen keeps playing (ListenKeeper owns its end)
  // Push-to-talk (docs/MANUAL.md): hold the button or Space; on a touch screen tap to start and tap to stop. The node decides; this only keeps the page honest.
  const secure = secureNow();
  if (!secure) void loadHttps();
  const httpsHref = $derived(ptt.https?.enabled && ptt.https.running && ptt.https.url ? ptt.https.url : '#/settings/system/https');
  let pttNote = $state(-1); // the tile whose "why not" popover is open
  /** Who talks on the tile now, as PTT sees it: null when nobody (the key is free). */
  function busyOf(c: Model): string | null {
    if (c.localTx) return app.node?.callsign || 'You';
    const t = c.talker;
    if (t) return t.callsign || (t.id ? `ID ${t.id}` : t.via === 'web' ? 'Web' : '');
    if (c.now) return who(c.now);
    return null;
  }
  const slotsOf = (): number[] => models.filter((m) => m.mode && !m.idle && !m.uses).map((m) => m.slot);
  const pttSlots = $derived.by(() => (app.pttOn ? slotsOf() : [])); // Space does nothing while the setting is off
  const pttOf = (c: Model) => stateFor(c.slot, busyOf(c), app.pttOn);
  let spaceDown = false;
  /** 1 / 2 toggle Listen on the TS1 / TS2 tile (either key on a single tile), the same as the speaker button. */
  function onListenKey(e: KeyboardEvent) {
    if (e.type !== 'keydown' || e.repeat || keyIgnored(e.target as HTMLElement | null, !!document.querySelector('dialog[open]'), e)) return;
    const slot = listenKeyTarget(e, models.map((m) => m.slot));
    const m = models.find((x) => x.slot === slot);
    if (!m || m.idle || noVoc) return;
    e.preventDefault();
    toggleListen(slot);
  }
  function onKey(e: KeyboardEvent) {
    if (e.key !== ' ' && e.code !== 'Space') { onListenKey(e); return; }
    const up = e.type === 'keyup';
    if (up && spaceDown) { e.preventDefault(); spaceDown = false; pttUp(); return; } // always unkey, whatever has focus now
    if (keyIgnored(e.target as HTMLElement | null, !!document.querySelector('dialog[open]'), e)) return;
    const slot = spaceTarget(pttSlots, pttArmed(listen.slot) ? listen.slot : -1);
    if (slot < 0) return;
    e.preventDefault(); // no page scroll, no click on a focused button
    if (up || e.repeat || spaceDown) return;
    const m = models.find((x) => x.slot === slot);
    if (!m || pttOf(m).state !== 'idle') return;
    spaceDown = true;
    pttDown(slot);
  }
  $effect(() => { if (!ptt.keyed && ptt.slot < 0) spaceDown = false; });
  $effect(() => { if (ptt.slot >= 0 && (!app.pttOn || !pttSlots.includes(ptt.slot) || !pttArmed(ptt.slot))) pttUp(); }); // the tile is gone, Listen left it, or PTT got unarmed (Arm PTT off)
  const coarse = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;
  // Touch is tap-to-start/tap-to-stop unless "Hold to talk on touch screens" is on (a per-browser pref); then it behaves like the mouse.
  const toggleTouch = $derived(coarse && !mic.touchHold);
  const isToggle = (e: PointerEvent): boolean => toggleTouch || (e.pointerType === 'touch' && !mic.touchHold);
  function pttPointerDown(e: PointerEvent, c: Model) {
    if (e.button !== 0 || pttOf(c).state === 'unavailable' && ptt.slot !== c.slot) return;
    e.preventDefault();
    if (isToggle(e)) { pttToggle(c.slot); return; } // tap to start, tap to stop
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    if (pttOf(c).state === 'idle') pttDown(c.slot);
  }
  function pttPointerUp(e: PointerEvent) { if (!isToggle(e)) pttUp(); }
  // The small mic and the phone's big bar share these: a click on a button that cannot talk toggles its note (Listen off needs no note), Enter talks like a tap.
  type PttAvail = ReturnType<typeof pttOf>;
  const toggleNote = (c: Model, pa: PttAvail) => { if (pa.state === 'unavailable' && pa.why !== 'listen' && pa.why !== 'arm') pttNote = pttNote === c.slot ? -1 : c.slot; };
  function pttEnter(e: KeyboardEvent, c: Model, pa: PttAvail) {
    if (e.key !== 'Enter' || e.repeat) return;
    e.preventDefault();
    if (pa.state !== 'busy' && pa.state !== 'unavailable') pttToggle(c.slot); else toggleNote(c, pa);
  }
  /** On a phone a call of more than 10 characters is set one size smaller so it is not cut off. */
  const longCall = (s: string | undefined | null): string => ((s ?? '').length > 10 ? 'max-sm:text-2xl' : '');
  $effect(() => { if (!noVoc) warnOpen = false; });

  const active = $derived(node?.active ?? '');
  const halves = $derived(slotHalves(app.nowcalling));
  const models = $derived(tiles.list);
  let nowMs = $state(Date.now()); // ticks each second while a tile shows a call hang or an IPSC3 link counting down to its drop: the status is pushed on changes only
  const hanging = $derived(models.some((m) => !!m.hang || m.drops?.until !== undefined)); // an IPSC3 link's "drops in 1:12" counts down too
  $effect(() => {
    if (!hanging) return;
    nowMs = Date.now();
    const t = setInterval(() => { nowMs = Date.now(); }, 1000);
    return () => clearInterval(t);
  });
  // The name of the talkgroup a call or call hang is on when the tile shows it instead of its statics ("91 / World-wide · receiving"):
  // the label of a favorite, else the mode's talkgroup list (BrandMeister, TGIF), loaded once per page.
  $effect(() => { for (const m of models) if (m.mode) loadTGList(m.mode); });
  const tgLabelOf = (c: (typeof models)[number], tg: number): string => {
    const f = c.favs.find((x) => x.target.trim() === String(tg) && x.label && x.label !== x.target);
    return f?.label || tgName(tgItems(c.mode), tg);
  };
  // What the pinned favorites are matched against: the tiles (red while they transmit a network call) and the modes running in the background.
  // BrandMeister in the background: its statics (GET /api/bm) make its pins' dots green, and red while a call comes in on one.
  const bmBehind = $derived(!!app.node?.background?.some((b) => b.mode === 'bm' && app.modes.find((m) => m.name === 'bm')?.connection === 'homebrew'));
  $effect(() => { if (bmBehind) return trackBM(); });
  const pinSources = $derived([...models.map((c) => ({ ...c, tx: c.live === 'remote', statics: c.statics, liveTg: c.liveTg })), ...backgroundPinTiles(app.node, app.modes, bmBehind ? bmShared.st : null)]);

  // The call on a tile (its timer) and the last one when idle: per slot from the Now Calling halves, the one tile from the strip state.
  const strip = $derived(stripState(app.nowcalling));
  const callOf = (c: Model): NowCall | null => (c.slot ? (halves[c.slot - 1]?.call ?? null) : strip.mode === 'talking' ? strip.call : null);
  // The last caller heard on a tile, of its mode (and in Split its timeslot): calls heard before its target changed are hidden (lib/tilelast.ts).
  let mems = $state<Record<number, TileMemory>>({});
  $effect(() => {
    for (const c of models) {
      const prev = untrack(() => mems[c.slot]), next = noteTarget(prev, tileKey(c.mode, c.cur), untrack(() => app.nowcalling));
      if (next && next !== prev) mems[c.slot] = next;
    }
  });
  const lastOf = (c: Model): NowCall | null => {
    const n = hideHeard(app.nowcalling, mems[c.slot]);
    return tileLast(n, c.mode, c.slot);
  };
  const allPins = $derived(pinnedFavorites(app.favorites));
  // The PINNED row under the tiles: the pinned favorites of the modes in the mode row (added, or running), including those of the mode(s) a tile runs
  // (doTap connects those, or picks the slot). The pins of other modes are only hidden: they stay stored in place and return when the mode is added.
  const rowPins = $derived(shownPins(allPins, rowModes(app.modes, added.names, split ? [modeOnSlot(node, 1), modeOnSlot(node, 2)].filter(Boolean) : [node?.active ?? ''].filter(Boolean)).map((m) => m.name)));
  // Re-order: the pins in a draft list the Reorder component changes; Done saves the order of the whole row with one request, Cancel drops it.
  let reordering = $state(false);
  let draft = $state<Favorite[]>([]);
  let saving = $state(false);
  function startReorder() { draft = [...rowPins]; reordering = true; }
  async function doneReorder() {
    const shown = draft.map((f) => f.id);
    if (sameOrder(shown, rowPins.map((f) => f.id))) { reordering = false; return; }
    const ids = mergePinOrder(allPins.map((f) => f.id), shown); // the server wants every pinned favorite; the hidden ones keep their places
    saving = true;
    try { await api.reorderPinned(ids); await refreshFavorites(); reordering = false; } catch (e) { toastError(e); } finally { saving = false; }
  }
  $effect(() => { if (rowPins.length < 2 && !saving) reordering = false; }); // nothing left to order
  /** Split: the tile's slot only; a duplex hat's tiles share one mode, so Stop ends it on both timeslots. */
  const stopText = (c: Model, title: string, where: string): string => (c.slot && !split ? `Stop ${title} (both timeslots)` : `Stop ${title}${where}`);
  const runs = (mode: string): boolean => (split ? [modeOnSlot(node, 1), modeOnSlot(node, 2)].includes(mode) : mode === active);

  // ---- The tuner: the tile label and "Connect" open it on the tile's mode and slot.
  let tunerOpen = $state(false), tunerMode = $state(''), tunerSlot = $state<0 | 1 | 2>(0);
  function openTuner(mode: string, slot: 0 | 1 | 2) { tunerMode = mode; tunerSlot = slot; tunerOpen = true; }
  // #/?panel=<mode>&slot=<n> (the Now Calling strip's links) opens the tuner on that mode; closing it drops the query again.
  $effect(() => {
    if (router.path !== '/') return;
    const q = new URLSearchParams(router.query), m = q.get('panel');
    if (!m) return;
    const n = Number(q.get('slot'));
    const sl = (n === 1 || n === 2 ? n : 0) as 0 | 1 | 2;
    untrack(() => openTuner(m, split ? (hostSlot(node, m) || sl) : sl));
  });
  $effect(() => { if (!tunerOpen && untrack(() => new URLSearchParams(router.query).has('panel'))) navigate('/'); });
  const CHIP = { off: 'text-muted', idle: 'text-muted', linked: 'text-ok', busy: 'text-warn', tx: 'text-danger', rx: 'text-accent', nolink: 'text-warn', error: 'text-danger' } as const;
  const DOT = { off: 'bg-muted/50', idle: 'bg-muted/60', linked: 'bg-ok', busy: 'bg-warn animate-pulse', tx: 'bg-danger', rx: 'bg-accent', nolink: 'bg-warn', error: 'bg-danger' } as const;
  // Room in the caller's row (truncate clips) for the caller button's hover highlight, which reaches past the text (CallerButton, PAD).
  const HOVER_ROOM = 'padding: 0.2em 0.25em; margin: -0.2em -0.25em';
  // The past-QSO badge is 0.7 of the callsign's size. Both offsets are in cap heights of its own (mono) font, so the digit
  // and the icon centre on the callsign's capitals in any font: the badge's baseline rises by half the cap difference,
  // and the icon's middle sits half a cap above that baseline.
  const PAST_ALIGN = 'vertical-align: calc(0.5cap * (1 / 0.7 - 1))';
  const PAST_ICON_ALIGN = 'vertical-align: calc(0.5cap - 0.4em)';
  // The " · 7s ago" after the last caller: a box one em high in the callsign's (mono) font whose middle is at half its cap
  // height (overflow-hidden puts the box's baseline at its bottom edge); the dot and the time centre in it.
  const AGO_ALIGN = 'vertical-align: calc(0.5cap - 0.5em)';
</script>

<svelte:window onkeydown={onKey} onkeyup={onKey} />

{#snippet pastBadge(call: string | undefined)}
  {#if app.user && call?.trim() && (pastCount(call) ?? 0) > 0}{@const n = pastCount(call)!}<button type="button" class="relative ml-1.5 inline-block rounded px-1 font-mono text-[0.7em] font-semibold leading-none text-muted after:absolute after:inset-x-0 after:-inset-y-3.5 after:content-[''] hover:bg-surface-2 hover:text-fg" style={PAST_ALIGN} aria-label={pastAria(n, call)} data-testid="slot-past-badge" onclick={() => { pastCall = call.trim(); pastOpen = true; }}><History size="0.8em" class="mr-0.5 inline-block" style={PAST_ICON_ALIGN} aria-hidden="true" />{n}</button>{/if}
{/snippet}
{#snippet rfQuality(q: RFQuality)}
  <p class="shrink-0 text-right text-sm leading-tight text-muted tabular-nums" data-testid="rf-quality" title="Received quality of the call on the radio">BER {rfPct(q.ber)}<br />loss {rfPct(q.loss)}</p>
{/snippet}
{#snippet logQso(caller: Caller)}
  {#if app.user && hasCaller(caller)}<button type="button" class="btn btn-sm min-h-9 shrink-0 gap-1 px-2.5" aria-label="Log QSO with {caller.call || caller.node || caller.dmrId}" data-testid="slot-log-qso" onclick={() => startQso(caller)}><NotebookPen size={14} aria-hidden="true" />Log<span class="max-sm:hidden"> QSO</span></button>{/if}
{/snippet}
{#snippet pttNoteBox(c: Model, pa: PttAvail, pos: string)}
  {#if pttNote === c.slot && pa.state === 'unavailable'}
    <div class="{pos} rounded-md border border-line bg-surface p-3 text-sm shadow-lg" role="group" aria-label="Push to talk is not available" data-testid="slot-ptt-note">
      <p>{pa.reason}</p>
      {#if pa.why === 'https'}<p class="mt-1 text-xs text-muted">The microphone works only on the secure page.</p><a class="btn btn-primary mt-2 min-h-11" href={httpsHref} data-testid="slot-ptt-https">{ptt.https?.enabled && ptt.https.running && ptt.https.url ? 'Open the secure page' : 'Set up the secure page'}</a>{/if}
      {#if pa.why === 'mic' || pa.why === 'timeout' || pa.why === 'other'}<a class="mt-2 inline-block text-xs text-accent underline" href={MIC_HREF} data-testid="slot-ptt-tune">Tune your mic</a>{/if}
    </div>
  {/if}
{/snippet}
{#snippet pill(label: string, sub: string, on: boolean, title: string, onclick: () => void, testid: string, disabled = false, tx = false, dotOn: boolean | undefined = undefined, dotTx: boolean | undefined = undefined, hangLabel = '')}
  {@const lk = dotOn ?? on}
  {@const dtx = dotTx ?? tx}
  {@const sd = favStatusDot(lk, lk && dtx)}
  {@const ttl = hangLabel ? `${title} · ${hangLabel}` : title}
  <button type="button" class="flex min-h-12 max-w-[12rem] shrink-0 flex-col justify-center rounded border bg-surface-2 px-4 text-left leading-tight transition-colors disabled:opacity-45 {on || hangLabel ? 'border-accent' : 'border-transparent hover:bg-line/60'}" disabled={disabled || !!slotUi.busy} title={ttl} aria-label={ttl} aria-pressed={on} aria-current={on ? 'true' : undefined} data-testid={testid} {onclick}>
    {#if sub}
      <span class="truncate text-[15px] font-semibold">{label}</span><span class="flex min-w-0 items-center gap-1 text-[11px] text-muted">{@render dot(hangLabel ? { cls: 'bg-accent animate-pulse', label: hangLabel } : sd)}<span class="truncate">{sub}</span></span>
    {:else}
      <span class="flex min-w-0 items-center gap-1">{@render dot(hangLabel ? { cls: 'bg-accent animate-pulse', label: hangLabel } : sd)}<span class="truncate text-[15px] font-semibold">{label}</span></span>
    {/if}
  </button>
{/snippet}
{#snippet dot(sd: { cls: string; label: string })}
  <span class="size-1.5 shrink-0 rounded-full {sd.cls}" title={sd.label} role="img" aria-label={sd.label} data-testid="fav-dot"></span>
{/snippet}

{#if models.length}
<div class="grid grid-cols-1 gap-2 {models.length > 1 ? 'md:grid-cols-2' : ''}" data-testid="slot-cards">
  {#each models as c (c.slot)}
  {@const title = c.mode ? tileTitle(c.mode, app.modes) : ''}
  {@const call = callOf(c)}
  {@const timer = cardTimer(call, clock.now)}
  {@const webTx = ptt.keyed && ptt.slot === c.slot}
  {@const tone = webTx ? 'rx' : tileTone({ mode: c.mode, state: c.state, live: c.live, linked: (!!c.cur && !c.linkDown) || c.listening || (c.mode === 'echotest' && c.state === 'connected'), notLinked: c.notLinked })}
  {@const hidden = c.idle && !c.localTx /* the row says where a transmission goes, or that it goes nowhere */}
  {@const pa = pttOf(c)}
  {@const where = c.slot ? ` on ${tsName(c.slot)}` : ''}
  {@const last = lastOf(c)}
  {@const hear = listen.slot === c.slot}
  {@const hearLabel = hearText({ noVoc, hear })}
  {@const own = c.favs.slice(0, FAV_CAP)}
  <article class="tile tile-{tone} rounded-md px-3 pb-3 pt-1.5" aria-label="{c.slot ? `${tsName(c.slot)}: ` : ''}{title || 'No mode'}" data-testid="slot-card" data-slot={c.slot || undefined} data-mode={c.mode || undefined} data-live={c.live} data-tone={tone}>
    <div class="flex min-h-11 items-center gap-2">
      <span class="inline-flex min-w-0 items-center gap-1.5 text-xs font-semibold uppercase tracking-[0.14em] text-muted" data-testid="slot-state" data-state={c.mode ? c.state : undefined}>
        {#if c.slot}<span class="text-fg/80">{tsName(c.slot)}</span><span aria-hidden="true">·</span>{/if}
        {#if c.mode && !c.uses}<span class="size-2 shrink-0 rounded-full {DOT[tone]}" aria-hidden="true"></span>{/if}
        <span class="truncate {c.mode && !c.uses ? CHIP[tone] : ''}" data-testid="slot-mode">{c.mode ? title : split ? 'Nothing on' : 'No mode'}</span>
        {#if c.mode && !c.uses}<span class="shrink-0 {CHIP[tone]}">{toneText(tone, c.mode)}</span>{/if}
        {#if timer}<span class="shrink-0 tabular-nums {CHIP[tone]}" data-testid="slot-timer" aria-label="Call time {timer}">{timer}</span>{/if}
        {#if timer}<span class="shrink-0 tabular-nums" data-testid="slot-utc" aria-label="UTC time {utcClock(clock.now)}"><span aria-hidden="true">·</span> <span class="max-sm:hidden">UTC&nbsp;</span><span class="font-mono text-fg/80">{utcClock(clock.now).slice(0, 5)}<span class="max-sm:hidden">{utcClock(clock.now).slice(5)}</span></span><span class="sm:hidden">Z</span></span>{/if}
      </span>
      <span class="ml-auto flex shrink-0 items-center gap-1">
        {#if c.mode}<button type="button" class="grid size-9 shrink-0 place-items-center rounded text-muted {tone === 'tx' ? 'hover:bg-danger/10 hover:text-danger' : tone === 'rx' ? 'hover:bg-accent/10 hover:text-accent' : 'hover:bg-fg/10 hover:text-fg'}" data-testid="slot-settings" aria-label="{title} settings" title="{title} settings" onclick={() => openModeSettings(c.mode)}><SettingsIcon size={16} aria-hidden="true" /></button>{/if}
        {#if c.mode}<button type="button" class="grid size-9 shrink-0 place-items-center rounded text-muted hover:bg-danger/10 hover:text-danger focus-visible:text-danger disabled:opacity-60" disabled={!!slotUi.busy} data-testid="slot-stop" title={stopText(c, title, where)} aria-label={stopText(c, title, where)} onclick={() => switchMode(split ? c.slot : 0, '')}><Power size={16} aria-hidden="true" /></button>{/if}
      </span>
    </div>
    {#if c.uses}
      <p class="pb-2 text-sm text-muted" data-testid="slot-uses">{c.uses}</p>
    {:else if c.mode}
      {@const ts = tileState(c, nowMs)}
      {@const name = ts?.tg !== undefined ? tgLabelOf(c, ts.tg) : c.name}
      <div class="flex items-start gap-1" data-testid="slot-card-target" title={c.others ? `${c.head} ${c.name} · ${c.others}` : undefined}>
        <div class="min-h-[2.8125rem] min-w-0 flex-1">
          <div data-testid="slot-target-text" data-link-down={c.linkDown ? 'true' : undefined}>
            <p class="truncate {c.linkDown && !c.fit ? 'opacity-50' : ''} {c.mono ? 'font-mono text-xl font-bold leading-tight tracking-tight' : c.mode === 'echotest' && c.state === 'connected' ? 'text-xl font-semibold leading-tight' : 'text-lg font-medium leading-[1.5625rem] text-muted'}" title={c.fit && ts?.tg === undefined ? `Static ${staticsHead(c.fit, Infinity)}` : undefined}>{#if ts?.tg !== undefined}{ts.tg}{:else if c.fit}<StaticsTitle fit={c.fit} />{:else}{c.head}{/if}</p>
            {#if c.linkDown}
              <p class="line-clamp-2 break-words text-sm text-warn" data-testid="slot-link-down">{c.downLabel} · link dropped · <button type="button" class="font-semibold underline underline-offset-2 hover:text-fg disabled:opacity-50" disabled={!!slotUi.busy} data-testid="slot-relink" title="Link {c.cur}{where} again" aria-label="Link {c.cur}{where} again" onclick={c.relink}>Relink {c.cur}</button></p>
            {:else if c.fit && !ts}
              <p class="text-sm text-muted"><span class="text-xs text-muted" data-testid="slot-state-text" data-state="static">Static</span></p>
            {:else if name || ts || c.drops || c.listenOnly}
              <p class="line-clamp-2 break-words text-sm {c.mono ? 'text-fg/80' : 'text-muted'}">{name}{#if ts}{#if name}{' '}{/if}<span class="text-xs text-muted" data-testid="slot-state-text" data-state={ts.accent ? 'hang-connect' : ts.text === 'receiving' ? 'receiving' : 'hang'}>{#if name}·{' '}{/if}<span class="tabular-nums {ts.accent ? 'font-semibold text-accent' : ''}">{ts.text}</span></span>{/if}{#if c.drops}{#if name || ts}{' '}{/if}<span class="text-xs text-muted" data-testid="slot-link-drops">{#if name || ts}·{' '}{/if}drops in <span class="tabular-nums">{dropsText(c.drops, nowMs)}</span></span>{/if}{#if c.listenOnly}{#if name || ts || c.drops}{' '}{/if}<span class="text-xs text-warn" data-testid="slot-listen-only" title="The reflector lets this node listen only: push-to-talk is refused">{#if name || ts || c.drops}·{' '}{/if}listen only</span>{/if}</p>
            {/if}
          </div>
        </div>
        {#if c.unlink}<button type="button" class="grid size-9 shrink-0 place-items-center rounded text-danger hover:bg-danger/10 focus-visible:bg-danger/10" disabled={!!slotUi.busy} data-testid="slot-unlink" title={c.unlink.label} aria-label="{c.unlink.label}{where}" onclick={c.unlink.fn}><X size={20} aria-hidden="true" /></button>{/if}
        {#if c.reconnect}{@const rc = c.reconnect}<button type="button" class="btn h-11 min-h-11 shrink-0 rounded px-3 text-muted hover:text-fg" disabled={!!slotUi.busy} data-testid="slot-reconnect" title="Reconnect{where} to {rc.t.id}" aria-label="Reconnect{where} to {rc.t.id}" onclick={rc.fn}><RotateCw size={13} aria-hidden="true" />{rc.t.id.length <= 8 ? rc.t.id : 'Reconnect'}</button>{/if}
      </div>
      <div class="mt-2 flex min-h-[4.25rem] items-center gap-2 max-sm:flex-wrap max-sm:py-2 rounded-md {hidden ? 'invisible' : ''} {c.live ? (tone === 'rx' ? 'bg-accent/10' : tone === 'nolink' ? 'bg-warn/10' : 'bg-danger/10') : 'bg-fg/5'} px-3" data-testid="slot-talker" data-live={c.live} aria-live="polite" aria-hidden={hidden ? 'true' : undefined} inert={hidden}>
        <span class="relative -ml-1 flex shrink-0 items-center" data-testid="slot-hear-wrap">
          <button type="button" class="relative grid size-11 shrink-0 place-items-center rounded transition-colors hover:bg-fg/10 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {hear ? 'text-accent' : 'text-fg'}"
            aria-pressed={hear} aria-label={hearLabel} title={hearLabel} data-testid="slot-hear" data-status={noVoc ? 'novocoder' : hear ? listen.status : 'off'}
            onclick={(e) => { if (noVoc) warnOpen = !warnOpen; else { toggleListen(c.slot); releaseAfterPointer(e); } }}>
            {#if hear}
              <svg aria-hidden="true" class="listen-on" class:pulse={listen.status === 'connecting'} xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z" /><path class="arc1" d="M16 9a5 5 0 0 1 0 6" /><path class="arc2" d="M19.364 18.364a9 9 0 0 0 0-12.728" /></svg>
              <span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center" aria-hidden="true"><span class="h-[3px] w-full overflow-hidden rounded-full bg-accent/25"><span class="block h-full rounded-full bg-accent" style="width: {Math.round(listen.level * 100)}%"></span></span></span>
            {:else if noVoc}
              <span class="relative" aria-hidden="true"><VolumeX size={22} /><TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" /></span>
            {:else}
              <VolumeX size={22} aria-hidden="true" /><span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center text-[8px] font-semibold uppercase leading-none tracking-wider text-muted translate-x-[6px]" aria-hidden="true" data-testid="slot-hear-hint">{#if !coarse}{models.length > 1 ? c.slot : 1}{/if}</span>
            {/if}
          </button>
          {#if noVoc && warnOpen}
            <div class="absolute left-0 top-full z-20 mt-1 w-64 rounded-md border border-line bg-surface p-3 text-sm shadow-lg" role="group" aria-label="Digital voice needs the vocoder" data-testid="slot-hear-novoc">
              <p>{pop.text}</p>
              {#if pop.install}
                <button type="button" class="btn btn-primary mt-2 min-h-11" disabled={vocoder.status?.job === 'running'} data-testid="slot-hear-install" onclick={installVoc}>{vocoder.status?.job === 'running' ? 'Installing…' : 'Install the vocoder'}</button>
              {/if}
            </div>
          {/if}
        </span>
        {#if app.pttOn}<span class="relative -ml-2 flex shrink-0 items-center max-sm:hidden" data-testid="slot-ptt-wrap">
          <button type="button" class="relative grid size-11 shrink-0 select-none place-items-center rounded transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {pa.state === 'tx' ? 'pulse bg-danger text-white' : pa.state === 'idle' ? 'text-fg hover:bg-fg/10' : 'text-muted hover:bg-fg/10'} {pa.state === 'busy' ? 'opacity-60' : ''}"
            style="touch-action: none; -webkit-touch-callout: none" aria-pressed={pa.state === 'tx'} aria-disabled={pa.state === 'busy' || pa.state === 'unavailable'}
            aria-label={pa.state === 'tx' ? 'Stop transmitting' : pa.state === 'idle' ? 'Push to talk: hold, or hold Space' : pa.reason} title={pa.state === 'tx' ? 'Release to stop' : pa.state === 'idle' ? (toggleTouch ? 'Tap to talk, tap again to stop' : coarse ? 'Hold to talk' : 'Hold to talk (or hold Space)') : pa.reason}
            data-testid="slot-ptt" data-state={pa.state} data-why={pa.why}
            onpointerdown={(e) => pttPointerDown(e, c)} onpointerup={pttPointerUp} onpointercancel={() => pttUp()} onlostpointercapture={() => { if (!toggleTouch) pttUp(); }} oncontextmenu={(e) => e.preventDefault()}
            onclick={() => toggleNote(c, pa)} onkeydown={(e) => pttEnter(e, c, pa)}>
            {#if pa.state === 'tx'}
              <Mic size={22} aria-hidden="true" /><span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center" aria-hidden="true"><span class="h-[3px] w-full overflow-hidden rounded-full bg-white/30"><span class="block h-full rounded-full bg-white" style="width: {Math.round(ptt.level * 100)}%"></span></span></span>
            {:else if pa.state === 'idle'}
              <Mic size={22} aria-hidden="true" /><span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center text-[8px] font-semibold uppercase leading-none tracking-wider text-muted" aria-hidden="true" data-testid="slot-ptt-hint">{#if !coarse && hear}Space{/if}</span>
            {:else}
              <span class="relative" aria-hidden="true"><MicOff size={22} />{#if pa.state === 'unavailable' && pa.why !== 'listen' && pa.why !== 'arm'}<TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" />{/if}</span>
            {/if}
          </button>
          {@render pttNoteBox(c, pa, 'absolute left-0 top-full z-20 mt-1 w-64')}
        </span>{/if}
        {#if webTx}
          <div class="min-w-0 flex-1" data-testid="web-tx"><p class="truncate text-3xl font-bold leading-tight {longCall(app.node?.callsign || 'You')}"><span class="font-mono">{app.node?.callsign || 'You'}</span></p><p class="truncate text-sm text-muted">Web{#if ptt.left !== null}{' · '}<span class="font-mono tabular-nums text-danger" data-testid="ptt-left">{countdown(ptt.left)}</span> left{/if}</p></div>
        {:else if pa.state === 'busy' && ptt.slot === c.slot}
          <div class="min-w-0 flex-1" data-testid="ptt-busy"><p class="truncate text-xl font-semibold leading-tight">Busy</p><p class="truncate text-sm text-muted">{pa.reason}</p></div>
        {:else if pa.state === 'unavailable' && ptt.slot === c.slot}
          <div class="min-w-0 flex-1" data-testid="ptt-denied"><p class="truncate text-xl font-semibold leading-tight">Not sent</p><p class="truncate text-sm text-muted">{pa.reason}</p></div>
        {:else if c.localTx}
          <div class="min-w-0 flex-1" data-testid="local-tx"><p class="truncate text-3xl font-bold leading-tight {longCall(app.node?.callsign || 'You')}"><span class="font-mono">{app.node?.callsign || 'You'}</span></p><p class="{c.notLinked ? 'text-sm font-semibold text-warn' : 'truncate text-sm text-muted'}" data-testid="local-tx-to">{localTxText(c, title)}</p></div>
        {:else if c.talker}{@const t = c.talker}
          <div class="min-w-0 flex-1"><p style={HOVER_ROOM} class="truncate text-3xl font-bold leading-tight {longCall(t.callsign || (t.id ? `ID ${t.id}` : 'Someone'))}"><CallerButton get={c.get!}><span class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</span><Flag cc={t.cc} country={t.country} /></CallerButton>{@render pastBadge(t.callsign)}</p>{#if t.name || t.place}<p class="truncate text-base text-fg/80">{t.name}{#if t.name && t.place}{' · '}{/if}{#if t.place}<span class="text-muted" title={t.place}>{t.place}</span>{/if}</p>{/if}</div>
        {:else if c.now}{@const n = c.now}
          <div class="min-w-0 flex-1"><p style={HOVER_ROOM} class="truncate text-3xl font-bold leading-tight {longCall(who(n))}"><CallerButton get={followNow(n, false)}><span class="font-mono">{who(n)}</span><Flag cc={n.cc} country={n.country} /></CallerButton>{@render pastBadge(followNow(n, false)().call)}</p>{#if noModeNote(n)}<p class="truncate text-sm text-muted" data-testid="talker-note">{noModeNote(n)}</p>{/if}</div>
        {:else if last}{@const lc = callerFromNow(last, !!c.slot)}{@const ln = (last.name || last.first || '').trim()}{@const lp = placeFull(last) || (last.location ?? '').trim()}
          <div class="min-w-0 flex-1" data-testid="slot-last"><p style={HOVER_ROOM} class="truncate text-3xl font-bold leading-tight text-muted {longCall(who(last))}" data-testid="slot-last-call">{#if hasCaller(lc)}<CallerButton get={() => callerFromNow(last, !!c.slot)}><span class="font-mono">{who(last)}</span><Flag cc={last.cc} country={last.country} /></CallerButton>{@render pastBadge(lc.call)}{:else}<span class="font-mono">{who(last)}</span><Flag cc={last.cc} country={last.country} />{/if}<span class="inline-block h-[1em] overflow-hidden font-mono" style={AGO_ALIGN}><span class="flex h-full items-center font-sans text-base font-normal tabular-nums" data-testid="slot-last-ago"><span class="mx-[0.6em] size-[0.25em] shrink-0 rounded-full bg-current" aria-hidden="true"></span>{agoShort(sinceSec(last, clock.now))}</span></span></p>{#if ln || lp}<p class="truncate text-base text-muted">{ln}{#if ln && lp}{' · '}{/if}{#if lp}<span title={lp}>{lp}</span>{/if}</p>{/if}</div>
        {:else}
          <p class="min-w-0 flex-1 text-base text-muted max-sm:text-sm max-sm:leading-tight sm:-my-2 sm:truncate sm:py-2"><span data-testid="slot-nothing-heard">Nothing heard yet</span></p>
        {/if}
        <!-- The received quality of a call on the radio (the hat, DMR) sits at the right, where Log QSO goes, so the tile keeps its height. -->{#if (c.localTx || (c.talker && c.local)) && app.node?.radio.rfQuality}{@render rfQuality(app.node.radio.rfQuality)}{/if}
        <!-- Phones: no Log QSO / Past QSOs buttons here; tapping the callsign opens the caller sheet, which has both. --><span class="contents max-sm:hidden">{#if webTx || c.localTx}{:else if c.talker}{@render logQso(c.get!())}{:else if c.now}{@render logQso(followNow(c.now, false)())}{:else if last}{@render logQso(callerFromNow(last, !!c.slot))}{/if}</span>
      </div>
      {#if app.pttOn && !c.idle}
        <div class="relative mt-2 sm:hidden" data-testid="slot-ptt-bar-wrap">
          <button type="button" class="relative flex min-h-14 w-full select-none items-center justify-center gap-2 rounded border px-3 text-[15px] font-semibold transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {pa.state === 'tx' ? 'pulse border-danger bg-danger text-white' : pa.state === 'idle' ? 'border-line bg-surface-2 text-fg active:bg-fg/10' : 'border-line bg-surface-2 text-muted'} {pa.state === 'busy' ? 'opacity-60' : ''}"
            style="touch-action: none; -webkit-touch-callout: none" aria-pressed={pa.state === 'tx'} aria-disabled={pa.state === 'busy' || pa.state === 'unavailable'}
            aria-label={pa.state === 'tx' ? 'Stop transmitting' : pa.state === 'idle' ? (toggleTouch ? 'Push to talk: tap to talk, tap again to stop' : 'Push to talk: hold to talk') : pa.reason}
            data-testid="slot-ptt-bar" data-state={pa.state} data-why={pa.why}
            onpointerdown={(e) => pttPointerDown(e, c)} onpointerup={pttPointerUp} onpointercancel={() => pttUp()} onlostpointercapture={() => { if (!toggleTouch) pttUp(); }} oncontextmenu={(e) => e.preventDefault()}
            onclick={() => toggleNote(c, pa)} onkeydown={(e) => pttEnter(e, c, pa)}>
            {#if pa.state === 'tx'}
              <Mic size={22} class="shrink-0" aria-hidden="true" /><span class="truncate" aria-hidden="true">Transmitting · {toggleTouch ? 'tap' : 'release'} to stop{#if ptt.left !== null}{' · '}<span class="font-mono tabular-nums" data-testid="ptt-bar-left">{countdown(ptt.left)}</span>{/if}</span>
              <span class="absolute inset-x-3 bottom-1.5 h-[3px] overflow-hidden rounded-full bg-white/30" aria-hidden="true"><span class="block h-full rounded-full bg-white" style="width: {Math.round(ptt.level * 100)}%"></span></span>
            {:else if pa.state === 'idle'}
              <Mic size={22} class="shrink-0" aria-hidden="true" /><span aria-hidden="true">{toggleTouch ? 'Tap to talk' : 'Hold to talk'}</span>
            {:else}
              <span class="relative shrink-0" aria-hidden="true"><MicOff size={22} />{#if pa.state === 'unavailable' && pa.why !== 'listen' && pa.why !== 'arm'}<TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" />{/if}</span><span class="truncate" aria-hidden="true">{pa.state === 'unavailable' && pa.why === 'listen' ? 'Turn on Listen to talk' : pa.reason}</span>
            {/if}
          </button>
          {@render pttNoteBox(c, pa, 'mt-1 w-full')}
        </div>
      {/if}
    {:else}
      <p class="py-2 text-[15px] text-muted" data-testid="slot-empty">{#if split}No mode active on {tsName(c.slot)}. Pick one in the row above.{:else if !added.names.length}No modes yet. Add one in the mode row above.{:else}No mode active. Pick one in the row above.{/if}</p>
    {/if}
    {#if !c.uses && c.mode === 'echotest'}
    <!-- Parrot has nothing to tune: its one setting, the codec, sits on the tile instead of a Connect button. -->
    <div class="mt-2" data-testid="slot-echo-codec"><EchoCodec id="echo-codec-tile-{c.slot}" /></div>
    {:else if !c.uses && c.mode}
    <div class="mt-2 flex items-start gap-2">
      <div class="hidden min-w-0 flex-1 flex-wrap gap-2 sm:flex" role="group" aria-label="Channels{where}" data-testid="slot-favorites">
        {#each own as f (f.id)}
          {@const on = !!c.cur && rowIsTarget(f.target, c.cur, hasModule(c.mode))}
          {@const fd = favDot(f, { cur: c.cur, tx: c.live === 'remote', statics: c.statics, liveTg: c.liveTg, hang: c.hang, nowMs })}
          {@render pill(f.label || f.target, f.label && f.label !== f.target ? f.target : '', on, `Connect ${title} to ${f.label || f.target}${where}`, () => (split ? tap(f) : doTap(f)), 'slot-fav', false, on && c.live === 'remote', fd.linked, fd.tx, fd.hang ? hangText(c.hang, nowMs) : '')}
        {/each}
      </div>
      <button type="button" class="flex min-h-12 w-full items-center justify-center gap-1.5 rounded px-3.5 text-[15px] font-semibold text-accent ring-1 ring-inset ring-accent/50 hover:bg-accent/10 sm:w-auto sm:shrink-0" aria-haspopup="dialog" data-testid="slot-more" aria-label="Connect{where}: modes, talkgroups, favorites{c.favs.length > FAV_CAP ? ` (${c.favs.length - FAV_CAP} more favorites)` : ''}" onclick={() => openTuner(c.mode, c.slot)}><Plug size={16} aria-hidden="true" />Connect</button>
    </div>
    {/if}
    {#if c.mode === 'dstar'}<DStarRecord />{/if}
  </article>
  {/each}
</div>
{#if rowPins.length}
  <section class="mt-4" data-testid="pinned-row" aria-labelledby="pinned-h">
    <div class="mb-3.5 flex items-center justify-between gap-2">
      <h2 id="pinned-h" class="text-[11px] font-semibold uppercase tracking-[0.14em] text-muted">Pinned</h2>
      {#if reordering}
        <span class="flex items-center gap-1">
          <button type="button" class="-my-3 inline-flex min-h-10 items-center rounded px-2 text-[13px] font-semibold text-accent hover:underline disabled:opacity-50" disabled={saving} data-testid="pinned-reorder-cancel" onclick={() => (reordering = false)}>Cancel</button>
          <button type="button" class="-my-3 inline-flex min-h-10 items-center rounded px-2 text-[13px] font-semibold text-accent hover:underline disabled:opacity-50" disabled={saving} data-testid="pinned-reorder-done" onclick={doneReorder}>Done</button>
        </span>
      {:else if rowPins.length >= 2}
        <button type="button" class="-my-3 inline-flex min-h-10 items-center rounded px-2 text-[13px] font-semibold text-accent hover:underline" data-testid="pinned-reorder" onclick={startReorder}>Re-order</button>
      {/if}
    </div>
    {#if reordering}
      <Reorder bind:items={draft} itemKey={(f) => f.id} name={(f) => f.label || f.target} label="Pinned favorites, in order" containerClass="grid min-w-0 grid-cols-2 gap-2 sm:flex sm:flex-wrap" cellClass="min-h-12 rounded border border-transparent bg-surface-2 sm:max-w-[14rem]">
        {#snippet children(f)}
          <span class="flex min-w-0 flex-col justify-center leading-tight"><span class="truncate text-[15px] font-semibold">{f.label || f.target}</span><span class="truncate text-[11px] text-muted">{modeTitle(f.mode, app.modes)}</span></span>
        {/snippet}
      </Reorder>
    {:else}
    <div class="grid min-w-0 grid-cols-2 gap-2 sm:flex sm:flex-wrap" role="group" aria-label="Pinned favorites">
      {#each rowPins as f (f.id)}
        {@render pill(f.label || f.target, modeTitle(f.mode, app.modes), pinLinked(f, pinSources), `${runs(f.mode) ? 'Connect' : 'Switch to'} ${modeTitle(f.mode, app.modes)} ${runs(f.mode) ? 'to' : 'and connect to'} ${f.label || f.target}`, () => doTap(f), 'slot-pin', false, pinTx(f, pinSources), pinDotLinked(f, pinSources), pinDotTx(f, pinSources))}
      {/each}
    </div>
    {/if}
  </section>
{/if}
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? slotUi.pickMode} options={slotUi.pickOptions} onpick={(n) => (slotUi.pickFav ? doTap(slotUi.pickFav, n) : slotUi.pickMode ? chipOnSlot(slotUi.pickMode, n) : undefined)} />
<Tuner bind:open={tunerOpen} mode={tunerMode} slot={tunerSlot} />
<PastQsos bind:open={pastOpen} call={pastCall} />
{/if}
