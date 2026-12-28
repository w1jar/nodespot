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
    addressForOthers, addSoftware, addStick, choiceError, choiceKeys, choiceOf, kindOf, moveChoice, NONE, parseServer, pick, pickTwo, portsOf, removeRow, SAME, sameKeys, sameSettings,
    savedKeys, SERVER, settingsError, shortServer, shownStation, SOFTWARE, statusOfAll, stickOptions, toRow, toSettings, twoByItself, undo, withChannels, type Choice, type EncoderRow, type Picked,
  } from '../../lib/ambe';
  import { AMBE_ONLY_CONFIRM } from '../../lib/ambetext';
  import { installVocoder, setUpVocoder, trackVocoder, vocoder } from '../../lib/vocoder.svelte';
  import { elapsedText, vocoderLastLine, vocoderStartMs, vocoderStep } from '../../lib/modes';
  import type { AmbeSettings, AmbeStatus, StationAdvanced } from '../../lib/types';
  import Confirm from '../Confirm.svelte';
  import SaveBar from './SaveBar.svelte';
  import VocoderAdvanced from './VocoderAdvanced.svelte';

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
  const kind = $derived(kindOf(rows, choice.one)), savedKind = $derived(kindOf(filled, savedChoice.one)), installed = $derived(!!st?.software);
  /** Back at what is saved, all is as it was. */
  function choose(to: string) {
    const base = undo(rows);
    if (to === savedKind && base.length === filled.length) set({ rows: base, choice: savedChoice });
    else set(pick({ rows, choice }, to, both, installed));
  }

  /** The address and the port in one field: "hotspot01", "hotspot01:2462". Timeslot 1's port, or that of timeslot 2 if only this one is there. */
  const remote1 = $derived(choice.one === SERVER), remote2 = $derived(both && choice.one !== NONE && choice.two === SERVER);
  const address = $derived(shortServer(choice.host, remote1 ? choice.port : choice.port2));
  let typed = $state<string>(); // while it is being typed, as it is typed
  function setAddress(text: string) {
    typed = text;
    const p = parseServer(text), port = p.port || '2460';
    choice = { ...choice, host: p.host, ...(remote1 ? { port } : { port2: port }) };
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
    error = '';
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

  let releasing = $state(false);
  async function release() {
    releasing = true;
    try { app.node = await api.releaseVocoder(); app.stateAt = Date.now(); } catch (e) { toastError(e); } finally { releasing = false; }
  }

  // ---- What the page shows.
  type Status = { text: string; tone: 'ok' | 'warn' | 'muted' } | undefined;
  const TONE = { ok: 'text-ok', warn: 'text-warn', muted: 'text-muted' } as const;
  const status = $derived(st?.encoders ?? []), devices = $derived(st?.devices ?? []), uses = $derived(st?.uses ?? {});
  const sticks = $derived(stickOptions(rows, devices, uses, status));
  const soft = $derived(rows.filter((r) => r.type === 'software'));
  const softStatus = $derived<Status>(installed ? statusOfAll(soft, status) : undefined);
  // The AMBE server's, as the node knows it: only while the saved one is shown.
  const serverStatus = $derived.by<Status>(() => {
    const mine = !v || choiceDirty ? [] : [v, ...(both && v.second ? [v.second] : [])].filter((e) => e.kind === 'server');
    if (!mine.length) return;
    if (mine.some((e) => e.down)) return { text: 'Not answering', tone: 'warn' };
    const chip = mine.find((e) => e.chip)?.chip;
    return chip ? { text: `Connected, ${chip}`, tone: 'ok' } : { text: 'Not used yet', tone: 'muted' };
  });
  const showTwo = $derived(both && !!choice.one && choice.one !== NONE && !twoByItself(rows, choice));
  const kind2 = $derived(kindOf(rows, choice.two));
  // Another channel of a stick counts as another vocoder, the same one does not.
  const sticks2 = $derived(sticks.filter((s) => s.kind !== kind || (s.row && portsOf(s.row).length > 1)));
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
{#snippet option(value: string, label: string, help: string, s: Status, disabled = false)}
  <label class="flex flex-wrap items-start gap-x-3 p-3 {disabled ? 'opacity-60' : 'cursor-pointer'}">
    <input type="radio" class="mt-1" name="vocoder" {value} checked={kind === value} {disabled} onchange={() => choose(value)} data-testid="vocoder-option" />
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
{#snippet timeslot2()}
  <div class="max-w-md space-y-2 px-3 pb-3 pl-10" data-testid="vocoder-two">
    <div>
      <label class="label" for="voc-two">One vocoder works for one call at a time. For timeslot 2, use</label>
      <select id="voc-two" class="input" value={kind2} onchange={(e) => set(pickTwo({ rows, choice }, e.currentTarget.value))}>
        {#if !kind2}<option value="">Choose a vocoder</option>{/if}
        <option value={SAME}>The same one</option>
        {#if st?.running}
          <option value={SOFTWARE}>{kind === SOFTWARE ? 'A second software vocoder' : 'Software'}</option>
          {#each sticks2 as s (s.kind)}<option value={s.kind}>{s.label}{s.kind === kind ? ', another channel' : ''}</option>{/each}
        {/if}
        <option value={SERVER}>{remote1 ? 'Another port of the AMBE server' : 'AMBE server'}</option>
      </select>
    </div>
    {#if remote2 && remote1}
      <div class="w-32"><label class="label" for="voc-port2">Its port</label><input id="voc-port2" class="input font-mono" inputmode="numeric" bind:value={choice.port2} autocomplete="off" /></div>
    {:else if remote2}{@render server()}{/if}
    {#if v?.pinnedSlot && !choiceDirty}
      <p class="flex flex-wrap items-center gap-2 text-sm">Timeslot {v.pinnedSlot} has it now. <button type="button" class="btn btn-sm" disabled={releasing} onclick={release}>Release</button></p>
    {:else if choice.two === SAME}
      <p class="text-xs text-muted" data-testid="vocoder-shared">It stays with the timeslot in use until 15 minutes after the last call.</p>
    {/if}
  </div>
{/snippet}
{#snippet server()}
  <div class="max-w-xs">
    <label class="label" for="voc-host">Its address</label>
    <input id="voc-host" class="input font-mono" value={typed ?? address} oninput={(e) => setAddress(e.currentTarget.value)} onblur={() => (typed = undefined)} placeholder="hotspot.local" autocomplete="off" autocapitalize="off" spellcheck="false" />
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
      {#if !kind && st.running}<p class="text-sm text-danger" role="status" data-testid="vocoder-none">This node has no vocoder. Choose one.</p>{/if}
      <div class="space-y-2" role="radiogroup" aria-label="Vocoder">
        <div class="rounded-md border {kind === SOFTWARE ? 'border-accent' : 'border-line'}">
          {@render option(SOFTWARE, 'Software', 'Runs on this computer.', kind === SOFTWARE ? softStatus : undefined, !st.running)}
          {#if kind === SOFTWARE}{@render install()}{#if showTwo}{@render timeslot2()}{/if}{/if}
        </div>
        {#each sticks as s (s.kind)}
          <div class="rounded-md border {kind === s.kind ? 'border-accent' : 'border-line'}">
            {@render option(s.kind, s.label, s.here ? 'Plugged into this computer.' : 'Not plugged in.', s.row && statusOfAll([s.row], status))}
            {#if kind === s.kind && showTwo}{@render timeslot2()}{/if}
          </div>
        {/each}
        <div class="rounded-md border {kind === SERVER ? 'border-accent' : 'border-line'}">
          {@render option(SERVER, 'AMBE server', 'The stick or software of another nodespot, or any other AMBE server.', kind === SERVER ? serverStatus : undefined)}
          {#if kind === SERVER}<div class="px-3 pb-3 pl-10">{@render server()}</div>{#if showTwo}{@render timeslot2()}{/if}{/if}
        </div>
        <div class="rounded-md border {kind === NONE ? 'border-accent' : 'border-line'}">
          {@render option(NONE, 'None', 'No Listen, leveler or cross-mode bridges for DMR, YSF and NXDN.', undefined)}
        </div>
      </div>
      {#if forOthers}<p class="text-xs text-muted" data-testid="vocoder-address">Other nodes can use this one as their AMBE server: <span class="font-mono text-fg/80">{forOthers}</span></p>{/if}
    {/if}
    {#if st?.running && saved}
      <details>
        <summary class="cursor-pointer text-xs text-muted">Advanced</summary>
        <div class="mt-3"><VocoderAdvanced {rows} bind:idle {devices} {uses} {status} onrows={(l) => (rows = l)} onremove={(r) => set(removeRow({ rows, choice }, r.key))} /></div>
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
