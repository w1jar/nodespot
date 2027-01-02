<script lang="ts">
  // Vocoders: the one question is what this node uses (software, a stick, an AMBE server, none). The list of this computer's vocoders, which its AMBE
  // server offers to other nodes too, follows from the answer and is only seen under Advanced.
  // Two things are saved: the choice in station.advanced (only its own keys change) and the list in the AMBE server (PUT /api/ambe).
  // A machine that is only an AMBE server has no node and so no choice: it says which vocoders to offer. This is then also its main page.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { VOCODER_ADV_KEYS, withKeys } from '../../lib/audio';
  import {
    addressForOthers, addSoftware, addStick, choiceError, choiceKeys, choiceOf, kindsOf, moveChoice, NONE, pick, pickSlot, portsOf, removeRow, SAME, sameAddress, sameKeys, sameSettings,
    savedKeys, SERVER, settingsError, shortServer, shownStation, SOFTWARE, statusOfAll, stickOptions, toRow, toSettings, undo, withChannels, type Choice, type EncoderRow, type Picked, type StickOption,
  } from '../../lib/ambe';
  import { AMBE_ONLY_CONFIRM } from '../../lib/ambetext';
  import { installVocoder, setUpVocoder, trackVocoder, vocoder } from '../../lib/vocoder.svelte';
  import { elapsedText, vocoderLastLine, vocoderStartMs, vocoderStep } from '../../lib/modes';
  import type { AmbeSettings, AmbeStatus, NodeVocoder, StationAdvanced } from '../../lib/types';
  import Confirm from '../Confirm.svelte';
  import SaveBar from './SaveBar.svelte';
  import VocoderAdvanced from './VocoderAdvanced.svelte';
  import VoiceRecord from './VoiceRecord.svelte';

  const ambeOnly = $derived(!!app.node?.ambeOnly);
  // Both timeslots are in use (Split, a duplex hat). Otherwise nothing here speaks of timeslots.
  const both = $derived(!ambeOnly && !!app.node?.vocoder?.twoSlots);

  let st = $state<AmbeStatus | null>(null), loadErr = $state('');
  // The list: as saved, and as edited.
  let saved = $state<AmbeSettings | null>(null);
  let rows = $state.raw<EncoderRow[]>([]), idle = $state(10);
  // The station's keys as saved, and the choice as edited.
  let raw = $state<StationAdvanced | null>(null), choice = $state<Choice>(choiceOf({}, []));
  // The list as the editor got it, with its keys: what is saved is told by these, whatever the owner edits.
  let filled = $state.raw<EncoderRow[]>([]);
  const adv = $derived(raw && shownStation(raw, filled, st?.software));
  const savedChoice = $derived(choiceOf(adv ?? {}, filled));
  let busy = $state(false), error = $state(''), askOnly = $state(false), root = $state<HTMLElement>();
  // An answer asked for before the latest save is out of date.
  let generation = 0;

  const draft = $derived(toSettings(idle, rows));
  const listDirty = $derived(!!saved && !sameSettings(draft, saved));
  const choiceDirty = $derived.by(() => {
    if (ambeOnly || !adv) return false;
    // A saved vocoder that is not there any more is no change of the owner's.
    if ((Object.keys(savedChoice) as (keyof Choice)[]).every((k) => savedChoice[k] === choice[k]) && !listDirty) return false;
    return !sameKeys(choiceKeys(choice, rows), savedKeys(adv, filled));
  });
  const dirty = $derived(listDirty || choiceDirty);
  const missing = $derived((listDirty ? settingsError(idle, rows) : '') || (choiceDirty ? choiceError(choice, rows, both) : ''));
  const changed = $derived(choiceDirty ? ['Vocoder'] : listDirty ? ['Vocoders'] : []);

  function fill(s: AmbeSettings) {
    const before = rows, edited = choiceDirty;
    rows = filled = (s.encoders ?? []).map((e) => toRow(e)); idle = s.idle;
    choice = edited ? moveChoice(choice, before, rows) : savedChoice;
  }
  /** Take a status. Edits that are not saved stay; `force` drops them. */
  function take(next: AmbeStatus, force = false) {
    const edited = !force && listDirty, unchanged = !choiceDirty;
    st = next; loadErr = '';
    if (!next.settings) return;
    if (force || (!edited && (!saved || !sameSettings(next.settings, saved)))) fill(next.settings);
    else if (edited) rows = withChannels(rows, next.settings.encoders ?? []);
    else if (unchanged) choice = savedChoice; // whether the software is installed can change what is shown (shownStation)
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
      raw = a; rows = undo(rows); choice = savedChoice;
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
    if (!first) untrack(() => { if (hasNode && raw && !choiceDirty && !busy) void loadStation(true); });
  });
  $effect(() => trackVocoder());

  const set = (p: Picked) => { rows = p.rows; choice = p.choice; };
  const kinds = $derived(kindsOf({ rows, choice })), savedKinds = $derived(kindsOf({ rows: filled, choice: savedChoice })), installed = $derived(!!st?.software);
  /** A timeslot's choice, or that of a node with one in use (0). Back at what is saved, all is as it was. */
  function choose(slot: Slot, to: string) {
    refused = undefined;
    const next = slot ? pickSlot({ rows, choice }, slot, to) : pick({ rows, choice }, to), now = kindsOf(next), base = undo(rows);
    const back = now[0] === savedKinds[0] && (!both || now[1] === savedKinds[1]) && base.length === filled.length;
    set(back ? { rows: base, choice: { ...savedChoice, server: next.choice.server || savedChoice.server, server2: next.choice.server2 || savedChoice.server2 } } : next);
    if (both && sameAddress(choice)) choice = { ...choice, server2: '' }; // left from before
  }
  // The other timeslot's address is not taken: the field goes back to what it had, and says why.
  let refused = $state<Slot>(), had = '';
  function entered(slot: Slot) {
    const k = slot === 2 ? 'server2' : 'server';
    if (!both || !sameAddress(choice)) { had = choice[k]; return; }
    choice = { ...choice, [k]: had };
    if (sameAddress(choice)) choice = { ...choice, [k]: '' };
    refused = slot;
  }

  async function save() {
    if (missing) return;
    busy = true; error = ''; generation++;
    try {
      const keys = choiceDirty ? choiceKeys(choice, rows) : null;
      if (listDirty) take(await api.saveAmbe(draft), true);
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
    error = ''; refused = undefined;
    if (saved) { rows = filled; idle = saved.idle; }
    choice = savedChoice;
  }
  async function setOnly(on: boolean) {
    busy = true; error = ''; generation++;
    try {
      take(await api.setAmbeOnly(on), true);
      raw = null;
      await refreshNode();
      toast(on ? 'This computer is now an AMBE server only' : 'This computer is a node again');
    } catch (e) { toastError(e); } finally { busy = false; }
  }

  // ---- The quick set-up: the software vocoders this node needs, and their install (the same job as the Dashboard's banner).
  const voc = $derived(vocoder.status);
  const installing = $derived(voc?.job === 'running');
  const v = $derived(ambeOnly ? undefined : app.node?.vocoder);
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
      if (ambeOnly) await installVocoder(); else await setUpVocoder(dirty ? { settings: draft, keys: choiceKeys(choice, rows) } : undefined);
      take(await api.ambe(), true);
      if (!ambeOnly) await loadStation();
    } catch (e) { toastError(e); } finally { starting = false; }
  }

  // ---- What the page shows.
  type Slot = 0 | 1 | 2;
  type Status = { text: string; tone: 'ok' | 'warn' | 'muted' } | undefined;
  const TONE = { ok: 'text-ok', warn: 'text-warn', muted: 'text-muted' } as const;
  const status = $derived(st?.encoders ?? []), devices = $derived(st?.devices ?? []), uses = $derived(st?.uses ?? {});
  const sticks = $derived(stickOptions(rows, devices, uses, status));
  const soft = $derived(rows.filter((r) => r.type === 'software'));
  const softStatus = $derived<Status>(installed ? statusOfAll(soft, status) : undefined);
  // An AMBE server's, as the node knows it: only while the saved one is shown.
  function serverStatus(slot: Slot): Status {
    const e: Pick<NodeVocoder, 'kind' | 'chip' | 'down'> | undefined = slot === 2 && choice.two !== SAME ? v?.second : v;
    if (choiceDirty || e?.kind !== 'server') return;
    if (e.down) return { text: 'Not answering', tone: 'warn' };
    return e.chip ? { text: `Connected, ${e.chip}`, tone: 'ok' } : { text: 'Not used yet', tone: 'muted' };
  }
  // Timeslot 2 has another channel of timeslot 1's stick to choose if there is one; else it can only share the stick.
  const spare = (s: StickOption) => !!s.row && portsOf(s.row).length > 1;
  const stick1 = $derived(sticks.find((s) => s.kind === kinds[0]));
  const host = location.hostname.replace(/^\[|\]$/g, '');
  const forOthers = $derived(st?.running ? addressForOthers(rows.filter((r) => !r.auto), adv ? choice : undefined, both, installed, host) : '');

  // Only an AMBE server: what it offers. What is turned on again is the row it was.
  function offer(on: boolean, is: (r: EncoderRow) => boolean, add: (l: EncoderRow[]) => EncoderRow[]) {
    const was = filled.filter(is), left = rows.filter((r) => !is(r));
    rows = !on ? left : was.length ? [...was, ...left].sort((a, b) => a.key - b.key) : add(left);
  }
  const offerAddress = (l: EncoderRow[]) => l.flatMap(portsOf).map((p) => shortServer(host, p)).join(', ');
</script>

{#snippet state(s: Status)}{#if s}<span class="shrink-0 text-sm {TONE[s.tone]} max-sm:w-full" data-testid="vocoder-status">{s.text}</span>{/if}{/snippet}
{#snippet option(slot: Slot, value: string, checked: boolean, label: string, help: string, s: Status, disabled = false)}
  <label class="flex flex-wrap items-start gap-x-3 p-3 {disabled ? 'opacity-60' : 'cursor-pointer'}">
    <input type="radio" class="mt-1" name="vocoder{slot}" {value} {checked} {disabled} onchange={() => choose(slot, value)} data-testid="vocoder-option" />
    <span class="min-w-0 flex-1"><span class="text-sm font-medium">{label}</span><span class="block text-xs text-muted">{help}</span></span>
    {@render state(s)}
  </label>
{/snippet}
{#snippet install()}
  {#if st?.software === false}
    <div class="flex flex-wrap items-center gap-2 px-3 pb-3 pl-10 text-sm" role="status" data-testid="ambe-install">
      {#if installing}
        <span class="min-w-0 flex-1">Installing. This can take a few minutes. <span class="text-xs text-muted">{elapsedText(vocoderStartMs(voc, vocoder.firstSeen), now)} · {vocoderStep(voc?.jobLog)}</span></span>
      {:else}
        <span class="min-w-0 flex-1 text-warn">Not installed.{#if voc?.job === 'failed'} The last install failed{vocoderLastLine(voc.jobLog) ? `: ${vocoderLastLine(voc.jobLog)}` : ''}.{/if}{#if voc && !voc.supported && voc.reason} {voc.reason}{/if}</span>
        {#if voc?.supported !== false}<button type="button" class="btn btn-primary btn-sm" disabled={starting || busy || !!settingsError(idle, rows) || (ambeOnly && dirty)} data-testid="ambe-install-button" onclick={quick}>Install</button>{/if}
      {/if}
    </div>
  {/if}
{/snippet}
{#snippet address(slot: Slot)}
  <div class="mt-auto w-full max-w-xs">
    <div class="flex items-baseline justify-between gap-2">
      <label class="label" for="voc-host{slot}">Its address</label>
      {#if refused === slot}<span class="text-xs text-danger" role="alert" data-testid="vocoder-refused">Timeslot {slot === 2 ? 1 : 2} already has that one</span>{/if}
    </div>
    <input id="voc-host{slot}" class="input font-mono" bind:value={() => (slot === 2 ? choice.server2 : choice.server), (a) => (choice = { ...choice, [slot === 2 ? 'server2' : 'server']: a })}
      onfocus={(e) => (had = e.currentTarget.value)} oninput={() => (refused = undefined)} onchange={() => entered(slot)} placeholder="ambeserver.local:2460" autocomplete="off" autocapitalize="off" spellcheck="false" />
  </div>
{/snippet}
<!-- What a node with one timeslot in use has (0), or one of its two timeslots. Both timeslots have the same rows (software, each stick, AMBE server,
     none), level with each other: the rows are those of the grid around them. Sharing is on the row of what is shared. -->
{#snippet options(slot: Slot)}
  {@const k = kinds[slot === 2 ? 1 : 0]}{@const shares = slot === 2 && k === SAME}{@const onServer = k === SERVER || (shares && kinds[0] === SERVER)}
  {@const share = slot === 2 && (stick1 ? !spare(stick1) || shares : shares && kinds[0] === SOFTWARE)}
  {#snippet sharing()}
    <div class="flex-1 rounded-md border {shares ? 'border-accent' : 'border-line'}">
      {@render option(slot, SAME, shares, stick1 ? 'Share the USB stick' : 'Share the software vocoder', 'The timeslot that uses it first has it until 15 minutes after its last call.', undefined)}
    </div>
  {/snippet}
  <div class="grid grid-rows-subgrid gap-2" style:grid-row="span {sticks.length + 3}" role="radiogroup" aria-label={slot ? `Vocoder for timeslot ${slot}` : 'Vocoder'}>
    <div class="flex flex-col gap-2">
      <div class="flex-1 rounded-md border {k === SOFTWARE ? 'border-accent' : 'border-line'}">
        {@render option(slot, SOFTWARE, k === SOFTWARE, 'Software', 'Runs on this computer.', k === SOFTWARE ? softStatus : undefined, !st?.running)}
        {#if k === SOFTWARE}{@render install()}{/if}
      </div>
      {#if share && !stick1}{@render sharing()}{/if}
    </div>
    {#each sticks as s (s.kind)}
      <div class="flex flex-col gap-2">
        {#if share && s === stick1}{@render sharing()}{/if}
        {#if slot !== 2 || s.kind !== kinds[0] || spare(s)}
          <div class="flex-1 rounded-md border {k === s.kind ? 'border-accent' : 'border-line'}">
            {@render option(slot, s.kind, k === s.kind, s.label, !s.here ? 'Not plugged in.' : slot === 2 && s.kind === kinds[0] ? 'Another channel of it.' : 'Plugged into this computer.', s.row && statusOfAll([s.row], status))}
          </div>
        {/if}
      </div>
    {/each}
    <div class="flex flex-col rounded-md border {onServer ? 'border-accent' : 'border-line'}">
      {@render option(slot, slot === 2 && kinds[0] === SERVER ? SAME : SERVER, onServer, 'AMBE server', 'The stick or software of another nodespot, or any other AMBE server.', onServer ? serverStatus(slot) : undefined)}
      {#if onServer}
        <div class="flex flex-1 flex-col gap-2 px-3 pb-3 pl-10">
          {#if slot === 2 && kinds[0] === SERVER}
            <select class="input max-w-xs" aria-label="AMBE server for timeslot 2" value={k} onchange={(e) => choose(2, e.currentTarget.value)} data-testid="vocoder-share">
              <option value={SAME}>Share timeslot 1's</option>
              <option value={SERVER}>Another one</option>
            </select>
          {/if}
          {#if !shares}{@render address(slot)}
          {:else}<p class="text-xs text-muted">The timeslot that uses it first has it until 15 minutes after its last call.</p>{/if}
        </div>
      {/if}
    </div>
    <div class="rounded-md border {k === NONE ? 'border-accent' : 'border-line'}">
      {@render option(slot, NONE, k === NONE, 'None', `No Listen, leveler or cross-mode bridges for DMR, YSF and NXDN${slot ? ' on this timeslot' : ''}.`, undefined)}
    </div>
  </div>
{/snippet}
{#snippet check(label: string, on: boolean, s: Status, l: EncoderRow[], help: string, set: (on: boolean) => void, disabled = false)}
  <label class="flex flex-wrap items-start gap-x-3 p-3 {disabled ? 'opacity-60' : 'cursor-pointer'}" data-testid="ambe-offer">
    <input type="checkbox" class="mt-1" checked={on} {disabled} onchange={(e) => set(e.currentTarget.checked)} />
    <span class="min-w-0 flex-1"><span class="text-sm font-medium">{label}</span><span class="block break-words text-xs text-muted">{#if on}Address: <span class="font-mono">{offerAddress(l)}</span>{:else}{help}{/if}</span></span>
    {#if on}{@render state(s)}{/if}
  </label>
{/snippet}

<div class="space-y-4" data-testid="vocoders" bind:this={root}>
  <section class="card space-y-3 p-4" aria-label="Vocoder" data-testid="vocoder-choice">
    <div>
      <h3 class="text-base font-semibold">{ambeOnly ? 'AMBE server' : 'Vocoder'}</h3>
      <p class="mt-1 text-xs text-muted">{ambeOnly ? 'This computer only offers its vocoders: its radio and modes are off. On a node, choose AMBE server and enter the address.' : 'DMR, YSF and NXDN voice needs one.'}</p>
    </div>
    {#if st && !st.running}
      <p class="rounded border border-warn/50 bg-warn/10 p-3 text-sm" role="alert" data-testid="ambe-down">The AMBE server of this computer is not running, and software and sticks need it. To see why, look at <span class="font-mono">journalctl -u nodespot-ambe</span>.</p>
    {:else if loadErr}<p class="text-sm text-danger" role="alert">{loadErr}</p>{/if}
    {#if !st || (!ambeOnly && !raw)}<p class="text-sm text-muted">Loading…</p>
    {:else if ambeOnly}
      {#if saved}
        <div class="space-y-2">
          {#each sticks as s (s.kind)}
            <div class="rounded-md border border-line">{@render check(s.label, !!s.row, s.row && statusOfAll([s.row], status), s.row ? [s.row] : [], s.here ? 'Plugged in' : 'Not plugged in', (on) => offer(on, (r) => r.type === 'stick' && r.device === s.device, (l) => addStick(l, s.device)))}</div>
          {/each}
          <div class="rounded-md border border-line">
            {@render check('Software', soft.length > 0, softStatus, soft, 'Runs on this computer', (on) => offer(on, (r) => r.type === 'software', (l) => addSoftware(addSoftware(l))))}
            {#if soft.length}{@render install()}{/if}
          </div>
        </div>
      {/if}
    {:else}
      {#if !kinds[0] && st.running}<p class="text-sm text-danger" role="status" data-testid="vocoder-none">{both ? 'Timeslot 1' : 'This node'} has no vocoder. Choose one.</p>{/if}
      {#if both}
        <div class="grid gap-x-4 gap-y-2 xl:grid-cols-2">
          {#each [1, 2] as const as slot (slot)}
            <section class="grid min-w-0 grid-rows-subgrid gap-2 {slot === 2 ? 'max-xl:mt-3' : ''}" style:grid-row="span {sticks.length + 4}" aria-label="Timeslot {slot}" data-testid="vocoder-ts{slot}"><h4 class="text-sm font-semibold">Timeslot {slot}</h4>{@render options(slot)}</section>
          {/each}
        </div>
      {:else}{@render options(0)}{/if}
      {#if forOthers}<p class="text-xs text-muted" data-testid="vocoder-address">Other nodes can use this one as their AMBE server: <span class="font-mono text-fg/80">{forOthers}</span></p>{/if}
    {/if}
    {#if hasNode || (st?.running && saved)}
      <details>
        <summary class="cursor-pointer text-xs text-muted">Advanced</summary>
        {#if st?.running && saved}<div class="mt-3"><VocoderAdvanced {rows} bind:idle {devices} {uses} {status} onrows={(l) => (rows = l)} onremove={(r) => set(removeRow({ rows, choice }, r.key))} /></div>{/if}
        {#if hasNode}<div class="mt-3"><VoiceRecord /></div>{/if}
      </details>
    {/if}
  </section>

  {#if st || ambeOnly || raw}
    <SaveBar {changed} {busy} error={error || missing} onsave={save} ondiscard={discard} testid="ambe-save" />
  {/if}

  <p class="text-xs text-muted" data-find="Use this computer only as an AMBE server">
    {#if ambeOnly}<button type="button" class="text-accent underline disabled:opacity-50" disabled={busy || dirty} data-testid="ambe-node-again" onclick={() => setOnly(false)}>Use this computer as a node again</button>
    {:else}No radio here? <button type="button" class="text-accent underline disabled:opacity-50" disabled={busy || dirty} data-testid="ambe-only" onclick={() => (askOnly = true)}>Use this computer only as an AMBE server</button>{/if}
  </p>
</div>
<Confirm bind:open={askOnly} title={AMBE_ONLY_CONFIRM.title} message={AMBE_ONLY_CONFIRM.message} confirmLabel={AMBE_ONLY_CONFIRM.label} onconfirm={() => setOnly(true)} />
