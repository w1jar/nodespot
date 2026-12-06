<script lang="ts">
  // The slot cards of a duplex DMR hat: one card per slot (TS1, TS2) with its mode, state, target (or BrandMeister statics), talker, mode picker and favorites.
  // Split: each slot runs its own mode and the picker changes one slot. Duplex: one mode on both slots; both cards show it, each with its own talkgroup,
  // talker and Disconnect, and the picker changes the mode for both slots. Used by the Dashboard and the top of the Modes page.
  // Actions, busy and the slot picker dialog live in lib/slotactions.svelte.ts.
  import { app } from '../lib/store.svelte';
  import { modeTitle, perSlotActive, pickerModes, slotLocal, slotViews, stateText, targetTag, targetText } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { canReconnect, modeStatics, slotLine, staticsKnown } from '../lib/tglist';
  import { duplexFavorites, isDuplexHat, isSplit, modeOnSlot, singleModeSlot, slotCards, splitFavorites, tsName, usesSlotText } from '../lib/hatsplit';
  import { settings } from '../lib/settings.svelte';
  import { followNow, followTalker } from '../lib/callsheet.svelte';
  import { who, noModeNote } from '../lib/nowcalling';
  import { pickMode, pickModeBoth, reconnectSlot, slotUi, tap, unlinkMode, unlinkSlot, doTap } from '../lib/slotactions.svelte';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import Unplug from '@lucide/svelte/icons/unplug';
  import type { Favorite, ModeInfo, ModeState, Talker, Target } from '../lib/types';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const duplex = $derived(isDuplexHat(node, app.modes));
  const FAV_CAP = 8;

  /** What one card shows. */
  interface Model {
    slot: 1 | 2; mode: string; state?: ModeState; info?: ModeInfo;
    /** The slot's line: a talkgroup, statics, a target or "Not connected"; muted when it is no target. */
    line?: string; mono: boolean; listening: boolean;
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
        return {
          slot: c.slot, mode: c.mode, state: st?.state, info: c.info,
          line: showLine ? bmLine.text : st?.target ? targetText(st.target) : 'No target', mono: showLine || !!st?.target, listening: !!showLine && bmLine.listening,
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
        const ln = known ? slotLine({ slot: 0, statics: staticTgs(slot), tuned: r?.target, last: v.last, state: st?.state }) : undefined;
        const sr = r ?? st?.slots?.find((x) => x.slot === slot);
        const shown = !!r || ln?.kind === 'statics';
        const reTarget = ln ? ln.reconnect : v.last && canReconnect(v.last, statics, slot) ? v.last : undefined;
        return {
          ...base, favs,
          line: shown ? (ln ? ln.text : targetText(r?.target)) : `Not connected${v.last ? ` · Last: ${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(v.last)}` : ''}`,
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
      return {
        ...base, favs,
        line: showSingle ? single.text : st?.target ? targetText(st.target) : 'No target', mono: showSingle || !!st?.target, listening: !!single?.listening,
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
  <div class="card space-y-1 px-3 py-2 {c.live === 'local' ? 'talk-live talk-local' : c.live ? 'talk-live' : ''}" data-testid="slot-card" data-slot={c.slot} data-live={c.live}>
    <div class="flex items-baseline gap-2">
      <span class="text-xs font-semibold uppercase tracking-wide text-muted">{tsName(c.slot)}</span>
      {#if c.mode}
        <a class="min-w-0 flex-1 truncate text-base font-semibold hover:underline" href="#/modes?mode={c.mode}">{modeTitle(c.mode, app.modes)}</a>
        <span class="badge {c.state === 'connected' ? 'text-ok' : c.state === 'error' ? 'text-danger' : 'text-warn'}">{stateText(c.state)}</span>
      {:else}
        <span class="min-w-0 flex-1 truncate text-base font-semibold text-muted" data-testid="slot-empty">No mode</span>
      {/if}
    </div>
    {#if c.uses}
      <p class="py-1 text-sm text-muted" data-testid="slot-uses">{c.uses}</p>
    {:else if c.mode}
      <div class="flex items-center gap-2">
        <div class="min-w-0 flex-1 truncate text-sm {c.mono ? 'font-mono' : 'text-muted'}" data-testid="slot-card-target">{c.line}{#if c.listening}<span class="ml-2 font-sans text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
        {#if c.unlink}<button type="button" class="btn btn-sm btn-bad-outline shrink-0" disabled={!!slotUi.busy} data-testid="slot-unlink" aria-label="{c.unlink.label} on {tsName(c.slot)}" onclick={c.unlink.fn}><Unplug size={12} aria-hidden="true" />{c.unlink.label}</button>{/if}
        {#if c.reconnect}{@const rc = c.reconnect}<button type="button" class="btn btn-sm shrink-0" disabled={!!slotUi.busy} data-testid="slot-reconnect" aria-label="Reconnect {tsName(c.slot)} to {rc.t.id}" onclick={rc.fn}>Reconnect</button>{/if}
      </div>
      <div class="flex items-center gap-1.5 py-1 text-sm" data-testid="slot-talker" data-live={c.live} aria-live="polite">
        <Mic size={14} class="shrink-0 {c.live ? (c.local ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
        {#if c.localTx}<span class="min-w-0 truncate" data-testid="local-tx"><b>Local station</b> · sending to {modeTitle(c.mode, app.modes)}</span>
        {:else if c.talker}{@const t = c.talker}<span class="min-w-0 truncate"><CallerButton get={c.get!}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}</span>
        {:else if c.now}{@const n = c.now}<span class="min-w-0 truncate"><CallerButton get={followNow(n, false)}><b class="font-mono">{who(n)}</b></CallerButton>{#if noModeNote(n)}{' · '}<span class="text-muted" data-testid="talker-note">{noModeNote(n)}</span>{/if}</span>
        {:else}<span class="text-muted">Nobody is talking</span>{/if}
      </div>
    {:else if split}
      <p class="text-sm text-muted">Nothing runs on {tsName(c.slot)}.</p>
    {:else}
      <p class="text-sm text-muted">Pick a mode to start.</p>
    {/if}
    <div class="flex items-center gap-2">
      <label class="sr-only" for="slot-pick-{c.slot}">Mode{split ? ` on ${tsName(c.slot)}` : ''}</label>
      {#if split}
        <select id="slot-pick-{c.slot}" class="input !min-h-9 py-1" disabled={!!slotUi.busy} value={c.mode} data-testid="slot-mode-pick" onchange={(e) => pickMode(c.slot, e.currentTarget.value, e.currentTarget, c.mode)}>
          {#if !c.mode}<option value="">Pick a mode</option>{:else}<option value="">None (stop {tsName(c.slot)})</option>{/if}
          {#each choices as m (m.name)}
            {@const other = modeOnSlot(node, c.slot === 1 ? 2 : 1) === m.name}
            <option value={m.name} disabled={other}>{m.title || modeTitle(m.name)}{other ? ` (on ${tsName(c.slot === 1 ? 2 : 1)})` : ''}</option>
          {/each}
        </select>
      {:else}
        <select id="slot-pick-{c.slot}" class="input !min-h-9 min-w-0 flex-1 py-1" disabled={!!slotUi.busy} value={c.mode} data-testid="slot-mode-pick" onchange={(e) => pickModeBoth(e.currentTarget.value, e.currentTarget, c.mode)}>
          {#if !c.mode}<option value="">Pick a mode</option>{:else}<option value="">None (stop the mode)</option>{/if}
          {#each choices as m (m.name)}
            <option value={m.name}>{m.title || modeTitle(m.name)}</option>
          {/each}
        </select>
        <span class="shrink-0 text-xs text-muted" data-testid="slot-both">(both slots)</span>
      {/if}
    </div>
    {#if c.favs.length}
      <div class="flex flex-wrap gap-1.5 pt-1" data-testid="slot-favorites">
        {#each c.favs.slice(0, FAV_CAP) as f (f.id)}
          <button type="button" class="btn btn-sm max-w-full truncate" disabled={!!slotUi.busy} title="Connect {modeTitle(f.mode, app.modes)} to {f.target}" onclick={() => (split ? tap(f) : doTap(f))}>{f.label || f.target}</button>
        {/each}
        {#if c.favs.length > FAV_CAP}<a class="btn btn-sm" href="#/modes?mode={c.mode}">+{c.favs.length - FAV_CAP} more</a>{/if}
      </div>
    {/if}
  </div>
  {/each}
</div>
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? ''} options={slotUi.pickOptions} onpick={(n) => slotUi.pickFav && doTap(slotUi.pickFav, n)} />
{/if}
