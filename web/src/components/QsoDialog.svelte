<script lang="ts">
  // Add a QSO by hand (qso is null: a finished one, starting now with the last mode) or edit one of the log (finished or in progress). The times are in the clock the log page shows (local or UTC, qsoTime) and are stored as UTC. A QSO with the same call and start time asks before it is saved. Leaving the Call field fills an empty Name and Grid from the node's lists.
  import { ApiError, api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import { modeTitle } from '../lib/modes';
  import { COMMON_BANDS, QSO_MODES, bandFor, blankQso, joinTime, lookupFill, splitTime, toInput, tzName } from '../lib/qso';
  import { lookupCall, qsoState, qsoTime, refreshOpenQsos } from '../lib/qso.svelte';
  import type { Qso } from '../lib/types';
  import { forgetPastQsos } from '../lib/pastqsos.svelte';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false), qso = null, lastMode = '', onsaved = () => {} }: { open: boolean; qso?: Qso | null; /** The mode of the newest QSO: a new QSO starts with it. */ lastMode?: string; onsaved?: () => void } = $props();
  const MODES = QSO_MODES;
  const isNew = $derived(!qso);
  const tz = $derived(qsoTime.tz), zone = $derived(tz === 'utc' ? 'UTC' : 'local');
  let f = $state({ call: '', mode: 'bm', tg: '', link: '', dmrId: '', freq: '', band: '', rstSent: '', rstRcvd: '', name: '', grid: '', notes: '', myGrid: '', onD: '', onT: '', offD: '', offT: '' });
  let busy = $state(false), error = $state(''), bandError = $state(''), dup = $state(0);
  let was = false;
  $effect(() => {
    if (open && !was) {
      // A new QSO is a finished one that starts now (and ends now: set the end), in the last mode.
      const q = qso ?? { ...blankQso(qsoState.defaults, lastMode), timeOff: undefined } as Partial<Qso> & { timeOn: string; call: string; mode: string };
      const a = splitTime(q.timeOn, tz), b = splitTime(qso ? q.timeOff : q.timeOn, tz);
      f = { call: q.call, mode: q.mode, tg: q.tg ?? '', link: q.link ?? '', dmrId: q.dmrId ?? '', freq: q.freqMHz ? String(q.freqMHz) : '', band: q.band ?? '', rstSent: q.rstSent ?? '', rstRcvd: q.rstRcvd ?? '',
        name: q.name ?? '', grid: q.grid ?? '', notes: q.notes ?? '', myGrid: q.myGrid ?? '', onD: a.d, onT: a.t, offD: b.d, offT: b.t };
      error = ''; bandError = ''; dup = 0; busy = false;
    }
    was = open;
  });
  const iso = (d: string, t: string) => joinTime(d, t, tz);
  // Leaving the Call field looks the call up in the node's own lists and fills an empty Name (and Grid); nothing found, nothing changes.
  async function fillFromCall() {
    const c = f.call.trim().toUpperCase();
    if (!c || (f.name.trim() && f.grid.trim())) return;
    const found = await lookupCall(c);
    if (!found || !open || f.call.trim().toUpperCase() !== c) return;
    const fill = lookupFill(found, { name: f.name, grid: f.grid });
    if (fill.name) f.name = fill.name;
    if (fill.grid) f.grid = fill.grid;
  }
  const bands = $derived(!f.band || COMMON_BANDS.includes(f.band) ? COMMON_BANDS : [f.band, ...COMMON_BANDS]);
  const freqInput = () => { const b = bandFor(Number(f.freq.trim().replace(',', '.'))); if (b) { f.band = b; bandError = ''; } };
  const modes = $derived(MODES.includes(f.mode) || !f.mode ? MODES : [f.mode, ...MODES]);
  async function save(e: Event, force = false) {
    e.preventDefault();
    const finished = isNew || !!qso?.timeOff;
    const on = iso(f.onD, f.onT), off = iso(f.offD, f.offT);
    if (!on) { error = 'Start date and time are required.'; return; }
    if (finished && !off) { error = 'End date and time are required for a finished QSO.'; return; }
    if (isNew && !f.call.trim()) { error = 'Call is required.'; return; }
    const freq = f.freq.trim() === '' ? 0 : Number(f.freq.trim().replace(',', '.'));
    if (!Number.isFinite(freq) || freq < 0) { error = 'Frequency must be a number in MHz.'; return; }
    if (finished && !f.band && !bandFor(freq)) { bandError = 'Pick the band; QRZ drops QSOs without one'; return; }
    busy = true; error = ''; bandError = '';
    try {
      const b = { ...(qso ? toInput(qso) : blankQso(qsoState.defaults, f.mode)), call: f.call.trim(), mode: f.mode, tg: f.tg.trim(), link: f.link.trim(), dmrId: f.dmrId.trim(), freqMHz: freq, band: f.band.trim(), rstSent: f.rstSent.trim(), rstRcvd: f.rstRcvd.trim(),
        name: f.name.trim(), grid: f.grid.trim(), notes: f.notes.trim(), myGrid: f.myGrid.trim(), timeOn: on, timeOff: off || undefined, force };
      if (qso) await api.updateQso(qso.id, b); else await api.addQso(b);
      toast(isNew ? 'QSO added' : 'QSO saved'); open = false; qsoState.rev++; forgetPastQsos(); void refreshOpenQsos(); onsaved();
    } catch (x) {
      if (x instanceof ApiError && x.code === 'duplicate_qso') dup = Number(x.body?.existingId);
      else { error = x instanceof Error ? x.message : String(x); toastError(x); }
    } finally { busy = false; }
  }
</script>
<Dialog bind:open title={isNew ? 'Add QSO' : 'Edit QSO'} wide>
  <form id="qsoform" class="space-y-3" onsubmit={(e) => save(e)}>
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div><label class="label" for="qcall">Call</label><input id="qcall" class="input font-mono uppercase" bind:value={f.call} maxlength="32" autocomplete="off" onblur={fillFromCall} /></div>
      <div><label class="label" for="qmode">Mode</label><select id="qmode" class="input" bind:value={f.mode}>{#each modes as m (m)}<option value={m}>{modeTitle(m)}</option>{/each}</select></div>
      <div><label class="label" for="qtg">TG</label><input id="qtg" class="input font-mono" bind:value={f.tg} maxlength="10" inputmode="numeric" /></div>
      <div><label class="label" for="qlink">Link</label><input id="qlink" class="input font-mono" bind:value={f.link} maxlength="40" /></div>
      <div class="col-span-2"><label class="label" for="qond">Start ({zone})</label>
        <div class="flex gap-1"><input id="qond" type="date" class="input" bind:value={f.onD} required /><input type="time" step="1" class="input" aria-label="Start time ({tzName(tz)})" bind:value={f.onT} required /></div></div>
      <div class="col-span-2"><label class="label" for="qoffd">End ({zone}){#if qso && !qso.timeOff}<span class="font-normal"> · in progress</span>{/if}</label>
        <div class="flex gap-1"><input id="qoffd" type="date" class="input" bind:value={f.offD} disabled={!!qso && !qso.timeOff} /><input type="time" step="1" class="input" aria-label="End time ({tzName(tz)})" bind:value={f.offT} disabled={!!qso && !qso.timeOff} /></div></div>
      <div><label class="label" for="qrs">RST sent</label><input id="qrs" class="input font-mono" bind:value={f.rstSent} maxlength="8" /></div>
      <div><label class="label" for="qrr">RST rcvd</label><input id="qrr" class="input font-mono" bind:value={f.rstRcvd} maxlength="8" /></div>
      <div><label class="label" for="qname">Name</label><input id="qname" class="input" bind:value={f.name} maxlength="60" /></div>
      <div><label class="label" for="qgrid2">Grid</label><input id="qgrid2" class="input font-mono" bind:value={f.grid} maxlength="8" placeholder="AA00aa" /></div>
      {#if !isNew}<div><label class="label" for="qid">DMR ID</label><input id="qid" class="input font-mono" bind:value={f.dmrId} maxlength="10" inputmode="numeric" /></div>{/if}
      <div><label class="label" for="qfreq">Freq (MHz)</label><input id="qfreq" class="input font-mono" bind:value={f.freq} oninput={freqInput} inputmode="decimal" placeholder="optional" /></div>
      <div><label class="label" for="qband">Band</label>
        <select id="qband" class="input font-mono" bind:value={f.band} aria-invalid={!!bandError} aria-describedby={bandError ? 'qbanderr' : undefined} onchange={() => (bandError = '')}>
          <option value="">—</option>{#each bands as b (b)}<option value={b}>{b}</option>{/each}
        </select>
        {#if bandError}<p id="qbanderr" class="mt-1 text-xs text-danger" role="alert">{bandError}</p>{/if}</div>
      <div><label class="label" for="qgrid">My grid</label><input id="qgrid" class="input font-mono" bind:value={f.myGrid} maxlength="8" placeholder="AA00aa" /></div>
      <div class="col-span-2 sm:col-span-4"><label class="label" for="qnotes">Notes</label><input id="qnotes" class="input" bind:value={f.notes} maxlength="200" /></div>
    </div>
    {#if dup}<p class="text-sm text-warn" role="alert">A QSO with this call and start time is logged already. <button type="button" class="underline" onclick={(e) => save(e, true)}>Save it anyway</button></p>{/if}
    {#if error}<p class="text-sm text-danger" role="alert">{error}</p>{/if}
  </form>
  {#snippet footer()}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
    <button class="btn btn-primary" type="submit" form="qsoform" disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
  {/snippet}
</Dialog>
