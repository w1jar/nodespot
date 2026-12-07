<script lang="ts">
  // The Dashboard's mode cards, where the radio is operated. A duplex DMR hat has one card per slot (TS1, TS2); every other radio one card for the
  // active mode, laid out the same. A card: the slot, the mode name with ▾ (the mode switch sheet), the call timer and state dot, the gear (the
  // connection's settings on the Connections page), the target (or BrandMeister statics) with Disconnect or Reconnect, the talker, the favorites
  // as chips and a [+] chip that opens the mode sheet (ModePanel: status, connect, the target list, Recent).
  // Split: each slot runs its own mode and its sheets change that slot. Duplex: one mode on both slots; both cards show it, each with its own
  // talkgroup, talker and Disconnect. Actions, busy and the slot picker dialog live in lib/slotactions.svelte.ts.
  import { app, clock } from '../lib/store.svelte';
  import { effectiveSlot, favoritesInOrder, isAnalogRadio, modeTitle, perSlotActive, slotLocal, slotViews, stateText, targetTag, targetText, txLine } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { canReconnect, modeStatics, rowIsTarget, slotLine, staticsKnown, targetParts, type SlotLine } from '../lib/tglist';
  import { duplexFavorites, hostSlot, isDuplexHat, isSplit, singleModeSlot, slotCards, splitFavorites, tsName, usesSlotText } from '../lib/hatsplit';
  import { router, navigate } from '../lib/router.svelte';
  import { cardTimer, connectionHref } from '../lib/dashboard';
  import { followNow, followTalker } from '../lib/callsheet.svelte';
  import { who, noModeNote, slotHalves, slotLastText } from '../lib/nowcalling';
  import { reconnectSlot, slotUi, tap, unlinkMode, unlinkSlot, doTap } from '../lib/slotactions.svelte';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import Dialog from './Dialog.svelte';
  import ModePanel from './ModePanel.svelte';
  import ModeSwitchSheet from './ModeSwitchSheet.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import { untrack } from 'svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import X from '@lucide/svelte/icons/x';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import type { Favorite, ModeInfo, ModeState, Talker, Target } from '../lib/types';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const duplex = $derived(isDuplexHat(node, app.modes));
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
        ...base, favs: favoritesInOrder(app.favorites, active), head: p.head || (active === 'echotest' ? (st?.state === 'connected' ? 'Key up, talk, unkey' : 'Not running') : 'Not connected'), name: p.name, badge: p.badge, others: p.others,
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

  // The call timer in a slot card's header (the Now Calling strip is hidden while the slot cards show).
  const timerOf = (c: Model): string => (c.slot ? cardTimer(halves[c.slot - 1]?.call, clock.now) : '');

  // ---- The two sheets: the mode switch (the ▾ of the header) and the mode sheet (the [+] chip).
  let switchOpen = $state(false), switchSlot = $state<0 | 1 | 2>(0), switchCur = $state('');
  function openSwitch(c: Model) { switchSlot = split ? c.slot : 0; switchCur = c.mode; switchOpen = true; }
  let panelOpen = $state(false), panelMode = $state(''), panelSlot = $state<0 | 1 | 2>(0);
  function openPanel(mode: string, slot: 0 | 1 | 2) { panelMode = mode; panelSlot = slot; panelOpen = true; }
  const panelTitle = $derived(`${split && panelSlot ? `${tsName(panelSlot)} · ` : ''}${modeTitle(panelMode, app.modes)}`);
  // #/?panel=<mode>&slot=<n> (the Now Calling strip's links) opens the mode sheet; closing it drops the query again.
  $effect(() => {
    if (router.path !== '/') return;
    const q = new URLSearchParams(router.query), m = q.get('panel');
    if (!m) return;
    const n = Number(q.get('slot'));
    const sl = (n === 1 || n === 2 ? n : 0) as 0 | 1 | 2;
    untrack(() => openPanel(m, split ? (hostSlot(node, m) || sl) : sl));
  });
  $effect(() => { if (!panelOpen && untrack(() => new URLSearchParams(router.query).has('panel'))) navigate('/'); });
</script>

{#if models.length}
<div class="grid grid-cols-1 gap-2 {models.length > 1 ? 'md:grid-cols-2' : ''}" data-testid="slot-cards">
  {#each models as c (c.slot)}
  {@const dot = c.state === 'connected' ? 'bg-ok' : c.state === 'connecting' || c.state === 'starting' ? 'bg-warn' : c.state === 'error' ? 'bg-danger' : 'bg-muted/60'}
  {@const title = c.mode ? modeTitle(c.mode, app.modes) : ''}
  {@const timer = timerOf(c)}
  {@const where = c.slot ? ` on ${tsName(c.slot)}` : ''}
  <div class="card space-y-1.5 px-3 py-2 {c.live === 'local' ? 'talk-live talk-local' : c.live ? 'talk-live' : ''}" data-testid="slot-card" data-slot={c.slot || undefined} data-mode={c.mode || undefined} data-live={c.live}>
    <div class="flex min-h-9 items-center gap-1.5">
      {#if c.slot}<span class="shrink-0 text-xs font-semibold uppercase tracking-wide text-muted">{tsName(c.slot)}</span>{/if}
      <button type="button" class="inline-flex min-h-9 min-w-0 items-center gap-1 rounded border border-transparent px-1.5 text-base font-semibold hover:border-line hover:bg-surface-2 focus-visible:border-accent focus-visible:outline-none disabled:opacity-60 {c.mode ? '' : 'text-muted'}"
        aria-haspopup="dialog" disabled={!!slotUi.busy} data-testid="slot-mode-pick" aria-label="{c.mode ? title : 'No mode'}{where}. Change the mode" onclick={() => openSwitch(c)}>
        <span class="truncate">{c.mode ? title : split ? 'Pick a mode' : 'No mode active'}</span><ChevronDown size={16} class="shrink-0 text-muted" aria-hidden="true" />
      </button>
      <span class="ml-auto flex shrink-0 items-center gap-1.5">
        {#if timer}<span class="font-mono text-sm font-semibold tabular-nums {c.local ? 'text-accent' : 'text-danger'}" data-testid="slot-timer" aria-label="Call time {timer}">{timer}</span>{/if}
        {#if c.mode}<span class="size-2.5 shrink-0 rounded-full {dot}" role="img" aria-label={stateText(c.state) || 'Idle'} title={stateText(c.state) || 'Idle'} data-testid="slot-state" data-state={c.state}></span>{/if}
        {#if c.mode}<a class="btn btn-sm btn-icon !border-transparent !bg-transparent text-muted hover:text-fg" href={connectionHref(c.mode)} data-testid="slot-settings" aria-label="{title} settings" title="{title} settings"><SettingsIcon size={16} aria-hidden="true" /></a>{/if}
      </span>
    </div>
    {#if c.uses}
      <p class="py-1 text-sm text-muted" data-testid="slot-uses">{c.uses}</p>
    {:else if c.mode}
      <div class="flex items-center gap-2">
        <div class="min-w-0 flex-1 truncate text-lg leading-snug {c.mono ? '' : 'text-muted'}" data-testid="slot-card-target" title={c.others ? `${c.head} ${c.name} · ${c.others}` : undefined}><span class="{c.mono ? 'font-mono font-semibold' : ''}">{c.head}</span>{#if c.name}<span class="ml-2 text-base {c.mono ? 'text-muted' : ''}">{c.name}</span>{/if}{#if c.others}<span class="ml-2 hidden text-xs text-muted sm:inline">{c.others}</span>{/if}{#if c.listening}<span class="ml-2 text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
        {#if c.badge}<span class="badge shrink-0 whitespace-nowrap" data-testid="slot-badge">{c.badge}</span>{/if}
        {#if c.unlink}<button type="button" class="btn btn-sm btn-icon shrink-0 !border-transparent !bg-transparent text-muted hover:!bg-danger/10 hover:text-danger focus-visible:text-danger" disabled={!!slotUi.busy} data-testid="slot-unlink" title={c.unlink.label} aria-label="{c.unlink.label}{where}" onclick={c.unlink.fn}><X size={16} aria-hidden="true" /></button>{/if}
        {#if c.reconnect}{@const rc = c.reconnect}<button type="button" class="btn btn-sm shrink-0 text-muted hover:text-fg" disabled={!!slotUi.busy} data-testid="slot-reconnect" title="Reconnect{where} to {rc.t.id}" aria-label="Reconnect{where} to {rc.t.id}" onclick={rc.fn}><RotateCw size={12} aria-hidden="true" />Reconnect</button>{/if}
      </div>
      {@const lastText = c.slot ? slotLastText(halves[c.slot - 1], clock.now) : ''}
      <div class="flex items-center gap-1.5 text-sm" data-testid="slot-talker" data-live={c.live} aria-live="polite">
        <Mic size={14} class="shrink-0 {c.live ? (c.local || c.localTx ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
        {#if c.localTx}<span class="min-w-0 truncate" data-testid="local-tx"><b>Local station</b> · sending to {modeTitle(c.mode, app.modes)}</span>
        {:else if c.talker}{@const t = c.talker}<span class="min-w-0 truncate"><CallerButton get={c.get!}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}</span>
        {:else if c.now}{@const n = c.now}<span class="min-w-0 truncate"><CallerButton get={followNow(n, false)}><b class="font-mono">{who(n)}</b></CallerButton>{#if noModeNote(n)}{' · '}<span class="text-muted" data-testid="talker-note">{noModeNote(n)}</span>{/if}</span>
        {:else}<span class="min-w-0 truncate text-muted">Nobody is talking{#if lastText}<span data-testid="slot-last">{' · '}{lastText}</span>{/if}</span>{/if}
      </div>
      {#if c.tx}<p class="break-words text-xs {c.tx.warn ? 'text-warn' : 'text-muted'}" data-testid="tx-target" data-warn={c.tx.warn}>{c.tx.text}</p>{/if}
    {:else if split}
      <p class="text-sm text-muted">Nothing runs on {tsName(c.slot)}.</p>
    {:else}
      <p class="text-sm text-muted" data-testid="slot-empty">The radio is idle. Pick a mode to operate.</p>
    {/if}
    {#if !c.uses}
    <div class="flex flex-wrap gap-1.5 pt-1" data-testid="slot-favorites">
      {#each c.favs.slice(0, FAV_CAP) as f (f.id)}
        {@const on = !!c.cur && rowIsTarget(f.target, c.cur, c.mode === 'm17')}
        <button type="button" class="btn btn-sm max-w-full truncate {on ? '!border-accent text-accent' : ''}" disabled={!!slotUi.busy} title="Connect {modeTitle(f.mode, app.modes)} to {f.target}" aria-pressed={on} aria-current={on ? 'true' : undefined} onclick={() => (split ? tap(f) : doTap(f))}>{#if on}<span class="size-1.5 shrink-0 rounded-full bg-accent" aria-hidden="true"></span>{/if}<span class="truncate">{f.label || f.target}</span></button>
      {/each}
      {#if c.favs.length > FAV_CAP}<button type="button" class="btn btn-sm text-muted" data-testid="slot-more-favs" onclick={() => openPanel(c.mode, c.slot)}>+{c.favs.length - FAV_CAP} more</button>{/if}
      {#if c.mode}
        <button type="button" class="btn btn-sm min-w-11 border-dashed text-muted hover:text-fg" aria-haspopup="dialog" data-testid="slot-more" aria-label="{title} controls{where}: connect, targets, favorites" title="{title} controls" onclick={() => openPanel(c.mode, c.slot)}><Plus size={15} aria-hidden="true" />{#if !c.favs.length}<span>Connect</span>{/if}</button>
      {:else}
        <button type="button" class="btn btn-sm btn-accent-outline" data-testid="slot-pick-mode" onclick={() => openSwitch(c)}>Pick a mode</button>
      {/if}
    </div>
    {/if}
  </div>
  {/each}
</div>
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? ''} options={slotUi.pickOptions} onpick={(n) => slotUi.pickFav && doTap(slotUi.pickFav, n)} />
<ModeSwitchSheet bind:open={switchOpen} slot={switchSlot} current={switchCur} />
<Dialog bind:open={panelOpen} title={panelTitle} sheet wide testid="mode-sheet">
  {#snippet header()}
    {#if panelMode}<a class="btn btn-icon min-h-11 min-w-11 border-transparent text-muted hover:text-fg" href={connectionHref(panelMode)} data-testid="mode-sheet-settings" aria-label="{modeTitle(panelMode, app.modes)} settings" title="Settings" onclick={() => (panelOpen = false)}><SettingsIcon size={18} aria-hidden="true" /></a>{/if}
  {/snippet}
  {#key panelMode + panelSlot}<ModePanel mode={panelMode} slot={panelSlot} />{/key}
</Dialog>
{/if}
