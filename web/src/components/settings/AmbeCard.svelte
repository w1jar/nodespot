<script lang="ts">
  // AMBE: where the node's AMBE voice is coded (this computer's encoders or another AMBE server), this computer's encoders, and "AMBE server only".
  // Two things are saved: the choice in station.advanced (only its own keys change) and the encoders in the AMBE server (PUT /api/ambe).
  // A machine that is only an AMBE server has no node and so no choice; this card is then also its main page.
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { VOCODER_ADV_KEYS, withKeys } from '../../lib/audio';
  import {
    channels, choiceError, choiceKeys, choiceOf, chooseKind, parseServer, sameChoice, sameSettings, serverPage, settingsError, toRow, toSettings,
    type Choice, type EncoderRow,
  } from '../../lib/ambe';
  import { AMBE_ONLY_CONFIRM } from '../../lib/ambetext';
  import { installVocoder, trackVocoder, vocoder } from '../../lib/vocoder.svelte';
  import { elapsedText, vocoderLastLine, vocoderStartMs, vocoderStep } from '../../lib/modes';
  import type { AmbeSettings, AmbeStatus } from '../../lib/types';
  import Confirm from '../Confirm.svelte';
  import SwitchRow from './SwitchRow.svelte';
  import SaveBar from './SaveBar.svelte';
  import AmbeEncoders from './AmbeEncoders.svelte';

  const ambeOnly = $derived(!!app.node?.ambeOnly);

  let st = $state<AmbeStatus | null>(null), loadErr = $state('');
  // The encoders: as saved, and as edited.
  let saved = $state<AmbeSettings | null>(null);
  let rows = $state<EncoderRow[]>([]), share = $state(false), idle = $state(10);
  // The choice of the station: as saved, and as edited.
  let savedChoice = $state<Choice | null>(null), choice = $state<Choice>(choiceOf({}));
  let busy = $state(false), error = $state(''), askOnly = $state(false), root = $state<HTMLElement>();
  // An answer asked for before the latest save is out of date.
  let generation = 0;

  const draft = $derived(toSettings(share, idle, rows));
  const encodersDirty = $derived(!!saved && !sameSettings(draft, saved));
  const choiceDirty = $derived(!ambeOnly && !!savedChoice && !sameChoice(choice, savedChoice));
  const dirty = $derived(encodersDirty || choiceDirty);
  const local = $derived(ambeOnly || choice.kind !== 'server');
  const missing = $derived((encodersDirty ? settingsError(idle, rows) : '') || (choiceDirty ? choiceError(choice) : ''));
  const changed = $derived([...(choiceDirty ? ['Encoders'] : []), ...(encodersDirty ? ['Encoder settings'] : [])]);

  function fill(s: AmbeSettings) {
    rows = (s.encoders ?? []).map((e) => toRow(e));
    share = s.share; idle = s.idle;
  }
  /** Take a status. Edits that are not saved stay; `force` drops them. */
  function take(next: AmbeStatus, force = false) {
    const edited = !force && encodersDirty;
    st = next; loadErr = '';
    if (!next.settings) return;
    const differs = !saved || !sameSettings(next.settings, saved);
    saved = next.settings;
    if (force || (!edited && differs)) fill(next.settings);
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
  async function loadStation() {
    try { const s = await api.station(); savedChoice = choiceOf(s.advanced); choice = { ...savedChoice }; } catch (e) { toastError(e); }
  }
  // A boolean: app.node is a new object with every status, and a reload would undo an unsaved choice.
  const hasNode = $derived(!!app.node && !app.node.ambeOnly);
  $effect(() => { if (hasNode) void loadStation(); });
  $effect(() => trackVocoder());

  /** "host:port" typed or pasted into the address goes to the two fields. */
  function split() {
    const p = parseServer(choice.host);
    if (p.port) { choice.host = p.host; choice.port = p.port; }
  }

  async function save() {
    split();
    if (missing) return;
    busy = true; error = ''; generation++;
    try {
      if (encodersDirty) take(await api.saveAmbe($state.snapshot(draft)), true);
      if (choiceDirty) {
        const fresh = await api.station();
        await api.saveStation({ ...fresh, advanced: withKeys(fresh.advanced, choiceKeys(choice), VOCODER_ADV_KEYS) });
        await loadStation();
      }
      if (!ambeOnly) await refreshNode();
      toast('AMBE settings saved');
    } catch (e) { error = e instanceof Error ? e.message : String(e); } finally { busy = false; }
  }
  function discard() {
    error = '';
    if (saved) fill(saved);
    if (savedChoice) choice = { ...savedChoice };
  }
  async function setOnly(on: boolean) {
    busy = true; error = ''; generation++;
    try {
      take(await api.setAmbeOnly(on), true);
      savedChoice = null;
      await refreshNode();
      toast(on ? 'This computer is now an AMBE server only' : 'This computer is a node again');
    } catch (e) { toastError(e); } finally { busy = false; }
  }

  // ---- The software vocoder: installed with the same job as the Dashboard's banner.
  const voc = $derived(vocoder.status);
  const installing = $derived(voc?.job === 'running');
  const needInstall = $derived(!!st?.running && st.software === false && rows.some((r) => r.type === 'software'));
  let now = $state(Date.now()), starting = $state(false);
  $effect(() => {
    if (!installing) return;
    now = Date.now();
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });
  async function install() {
    starting = true;
    try { await installVocoder(); } catch (e) { toastError(e); } finally { starting = false; }
  }

  // ---- What the node uses now. Only for another AMBE server: this computer's encoders have their status in the list. The node opens the second
  // encoder only while both timeslots are in use (Split or a duplex hat).
  const v = $derived(ambeOnly ? undefined : app.node?.vocoder);
  const nodeLines = $derived.by(() => {
    if (v?.kind !== 'server') return [];
    const one = { label: v.second ? 'Timeslot 1' : 'Encoder', e: { where: v.where, chip: v.chip, version: v.version, down: v.down } };
    return v.second ? [one, { label: 'Timeslot 2', e: v.second }] : [one];
  });
  let releasing = $state(false);
  async function release() {
    releasing = true;
    try { app.node = await api.releaseVocoder(); app.stateAt = Date.now(); } catch (e) { toastError(e); } finally { releasing = false; }
  }

  const link = $derived(serverPage(choice.host, location));
  const ports = $derived(saved ? channels(saved.encoders ?? []) : []);
  // As saved: one encoder for both timeslots.
  const shared = $derived(savedChoice?.kind === 'server' ? !savedChoice.port2 : ports.length === 1);
  const CHOICES: { v: Choice['kind']; label: string }[] = [{ v: '', label: 'This computer' }, { v: 'server', label: 'Another AMBE server' }];
</script>

<section class="card mt-4 space-y-4 p-4" aria-label="AMBE" data-testid="ambe-card" bind:this={root}>
  <div class="flex flex-wrap items-center gap-2">
    <h2 class="text-base font-semibold">AMBE</h2>
    <span class="badge">Experimental</span>
    {#if dirty}<span class="badge" role="status">Unsaved changes</span>{/if}
  </div>
  {#if ambeOnly}
    <p class="text-sm text-muted">This computer is only an AMBE server: its radio and modes are off.{#if st?.running && st.settings?.share && ports.length}{' '}Other nodes use it with the address <span class="font-mono text-fg">{location.hostname}</span>, port <span class="font-mono text-fg">{ports[0]}</span>{#if ports[1]}{' '}for timeslot 1 and <span class="font-mono text-fg">{ports[1]}</span> for timeslot 2{/if}.{/if}</p>
  {:else}
    <p class="text-xs text-muted">Digital voice (DMR, YSF, NXDN) needs an AMBE encoder: software, or a USB stick with a DVSI AMBE-3000 chip.</p>
    <fieldset class="space-y-2" disabled={!savedChoice}>
      <legend class="text-sm font-medium">Encoders</legend>
      {#each CHOICES as c (c.v)}
        <label class="flex cursor-pointer items-center gap-2 text-sm"><input type="radio" name="amb-kind" class="size-4 accent-[var(--accent)]" checked={choice.kind === c.v} onchange={() => savedChoice && (choice = chooseKind(choice, c.v, savedChoice))} data-testid="amb-kind-{c.v || 'here'}" />{c.label}</label>
      {/each}
    </fieldset>
  {/if}

  {#if !local}
    <div class="space-y-3">
      <div>
        <label class="label" for="amb-host">Address</label>
        <input id="amb-host" class="input font-mono" bind:value={choice.host} onchange={split} placeholder="ambe.example.org" autocomplete="off" spellcheck="false" />
        {#if link}<p class="mt-1 text-xs text-muted">Its settings are on its own page. <a class="text-accent underline" href={link} target="_blank" rel="noopener">Open nodespot on {choice.host.trim()}</a></p>{/if}
      </div>
      <div class="grid gap-3 sm:grid-cols-2">
        <div>
          <label class="label" for="amb-port1">Port for timeslot 1</label>
          <input id="amb-port1" class="input font-mono" inputmode="numeric" bind:value={choice.port} placeholder="2460" autocomplete="off" />
        </div>
        <div>
          <label class="label" for="amb-port2">Port for timeslot 2</label>
          <input id="amb-port2" class="input font-mono" inputmode="numeric" bind:value={choice.port2} autocomplete="off" />
          <p class="mt-1 text-xs text-muted">Empty: both timeslots share the first encoder.</p>
        </div>
      </div>
    </div>
  {:else if st && !st.running}
    <p class="rounded border border-warn/50 bg-warn/10 p-3 text-sm" role="alert" data-testid="ambe-down">The AMBE server is not running. To see why, look at <span class="font-mono">journalctl -u nodespot-ambe</span>.</p>
  {:else if st && saved}
    {#if needInstall || installing}
      <div class="flex flex-wrap items-center gap-2 rounded border border-warn/60 bg-warn/5 px-3 py-2 text-sm" role="status" data-testid="ambe-install">
        {#if installing}
          <span class="min-w-0 flex-1">Installing the software vocoder. This can take a few minutes. <span class="text-xs text-muted">{elapsedText(vocoderStartMs(voc, vocoder.firstSeen), now)} · {vocoderStep(voc?.jobLog)}</span></span>
        {:else}
          <span class="min-w-0 flex-1">The software encoders need the software vocoder, which is not installed.{#if voc?.job === 'failed'} The last install failed{vocoderLastLine(voc.jobLog) ? `: ${vocoderLastLine(voc.jobLog)}` : ''}.{/if}{#if voc && !voc.supported && voc.reason} {voc.reason}{/if}</span>
          {#if voc?.supported !== false}<button type="button" class="btn btn-primary btn-sm" disabled={starting} data-testid="ambe-install-button" onclick={install}>Install</button>{/if}
        {/if}
      </div>
    {/if}
    <AmbeEncoders bind:rows status={st.encoders ?? []} devices={st.devices ?? []} uses={st.uses ?? {}} mayFind={!!st.mayFind} timeslots={!ambeOnly} />
    <div data-find="Let other computers use these encoders">
      <SwitchRow label="Let other computers use these encoders" checked={share} testid="ambe-share" help="There is no password: turn this on only on your own network." onchange={(on) => (share = on)} />
    </div>
    <details>
      <summary class="cursor-pointer text-xs text-muted">Advanced</summary>
      <div class="mt-2 max-w-60">
        <label class="label" for="amb-idle">Free an encoder after (seconds)</label>
        <input id="amb-idle" class="input" type="number" min="1" max="3600" bind:value={idle} />
        <p class="mt-1 text-xs text-muted">How long a client must be quiet before another one gets its encoder.</p>
      </div>
    </details>
  {:else if loadErr}<p class="text-sm text-danger" role="alert">{loadErr}</p>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}

  {#if !ambeOnly && local}
    <SwitchRow label="Never suggest installing a vocoder" checked={choice.noVocoder} disabled={!savedChoice} testid="vc-novocoder" help="Hides the install prompts. Listen, the hat leveler and the cross-mode bridges still need a vocoder." onchange={(on) => (choice.noVocoder = on)} />
  {/if}

  {#if nodeLines.length}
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
  {#if !ambeOnly}
    {#if v?.pinnedSlot}
      <p class="flex flex-wrap items-center gap-2 text-sm">The encoder is pinned to timeslot {v.pinnedSlot}. <button type="button" class="btn btn-sm" disabled={releasing} onclick={release}>Release</button></p>
    {:else if shared}
      <p class="text-xs text-muted">With one encoder, both timeslots share it: in Split or on a duplex hat it stays with the timeslot in use until released (15 minutes after the last use).</p>
    {/if}
  {/if}

  {#if st || ambeOnly || savedChoice}
    <SaveBar {changed} {busy} error={error || missing} onsave={save} ondiscard={discard} testid="ambe-save" />
  {/if}

  <div class="space-y-2 border-t border-line pt-3" data-find="Use this computer only as an AMBE server">
    {#if ambeOnly}
      <p class="text-xs text-muted">Turns the radio and the modes on again.</p>
      <button type="button" class="btn" disabled={busy || dirty} data-testid="ambe-node-again" onclick={() => setOnly(false)}>Use this computer as a node again</button>
    {:else}
      <p class="text-xs text-muted">For a computer without a radio that only offers its encoders to other nodes.</p>
      <button type="button" class="btn" disabled={busy || dirty} data-testid="ambe-only" onclick={() => (askOnly = true)}>Use this computer only as an AMBE server</button>
    {/if}
    {#if dirty}<p class="text-xs text-muted">Save or discard your changes first.</p>{/if}
  </div>
</section>
<Confirm bind:open={askOnly} title={AMBE_ONLY_CONFIRM.title} message={AMBE_ONLY_CONFIRM.message} confirmLabel={AMBE_ONLY_CONFIRM.label} onconfirm={() => setOnly(true)} />
