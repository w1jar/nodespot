<script lang="ts">
  // The window of the QSO in progress: a centered modal dialog that stays open until End or Dismiss (no Escape, no backdrop click, no close button), so a
  // QSO is not lost by accident. One QSO at a time; it lives on the node, so the window is back after a reload. The fields are saved as you type.
  import { onMount, tick } from 'svelte';
  import { api } from '../lib/api';
  import { clock } from '../lib/store.svelte';
  import { modeTitle } from '../lib/modes';
  import { COMMON_BANDS, bandFor, elapsed, fmtTime, lookupFill, qsoComment, tzName, utcClock, where } from '../lib/qso';
  import { discardQso, endQso, loadQsoDefaults, logAnyway, lookupCall, openExisting, qsoState, qsoTime, refreshOpenQsos, saveOpen, watchOpenQsos } from '../lib/qso.svelte';
  import ClockWarn from './QsoClockWarn.svelte';
  import Confirm from './Confirm.svelte';
  import Dialog from './Dialog.svelte';
  import Square from '@lucide/svelte/icons/square';
  import Trash from '@lucide/svelte/icons/trash-2';

  onMount(() => { void refreshOpenQsos(); void loadQsoDefaults(); watchOpenQsos(); });
  const qso = $derived(qsoState.open.find((x) => x.id === qsoState.windowId) ?? null);

  // The dialog is open while its QSO is. It cannot be closed from outside the buttons: if the browser closes it anyway, it opens again.
  let open = $state(false);
  $effect(() => { if (open !== !!qso) open = !!qso; });

  // The fields start from the QSO and are then the user's own (saved as typed). The grid arrives from hamdb.org in the background: it fills the field
  // until it is typed in, and an untouched grid is not sent with the autosave (the server keeps the one it has).
  let call = $state(''), rstSent = $state(''), rstRcvd = $state(''), name = $state(''), grid = $state(''), notes = $state('');
  let band = $state(''), freq = $state(''), bandError = $state('');
  let gridTouched = false, loadedId = 0, saving = $state(false), confirmOpen = $state(false), busy = $state(false);
  let callEl: HTMLInputElement | undefined = $state(), bandEl: HTMLSelectElement | undefined = $state();
  let timer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    const q = qso;
    if (!q || q.id === loadedId) return;
    loadedId = q.id; gridTouched = false;
    call = q.call; rstSent = q.rstSent ?? ''; rstRcvd = q.rstRcvd ?? ''; name = q.name ?? ''; grid = q.grid ?? ''; notes = q.notes ?? '';
    band = q.band ?? ''; freq = q.freqMHz ? String(q.freqMHz) : ''; bandError = '';
    void tick().then(() => callEl?.focus());
  });
  $effect(() => { if (!qso) loadedId = 0; });
  $effect(() => { const g = qso?.grid; if (g && !gridTouched) grid = g; });
  // While the grid of a new call is awaited, look again every few seconds (the list of open QSOs is only fetched every 30 s).
  $effect(() => {
    const id = qso?.id;
    if (!id || !qso?.call || qso.grid || gridTouched) return;
    let tries = 0;
    const t = setInterval(async () => {
      if (++tries > 12 || document.hidden) { if (tries > 12) clearInterval(t); return; }
      try { const got = await api.qso(id); if (got.grid) { qsoState.open = qsoState.open.map((x) => (x.id === id ? { ...x, grid: got.grid } : x)); clearInterval(t); } } catch { /* try again */ }
    }, 5000);
    return () => clearInterval(t);
  });

  // The text the export writes as the ADIF COMMENT (what QRZ shows), live from the fields; the same builder as the server's (qsoComment).
  const comment = $derived(qso ? qsoComment({ mode: qso.mode, tg: qso.tg, link: qso.link, notes }) : '');
  const freqMHz = () => { const f = Number(freq.trim().replace(',', '.')); return freq.trim() !== '' && Number.isFinite(f) && f > 0 ? f : 0; };
  const bands = $derived(!band || COMMON_BANDS.includes(band) ? COMMON_BANDS : [band, ...COMMON_BANDS]);
  // A typed frequency picks its band (the select can still be changed after).
  function freqInput() { const b = bandFor(freqMHz()); if (b) { band = b; bandError = ''; } later(); }
  const dirty = () => !!qso && (call.trim().toUpperCase() !== qso.call || rstSent !== (qso.rstSent ?? '') || rstRcvd !== (qso.rstRcvd ?? '') || name !== (qso.name ?? '') || notes !== (qso.notes ?? '') || band !== (qso.band ?? '') || freqMHz() !== (qso.freqMHz ?? 0) || (gridTouched && grid.trim() !== (qso.grid ?? '')));
  async function flush(): Promise<boolean> {
    clearTimeout(timer);
    const q = qso;
    if (!q || !dirty()) return true;
    saving = true;
    const got = await saveOpen({ ...q, call: call.trim().toUpperCase(), rstSent: rstSent.trim(), rstRcvd: rstRcvd.trim(), name: name.trim(), notes: notes.trim(), band, freqMHz: freqMHz(), grid: gridTouched ? grid.trim() : undefined });
    saving = false;
    return !!got;
  }
  // Leaving the Call field looks the call up in the node's own lists and fills an empty Name (and Grid); nothing found, nothing changes.
  async function fillFromCall() {
    const id = qso?.id, c = call.trim().toUpperCase();
    if (!id || !c || (name.trim() && grid.trim())) return;
    const found = await lookupCall(c);
    if (!found || qso?.id !== id || call.trim().toUpperCase() !== c) return; // the QSO or the call changed meanwhile
    const fill = lookupFill(found, { name, grid });
    if (fill.name) name = fill.name;
    if (fill.grid) { grid = fill.grid; gridTouched = true; }
    if (fill.name || fill.grid) later();
  }
  const later = () => { clearTimeout(timer); timer = setTimeout(flush, 800); };
  async function end() {
    if (!band) { bandError = 'Pick the band; QRZ drops QSOs without one'; void tick().then(() => bandEl?.focus()); return; }
    busy = true;
    try { if (await flush() && qso) await endQso(qso.id); } finally { busy = false; }
  }
  async function discard() { clearTimeout(timer); if (qso) await discardQso(qso.id); }

  let dupOpen = $state(false);
  $effect(() => { dupOpen = !!qsoState.dup; });
  $effect(() => { if (!dupOpen && qsoState.dup) qsoState.dup = null; });
</script>

<Dialog bind:open locked onlockedkey={() => { if (!busy) confirmOpen = true; }} title="Log QSO" wide testid="qso-window">
  {#if qso}
    <div class="space-y-3" data-testid="qso-item">
      <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <p class="min-w-0 truncate text-sm font-medium">{modeTitle(qso.mode)}{#if where(qso)}{" · "}<span class="font-mono">{where(qso)}</span>{/if}</p>
        <div class="flex flex-wrap items-baseline justify-end gap-x-4 gap-y-0.5">
          <p class="text-sm text-muted">Running <time class="font-mono text-lg font-semibold tabular-nums text-ok" data-testid="qso-timer" title="Running since {fmtTime(qso.timeOn, qsoTime.tz)} ({tzName(qsoTime.tz)})">{elapsed(qso.timeOn, clock.now)}</time> <span class="text-xs">since {fmtTime(qso.timeOn, qsoTime.tz, false)} {qsoTime.tz === 'utc' ? 'UTC' : 'local'}</span></p>
          <p class="text-sm text-muted">UTC <time class="font-mono text-base font-semibold tabular-nums text-fg" data-testid="qso-utc-now">{utcClock(clock.now)}</time></p>
        </div>
      </div>
      <ClockWarn />
      <form id="qsowin" class="space-y-3" onsubmit={(e) => { e.preventDefault(); void end(); }}>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <div class="col-span-2"><label class="label" for="wcall">Call</label><input id="wcall" bind:this={callEl} class="input font-mono uppercase" maxlength="32" autocomplete="off" autocapitalize="characters" spellcheck="false" bind:value={call} oninput={later} onblur={() => { void flush(); void fillFromCall(); }} /></div>
          <div><label class="label" for="wrs">RST sent</label><input id="wrs" class="input font-mono" maxlength="8" bind:value={rstSent} oninput={later} onblur={flush} /></div>
          <div><label class="label" for="wrr">RST rcvd</label><input id="wrr" class="input font-mono" maxlength="8" bind:value={rstRcvd} oninput={later} onblur={flush} /></div>
          <div class="col-span-2"><label class="label" for="wname">Name</label><input id="wname" class="input" maxlength="60" bind:value={name} oninput={later} onblur={flush} /></div>
          <div class="col-span-2"><label class="label" for="wgrid">Grid</label><input id="wgrid" class="input font-mono" maxlength="8" placeholder="AA00aa" bind:value={grid} oninput={() => { gridTouched = true; later(); }} onblur={flush} /></div>
          <div><label class="label" for="wband">Band</label>
            <select id="wband" bind:this={bandEl} class="input font-mono" bind:value={band} aria-invalid={!!bandError} aria-describedby={bandError ? 'wbanderr' : undefined} onchange={() => { bandError = ''; later(); }}>
              <option value="">—</option>{#each bands as b (b)}<option value={b}>{b}</option>{/each}
            </select></div>
          <div><label class="label" for="wfreq">Freq (MHz)</label><input id="wfreq" class="input font-mono" inputmode="decimal" placeholder="optional" autocomplete="off" bind:value={freq} oninput={freqInput} onblur={flush} /></div>
          {#if bandError}<p id="wbanderr" class="col-span-2 -mt-1 text-xs text-danger sm:col-span-4" role="alert" data-testid="qso-band-error">{bandError}</p>{/if}
          <div class="col-span-2 sm:col-span-4"><label class="label" for="wnotes">Notes</label><input id="wnotes" class="input" maxlength="200" bind:value={notes} oninput={later} onblur={flush} />
            <p class="mt-1 truncate text-xs text-muted" title={comment} data-testid="qso-comment">QRZ comment: {#if comment}<span class="font-mono">{comment}</span>{:else}(empty){/if}</p></div>
        </div>
        <button type="submit" class="sr-only" tabindex="-1">End</button>
      </form>
    </div>
  {/if}
  {#snippet footer()}
    <span class="mr-auto self-center text-xs text-muted" aria-live="polite">{saving ? 'Saving…' : 'Saved as you type'}</span>
    <button class="btn text-danger" disabled={busy} onclick={() => (confirmOpen = true)}><Trash size={14} />Dismiss</button>
    <button class="btn btn-primary" disabled={busy} data-testid="qso-end" onclick={end}><Square size={14} />End</button>
  {/snippet}
</Dialog>
<Confirm bind:open={confirmOpen} title="Discard this QSO?" message="It is deleted without being logged." confirmLabel="Discard" focusConfirm onconfirm={discard} />

<Dialog bind:open={dupOpen} title="QSO logged already">
  <p class="text-sm">A QSO with this call and start time is in the log already. Open it, or log another one anyway?</p>
  {#snippet footer()}
    <button class="btn" onclick={logAnyway}>Log another</button>
    <button class="btn btn-primary" onclick={openExisting}>Open existing</button>
  {/snippet}
</Dialog>
