<script lang="ts">
  // The Dashboard's radio tiles, the front panel of the radio. A Split or Duplex hat has one tile per timeslot; every other radio one tile for the
  // active mode. A tile: the small "TS2 · BRANDMEISTER ▾" label (opens the tuner), the state chip or call timer, the target (TG number and
  // name) in a medium size with a quiet × to disconnect or Reconnect, the live talker as the largest line with activity bars and TX/RX (or "Last heard …" when idle), and the
  // channel strip: the mode's favorites as large pills, one tap connects, then "Tune" (the tuner). Every pinned favorite, the
  // running mode's too, sits in one PINNED row under the tiles; a tap connects it (or switches the mode first; Split asks which timeslot unless the mode runs on one).
  // Split: each slot runs its own mode and its tuner changes that slot. Duplex: one mode on both slots, each tile its own talkgroup. Actions live in lib/slotactions.svelte.ts.
  import { app, clock } from '../lib/store.svelte';
  import { effectiveSlot, favoritesInOrder, pinnedFavorites, isAnalogRadio, modeTitle, perSlotActive, slotLocal, slotViews, stateText, targetTag, targetText, txLine } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { canReconnect, modeStatics, rowIsTarget, slotLine, staticsKnown, targetParts, type SlotLine } from '../lib/tglist';
  import { duplexFavorites, duplexSlotTiles, hostSlot, isSplit, modeOnSlot, singleModeSlot, slotCards, splitFavorites, tsName, usesSlotText } from '../lib/hatsplit';
  import { router, navigate } from '../lib/router.svelte';
  import { cardTimer, pinLinked, tileTone, TONE_TEXT } from '../lib/dashboard';
  import { followNow, followTalker } from '../lib/callsheet.svelte';
  import { agoText, who, noModeNote, sinceSec, slotHalves, stripState } from '../lib/nowcalling';
  import { chipOnSlot, reconnectSlot, slotUi, switchMode, tap, unlinkMode, unlinkSlot, doTap } from '../lib/slotactions.svelte';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import Tuner from './Tuner.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import { untrack } from 'svelte';
  import X from '@lucide/svelte/icons/x';
  import Power from '@lucide/svelte/icons/power';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import type { Favorite, ModeInfo, ModeState, NowCall, Talker, Target } from '../lib/types';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const duplex = $derived(duplexSlotTiles(node, app.modes, node?.active));
  const FAV_CAP = 8;

  /** What one card shows. */
  interface Model {
    /** 1 or 2: a slot card of a duplex hat; 0: the one card of every other radio. */
    slot: 0 | 1 | 2; mode: string; state?: ModeState; info?: ModeInfo;
    /** The target line: "TG 91" (mono), its name, the state badge and the other statics; muted when it is no target ("Not connected", "No target"). */
    head?: string; name?: string; badge?: string; others?: string; mono: boolean; listening: boolean;
    /** The id of the target linked on this slot, for the highlighted favorite. */
    cur?: string;
    /** Duplex: the mode uses the other slot only. */
    uses?: string;
    unlink?: { label: string; fn: () => void }; reconnect?: { t: Target; fn: () => void };
    talker?: Talker; local: boolean; get?: ReturnType<typeof followTalker>;
    localTx: boolean; now?: NonNullable<typeof app.nowcalling>['current'];
    live?: 'local' | 'remote'; favs: Favorite[];
    /** The one card: where a key-up goes on a sound-chip radio. */
    tx?: { text: string; warn: boolean };
  }

  // BrandMeister's statics and DMR+'s (the mode list) make a slot's line read "TG 91 Static" instead of "Not connected".
  const active = $derived(node?.active ?? '');
  const modeInfo = $derived(app.modes.find((m) => m.name === active));
  const bmWatch = $derived(split ? (slotCards(node, app.modes).some((c) => c.mode === 'bm' && c.info?.connection === 'homebrew')) : active === 'bm' && modeInfo?.connection === 'homebrew');
  $effect(() => { if (bmWatch) return trackBM(); });
  const statics = $derived(modeStatics(modeInfo, bmWatch ? bmShared.st : null));
  const known = $derived(!!active && staticsKnown(modeInfo, bmWatch ? bmShared.st : null));
  const staticTgs = (slot: number): number[] => [...new Set(statics.filter((x) => !slot || x.slot === slot).map((x) => x.tg))].sort((a, b) => a - b);
  const talkersNow = () => [node?.mode?.talker, ...(node?.mode?.talkers ?? []), ...(node?.mode?.slots?.map((s) => s.talker) ?? [])];

  /** The label of the favorite that names this target on the mode (the one of this slot first). */
  const favLabel = (mode: string, t: Target | undefined, slot: number): string => {
    if (!t) return '';
    const fs = app.favorites.filter((f) => f.mode === mode && rowIsTarget(f.target, t.id, mode === 'm17'));
    return (fs.find((f) => effectiveSlot(f.slot) === slot) ?? fs[0])?.label ?? '';
  };
  const parts = (mode: string, slot: number, t: Target | undefined, line: SlotLine | undefined, detail: string | undefined) => targetParts(t, { line, detail, bm: mode === 'bm', label: favLabel(mode, t, slot) });
  const halves = $derived(slotHalves(app.nowcalling));

  const models = $derived.by((): Model[] => {
    if (split) {
      return slotCards(node, app.modes).map((c) => {
        const st = c.status;
        const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
        const bmCard = c.mode === 'bm' && c.info?.connection === 'homebrew';
        const bmStatics = bmCard ? [...new Set(modeStatics(c.info, bmShared.st).map((x) => x.tg))].sort((a, b) => a - b) : [];
        const bmLine = bmCard && staticsKnown(c.info, bmShared.st) ? slotLine({ slot: 0, statics: bmStatics, tuned: linked ? st?.target : undefined, last: c.info?.last, state: st?.state }) : undefined;
        const ours = [st?.talker, ...(st?.talkers ?? [])];
        const showLine = bmLine && bmLine.kind !== 'idle';
        const p = showLine && bmLine.kind === 'statics' ? { head: bmLine.text, name: '', badge: '', others: '' } : parts(c.mode, c.slot, st?.target, bmLine, st?.detail);
        return {
          slot: c.slot, mode: c.mode, state: st?.state, info: c.info,
          head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, mono: !!p.head, listening: !!showLine && bmLine.listening, cur: linked ? st?.target?.id : undefined,
          ...(linked && (!bmLine || bmLine.disconnect) ? { unlink: { label: bmLine?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(c.slot) } } : {}),
          talker: st?.talker, local: st?.talker?.via === 'rf', get: st?.talker ? followTalker(st.talker, c.mode, false, () => ours) : undefined, localTx: false,
          live: st?.talker ? (st.talker.via === 'rf' ? 'local' : 'remote') : undefined,
          favs: c.mode ? splitFavorites(app.favorites, c.mode) : [],
        } satisfies Model;
      });
    }
    const st = node?.mode;
    if (!duplex) {
      // Every other radio: one card for the active mode, the same layout as a slot card.
      const base = { slot: 0, mode: active, state: active ? st?.state : undefined, info: modeInfo, mono: false, listening: false, local: false, localTx: false, favs: [] } satisfies Model;
      if (!active) return [base];
      const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked ? st?.target : undefined, last: modeInfo?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const localTx = !!node?.radio.rxActive;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, name: '', badge: '', others: '' } : parts(active, 0, st?.target, single, st?.detail);
      const reTarget = !linked && !showSingle && modeInfo?.last && active !== 'echotest' && canReconnect(modeInfo.last, statics, 0) ? modeInfo.last : undefined;
      return [{
        ...base, favs: favoritesInOrder(app.favorites, active), head: p.head || (active === 'echotest' ? (st?.state === 'connected' ? 'Ready to record' : 'Not running') : 'Not connected'), name: active === 'echotest' && !p.head ? 'Key up, talk, unkey: it plays you back' : p.name, badge: p.badge, others: p.others,
        cur: linked ? st?.target?.id : undefined, mono: !!p.head, listening: !!single?.listening,
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, reTarget.slot ?? 0) } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : app.nowcalling?.current,
        live: localTx ? 'local' : t || app.nowcalling?.current ? 'remote' : undefined,
        tx: txLine(modeInfo, st, true, isAnalogRadio(node?.radio)) ?? undefined,
      }];
    }
    const info = modeInfo;
    const perSlot = !!active && perSlotActive(info, st);
    const only = singleModeSlot(info);
    const views = perSlot ? slotViews(info, st) : [];
    const localTx = !!node?.radio.rxActive && !!active;
    return ([1, 2] as const).map((slot): Model => {
      const base = { slot, mode: active, state: active ? st?.state : undefined, info, mono: false, listening: false, local: false, localTx: false, favs: [] } satisfies Model;
      if (!active) return base;
      const favs = duplexFavorites(app.favorites, active, info, slot);
      if (perSlot) {
        const v = views[slot - 1];
        const r = v.linked;
        const ln = known ? slotLine({ slot: 0, statics: staticTgs(slot), tuned: r?.target, last: v.last, state: st?.state }) : undefined;
        const sr = r ?? st?.slots?.find((x) => x.slot === slot);
        const shown = !!r || ln?.kind === 'statics';
        const reTarget = ln ? ln.reconnect : v.last && canReconnect(v.last, statics, slot) ? v.last : undefined;
        const p = shown ? (ln?.kind === 'statics' ? { head: ln.text, name: '', badge: '', others: '' } : parts(active, slot, r?.target, ln, r?.detail)) : { head: 'Not connected', name: v.last ? `Last: ${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(v.last)}` : '', badge: '', others: '' };
        return {
          ...base, favs, head: p.head, name: p.name, badge: p.badge, others: p.others, cur: r?.target?.id,
          mono: shown, listening: !!ln?.listening,
          ...(r && (!ln || ln.disconnect) ? { unlink: { label: ln?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(slot) } } : {}),
          ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, slot) } } : {}),
          talker: sr?.talker, local: !!sr && slotLocal(sr), get: sr?.talker ? followTalker(sr.talker, active, true, talkersNow) : undefined,
          live: sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined,
        };
      }
      if (slot !== only) return { ...base, uses: usesSlotText(modeTitle(active, app.modes), only) };
      const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked ? st?.target : undefined, last: info?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, name: '', badge: '', others: '' } : parts(active, slot, st?.target, single, st?.detail);
      return {
        ...base, favs, head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, cur: linked ? st?.target?.id : undefined,
        mono: !!p.head, listening: !!single?.listening,
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : app.nowcalling?.current,
        live: localTx ? 'local' : t || app.nowcalling?.current ? 'remote' : undefined,
      };
    });
  });

  // The call on a tile (its timer) and the last one when idle: per slot from the Now Calling halves, the one tile from the strip state.
  const strip = $derived(stripState(app.nowcalling));
  const callOf = (c: Model): NowCall | null => (c.slot ? (halves[c.slot - 1]?.call ?? null) : strip.mode === 'talking' ? strip.call : null);
  const lastOf = (c: Model): NowCall | null => (c.slot ? (halves[c.slot - 1]?.last ?? null) : (app.nowcalling?.recent ?? []).find((x) => !x.kind || x.kind === c.mode) ?? null);
  const pins = $derived(pinnedFavorites(app.favorites));
  // The PINNED row under the tiles: every pinned favorite, including those of the mode(s) a tile runs (doTap connects those, or picks the slot).
  const rowPins = $derived(pins);
  /** Split: the tile's slot only; a duplex hat's tiles share one mode, so Stop ends it on both timeslots. */
  const stopText = (c: Model, title: string, where: string): string => (c.slot && !split ? `Stop ${title} (both timeslots)` : `Stop ${title}${where}`);
  const runs = (mode: string): boolean => (split ? [modeOnSlot(node, 1), modeOnSlot(node, 2)].includes(mode) : mode === active);

  // ---- The tuner: the tile label and "Tune" open it on the tile's mode and slot.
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
  const CHIP = { off: 'text-muted', idle: 'text-muted', linked: 'text-ok', busy: 'text-warn', tx: 'text-danger', rx: 'text-accent', error: 'text-danger' } as const;
  const DOT = { off: 'bg-muted/50', idle: 'bg-muted/60', linked: 'bg-ok', busy: 'bg-warn animate-pulse', tx: 'bg-danger', rx: 'bg-accent', error: 'bg-danger' } as const;

  // The strip keeps the linked favorite in view, clear of the fade at its end: at once when the tile appears, smoothly when the link changes.
  const FADE = 32;
  function showActive(node: HTMLElement, key: unknown) {
    let first = true;
    const go = () => requestAnimationFrame(() => {
      const el = node.querySelector<HTMLElement>('[aria-current="true"]');
      if (!el) return;
      const nb = node.getBoundingClientRect(), eb = el.getBoundingClientRect();
      const d = eb.right > nb.right - FADE ? eb.right - (nb.right - FADE) : eb.left < nb.left ? eb.left - nb.left : 0;
      if (d) node.scrollBy({ left: d, behavior: first ? 'instant' : 'smooth' });
      first = false;
    });
    go();
    return { update: (k: unknown) => { if (k !== key) { key = k; go(); } } };
  }
</script>

{#snippet pill(label: string, sub: string, on: boolean, title: string, onclick: () => void, testid: string, disabled = false)}
  <button type="button" class="flex min-h-12 max-w-[12rem] sm:min-h-10 shrink-0 snap-start flex-col justify-center rounded border bg-surface-2 px-4 text-left leading-tight transition-colors disabled:opacity-45 {on ? 'border-accent' : 'border-transparent hover:bg-line/60'}" disabled={disabled || !!slotUi.busy} {title} aria-label={title} aria-pressed={on} aria-current={on ? 'true' : undefined} data-testid={testid} {onclick}>
    <span class="truncate text-[15px] font-semibold">{label}</span>{#if sub || on}<span class="flex min-w-0 items-center gap-1 text-[11px] text-muted">{#if on}<span class="size-1.5 shrink-0 rounded-full bg-ok" aria-hidden="true"></span>{/if}<span class="truncate">{sub}</span></span>{/if}
  </button>
{/snippet}

{#if models.length}
<div class="grid grid-cols-1 gap-2 {models.length > 1 ? 'md:grid-cols-2' : ''}" data-testid="slot-cards">
  {#each models as c (c.slot)}
  {@const title = c.mode ? modeTitle(c.mode, app.modes) : ''}
  {@const call = callOf(c)}
  {@const timer = cardTimer(call, clock.now)}
  {@const tone = tileTone({ mode: c.mode, state: c.state, live: c.live, linked: !!c.cur || (c.mode === 'echotest' && c.state === 'connected') })}
  {@const where = c.slot ? ` on ${tsName(c.slot)}` : ''}
  {@const last = lastOf(c)}
  {@const own = c.favs.slice(0, FAV_CAP)}
  <article class="tile tile-{tone} rounded-md p-3" aria-label="{c.slot ? `${tsName(c.slot)}: ` : ''}{title || 'No mode'}" data-testid="slot-card" data-slot={c.slot || undefined} data-mode={c.mode || undefined} data-live={c.live} data-tone={tone}>
    <div class="flex min-h-11 items-center gap-2 sm:min-h-5">
      <button type="button" class="-ml-2 inline-flex min-h-11 min-w-0 sm:-my-2 sm:min-h-9 items-center gap-1.5 rounded px-2 text-xs font-semibold uppercase tracking-[0.14em] text-muted hover:bg-surface-2 hover:text-fg disabled:opacity-60"
        aria-haspopup="dialog" disabled={!!slotUi.busy} data-testid="slot-mode-pick" aria-label="{c.mode ? title : 'No mode'}{where}. Tune: change the mode or target" onclick={() => openTuner(c.mode, c.slot)}>
        {#if c.slot}<span class="text-fg/80">{tsName(c.slot)}</span><span aria-hidden="true">·</span>{/if}<span class="truncate">{c.mode ? title : split ? 'Nothing on' : 'No mode'}</span><ChevronDown size={14} class="shrink-0" aria-hidden="true" />
      </button>
      {#if c.mode}<button type="button" class="grid size-11 shrink-0 place-items-center rounded text-muted sm:-my-2 sm:size-9 hover:bg-danger/10 hover:text-danger focus-visible:text-danger disabled:opacity-60" disabled={!!slotUi.busy} data-testid="slot-stop" title={stopText(c, title, where)} aria-label={stopText(c, title, where)} onclick={() => switchMode(split ? c.slot : 0, '')}><Power size={16} aria-hidden="true" /></button>{/if}
      <span class="ml-auto flex shrink-0 items-center gap-2">
        {#if timer}<span class="font-mono text-lg font-semibold leading-5 tabular-nums {tone === 'rx' ? 'text-accent' : 'text-danger'}" data-testid="slot-timer" aria-label="Call time {timer}">{timer}</span>{/if}
        {#if c.mode && !c.uses}<span class="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider {CHIP[tone]}" data-testid="slot-state" data-state={c.state} role="img" aria-label={stateText(c.state) || 'Idle'} title={stateText(c.state) || 'Idle'}><span class="size-2 rounded-full {DOT[tone]}" aria-hidden="true"></span>{timer ? '' : TONE_TEXT[tone === 'tx' || tone === 'rx' ? 'linked' : tone]}</span>{/if}
      </span>
    </div>
    {#if c.uses}
      <p class="pb-2 text-sm text-muted" data-testid="slot-uses">{c.uses}</p>
    {:else if c.mode}
      <div class="flex items-start gap-1" data-testid="slot-card-target" title={c.others ? `${c.head} ${c.name} · ${c.others}` : undefined}>
        <div class="min-h-[2.8125rem] min-w-0 flex-1">
          <p class="truncate {c.mono ? 'font-mono text-xl font-bold leading-tight tracking-tight' : c.mode === 'echotest' && c.state === 'connected' ? 'text-xl font-semibold leading-tight' : 'text-lg font-medium leading-[1.5625rem] text-muted'}">{c.head}</p>
          {#if c.name || c.badge || c.others || c.listening}
            <p class="truncate text-sm {c.mono ? 'text-fg/80' : 'text-muted'}">{c.name}{#if c.badge}<span class="ml-2 text-[11px] font-semibold uppercase tracking-wider text-accent" data-testid="slot-badge">{c.badge}</span>{/if}{#if c.others}<span class="ml-2 text-xs text-muted">{c.others}</span>{/if}{#if c.listening}<span class="ml-2 text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</p>
          {/if}
        </div>
        {#if c.unlink}<button type="button" class="-mr-2 grid size-11 shrink-0 sm:size-9 place-items-center rounded text-danger hover:bg-danger/10 focus-visible:bg-danger/10" disabled={!!slotUi.busy} data-testid="slot-unlink" title={c.unlink.label} aria-label="{c.unlink.label}{where}" onclick={c.unlink.fn}><X size={20} aria-hidden="true" /></button>{/if}
        {#if c.reconnect}{@const rc = c.reconnect}<button type="button" class="btn -mr-2 h-11 min-h-11 shrink-0 sm:h-9 sm:min-h-9 rounded px-3 text-muted hover:text-fg" disabled={!!slotUi.busy} data-testid="slot-reconnect" title="Reconnect{where} to {rc.t.id}" aria-label="Reconnect{where} to {rc.t.id}" onclick={rc.fn}><RotateCw size={13} aria-hidden="true" />{rc.t.id.length <= 8 ? rc.t.id : 'Reconnect'}</button>{/if}
      </div>
      <div class="mt-1.5 flex min-h-[4.5rem] items-center gap-3 rounded-md py-2 {c.live ? (tone === 'rx' ? 'bg-accent/10' : 'bg-danger/10') : ''} {c.live ? 'px-3' : ''}" data-testid="slot-talker" data-live={c.live} aria-live="polite">
        {#if c.live}<span class="eq shrink-0 {tone === 'rx' ? 'text-accent' : 'text-danger'}" aria-hidden="true"><i></i><i></i><i></i><i></i></span>{/if}
        {#if c.localTx}
          <div class="min-w-0 flex-1" data-testid="local-tx"><p class="truncate text-2xl font-semibold leading-tight">Local station</p><p class="truncate text-sm text-muted">Sending to {title}</p></div>
        {:else if c.talker}{@const t = c.talker}
          <div class="min-w-0 flex-1"><p class="truncate text-2xl font-bold leading-tight"><CallerButton get={c.get!}><span class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</span></CallerButton></p>{#if t.name || t.place}<p class="truncate text-[15px] leading-5 text-fg/80">{t.name}{#if t.name && t.place}{' · '}{/if}{#if t.place}<span class="text-muted">{t.place}</span>{/if}</p>{/if}</div>
        {:else if c.now}{@const n = c.now}
          <div class="min-w-0 flex-1"><p class="truncate text-2xl font-bold leading-tight"><CallerButton get={followNow(n, false)}><span class="font-mono">{who(n)}</span></CallerButton></p>{#if noModeNote(n)}<p class="truncate text-sm text-muted" data-testid="talker-note">{noModeNote(n)}</p>{/if}</div>
        {:else}
          <p class="min-w-0 flex-1 truncate text-base text-muted">{#if last}<span data-testid="slot-last">Last heard <b class="font-mono font-semibold text-fg/80">{who(last)}</b> · {agoText(sinceSec(last, clock.now))}</span>{:else}Quiet: nobody heard yet{/if}</p>
        {/if}
        {#if c.live}<span class="shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-bold tracking-wider {tone === 'rx' ? 'bg-accent text-bg' : 'bg-danger text-white'}" title={tone === 'rx' ? 'Receiving the local station' : 'Transmitting the call on the radio'}>{tone === 'rx' ? 'RX' : 'TX'}</span>{/if}
      </div>
      {#if c.tx}<p class="mt-1 break-words text-xs {c.tx.warn ? 'text-warn' : 'text-muted'}" data-testid="tx-target" data-warn={c.tx.warn}>{c.tx.text}</p>{/if}
    {:else}
      <p class="py-2 text-[15px] text-muted" data-testid="slot-empty">{split ? `Nothing runs on ${tsName(c.slot)}.` : 'The radio is idle.'} Tune to pick a mode.</p>
    {/if}
    {#if !c.uses}
    <div class="mt-1.5 flex items-center gap-2">
      <div class="strip-fade no-scrollbar flex min-w-0 flex-1 snap-x gap-2 overflow-x-auto" role="group" aria-label="Channels{where}" data-testid="slot-favorites" use:showActive={c.cur}>
        {#each own as f (f.id)}
          {@const on = !!c.cur && rowIsTarget(f.target, c.cur, c.mode === 'm17')}
          {@render pill(f.label || f.target, f.label && f.label !== f.target ? f.target : '', on, `Connect ${title} to ${f.label || f.target}${where}`, () => (split ? tap(f) : doTap(f)), 'slot-fav')}
        {/each}
        <span class="w-6 shrink-0" aria-hidden="true"></span><!-- room to scroll the last pill clear of the fade -->
      </div>
      <button type="button" class="flex min-h-12 shrink-0 items-center gap-1.5 rounded px-3.5 sm:min-h-10 text-[15px] font-semibold text-accent ring-1 ring-inset ring-accent/50 hover:bg-accent/10" aria-haspopup="dialog" data-testid="slot-more" aria-label="Tune{where}: modes, talkgroups, favorites{c.favs.length > FAV_CAP ? ` (${c.favs.length - FAV_CAP} more favorites)` : ''}" onclick={() => openTuner(c.mode, c.slot)}><SlidersHorizontal size={16} aria-hidden="true" />Tune</button>
    </div>
    {/if}
  </article>
  {/each}
</div>
{#if rowPins.length}
  <section class="mt-4" data-testid="pinned-row" aria-labelledby="pinned-h">
    <h2 id="pinned-h" class="mb-2 text-[11px] font-semibold uppercase tracking-[0.14em] text-muted">Pinned</h2>
    <div class="no-scrollbar flex min-w-0 gap-2 overflow-x-auto" role="group" aria-label="Pinned favorites">
      {#each rowPins as f (f.id)}
        {@render pill(f.label || f.target, modeTitle(f.mode, app.modes), pinLinked(f, models), `${runs(f.mode) ? 'Connect' : 'Switch to'} ${modeTitle(f.mode, app.modes)} ${runs(f.mode) ? 'to' : 'and connect to'} ${f.label || f.target}`, () => doTap(f), 'slot-pin')}
      {/each}
    </div>
  </section>
{/if}
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? slotUi.pickMode} options={slotUi.pickOptions} onpick={(n) => (slotUi.pickFav ? doTap(slotUi.pickFav, n) : slotUi.pickMode ? chipOnSlot(slotUi.pickMode, n) : undefined)} />
<Tuner bind:open={tunerOpen} mode={tunerMode} slot={tunerSlot} />
{/if}
