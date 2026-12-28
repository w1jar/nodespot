<script lang="ts">
  // Vocoders: which one this node uses (one menu, or one per timeslot while both timeslots are in use), this computer's vocoders, and "AMBE server only".
  // Two things are saved: the choice in station.advanced (only its own keys change) and the vocoders in the AMBE server (PUT /api/ambe).
  // A machine that is only an AMBE server has no node and so no choice; this is then also its main page.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { VOCODER_ADV_KEYS, withKeys } from '../../lib/audio';
  import {
    channels, choiceError, choiceKeys, choiceOf, chooseOne, chooseTwo, followList, localOptions, moveChoice, NONE, parseServer, SAME, sameKeys, sameSettings, savedKeys,
    SERVER, serverPage, settingsError, toRow, toSettings, usedBy, vocodersNeeded, withChannels, type Choice, type EncoderRow,
  } from '../../lib/ambe';
  import { AMBE_ONLY_CONFIRM } from '../../lib/ambetext';
  import { installVocoder, setUpVocoder, trackVocoder, vocoder } from '../../lib/vocoder.svelte';
  import { elapsedText, vocoderLastLine, vocoderStartMs, vocoderStep } from '../../lib/modes';
  import type { AmbeSettings, AmbeStatus, StationAdvanced } from '../../lib/types';
  import Confirm from '../Confirm.svelte';
  import SwitchRow from './SwitchRow.svelte';
  import SaveBar from './SaveBar.svelte';
  import VocoderList from './VocoderList.svelte';

  const ambeOnly = $derived(!!app.node?.ambeOnly);
  // Both timeslots are in use (Split, a duplex hat). Otherwise nothing here speaks of timeslots.
  const both = $derived(!ambeOnly && !!app.node?.vocoder?.twoSlots);

  let st = $state<AmbeStatus | null>(null), loadErr = $state('');
  // The vocoders: as saved, and as edited.
  let saved = $state<AmbeSettings | null>(null);
  let rows = $state<EncoderRow[]>([]), idle = $state(10);
  // The choice of the station: the keys as saved, and as edited.
  let adv = $state<StationAdvanced | null>(null), choice = $state<Choice>(choiceOf({}, []));
  // The vocoders as the editor got them, with its keys: what is saved is told by these, whatever the owner edits.
  let filled = $state.raw<EncoderRow[]>([]);
  const savedChoice = $derived(choiceOf(adv ?? {}, filled));
  // The node is to use something else once this is saved.
  const moves = $derived.by(() => {
    const c = choice, was = savedChoice;
    if (!adv) return false;
    return c.one !== was.one || c.two !== was.two || ((c.one === SERVER || c.two === SERVER) && c.host !== was.host)
      || (c.one === SERVER && c.port !== was.port) || (c.two === SERVER && c.port2 !== was.port2);
  });
  let busy = $state(false), error = $state(''), askOnly = $state(false), root = $state<HTMLElement>();
  // An answer asked for before the latest save is out of date.
  let generation = 0;

  const savedRows = $derived((saved?.encoders ?? []).map((e) => toRow(e)));
  const draft = $derived(toSettings(idle, rows));
  const listDirty = $derived(!!saved && !sameSettings(draft, saved));
  const choiceDirty = $derived.by(() => {
    if (ambeOnly || !adv) return false;
    const was = choiceOf(adv, rows);
    // A saved vocoder that is not there any more is no change of the owner's.
    if ((Object.keys(was) as (keyof Choice)[]).every((k) => was[k] === choice[k])) return !sameKeys(savedKeys(adv, rows), savedKeys(adv, savedRows));
    return !sameKeys(choiceKeys(choice, rows), savedKeys(adv, savedRows));
  });
  const dirty = $derived(listDirty || choiceDirty);
  const missing = $derived((listDirty ? settingsError(idle, rows) : '') || (choiceDirty ? choiceError(choice, rows, both) : ''));
  const changed = $derived([...(choiceDirty ? ['This node uses'] : []), ...(listDirty ? ['Vocoders'] : [])]);

  function fill(s: AmbeSettings) {
    const before = rows, edited = choiceDirty;
    rows = (s.encoders ?? []).map((e) => toRow(e)); idle = s.idle;
    filled = $state.snapshot(rows);
    if (edited) choice = moveChoice(choice, before, rows); else if (adv) choice = choiceOf(adv, rows);
  }
  /** Take a status. Edits that are not saved stay; `force` drops them. */
  function take(next: AmbeStatus, force = false) {
    const edited = !force && listDirty;
    st = next; loadErr = '';
    if (!next.settings) return;
    const differs = !saved || !sameSettings(next.settings, saved);
    if (force || (!edited && differs)) fill(next.settings);
    else if (edited) { const found = withChannels(rows, next.settings.encoders ?? []); if (found !== rows) setRows(found); }
    saved = next.settings;
  }
  async function poll() {
    const g = generation;
    try { const next = await api.ambe(); if (g === generation && !busy) take(next); } catch (e) { if (g === generation) { loadErr = e instanceof Error ? e.message : String(e); if (st) st = { ...st, running: false }; } }
  }
  $effect(() => {
    void poll();
    const t = setInterval(() => { if (!document.hidden && root?.offsetParent) void poll(); }, 3000);
    return () => clearInterval(t);
  });
  async function loadStation(keepEdits = false) {
    try {
      const a = (await api.station()).advanced ?? {};
      if (keepEdits && (choiceDirty || busy)) return;
      adv = a; choice = choiceOf(a, rows);
    } catch (e) { toastError(e); }
  }
  // A boolean: app.node is a new object with every status, and a reload would undo an unsaved choice.
  const hasNode = $derived(!!app.node && !app.node.ambeOnly);
  $effect(() => { if (hasNode) void loadStation(); });
  // The node went to another vocoder: perhaps chosen in another browser.
  const where = $derived(`${app.node?.vocoder?.where} ${app.node?.vocoder?.second?.where}`);
  let lastWhere = '';
  $effect(() => {
    const first = !lastWhere;
    if (where === lastWhere) return;
    lastWhere = where;
    if (!first) untrack(() => { if (hasNode && adv && !choiceDirty && !busy) void loadStation(true); });
  });
  $effect(() => trackVocoder());

  /** The list got a vocoder more or less: the menus follow. */
  function setRows(next: EncoderRow[]) {
    if (!ambeOnly && adv) choice = followList(choice, rows, next, both);
    rows = next;
  }

  /** "host:port" typed or pasted into the address goes to the two fields. */
  function split() {
    const p = parseServer(choice.host);
    if (!p.port) return;
    choice.host = p.host;
    if (choice.one === SERVER) choice.port = p.port; else choice.port2 = p.port;
  }

  async function save() {
    split();
    if (missing) return;
    busy = true; error = ''; generation++;
    try {
      const keys = choiceDirty ? choiceKeys(choice, rows) : null;
      if (listDirty) take(await api.saveAmbe($state.snapshot(draft)), true);
      if (keys) {
        const fresh = await api.station();
        await api.saveStation({ ...fresh, advanced: withKeys(fresh.advanced, keys, VOCODER_ADV_KEYS) });
        await loadStation();
      }
      if (!ambeOnly) await refreshNode();
      toast('Vocoder settings saved');
    } catch (e) { error = e instanceof Error ? e.message : String(e); } finally { busy = false; }
  }
  function discard() {
    error = '';
    if (adv) choice = choiceOf(adv, rows);
    if (saved) fill(saved);
    if (adv) choice = choiceOf(adv, rows);
  }
  async function setOnly(on: boolean) {
    busy = true; error = ''; generation++;
    try {
      take(await api.setAmbeOnly(on), true);
      adv = null;
      await refreshNode();
      toast(on ? 'This computer is now an AMBE server only' : 'This computer is a node again');
    } catch (e) { toastError(e); } finally { busy = false; }
  }

  // ---- The quick set-up: the software vocoders this node needs, and their install (the same job as the Dashboard's banner).
  const voc = $derived(vocoder.status);
  const installing = $derived(voc?.job === 'running');
  const v = $derived(ambeOnly ? undefined : app.node?.vocoder);
  // As edited: also right after the only vocoder was given to other computers.
  const none = $derived(!ambeOnly && !!st?.running && !!saved && !!adv && !choice.one);
  const notInstalled = $derived(!!st?.running && st.software === false && !!saved?.encoders?.some((r) => r.type === 'software'));
  // Both timeslots share one vocoder of this computer, and nobody said they should.
  const oneForTwo = $derived(both && !none && !!adv && !adv.vocoder2 && adv.vocoder !== 'server' && !!saved && channels((saved.encoders ?? []).filter((e) => !e.share)).length === 1);
  let now = $state(Date.now()), starting = $state(false);
  $effect(() => {
    if (!installing) return;
    now = Date.now();
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });
  async function quick() {
    starting = true; generation++;
    try {
      if (ambeOnly) await installVocoder(); else await setUpVocoder(dirty ? { settings: $state.snapshot(draft), keys: choiceKeys(choice, rows) } : undefined);
      take(await api.ambe(), true);
      if (!ambeOnly) await loadStation();
    } catch (e) { toastError(e); } finally { starting = false; }
  }

  // ---- What the node uses now, not what is chosen and not saved. Only for another AMBE server: this computer's vocoders have their status in the list.
  const nodeLines = $derived.by(() => {
    if (!v) return [];
    const two = both ? v.second : undefined;
    const one = { label: two ? 'Timeslot 1' : moves ? 'In use until you save' : 'AMBE server', kind: v.kind, e: { where: v.where, chip: v.chip, version: v.version, down: v.down } };
    return [one, ...(two ? [{ label: 'Timeslot 2', kind: two.kind, e: two }] : [])].filter((l, i) => l.kind === 'server' && (i && savedChoice.two !== SAME ? savedChoice.two : savedChoice.one) === SERVER);
  });
  let releasing = $state(false);
  async function release() {
    releasing = true;
    try { app.node = await api.releaseVocoder(); app.stateAt = Date.now(); } catch (e) { toastError(e); } finally { releasing = false; }
  }

  const remote1 = $derived(choice.one === SERVER), two = $derived(both && choice.one !== NONE), remote2 = $derived(two && choice.two === SERVER);
  const link = $derived(serverPage(choice.host, location));
  const here = $derived(localOptions(rows));
  const used = $derived(ambeOnly || !adv ? undefined : (r: EncoderRow) => {
    const was = filled.find((f) => f.key === r.key);
    return was ? usedBy(filled, was, savedChoice, both) : '';
  });
  // This computer's vocoders do nothing: the node uses another AMBE server, or none, and nothing is shared.
  const elsewhere = (c: Choice) => c.one === NONE || (c.one === SERVER && (!both || c.two === SERVER || c.two === SAME));
  const fold = $derived(!ambeOnly && !!adv && !!saved && !listDirty && elsewhere(choice) && elsewhere(savedChoice) && !rows.some((r) => r.share));
  let opened = $state(false);
  const noneText = $derived(rows.length ? 'Choose a vocoder' : 'No vocoder');
</script>

{#snippet noneLeft(id: string)}
  <div class="flex flex-wrap items-center gap-2 rounded border border-danger/60 bg-danger/5 px-3 py-2 text-sm" role="status" data-testid={id}>
    <span class="min-w-40 flex-1 text-danger">This node has no vocoder{rows.length ? ' of its own' : ''}.</span>
    <button type="button" class="btn btn-primary btn-sm" disabled={starting || busy || installing || !!settingsError(idle, rows)} onclick={quick}>Use software for this node</button>
    <button type="button" class="btn btn-sm" onclick={() => (choice = chooseOne(choice, NONE, rows, both))}>None needed</button>
  </div>
{/snippet}
{#snippet offer()}{@render noneLeft('vocoder-given')}{/snippet}

<div class="space-y-4" data-testid="vocoders" bind:this={root}>
  {#if !ambeOnly}
    <section class="card space-y-4 p-4" aria-label="This node uses" data-testid="vocoder-choice">
      <div>
        <h3 class="text-base font-semibold">This node uses</h3>
        <p class="mt-1 text-xs text-muted">Digital voice (DMR, YSF, NXDN) needs a vocoder: software, or a USB stick with a DVSI AMBE-3000 chip.</p>
      </div>
      {#if none}{@render noneLeft('vocoder-none')}{/if}
      <div class="grid gap-3 {two ? 'sm:grid-cols-2' : ''}">
        <div>
          <label class="label" for="voc-one">{two ? 'Vocoder for timeslot 1' : 'Vocoder'}</label>
          <select id="voc-one" class="input" disabled={!adv} value={choice.one} onchange={(e) => (choice = chooseOne(choice, e.currentTarget.value, rows, both))} data-testid="voc-one">
            {#if !choice.one}<option value="">{noneText}</option>{/if}
            {#each here as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
            <option value={SERVER}>Another AMBE server</option>
            <option value={NONE}>None</option>
          </select>
        </div>
        {#if two}
          <div>
            <label class="label" for="voc-two">Vocoder for timeslot 2</label>
            <select id="voc-two" class="input" disabled={!adv} value={choice.two} onchange={(e) => (choice = chooseTwo(choice, e.currentTarget.value))} data-testid="voc-two">
              {#if !choice.two}<option value="">{noneText}</option>{/if}
              <option value={SAME}>Same as timeslot 1</option>
              {#each here.filter((o) => o.value !== choice.one) as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
              <option value={SERVER}>Another AMBE server</option>
            </select>
          </div>
        {/if}
      </div>
      {#if remote1 || remote2}
        <div class="grid gap-3 sm:grid-cols-4">
          <div class="sm:col-span-2">
            <label class="label" for="voc-host">Address of the AMBE server</label>
            <input id="voc-host" class="input font-mono" bind:value={choice.host} onchange={split} placeholder="ambe.example.org" autocomplete="off" spellcheck="false" />
          </div>
          {#if remote1}
            <div>
              <label class="label" for="voc-port1">{both ? 'Port for timeslot 1' : 'Port'}</label>
              <input id="voc-port1" class="input font-mono" inputmode="numeric" bind:value={choice.port} placeholder="2460" autocomplete="off" />
            </div>
          {/if}
          {#if remote2}
            <div>
              <label class="label" for="voc-port2">Port for timeslot 2</label>
              <input id="voc-port2" class="input font-mono" inputmode="numeric" bind:value={choice.port2} autocomplete="off" />
            </div>
          {/if}
          {#if link}<p class="text-xs text-muted sm:col-span-4">Its settings are on its own page. <a class="text-accent underline" href={link} target="_blank" rel="noopener">Open nodespot on {choice.host.trim()}</a></p>{/if}
        </div>
      {/if}
      {#if nodeLines.length}
        {#if moves && both && v?.second}<p class="text-sm text-muted">In use until you save:</p>{/if}
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm" data-testid="vocoder-status">
          {#each nodeLines as l (l.label)}
            <dt class="text-muted">{l.label}</dt>
            <dd class="min-w-0 break-words">
              {#if l.e.down}<span class="text-warn">Not answering</span>{:else}{[l.e.chip, l.e.version].filter(Boolean).join(' ') || 'Not used yet'}{/if}
              {#if l.e.where}<span class="ml-1 font-mono text-xs text-muted">{l.e.where}</span>{/if}
            </dd>
          {/each}
        </dl>
      {/if}
      {#if both}
        {#if v?.pinnedSlot}
          <p class="flex flex-wrap items-center gap-2 text-sm">The vocoder is pinned to timeslot {v.pinnedSlot}. <button type="button" class="btn btn-sm" disabled={releasing} onclick={release}>Release</button></p>
        {:else if two && choice.two === SAME && choice.one}
          <div class="flex flex-wrap items-center gap-2 text-sm" data-testid="vocoder-shared">
            <p class="min-w-0 flex-1 text-xs text-muted">Both timeslots share one vocoder: it stays with the timeslot in use until released (15 minutes after the last use).</p>
            {#if oneForTwo}<button type="button" class="btn btn-sm" disabled={starting || dirty || installing} data-testid="vocoder-second" onclick={quick}>Add a second vocoder</button>{/if}
          </div>
        {/if}
      {/if}
      {#if choice.one === NONE}
        <p class="text-xs text-muted">Listen, the hat leveler and the cross-mode bridges do not work without a vocoder.</p>
      {:else if !remote1}
        <SwitchRow label="Never suggest installing a vocoder" checked={choice.noVocoder} disabled={!adv} testid="vc-novocoder" help="Hides the install prompts. Listen, the hat leveler and the cross-mode bridges still need a vocoder." onchange={(on) => (choice.noVocoder = on)} />
      {/if}
    </section>
  {/if}

  <details class="card p-4" aria-label="Vocoders of this computer" open={!fold || opened} data-testid="vocoders-here">
    <summary class="flex list-none flex-wrap items-baseline gap-x-3 [&::-webkit-details-marker]:hidden {fold ? 'cursor-pointer' : 'pointer-events-none'}" tabindex={fold ? 0 : -1} onclick={(e) => { e.preventDefault(); if (fold) opened = !opened; }}>
      <h3 class="text-base font-semibold">Vocoders of this computer</h3>
      {#if fold}<span class="text-sm text-muted">Not used</span><span class="ml-auto text-sm text-accent">{opened ? 'Hide' : 'Show'}</span>{/if}
    </summary>
    <div class="mt-4 space-y-4">
    {#if ambeOnly}<p class="text-sm text-muted">This computer is only an AMBE server: its radio and modes are off.</p>{/if}
    {#if st && !st.running}
      <p class="rounded border border-warn/50 bg-warn/10 p-3 text-sm" role="alert" data-testid="ambe-down">The AMBE server is not running. To see why, look at <span class="font-mono">journalctl -u nodespot-ambe</span>.</p>
    {:else if st && saved}
      {#if notInstalled || installing}
        <div class="flex flex-wrap items-center gap-2 rounded border border-warn/60 bg-warn/5 px-3 py-2 text-sm" role="status" data-testid="ambe-install">
          {#if installing}
            <span class="min-w-0 flex-1">Installing the software vocoder. This can take a few minutes. <span class="text-xs text-muted">{elapsedText(vocoderStartMs(voc, vocoder.firstSeen), now)} · {vocoderStep(voc?.jobLog)}</span></span>
          {:else}
            <span class="min-w-0 flex-1">The software vocoder is not installed.{#if voc?.job === 'failed'} The last install failed{vocoderLastLine(voc.jobLog) ? `: ${vocoderLastLine(voc.jobLog)}` : ''}.{/if}{#if voc && !voc.supported && voc.reason} {voc.reason}{/if}</span>
            {#if voc?.supported !== false}<button type="button" class="btn btn-primary btn-sm" disabled={starting || dirty} data-testid="ambe-install-button"onclick={quick}>Install</button>{/if}
          {/if}
        </div>
      {/if}
      <VocoderList bind:rows onlist={setRows} status={st.encoders ?? []} devices={st.devices ?? []} uses={st.uses ?? {}} mayFind={!!st.mayFind} {used} shareNew={ambeOnly} offer={none ? offer : undefined} />
      <details>
        <summary class="cursor-pointer text-xs text-muted">Advanced</summary>
        <div class="mt-2 max-w-60">
          <label class="label" for="amb-idle">Free a vocoder after (seconds)</label>
          <input id="amb-idle" class="input" type="number" min="1" max="3600" bind:value={idle} />
          <p class="mt-1 text-xs text-muted">How long a client must be quiet before another one gets its vocoder.</p>
        </div>
      </details>
    {:else if loadErr}<p class="text-sm text-danger" role="alert">{loadErr}</p>
    {:else}<p class="text-sm text-muted">Loading…</p>{/if}
    </div>
  </details>

  {#if st || ambeOnly || adv}
    <SaveBar {changed} {busy} error={error || missing} onsave={save} ondiscard={discard} testid="ambe-save" />
  {/if}

  <section class="card space-y-2 p-4" aria-label="AMBE server only" data-find="Use this computer only as an AMBE server">
    {#if ambeOnly}
      <p class="text-xs text-muted">Turns the radio and the modes on again.</p>
      <button type="button" class="btn" disabled={busy || dirty} data-testid="ambe-node-again" onclick={() => setOnly(false)}>Use this computer as a node again</button>
    {:else}
      <p class="text-xs text-muted">For a computer without a radio that only offers its vocoders to other nodes.</p>
      <button type="button" class="btn" disabled={busy || dirty} data-testid="ambe-only" onclick={() => (askOnly = true)}>Use this computer only as an AMBE server</button>
    {/if}
    {#if dirty}<p class="text-xs text-muted">Save or discard your changes first.</p>{/if}
  </section>
</div>
<Confirm bind:open={askOnly} title={AMBE_ONLY_CONFIRM.title} message={AMBE_ONLY_CONFIRM.message} confirmLabel={AMBE_ONLY_CONFIRM.label} onconfirm={() => setOnly(true)} />
