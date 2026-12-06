<script lang="ts">
  // The slot cards of a duplex DMR hat: one card per slot (TS1, TS2) with its mode, state, target (or BrandMeister statics), talker, mode picker and favorites.
  // Split: each slot runs its own mode and the picker changes one slot. Duplex: one mode on both slots; both cards show it, each with its own talkgroup,
  // talker and Disconnect, and no picker (the mode is changed on the Modes page). Used by the Dashboard and the top of the Modes page.
  // Actions, busy and the slot picker dialog live in lib/slotactions.svelte.ts.
  import { app, clock } from '../lib/store.svelte';
  import { effectiveSlot, modeTitle, perSlotActive, pickerModes, slotLocal, slotViews, stateText, targetTag, targetText } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { autoOnlyTgs, canReconnect, modeStatics, rowIsTarget, slotLine, staticsKnown, targetParts, type SlotLine } from '../lib/tglist';
  import { duplexFavorites, isDuplexHat, isSplit, modeOnSlot, singleModeSlot, slotCards, splitFavorites, tsName, usesSlotText } from '../lib/hatsplit';
  import { settings } from '../lib/settings.svelte';
  import { followNow, followTalker } from '../lib/callsheet.svelte';
  import { who, noModeNote, slotHalves, slotLastText } from '../lib/nowcalling';
  import { pickMode, reconnectSlot, slotUi, tap, unlinkMode, unlinkSlot, doTap } from '../lib/slotactions.svelte';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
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
    slot: 1 | 2; mode: string; state?: ModeState; info?: ModeInfo;
    /** The target line: "TG 91" (mono), its name, the state badge and the other statics; muted when it is no target ("Not connected", "No target"). */
    head?: string; name?: string; badge?: string; others?: string; mono: boolean; listening: boolean;
    /** The id of the target linked on this slot, for the highlighted favorite. */
    cur?: string;
    /** Duplex: the mode uses the other slot only. */
    uses?: string;
    unlink?: { label: string; fn: () => void }; reconnect?: { t: Target; fn: () => void };
    talker?: Talker; local: boolean; get?: ReturnType<typeof followTalker>;
    localTx: boolean; now?: NonNullable<typeof app.nowcalling>['current'];
    live?: 'local' | 'remote'; favs: Favorite[]; keep: string[];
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
  const parts = (mode: string, slot: number, t: Target | undefined, line: SlotLine | undefined, detail: string | undefined, auto: readonly number[]) => targetParts(t, { line, detail, auto, label: favLabel(mode, t, slot) });
  const halves = $derived(slotHalves(app.nowcalling));

  const models = $derived.by((): Model[] => {
    if (split) {
      return slotCards(node, app.modes).map((c) => {
        const st = c.status;
        const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
        const bmCard = c.mode === 'bm' && c.info?.connection === 'homebrew';
        const bmStatics = bmCard ? [...new Set(modeStatics(c.info, bmShared.st).map((x) => x.tg))].sort((a, b) => a - b) : [];
        const bmLine = bmCard && staticsKnown(c.info, bmShared.st) ? slotLine({ slot: 0, statics: bmStatics, auto: autoOnlyTgs(modeStatics(c.info, bmShared.st)), tuned: linked ? st?.target : undefined, last: c.info?.last, state: st?.state }) : undefined;
        const ours = [st?.talker, ...(st?.talkers ?? [])];
        const showLine = bmLine && bmLine.kind !== 'idle';
        const p = showLine && bmLine.kind === 'statics' ? { head: bmLine.text, name: '', badge: '', others: '' } : parts(c.mode, c.slot, st?.target, bmLine, st?.detail, bmCard ? autoOnlyTgs(modeStatics(c.info, bmShared.st)) : []);
        return {
          slot: c.slot, mode: c.mode, state: st?.state, info: c.info,
          head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, mono: !!p.head, listening: !!showLine && bmLine.listening, cur: linked ? st?.target?.id : undefined,
          ...(linked && (!bmLine || bmLine.disconnect) ? { unlink: { label: bmLine?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(c.slot) } } : {}),
          talker: st?.talker, local: st?.talker?.via === 'rf', get: st?.talker ? followTalker(st.talker, c.mode, false, () => ours) : undefined, localTx: false,
          live: st?.talker ? (st.talker.via === 'rf' ? 'local' : 'remote') : undefined,
          favs: c.mode ? splitFavorites(app.favorites, c.mode) : [], keep: c.mode ? [c.mode] : [],
        } satisfies Model;
      });
    }
    if (!duplex) return [];
    const st = node?.mode;
    const info = modeInfo;
    const perSlot = !!active && perSlotActive(info, st);
    const only = singleModeSlot(info);
    const views = perSlot ? slotViews(info, st) : [];
    const localTx = !!node?.radio.rxActive && !!active;
    return ([1, 2] as const).map((slot): Model => {
      const base = { slot, mode: active, state: active ? st?.state : undefined, info, mono: false, listening: false, local: false, localTx: false, favs: [], keep: active ? [active] : [] } satisfies Model;
      if (!active) return base;
      const favs = duplexFavorites(app.favorites, active, info, slot);
      if (perSlot) {
        const v = views[slot - 1];
        const r = v.linked;
        const ln = known ? slotLine({ slot: 0, statics: staticTgs(slot), auto: autoOnlyTgs(statics, slot), tuned: r?.target, last: v.last, state: st?.state }) : undefined;
        const sr = r ?? st?.slots?.find((x) => x.slot === slot);
        const shown = !!r || ln?.kind === 'statics';
        const reTarget = ln ? ln.reconnect : v.last && canReconnect(v.last, statics, slot) ? v.last : undefined;
        const p = shown ? (ln?.kind === 'statics' ? { head: ln.text, name: '', badge: '', others: '' } : parts(active, slot, r?.target, ln, r?.detail, autoOnlyTgs(statics, slot))) : { head: 'Not connected', name: v.last ? `Last: ${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(v.last)}` : '', badge: '', others: '' };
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
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), auto: autoOnlyTgs(statics), tuned: linked ? st?.target : undefined, last: info?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, name: '', badge: '', others: '' } : parts(active, slot, st?.target, single, st?.detail, autoOnlyTgs(statics));
      return {
        ...base, favs, head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, cur: linked ? st?.target?.id : undefined,
        mono: !!p.head, listening: !!single?.listening,
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : app.nowcalling?.current,
        live: localTx ? 'local' : t || app.nowcalling?.current ? 'remote' : undefined,
      };
    });
  });
</script>

{#if models.length}
<div class="grid grid-cols-1 gap-2 md:grid-cols-2" data-testid="slot-cards">
  {#each models as c (c.slot)}
  {@const choices = pickerModes(app.modes, settings.hiddenModes, c.keep)}
  {@const dot = c.state === 'connected' ? 'bg-ok' : c.state === 'connecting' || c.state === 'starting' ? 'bg-warn' : c.state === 'error' ? 'bg-danger' : 'bg-muted/60'}
  {@const selLabel = c.mode ? (choices.find((m) => m.name === c.mode)?.title || modeTitle(c.mode, app.modes)) : 'Pick a mode'}
  <div class="card space-y-1.5 px-3 py-2 {c.live === 'local' ? 'talk-live talk-local' : c.live ? 'talk-live' : ''}" data-testid="slot-card" data-slot={c.slot} data-live={c.live}>
    <div class="flex min-h-7 items-center gap-2">
      <span class="text-xs font-semibold uppercase tracking-wide text-muted">{tsName(c.slot)}</span>
      {#if split}
        <label class="sr-only" for="slot-pick-{c.slot}">Mode on {tsName(c.slot)}</label>
        <!-- A native select (keyboard and screen readers), drawn as text with a chevron. The hidden span gives the width of the shown choice. -->
        <div class="relative inline-grid min-w-0 max-w-full">
          <span class="invisible col-start-1 row-start-1 truncate whitespace-nowrap border border-transparent py-0.5 pl-1.5 pr-6 text-base font-semibold" aria-hidden="true">{selLabel}</span>
          <select id="slot-pick-{c.slot}" class="col-start-1 row-start-1 w-0 min-w-full cursor-pointer appearance-none truncate rounded border border-transparent bg-transparent py-0.5 pl-1.5 pr-6 text-base font-semibold text-fg transition-colors hover:border-line hover:bg-surface-2 focus-visible:border-accent focus-visible:bg-surface-2 focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-60 {c.mode ? '' : 'text-muted'} [&>option]:bg-surface [&>option]:text-fg" disabled={!!slotUi.busy} value={c.mode} data-testid="slot-mode-pick" onchange={(e) => pickMode(c.slot, e.currentTarget.value, e.currentTarget, c.mode)}>
            {#if !c.mode}<option value="">Pick a mode</option>{:else}<option value="">None (stop {tsName(c.slot)})</option>{/if}
            {#each choices as m (m.name)}
              {@const other = modeOnSlot(node, c.slot === 1 ? 2 : 1) === m.name}
              <option value={m.name} disabled={other}>{m.title || modeTitle(m.name)}{other ? ` (on ${tsName(c.slot === 1 ? 2 : 1)})` : ''}</option>
            {/each}
          </select>
          <ChevronDown size={14} class="pointer-events-none absolute right-1.5 top-1/2 -translate-y-1/2 text-muted" aria-hidden="true" />
        </div>
      {:else if c.mode}
        <a class="min-w-0 truncate text-base font-semibold hover:underline" href="#/modes?mode={c.mode}">{modeTitle(c.mode, app.modes)}</a>
      {:else}
        <span class="min-w-0 truncate text-base font-semibold text-muted" data-testid="slot-empty">No mode</span>
      {/if}
      {#if c.mode}<span class="ml-auto size-2.5 shrink-0 rounded-full {dot}" role="img" aria-label={stateText(c.state) || 'Idle'} title={stateText(c.state) || 'Idle'} data-testid="slot-state" data-state={c.state}></span>{/if}
    </div>
    {#if c.uses}
      <p class="py-1 text-sm text-muted" data-testid="slot-uses">{c.uses}</p>
    {:else if c.mode}
      <div class="flex items-center gap-2">
        <div class="min-w-0 flex-1 truncate text-lg leading-snug {c.mono ? '' : 'text-muted'}" data-testid="slot-card-target" title={c.others ? `${c.head} ${c.name} · ${c.others}` : undefined}><span class="{c.mono ? 'font-mono font-semibold' : ''}">{c.head}</span>{#if c.name}<span class="ml-2 text-base {c.mono ? 'text-muted' : ''}">{c.name}</span>{/if}{#if c.others}<span class="ml-2 hidden text-xs text-muted sm:inline">{c.others}</span>{/if}{#if c.listening}<span class="ml-2 text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
        {#if c.badge}<span class="badge shrink-0 whitespace-nowrap" data-testid="slot-badge">{c.badge}</span>{/if}
        {#if c.unlink}<button type="button" class="btn btn-sm btn-icon shrink-0 !border-transparent !bg-transparent text-muted hover:!bg-danger/10 hover:text-danger focus-visible:text-danger" disabled={!!slotUi.busy} data-testid="slot-unlink" title={c.unlink.label} aria-label={c.unlink.label} onclick={c.unlink.fn}><X size={16} aria-hidden="true" /></button>{/if}
        {#if c.reconnect}{@const rc = c.reconnect}<button type="button" class="btn btn-sm shrink-0 text-muted hover:text-fg" disabled={!!slotUi.busy} data-testid="slot-reconnect" title="Reconnect {tsName(c.slot)} to {rc.t.id}" aria-label="Reconnect {tsName(c.slot)} to {rc.t.id}" onclick={rc.fn}><RotateCw size={12} aria-hidden="true" />Reconnect</button>{/if}
      </div>
      {@const lastText = slotLastText(halves[c.slot - 1], clock.now)}
      <div class="flex items-center gap-1.5 text-sm" data-testid="slot-talker" data-live={c.live} aria-live="polite">
        <Mic size={14} class="shrink-0 {c.live ? (c.local ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
        {#if c.localTx}<span class="min-w-0 truncate" data-testid="local-tx"><b>Local station</b> · sending to {modeTitle(c.mode, app.modes)}</span>
        {:else if c.talker}{@const t = c.talker}<span class="min-w-0 truncate"><CallerButton get={c.get!}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}</span>
        {:else if c.now}{@const n = c.now}<span class="min-w-0 truncate"><CallerButton get={followNow(n, false)}><b class="font-mono">{who(n)}</b></CallerButton>{#if noModeNote(n)}{' · '}<span class="text-muted" data-testid="talker-note">{noModeNote(n)}</span>{/if}</span>
        {:else}<span class="min-w-0 truncate text-muted">Nobody is talking{#if lastText}<span data-testid="slot-last">{' · '}{lastText}</span>{/if}</span>{/if}
      </div>
    {:else if split}
      <p class="text-sm text-muted">Nothing runs on {tsName(c.slot)}.</p>
    {:else}
      <p class="text-sm text-muted">Pick a mode on the <a class="underline" href="#/modes">Modes page</a>.</p>
    {/if}
    {#if c.favs.length}
      <div class="flex flex-wrap gap-1.5 pt-1" data-testid="slot-favorites">
        {#each c.favs.slice(0, FAV_CAP) as f (f.id)}
          {@const on = !!c.cur && rowIsTarget(f.target, c.cur, c.mode === 'm17')}
          <button type="button" class="btn btn-sm max-w-full truncate {on ? '!border-accent text-accent' : ''}" disabled={!!slotUi.busy} title="Connect {modeTitle(f.mode, app.modes)} to {f.target}" aria-pressed={on} aria-current={on ? 'true' : undefined} onclick={() => (split ? tap(f) : doTap(f))}>{#if on}<span class="size-1.5 shrink-0 rounded-full bg-accent" aria-hidden="true"></span>{/if}<span class="truncate">{f.label || f.target}</span></button>
        {/each}
        {#if c.favs.length > FAV_CAP}<a class="btn btn-sm" href="#/modes?mode={c.mode}">+{c.favs.length - FAV_CAP} more</a>{/if}
      </div>
    {/if}
  </div>
  {/each}
</div>
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? ''} options={slotUi.pickOptions} onpick={(n) => slotUi.pickFav && doTap(slotUi.pickFav, n)} />
{/if}
