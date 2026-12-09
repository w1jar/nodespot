<script lang="ts">
  // The QSO log: newest first, paged, with search by call and filters by mode and UTC date. Everything is UTC.
  import { api } from '../lib/api';
  import { toastError } from '../lib/toast.svelte';
  import { modeTitle } from '../lib/modes';
  import { fmtUtc, where } from '../lib/qso';
  import { qsoState, endQso, loadQsoDefaults, refreshOpenQsos, startFrom } from '../lib/qso.svelte';
  import { blankQso } from '../lib/qso';
  import type { Qso } from '../lib/types';
  import QsoDialog from './QsoDialog.svelte';
  import QsoExport from './QsoExport.svelte';
  import ClockWarn from './QsoClockWarn.svelte';
  import Confirm from './Confirm.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash from '@lucide/svelte/icons/trash-2';
  import Download from '@lucide/svelte/icons/download';
  import Square from '@lucide/svelte/icons/square';

  const PAGE = 50;
  const MODES = ['allstar', 'echolink', 'bm', 'tgif', 'dmr', 'ysf', 'p25', 'nxdn', 'm17', 'beacon', 'echotest'];
  let items = $state<Qso[]>([]), total = $state(0), offset = $state(0), loading = $state(true), loaded = $state(false);
  let q = $state(''), mode = $state(''), from = $state(''), to = $state(''), noband = $state(false);
  let editing = $state<Qso | null>(null), editOpen = $state(false);
  let del = $state<Qso | null>(null), delOpen = $state(false), exportOpen = $state(false);

  let seq = 0;
  async function load() {
    const n = ++seq;
    try {
      const p = await api.qsos({ q: q.trim(), mode, from, to, noband, limit: PAGE, offset });
      if (n !== seq) return;
      items = p.items; total = p.total;
      if (offset > 0 && items.length === 0 && total > 0) { offset = Math.max(0, (Math.ceil(total / PAGE) - 1) * PAGE); return load(); }
    } catch (e) { if (n === seq) toastError(e); }
    finally { if (n === seq) { loading = false; loaded = true; } }
  }
  // Reload when a filter or the page changes (search waits for a pause in typing) and when a QSO changed anywhere in the app.
  let timer: ReturnType<typeof setTimeout> | undefined;
  let key = '';
  $effect(() => {
    const k = JSON.stringify([q, mode, from, to, noband, offset, qsoState.rev]);
    if (k === key) return;
    const first = key === ''; key = k;
    clearTimeout(timer);
    timer = setTimeout(load, first ? 0 : 250);
    return () => clearTimeout(timer);
  });
  const filter = () => { offset = 0; };
  $effect(() => { void loadQsoDefaults(); });

  async function add() {
    const d = qsoState.defaults ?? (await loadQsoDefaults());
    await startFrom(blankQso(d));
  }
  async function remove(x: Qso) {
    try { await api.deleteQso(x.id); qsoState.rev++; void refreshOpenQsos(); } catch (e) { toastError(e); }
  }
  const page = $derived(Math.floor(offset / PAGE) + 1), pages = $derived(Math.max(1, Math.ceil(total / PAGE)));
  const filtered = $derived(!!(q.trim() || mode || from || to || noband));
</script>

<div class="space-y-2">
  <section class="rounded-md border border-line bg-surface p-2" aria-label="QSO log">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
      <h1 class="text-sm font-semibold uppercase tracking-wide text-muted">QSO log</h1>
      <span class="text-xs text-muted" data-testid="qso-total">{total} {total === 1 ? 'QSO' : 'QSOs'}{filtered ? ' match' : ''} · times are UTC</span>
      <div class="ml-auto flex gap-1.5">
        <button class="btn btn-sm" onclick={() => (exportOpen = true)}><Download size={14} />Export</button>
        <button class="btn btn-sm btn-primary" onclick={add}><Plus size={14} />Add</button>
      </div>
    </div>
    <ClockWarn />
    <div class="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-[minmax(0,1fr)_9rem_9rem_9rem]">
      <div class="col-span-2 sm:col-span-1"><label class="label" for="qsrch">Call</label><input id="qsrch" type="search" class="input font-mono" placeholder="Search by call" bind:value={q} oninput={filter} autocomplete="off" /></div>
      <div><label class="label" for="qfmode">Mode</label>
        <select id="qfmode" class="input" bind:value={mode} onchange={filter}><option value="">All modes</option>{#each MODES as m (m)}<option value={m}>{modeTitle(m)}</option>{/each}</select></div>
      <div><label class="label" for="qffrom">From (UTC)</label><input id="qffrom" type="date" class="input" bind:value={from} onchange={filter} /></div>
      <div><label class="label" for="qfto">To (UTC)</label><input id="qfto" type="date" class="input" bind:value={to} onchange={filter} /></div>
    </div>
    <label class="mt-2 flex w-fit items-center gap-1.5 text-xs text-muted"><input type="checkbox" bind:checked={noband} onchange={filter} data-testid="qso-noband-filter" />Only QSOs with no band (QRZ drops them)</label>
  </section>

  <section class="rounded-md border border-line bg-surface" aria-label="QSOs">
    {#if loading && !loaded}
      <p class="p-3 text-sm text-muted" role="status">Loading…</p>
    {:else if items.length === 0}
      <p class="p-3 text-sm text-muted" data-testid="qso-empty">{filtered ? 'No QSO matches.' : 'No QSOs yet. Use Log QSO on a caller, or Add.'}</p>
    {:else}
      <div class="overflow-x-auto">
        <table class="w-full min-w-[50rem] text-left text-[13px]" data-testid="qso-table">
          <thead class="border-b border-line text-xs text-muted"><tr>
            <th class="px-2 py-1 font-medium">Date and time (UTC)</th><th class="px-2 py-1 font-medium">Call</th><th class="px-2 py-1 font-medium">Mode</th><th class="px-2 py-1 font-medium">TG / link</th>
            <th class="px-2 py-1 font-medium">Band</th><th class="px-2 py-1 font-medium">RST s/r</th><th class="px-2 py-1 font-medium">Name</th><th class="px-2 py-1 font-medium">Notes</th><th class="px-2 py-1"><span class="sr-only">Actions</span></th>
          </tr></thead>
          <tbody class="divide-y divide-line/50">
            {#each items as x (x.id)}
              <tr class="align-middle">
                <td class="whitespace-nowrap px-2 py-1 font-mono">{fmtUtc(x.timeOn)}</td>
                <td class="px-2 py-1 font-mono font-semibold">{x.call || '—'}</td>
                <td class="whitespace-nowrap px-2 py-1">{modeTitle(x.mode)}</td>
                <td class="px-2 py-1 font-mono">{where(x)}</td>
                <td class="whitespace-nowrap px-2 py-1 font-mono">{#if x.band}{x.band}{:else}<span class="badge border-warn text-warn" title="QRZ drops QSOs without a band. Edit the QSO to set it." data-testid="qso-noband">no band</span>{/if}</td>
                <td class="whitespace-nowrap px-2 py-1 font-mono">{x.rstSent ?? ''}/{x.rstRcvd ?? ''}</td>
                <td class="max-w-32 truncate px-2 py-1" title={x.name}>{x.name ?? ''}</td>
                <td class="max-w-48 truncate px-2 py-1" title={x.notes}>{#if !x.timeOff}<span class="badge mr-1 border-ok text-ok" data-testid="qso-open">In progress</span>{/if}{x.notes ?? ''}</td>
                <td class="whitespace-nowrap px-2 py-1 text-right">
                  {#if !x.timeOff}<button class="btn btn-sm" onclick={() => endQso(x.id)} aria-label="End QSO {x.call}"><Square size={12} />End</button>{/if}
                  <button class="btn btn-sm btn-icon" onclick={() => { editing = x; editOpen = true; }} aria-label="Edit QSO {x.call}"><Pencil size={13} /></button>
                  <button class="btn btn-sm btn-icon text-danger" onclick={() => { del = x; delOpen = true; }} aria-label="Delete QSO {x.call}"><Trash size={13} /></button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      {#if pages > 1}
        <div class="flex items-center justify-between gap-2 border-t border-line px-2 py-1.5 text-xs text-muted">
          <button class="btn btn-sm" disabled={offset === 0} onclick={() => (offset = Math.max(0, offset - PAGE))}>Newer</button>
          <span>Page {page} of {pages}</span>
          <button class="btn btn-sm" disabled={offset + PAGE >= total} onclick={() => (offset += PAGE)}>Older</button>
        </div>
      {/if}
    {/if}
  </section>
</div>

<QsoDialog bind:open={editOpen} qso={editing} onsaved={load} />
<QsoExport bind:open={exportOpen} onshownoband={() => { q = ''; mode = ''; from = ''; to = ''; noband = true; offset = 0; }} />
<Confirm bind:open={delOpen} title="Delete QSO?" message="Delete the QSO with {del?.call || 'no call'} from {del ? fmtUtc(del.timeOn) : ''} UTC? This cannot be undone." confirmLabel="Delete" onconfirm={() => del && remove(del)} />
