<script lang="ts">
  // Edit one QSO of the log (finished or in progress). Times are UTC. A QSO with the same call and start time asks before it is saved.
  import { ApiError, api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import { modeTitle } from '../lib/modes';
  import { COMMON_BANDS, bandFor, toInput } from '../lib/qso';
  import { qsoState, refreshOpenQsos } from '../lib/qso.svelte';
  import type { Qso } from '../lib/types';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false), qso = null, onsaved = () => {} }: { open: boolean; qso?: Qso | null; onsaved?: () => void } = $props();
  const MODES = ['allstar', 'echolink', 'bm', 'tgif', 'dmr', 'ysf', 'p25', 'nxdn', 'm17', 'beacon', 'echotest', 'dstar', 'fm'];
  const split = (iso?: string) => (iso ? { d: iso.slice(0, 10), t: iso.slice(11, 19) } : { d: '', t: '' });
  let f = $state({ call: '', mode: 'bm', tg: '', link: '', dmrId: '', freq: '', band: '', rstSent: '', rstRcvd: '', name: '', grid: '', notes: '', myGrid: '', onD: '', onT: '', offD: '', offT: '' });
  let busy = $state(false), error = $state(''), bandError = $state(''), dup = $state(0);
  let was = false;
  $effect(() => {
    if (open && !was && qso) {
      const a = split(qso.timeOn), b = split(qso.timeOff);
      f = { call: qso.call, mode: qso.mode, tg: qso.tg ?? '', link: qso.link ?? '', dmrId: qso.dmrId ?? '', freq: qso.freqMHz ? String(qso.freqMHz) : '', band: qso.band ?? '', rstSent: qso.rstSent ?? '', rstRcvd: qso.rstRcvd ?? '',
        name: qso.name ?? '', grid: qso.grid ?? '', notes: qso.notes ?? '', myGrid: qso.myGrid ?? '', onD: a.d, onT: a.t, offD: b.d, offT: b.t };
      error = ''; bandError = ''; dup = 0; busy = false;
    }
    was = open;
  });
  const iso = (d: string, t: string) => (d && t ? `${d}T${t.length === 5 ? t + ':00' : t}Z` : '');
  const bands = $derived(!f.band || COMMON_BANDS.includes(f.band) ? COMMON_BANDS : [f.band, ...COMMON_BANDS]);
  const freqInput = () => { const b = bandFor(Number(f.freq.trim().replace(',', '.'))); if (b) { f.band = b; bandError = ''; } };
  const modes = $derived(MODES.includes(f.mode) || !f.mode ? MODES : [f.mode, ...MODES]);
  async function save(e: Event, force = false) {
    e.preventDefault();
    if (!qso) return;
    const on = iso(f.onD, f.onT), off = iso(f.offD, f.offT);
    if (!on) { error = 'Start date and time are required.'; return; }
    if (qso.timeOff && !off) { error = 'End date and time are required for a finished QSO.'; return; }
    const freq = f.freq.trim() === '' ? 0 : Number(f.freq.trim().replace(',', '.'));
    if (!Number.isFinite(freq) || freq < 0) { error = 'Frequency must be a number in MHz.'; return; }
    if (qso.timeOff && !f.band && !bandFor(freq)) { bandError = 'Pick the band; QRZ drops QSOs without one'; return; }
    busy = true; error = ''; bandError = '';
    try {
      const b = { ...toInput(qso), call: f.call.trim(), mode: f.mode, tg: f.tg.trim(), link: f.link.trim(), dmrId: f.dmrId.trim(), freqMHz: freq, band: f.band.trim(), rstSent: f.rstSent.trim(), rstRcvd: f.rstRcvd.trim(),
        name: f.name.trim(), grid: f.grid.trim(), notes: f.notes.trim(), myGrid: f.myGrid.trim(), timeOn: on, timeOff: off || undefined, force };
      await api.updateQso(qso.id, b);
      toast('QSO saved'); open = false; qsoState.rev++; void refreshOpenQsos(); onsaved();
    } catch (x) {
      if (x instanceof ApiError && x.code === 'duplicate_qso') dup = Number(x.body?.existingId);
      else { error = x instanceof Error ? x.message : String(x); toastError(x); }
    } finally { busy = false; }
  }
</script>
<Dialog bind:open title="Edit QSO" wide>
  <form id="qsoform" class="space-y-3" onsubmit={(e) => save(e)}>
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div><label class="label" for="qcall">Call</label><input id="qcall" class="input font-mono uppercase" bind:value={f.call} maxlength="32" autocomplete="off" /></div>
      <div><label class="label" for="qmode">Mode</label><select id="qmode" class="input" bind:value={f.mode}>{#each modes as m (m)}<option value={m}>{modeTitle(m)}</option>{/each}</select></div>
      <div><label class="label" for="qtg">TG</label><input id="qtg" class="input font-mono" bind:value={f.tg} maxlength="10" inputmode="numeric" /></div>
      <div><label class="label" for="qlink">Link</label><input id="qlink" class="input font-mono" bind:value={f.link} maxlength="40" /></div>
      <div class="col-span-2"><label class="label" for="qond">Start (UTC)</label>
        <div class="flex gap-1"><input id="qond" type="date" class="input" bind:value={f.onD} required /><input type="time" step="1" class="input" aria-label="Start time (UTC)" bind:value={f.onT} required /></div></div>
      <div class="col-span-2"><label class="label" for="qoffd">End (UTC){#if !qso?.timeOff}<span class="font-normal"> · in progress</span>{/if}</label>
        <div class="flex gap-1"><input id="qoffd" type="date" class="input" bind:value={f.offD} disabled={!qso?.timeOff} /><input type="time" step="1" class="input" aria-label="End time (UTC)" bind:value={f.offT} disabled={!qso?.timeOff} /></div></div>
      <div><label class="label" for="qrs">RST sent</label><input id="qrs" class="input font-mono" bind:value={f.rstSent} maxlength="8" /></div>
      <div><label class="label" for="qrr">RST rcvd</label><input id="qrr" class="input font-mono" bind:value={f.rstRcvd} maxlength="8" /></div>
      <div><label class="label" for="qname">Name</label><input id="qname" class="input" bind:value={f.name} maxlength="60" /></div>
      <div><label class="label" for="qgrid2">Grid</label><input id="qgrid2" class="input font-mono" bind:value={f.grid} maxlength="8" placeholder="AA00aa" /></div>
      <div><label class="label" for="qid">DMR ID</label><input id="qid" class="input font-mono" bind:value={f.dmrId} maxlength="10" inputmode="numeric" /></div>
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
