<script lang="ts">
  // The settings form of one mode, drawn from the fields the server lists. A password field stays empty and shows "set"
  // when a value is saved; leave it empty to keep it.
  import { api } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import { isSplit } from '../lib/hatsplit';
  import { asText, callsignWarning, fieldApplies, fieldShown, optionText, splitSlotNote, stationHint, stationValue, visibleFields, type StationValues } from '../lib/modes';
  import { masterHint, masterListNote, masterOptions, masterPick, masterSearch, type MasterKind, type MasterOption } from '../lib/hostlists';
  import NodePicker from './NodePicker.svelte';
  import type { HostItem, ModeInfo } from '../lib/types';
  import Confirm from './Confirm.svelte';
  import BrandMeisterKey from './BrandMeisterKey.svelte';
  let { mode, draft = $bindable(), idPrefix = 'mf', busy = false, onclear, hat = false }: { hat?: boolean; mode: ModeInfo; draft: Record<string, string>; idPrefix?: string; busy?: boolean; onclear?: (key: string) => void } = $props();
  const fields = $derived(visibleFields(mode.fields ?? [], hat));
  // Split timeslots: a DMR network always uses network TS2, so its slot fields are hidden and a note says why.
  const hatSplit = $derived(isSplit(app.node));
  const basic = $derived(fields.filter((f) => !f.advanced && fieldShown(f, draft) && fieldApplies(f, mode, hatSplit)));
  const adv = $derived(fields.filter((f) => f.advanced && fieldShown(f, draft) && fieldApplies(f, mode, hatSplit)));
  const slotNote = $derived(splitSlotNote(fields, hatSplit));
  // The BrandMeister API key (Homebrew connection) lives in Advanced; it saves on its own.
  const bmKeyBlock = $derived(mode.name === 'bm' && mode.connection === 'homebrew');
  const id = (k: string) => `${idPrefix}-${mode.name}-${k}`;
  // The station values the empty fields fall back to; shown as placeholders.
  let st = $state<StationValues | undefined>(undefined);
  $effect(() => { if (fields.some((f) => f.stationDefault)) api.station().then((s) => { st = { callsign: s.callsign, dmrId: s.dmrId, nxdnId: s.nxdnId }; }).catch(() => { /* the node checks */ }); });
  // Fields with a host list (BrandMeister and DMR masters) are a type-to-search combobox: typing filters the list by name,
  // host or country, arrow keys and Enter pick, and any other text (host or host:port) is kept as typed.
  // undefined: not loaded yet; []: the list is not downloaded, so the field shows with a note.
  let lists = $state<Record<string, HostItem[] | undefined>>({});
  const asked = new Set<string>();
  $effect(() => {
    for (const f of fields) {
      const k = f.hostList;
      if (!k || asked.has(k)) continue;
      asked.add(k);
      api.hostLists(k).then((h) => { lists[k] = h.items; }).catch(() => { lists[k] = []; });
    }
  });
  function pickMaster(f: (typeof fields)[number], o: MasterOption) {
    const ch = masterPick(f.hostList as MasterKind, o.item, draft, !!mode.secretsSet?.password);
    draft[f.key] = ch.address;
    if (ch.password !== undefined) draft.password = ch.password;
  }
  // The saved password the Clear button would delete, after the confirm dialog.
  let clearKey = $state<string | null>(null), clearOpen = $state(false);
  const clearLabel = $derived(fields.find((x) => x.key === clearKey)?.label ?? 'password');
  // A write-only secret (writeOnly, the Beacon password) shows "Password set" with Replace and Clear; its input only appears for Replace.
  // The DMR ID the node logs in with: the field if typed, else the station's.
  const beaconId = $derived((draft.dmr_id ?? '').trim() || (st?.dmrId ? String(st.dmrId) : ''));
  let replacing = $state<Record<string, boolean>>({});
  const chk = 'size-4 accent-[var(--accent)]';
</script>

{#snippet field(f: (typeof fields)[number])}
  {#if f.kind === 'bool'}
    <label class="flex cursor-pointer items-start gap-2 text-sm sm:col-span-2"><input type="checkbox" class="mt-0.5 {chk}" checked={draft[f.key] === 'true'} onchange={(e) => (draft[f.key] = e.currentTarget.checked ? 'true' : 'false')} /><span>{f.label}{#if f.help}<span class="block text-xs text-muted">{f.help}</span>{/if}</span></label>
  {:else}
    <!-- Timeslots starts a row, so it and Call hang share a line in every DMR mode;
         with no Timeslots shown, Call hang starts the row itself and is never beside the password. -->
    <div class={f.key === 'timeslots' || (f.key === 'call_hang' && !basic.some((b) => b.key === 'timeslots')) ? 'sm:col-start-1' : undefined}>
      <label class="label" for={id(f.key)}>{f.label}{#if f.required && !f.stationDefault}<span class="text-danger" aria-hidden="true"> *</span>{/if}</label>
      {#if f.kind === 'select'}
        <select id={id(f.key)} class="input" bind:value={draft[f.key]}>{#if !f.default}<option value="">Automatic</option>{/if}{#each f.options ?? [] as o}<option value={o}>{optionText(f, o)}</option>{/each}</select>
      {:else if f.kind === 'list'}
        <textarea id={id(f.key)} class="input min-h-16 font-mono" rows="3" autocomplete="off" spellcheck="false" bind:value={draft[f.key]} placeholder="2000, N0CALL"></textarea>
      {:else if f.writeOnly && mode.secretsSet?.[f.key] && !replacing[f.key]}
        <p class="flex flex-wrap items-center gap-2 text-sm" data-testid="key-set-{f.key}"><span class="rounded bg-ok/15 px-2 py-0.5 text-xs font-medium">{f.label} set</span>
          <button type="button" class="btn btn-sm" disabled={busy} data-testid="replace-secret-{f.key}" onclick={() => (replacing[f.key] = true)}>Replace</button>
          {#if onclear}<button type="button" class="btn btn-sm btn-bad-outline" disabled={busy} data-testid="clear-secret-{f.key}" onclick={() => { clearKey = f.key; clearOpen = true; }}>Clear</button>{/if}
        </p>
      {:else if (f.kind === 'password' || f.secret)}
        <input id={id(f.key)} class="input" type="password" autocomplete="new-password" bind:value={draft[f.key]} placeholder={mode.secretsSet?.[f.key] ? 'set' : ''} required={f.required && !mode.secretsSet?.[f.key]} />
      {:else if f.hostList && lists[f.hostList]?.length}
        {@const kind = f.hostList as MasterKind}
        {@const items = lists[f.hostList] ?? []}
        {@const opts = masterOptions(kind, items)}
        {@const hint = masterHint(kind, draft[f.key] ?? '', items)}
        <NodePicker id={id(f.key)} bind:value={draft[f.key]} options={opts} search={(t) => masterSearch(opts, t)} onpickoption={(o) => pickMaster(f, o)}
          placeholder="Search name, host or country, or type host:port" inputmode="text" testid="master-combo" describedby="{id(f.key)}-hint" />
        {#if hint}<p id="{id(f.key)}-hint" class="mt-1 text-xs text-muted" data-testid="master-hint">{hint}</p>{/if}
      {:else}
        <input id={id(f.key)} class="input {f.kind === 'number' ? 'tabular-nums' : ''}" type={f.kind === 'number' ? 'number' : 'text'} autocomplete="off" value={asText(draft[f.key])} oninput={(e) => (draft[f.key] = e.currentTarget.value)} placeholder={f.stationDefault ? stationValue(f, st, draft) : f.default ?? ''} required={f.required && !f.stationDefault} />
      {/if}
      {#if f.help}<p class="mt-1 whitespace-pre-line text-xs text-muted" data-testid="field-help-{f.key}">{f.help}</p>{/if}
      {#if f.hostList && lists[f.hostList] && !lists[f.hostList]?.length}<p class="mt-1 text-xs text-warn" data-testid="master-note">{masterListNote(f.hostList)}</p>{/if}
      {#if f.stationDefault}<p class="mt-1 text-xs text-muted">Leave empty to use the station value ({stationHint(f, st, draft)}).</p>{/if}
      {#if callsignWarning(f, draft[f.key] ?? '')}<p class="mt-1 text-xs text-warn" data-testid="callsign-warning">{callsignWarning(f, draft[f.key] ?? '')}</p>{/if}
      {#if (f.kind === 'password' || f.secret) && mode.secretsSet?.[f.key] && !f.writeOnly}
        <p class="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted">Saved. Leave empty to keep it.
          {#if onclear}<button type="button" class="btn btn-sm btn-bad-outline" disabled={busy} data-testid="clear-secret-{f.key}" onclick={() => { clearKey = f.key; clearOpen = true; }}>Clear</button>{/if}
        </p>
      {/if}
    </div>
  {/if}
{/snippet}

{#if mode.name === 'beacon'}
  <!-- How to get the values: open until the mode is set up, then a closed "How to get these values" line. -->
  <details class="mb-3 rounded border border-line" open={!(mode.secretsSet?.password && draft.address)} data-testid="beacon-steps">
    <summary class="cursor-pointer px-2 py-1 text-sm font-medium">How to get these values</summary>
    <ol class="list-decimal space-y-1 p-2 pl-6 text-xs text-muted">
      <li>Sign in at <a class="underline" href="https://qso1.net" target="_blank" rel="noopener">qso1.net</a> with an account that has your callsign in its profile (the account is free).</li>
      <li>Open <b>My hotspots</b> (<a class="underline" href="https://qso1.net/account/hotspots" target="_blank" rel="noopener">qso1.net/account/hotspots</a>) and press <b>Make a hotspot key</b>, then press <b>No install (openSPOT)</b> on that hotspot. Ignore the install command: it is for Pi-Star and WPSD.</li>
      <li>Type your 7-digit DMR ID there and press <b>Save DMR ID</b>. Use this node's DMR ID: {#if beaconId}<b data-testid="beacon-dmrid">{beaconId}</b> (it must be exactly this one){:else}<span data-testid="beacon-dmrid-none">none is set yet: <a class="underline" href="#/settings/station/station">set the station's DMR ID</a> or type one in the DMR ID field below, and use the same one there</span>{/if}.</li>
      <li>Copy the <b>server address</b>, <b>port</b> and <b>password</b> shown there into the fields below. They are different for each user.</li>
    </ol>
    <p class="px-2 pb-2 text-xs text-muted">Use one hotspot key per node. After you save, the password is never shown again here; a backup holds it only when made with passwords included. Room numbers are on the <a class="underline" href="https://qso1.net/guides/beacon-rooms" target="_blank" rel="noopener">Beacon rooms list</a>.</p>
  </details>
{/if}
<div class="grid gap-3 sm:grid-cols-2">
  {#each basic as f (f.key)}{@render field(f)}{/each}
</div>
{#if slotNote}<p class="mt-2 text-xs text-muted" data-testid="split-slot-note">{slotNote}</p>{/if}
{#if adv.length || bmKeyBlock}
  <details class="mt-3 rounded border border-line">
    <summary class="cursor-pointer px-2 py-1 text-sm font-medium">Advanced</summary>
    <div class="grid gap-3 p-2 sm:grid-cols-2">{#each adv as f (f.key)}{@render field(f)}{/each}{#if bmKeyBlock}<BrandMeisterKey />{/if}</div>
  </details>
{/if}
<Confirm bind:open={clearOpen} title="Clear {clearLabel}?" message="The saved {clearLabel.toLowerCase()} is removed from {mode.title || mode.name}. Other settings stay. {mode.title || mode.name} will not be ready until you enter a new one." confirmLabel="Clear" onconfirm={() => { if (clearKey) onclear?.(clearKey); }} />
