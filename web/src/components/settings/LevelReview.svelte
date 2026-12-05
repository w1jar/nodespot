<script lang="ts">
  // The level review (Settings, Station, Level review): the network calls the node recorded, replayed at leveler settings you choose with the
  // same code the node runs live. Listen to a call in the browser or on the radio and rate it; export the numbers. The node does the work
  // (internal/native/node/hatreview.go); stations show only as anonymous numbers.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { agoText } from '../../lib/nowcalling';
  import {
    NOTE_MAX, PARAM_FIELDS, PARAM_TOGGLES, RATE_LABELS, REVIEW_EXPORT_NOTE, REVIEW_INTRO, REVIEW_PRIVACY, REVIEW_RADIO_NOTE, REVIEW_DELETE_ALL_ASK, REVIEW_TITLE,
    cleanNote, corrText, countsText, dbovText, didText, durationText, emptyText, groupText, lastRating, recorderText, sameParams, setParam, stationText, statsText,
  } from '../../lib/levelreview';
  import type { LevelParams, ReviewCall, ReviewList } from '../../lib/types';

  let data = $state<ReviewList | null>(null), params = $state<LevelParams | null>(null);
  let busy = $state(false), loading = $state(true), err = $state('');
  let playing = $state(''), audioUrl = $state(''), radioBusy = $state('');
  let open = $state(''), note = $state('');

  const defaults = $derived(data?.defaults ?? null);
  const live = $derived(!!params && !!defaults && sameParams(params, defaults));
  const calls = $derived(data?.calls ?? []);
  const ago = (at: string) => agoText(Math.max(0, Math.round((Date.now() - Date.parse(at)) / 1000)));

  async function load(replay = false) {
    busy = true; err = '';
    try {
      const d = replay && params ? await api.reviewReplay(params) : await api.reviewList();
      data = d;
      if (!params) params = { ...d.defaults };
    } catch (e) { err = e instanceof Error ? e.message : String(e); } finally { busy = false; loading = false; }
  }
  $effect(() => { untrack(() => load()); });
  $effect(() => () => { if (audioUrl) URL.revokeObjectURL(audioUrl); });

  const replay = () => load(true);
  function reset() { if (defaults) params = { ...defaults }; return load(true); }
  function edit(key: keyof LevelParams, raw: string) { if (params) params = setParam(params, key, raw); }

  async function listen(c: ReviewCall) {
    playing = c.id;
    try {
      const blob = await api.reviewWav(c.id, params ?? undefined);
      if (audioUrl) URL.revokeObjectURL(audioUrl);
      audioUrl = URL.createObjectURL(blob);
    } catch (e) { toastError(e); playing = ''; }
  }
  async function onRadio(c: ReviewCall) {
    radioBusy = c.id;
    try { const r = await api.reviewPlay(c.id, params ?? undefined); toast(r.started ? 'Playing on the radio' : 'Not started'); } catch (e) { toastError(e); } finally { radioBusy = ''; }
  }
  async function rate(c: ReviewCall, verdict: string) {
    try { await api.reviewRate(c.id, verdict, cleanNote(note), params ?? undefined); note = ''; toast('Rating saved'); await load(true); } catch (e) { toastError(e); }
  }
  async function remove(c: ReviewCall) {
    try { await api.reviewDelete(c.id); if (open === c.id) open = ''; if (playing === c.id) playing = ''; await load(true); toast('Recording deleted'); } catch (e) { toastError(e); }
  }
  async function removeAll() {
    if (typeof confirm === 'function' && !confirm(REVIEW_DELETE_ALL_ASK)) return;
    try { await api.reviewDeleteAll(); open = ''; playing = ''; await load(true); toast('Recordings deleted'); } catch (e) { toastError(e); }
  }
  async function exportAs(fmt: 'json' | 'csv') {
    busy = true;
    try { const n = await api.reviewExport(fmt, params ?? undefined); toast(`Saved ${n}`); } catch (e) { toastError(e); } finally { busy = false; }
  }
  const tone = (c: ReviewCall) => (c.ratings.at(-1)?.verdict === 'good' ? 'text-ok' : c.ratings.length ? 'text-warn' : 'text-muted');
</script>

<div class="space-y-4" data-testid="level-review">
  <h2 class="text-lg font-semibold">{REVIEW_TITLE}</h2>
  <p class="text-sm text-muted">{REVIEW_INTRO}</p>
  <p class="text-xs text-muted" data-testid="lr-privacy">{REVIEW_PRIVACY}</p>
  {#if err}<p class="text-sm text-warn" role="alert" data-testid="lr-error">{err}</p>{/if}

  {#if loading}
    <p class="text-sm text-muted" role="status">Loading</p>
  {:else if data}
    <p class="text-sm tabular-nums" data-testid="lr-recorder">{recorderText(data.recorder)}</p>

    {#if params && defaults}
      <section class="space-y-3 rounded border border-line p-3" aria-label="Replay settings" data-testid="lr-params">
        <h3 class="text-sm font-semibold">Replay settings {#if live}<span class="font-normal text-muted">(the live settings)</span>{/if}</h3>
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {#each PARAM_FIELDS as f (f.key)}
            <label class="block text-sm" title={f.help}>
              <span>{f.label} <span class="text-xs text-muted">({f.unit}, live {defaults[f.key]})</span></span>
              <input class="mt-1 w-full rounded border border-line bg-bg px-2 py-1 tabular-nums" type="number" min={f.min} max={f.max} step={f.step} value={params[f.key] as number} onchange={(e) => edit(f.key, e.currentTarget.value)} data-testid="lr-p-{f.key}" />
            </label>
          {/each}
        </div>
        <div class="flex flex-wrap gap-x-6 gap-y-1">
          {#each PARAM_TOGGLES as t (t.key)}
            <label class="flex items-center gap-2 text-sm" title={t.help}><input type="checkbox" class="size-4 accent-[var(--accent)]" checked={params[t.key]} onchange={(e) => params && (params = { ...params, [t.key]: e.currentTarget.checked })} data-testid="lr-p-{t.key}" />{t.label}</label>
          {/each}
        </div>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={replay} data-testid="lr-replay">Replay at these settings</button>
          <button type="button" class="btn btn-sm" disabled={busy || live} onclick={reset} data-testid="lr-reset">Use the live settings</button>
        </div>
      </section>
    {/if}

    <section class="space-y-1" aria-label="Summary" data-testid="lr-summary">
      <p class="text-sm font-semibold tabular-nums" data-testid="lr-count">{data.summary.calls} {data.summary.calls === 1 ? 'call' : 'calls'}{#if data.skipped} · {data.skipped} could not be decoded{/if}</p>
      {#each data.summary.replay as s (s.mode)}<p class="text-sm tabular-nums" data-testid="lr-stats">{statsText(s)}</p>{/each}
      {#if data.summary.live.length && !live}
        <p class="text-xs text-muted">As the node did it live:</p>
        {#each data.summary.live as s (s.mode)}<p class="text-xs text-muted tabular-nums">{statsText(s)}</p>{/each}
      {/if}
      <p class="text-sm tabular-nums" data-testid="lr-ratings">Ratings: {countsText(data.summary.ratings)}{#if !live} · at these settings: {countsText(data.summary.ratingsHere)}{/if}</p>
    </section>

    <div class="flex flex-wrap gap-2">
      <button type="button" class="btn btn-sm" disabled={busy || !calls.length} onclick={() => exportAs('json')} data-testid="lr-export-json">Export JSON</button>
      <button type="button" class="btn btn-sm" disabled={busy || !calls.length} onclick={() => exportAs('csv')} data-testid="lr-export-csv">Export CSV</button>
      <button type="button" class="btn btn-sm" disabled={busy || !calls.length} onclick={removeAll} data-testid="lr-delete-all">Delete all recordings</button>
    </div>
    <p class="text-xs text-muted">{REVIEW_EXPORT_NOTE}</p>

    {#if !calls.length}
      <p class="text-sm text-muted" data-testid="lr-empty">{emptyText(data.recorder)}</p>
    {:else}
      <ul class="space-y-2" data-testid="lr-calls">
        {#each calls as c (c.id)}
          <li class="rounded border border-line p-2" data-testid="lr-call">
            <button type="button" class="block w-full text-left" aria-expanded={open === c.id} onclick={() => (open = open === c.id ? '' : c.id)} data-testid="lr-row">
              <span class="flex flex-wrap justify-between gap-x-3 text-sm tabular-nums">
                <span>{ago(c.start)} · {c.mode.toUpperCase()} · {c.network}</span>
                <span>{stationText(c.station)}{#if groupText(c.group)} · {groupText(c.group)}{/if} · {durationText(c.durationMs)}</span>
              </span>
              <span class="flex flex-wrap justify-between gap-x-3 text-xs text-muted tabular-nums">
                <span>{#if c.live.estimateDbov !== undefined}estimate {dbovText(c.live.estimateDbov)} · {/if}decoded {dbovText(c.live.callDbov)}</span>
                <span data-testid="lr-did">{didText(c.live)}</span>
              </span>
              {#if c.replay && !live}
                <span class="block text-xs tabular-nums" data-testid="lr-replayed">At these settings: {didText(c.replay)}{#if c.replay.hold} ({c.replay.hold}){/if}</span>
              {/if}
              {#if lastRating(c)}<span class="block text-xs {tone(c)}" data-testid="lr-rated">Rated {lastRating(c)}{#if c.ratings.length > 1} (and {c.ratings.length - 1} more){/if}</span>{/if}
            </button>
            {#if open === c.id}
              <div class="mt-2 space-y-2 border-t border-line pt-2" data-testid="lr-detail">
                {#if c.replay}
                  <p class="text-xs text-muted tabular-nums">Replay: started at {corrText(c.replay.startDb)}, mean {corrText(c.replay.avgGainDb)}, gain {corrText(c.replay.minGainDb)} to {corrText(c.replay.maxGainDb)}, leveled {dbovText(c.replay.leveledDbov)}</p>
                {/if}
                <div class="flex flex-wrap gap-2">
                  <button type="button" class="btn btn-sm" onclick={() => listen(c)} data-testid="lr-listen">Play here</button>
                  <button type="button" class="btn btn-sm" disabled={radioBusy === c.id} onclick={() => onRadio(c)} data-testid="lr-radio">Play on radio</button>
                  <button type="button" class="btn btn-sm" onclick={() => remove(c)} data-testid="lr-delete">Delete</button>
                </div>
                {#if playing === c.id && audioUrl}<!-- svelte-ignore a11y_media_has_caption --><audio controls autoplay src={audioUrl} class="w-full" data-testid="lr-audio"></audio>{/if}
                <p class="text-xs text-muted">{REVIEW_RADIO_NOTE}</p>
                <div class="flex flex-wrap items-center gap-2">
                  <input class="min-w-0 flex-1 rounded border border-line bg-bg px-2 py-1 text-sm" type="text" maxlength={NOTE_MAX} placeholder="Note (optional)" aria-label="Note" bind:value={note} data-testid="lr-note" />
                  {#each Object.entries(RATE_LABELS) as [v, label] (v)}
                    <button type="button" class="btn btn-sm" onclick={() => rate(c, v)} data-testid="lr-rate-{v}">{label}</button>
                  {/each}
                </div>
                {#if c.ratings.length}
                  <ul class="space-y-0.5 text-xs text-muted" data-testid="lr-rating-list">
                    {#each c.ratings as r (r.id)}<li>{ago(r.at)}: {RATE_LABELS[r.verdict] ?? r.verdict}{r.note ? ` · ${r.note}` : ''} · target {r.params.targetDb} dBov, hold {r.params.holdSpeechSec} s</li>{/each}
                  </ul>
                {/if}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>
