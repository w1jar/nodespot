<script lang="ts">
  // Sound > Levels, the Advanced card: the filters, the AGC, a fixed level in every mode and the static gains (one save), the level
  // table and Reset to defaults. The sliders above it (AudioTune.svelte) save the same station: each reloads when the other saved.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { hasK4H818, hasSA818, autoPreset, resolveInterface } from '../../lib/radio';
  import { AGC_DEFAULTS, AGC_FIELDS, AGC_TARGET_FIELDS, AUDIO_ADV_KEYS, GAIN_FIELDS, audioBody, audioDirty, audioError, effectiveFlat, effectivePL, fieldError, k4h818Audio, sa818EmphasisOn, wideOffered, withKeys } from '../../lib/audio';
  import type { NumField } from '../../lib/audio';
  import { levelSnapshot, levelsAreDefault, levelsNow, overrideTarget, resetLevels, restoreLevels, signedText, targetText, tunedAtText } from '../../lib/audiolevels';
  import type { Direction, LevelSnapshot } from '../../lib/audiolevels';
  import { audioSaved } from '../../lib/audiosaved.svelte';
  import { changedNames, changedPaths, mergeDraft } from '../../lib/draft';
  import { levelerTargetOf } from '../../lib/hatlevel';
  import { levelAvailable } from '../../lib/levels';
  import { isMMDVM, levelerTargetLabel, savedHatMode, voiceLevelLabel } from '../../lib/mmdvm';
  import type { InputLevel, RadioInfo, RadioLevels, Station, StationAdvanced } from '../../lib/types';
  import Confirm from '../Confirm.svelte';
  import SaveBar from './SaveBar.svelte';
  import SwitchRow from './SwitchRow.svelte';

  let lv = $state<RadioLevels | null>(null), info = $state<RadioInfo | null>(null), inp = $state<InputLevel | null>(null);
  let saved = $state.raw<Station | null>(null), adv = $state<StationAdvanced>({}), fixedOn = $state({ rx: false, tx: false });
  let err = $state(''), busy = $state(false);
  const present = $derived(app.node?.radio.present ?? false);
  const capture = $derived(!!lv && levelAvailable(lv.CaptureVolume));
  const playback = $derived(!!lv && levelAvailable(lv.PlaybackVolume));
  const iface = $derived(saved && info ? resolveInterface(saved.radio, info.presets, autoPreset(info)) : undefined);
  const mmdvm = $derived(!!saved && isMMDVM(iface?.preset ?? saved.radio.preset));
  const hat = $derived(inp?.hat);
  const isHat = $derived(mmdvm || !!hat);
  // Flat Listen audio, which the node can brighten: a hat, or no radio at all.
  const flatListen = $derived(isHat || app.node?.radio.present === false);
  const hatMode = $derived(savedHatMode(saved?.radio.mmdvm));
  const dmrHat = $derived(hatMode === 'dmr');
  const p25Hat = $derived(hatMode === 'p25');
  const voiceDb = $derived(saved?.radio.mmdvm?.voiceLevelDb ?? 0);
  const now = $derived(saved ? levelsNow(saved.advanced) : null);
  // The gain fields that are not a slider of the sound chip card (a chip with no mixer).
  const gainFields = $derived(isHat ? GAIN_FIELDS : GAIN_FIELDS.filter((f) => (f.key === 'rxGainDb' ? capture : playback)));
  const advFields = $derived([...gainFields, ...AGC_FIELDS.filter((f) => !AGC_TARGET_FIELDS.includes(f))]);

  // Without the radio info (an old node) the SA818 port decides, as in the radio card.
  const sa818 = $derived(saved ? (info ? hasSA818(iface) : !!saved.radio.sa818Port) : false);
  // With a K4H818 the node sets both filters itself (null: any other radio).
  const k4 = $derived(saved && hasK4H818(iface) ? k4h818Audio(saved.radio.k4h818) : null);
  const canWide = $derived(!!saved && wideOffered(iface));
  const wideOn = $derived(canWide && adv.wideAudio === true); // no radio behind the device: the node leaves both filters out
  const plOn = $derived(k4 ? k4.pl : !wideOn && effectivePL(adv, sa818));
  const listenEmphOn = $derived(adv.listenEmphasis !== false); // unset is on
  // Unset is automatic: on for an SA818 whose own emphasis (as saved) is off, as the node decides it.
  const flatOn = $derived(k4 ? k4.flat : !wideOn && effectiveFlat(adv, sa818, saved?.radio.sa818Filter?.emphasis === true));
  // Software emphasis on top of the SA818's own (as last programmed) would apply it twice.
  const doubleEmphasis = $derived(sa818 && flatOn && sa818EmphasisOn(info));

  const FIXED: { dir: Direction; label: string; f: NumField }[] = [
    { dir: 'rx', label: 'Your radio on the network', f: AGC_TARGET_FIELDS[0]! },
    { dir: 'tx', label: 'Network on your radio', f: AGC_TARGET_FIELDS[1]! },
  ];
  const LABELS: [string, string][] = [
    ['flatAudio', 'Software pre- and de-emphasis'], ['plFilter', 'PL filter'], ['listenEmphasis', 'Brighter Listen audio'], ['wideAudio', 'No radio behind this USB sound device'],
    ['radioAgc', 'AGC, your radio on the network'], ['modeAgc', 'AGC, network on your radio'],
    ['rxAgcTargetDb', 'Fixed level, your radio on the network'], ['txAgcTargetDb', 'Fixed level, network on your radio'],
    ...[...GAIN_FIELDS, ...AGC_FIELDS].map((f): [string, string] => [f.key, f.label]),
  ];
  // Compared as they would be saved.
  const changed = $derived.by(() => {
    if (!saved) return [];
    const edited = withKeys(saved.advanced, adv, AUDIO_ADV_KEYS);
    if (!audioDirty(saved, edited, saved.id)) return [];
    return changedNames(changedPaths(audioBody(saved, saved.advanced, saved.id).advanced, audioBody(saved, edited, saved.id).advanced), LABELS);
  });

  function setAdv(s: Station) { adv = { ...s.advanced }; fixedOn = { rx: overrideTarget(s.advanced, 'rx') !== undefined, tx: overrideTarget(s.advanced, 'tx') !== undefined }; err = ''; }
  // With `keep`, unsaved edits stay: they go on top of what is saved now.
  async function load(keep = false) {
    try {
      const s = await api.station(), before = saved;
      const edits = keep && before && changed.length ? mergeDraft(before.advanced, $state.snapshot(adv) as StationAdvanced, s.advanced) : null, fixed = { ...fixedOn };
      saved = s; setAdv(s);
      if (edits) { adv = { ...edits }; fixedOn = fixed; }
    } catch (e) { toastError(e); }
    try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
    try { lv = await api.radio(); } catch { /* the radio may be absent */ }
    try { inp = await api.radioInput(); } catch { /* no radio */ }
  }
  // Loaded on opening, when a slider saved and when the sound chip came or went.
  $effect(() => { audioSaved.count('levels'); void present; untrack(() => load(true)); });

  function fixedToggle(dir: Direction, on: boolean) {
    const f = AGC_TARGET_FIELDS[dir === 'rx' ? 0 : 1]!;
    fixedOn[dir] = on;
    if (!on) adv[f.key] = undefined;
    else if (!Number(adv[f.key])) adv[f.key] = f.def;
  }
  async function save(ev: Event) {
    ev.preventDefault();
    if (!saved) return;
    const before = saved, edited = $state.snapshot(adv) as StationAdvanced;
    err = audioError(edited, before.id);
    if (err) return;
    busy = true;
    try {
      // Only the changed settings, over the station as saved now.
      const fresh = await api.station();
      await api.saveStation(audioBody(fresh, withKeys(fresh.advanced, mergeDraft(before.advanced, edited, fresh.advanced), AUDIO_ADV_KEYS), fresh.id));
      audioSaved.mark('advanced'); await refreshNode(); await load(); toast('Audio settings saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }

  // Over the station as saved now; unsaved edits of this card stay.
  async function put(change: (a: StationAdvanced) => StationAdvanced) {
    const fresh = await api.station();
    await api.saveStation(audioBody(fresh, change(fresh.advanced), fresh.id));
    audioSaved.mark('advanced'); await refreshNode(); await load(true);
  }
  // Reset to defaults clears the offsets, corrections and test date in one write; the fixed levels stay. Undo puts them back.
  const isDefault = $derived(!!saved && levelsAreDefault(saved.advanced));
  let askReset = $state(false), resetting = $state(false), undoSnap = $state<LevelSnapshot | null>(null);
  async function resetAll() {
    if (!saved) return;
    resetting = true;
    const snap = levelSnapshot(saved.advanced);
    try { await put((a) => resetLevels(a)); undoSnap = snap; toast('Levels are back to the defaults'); } catch (e) { toastError(e); } finally { resetting = false; }
  }
  async function undoReset() {
    const snap = undoSnap;
    if (!snap) return;
    resetting = true;
    try { await put((a) => restoreLevels(a, snap)); undoSnap = null; toast('Your levels are back'); } catch (e) { toastError(e); } finally { resetting = false; }
  }
</script>

{#snippet num(f: NumField, o: Record<string, unknown>, p: string)}
  <div class="set-row">
    <label class="label" for="{p}-{f.key}">{f.label} ({f.unit})</label>
    <input id="{p}-{f.key}" class="input tabular-nums" type="number" inputmode="numeric" min={f.min} max={f.max} step={f.step} bind:value={o[f.key] as number | undefined} placeholder={String(f.def)} />
    <p class="text-xs text-muted">{f.help}</p>
  </div>
{/snippet}

{#if saved}
  <details class="card" data-testid="audio-advanced">
    <summary class="cursor-pointer px-4 py-3 text-sm font-semibold">Advanced</summary>
    <div class="space-y-6 border-t border-line p-4">
      <form class="space-y-6" onsubmit={save}>
        {#if present && !isHat}
          <fieldset class="space-y-3" data-testid="au-filters">
            <legend class="text-sm font-semibold">Filters</legend>
            <p class="text-xs text-muted">How the radio's audio is wired. {k4 ? 'With a K4H818 the node sets these two itself.' : "The defaults suit an SA818 radio board or a radio's speaker and mic jacks."}</p>
            <div class="set-rows">
              <label class="set-switch"><input type="checkbox" checked={flatOn} disabled={!!k4 || wideOn} onchange={(e) => (adv.flatAudio = e.currentTarget.checked)} /><span>Software pre- and de-emphasis<span class="block text-xs text-muted">Adds pre-emphasis to the audio sent to the radio and de-emphasis to the audio received from it, 6 dB per octave as on two-way radios. {#if k4}On only while the K4H818's own pre/de-emphasis is off, so the audio gets it once. Its switch is on the K4H818 card in Radio, Channel.{:else}Use it when the radio's own emphasis is off: a data port or discriminator, or a SHARI or other SA818 radio with the SA818's emphasis off (the SHARI manual's setup). {sa818 ? 'On by default for an SA818, unless its own emphasis is on.' : 'Off by default.'}{/if}</span></span></label>
              <label class="set-switch"><input type="checkbox" checked={plOn} disabled={!!k4 || wideOn} onchange={(e) => (adv.plFilter = e.currentTarget.checked)} /><span>PL filter (receive)<span class="block text-xs text-muted">A 300 Hz high-pass that removes the PL tone from received audio. {k4 ? "Always on with a K4H818: some of the tone gets past the module's own filter." : sa818 ? 'Off by default for an SA818, which filters it itself.' : 'On by default.'}</span></span></label>
              {#if canWide}
                <label class="set-switch"><input type="checkbox" checked={wideOn} onchange={(e) => (adv.wideAudio = e.currentTarget.checked)} data-testid="au-wide" /><span>No radio behind this USB sound device<span class="block text-xs text-muted">For a headset, a speaker with a microphone or a similar device. AllStar calls with Opus then play and are sent at 48 kHz, their full bandwidth. The node never keys the device's PTT line, and the two filters above are off. Leave it off with a radio connected: it would not transmit.</span></span></label>
              {/if}
            </div>
            {#if doubleEmphasis}<p class="text-sm text-warn" role="alert" data-testid="double-emphasis">The SA818's emphasis is on too: the audio gets emphasis twice. Turn one of them off.</p>{/if}
          </fieldset>
        {/if}

        {#if flatListen}
          <fieldset class="space-y-3" data-testid="au-hat-filters">
            <legend class="text-sm font-semibold">Filters</legend>
            <label class="set-switch"><input type="checkbox" checked={listenEmphOn} onchange={(e) => (adv.listenEmphasis = e.currentTarget.checked)} data-testid="au-listen-emphasis" /><span>Brighter Listen audio (emphasis)<span class="block text-xs text-muted">Adds the same treble lift an analog radio's Listen has. Listen in the browser only; the air is not changed. On by default.</span></span></label>
          </fieldset>
        {/if}

        <fieldset class="space-y-3" data-testid="au-agc">
          <legend class="text-sm font-semibold">AGC</legend>
          <p class="text-xs text-muted">Evens out loud and quiet stations to a target speech level, each way. It works on audio: {isHat ? (p25Hat ? 'on this hat, the calls of every mode but P25, whose calls the leveler evens out.' : 'on a hat, the calls of AllStar, EchoLink, P25 and M17, not those of the DMR networks, YSF and NXDN, which pass as digital frames.') : 'every call through an analog radio, in any mode, including DMR+, YSF and the other digital modes decoded by the software AMBE vocoder.'} Both are on by default.</p>
          <div class="set-rows">
            {#each [{ key: 'radioAgc', label: 'Your radio on the network' }, { key: 'modeAgc', label: 'Network on your radio' }] as row (row.key)}
              {@const on = (adv[row.key] as boolean | undefined) ?? AGC_DEFAULTS[row.key as 'radioAgc' | 'modeAgc']}
              <SwitchRow label={row.label} checked={on} testid="au-{row.key}" onchange={(v) => (adv[row.key] = v)} />
            {/each}
          </div>
        </fieldset>

        <fieldset class="space-y-3" data-testid="au-fixed">
          <legend class="text-sm font-semibold">Use one fixed level in every mode</legend>
          <p class="text-xs text-muted">Instead of the target the node picks for each mode. The Level slider for that direction is then off. Targets are -40 to -6 dBFS; empty is -22.</p>
          <div class="set-rows">
              {#each FIXED as row (row.dir)}
                <div class="space-y-2">
                  <label class="set-switch"><input type="checkbox" checked={fixedOn[row.dir]} onchange={(e) => fixedToggle(row.dir, e.currentTarget.checked)} data-testid="au-fixed-{row.dir}" /><span>{row.label}</span></label>
                  {#if fixedOn[row.dir]}
                    <div class="flex items-center justify-end gap-2">
                      <label class="text-xs text-muted" for="au-{row.f.key}">Fixed level<span class="sr-only">, {row.label}</span></label>
                      <input id="au-{row.f.key}" class="input w-28 tabular-nums" type="number" inputmode="numeric" min={row.f.min} max={row.f.max} step={row.f.step} bind:value={adv[row.f.key] as number | undefined} placeholder={String(row.f.def)} aria-invalid={!!fieldError(row.f, adv[row.f.key])} />
                      <span class="shrink-0 text-xs text-muted">dBFS</span>
                    </div>
                  {/if}
                </div>
              {/each}
            </div>
        </fieldset>

        <fieldset class="space-y-3">
          <legend class="text-sm font-semibold">Gain</legend>
          <p class="text-xs text-muted">Fixed gain and the AGC's limit. The defaults suit most radios.</p>
          <div class="set-rows">{#each advFields as f (f.key)}{@render num(f, adv, 'au')}{/each}</div>
        </fieldset>

        <SaveBar {changed} {busy} error={err} ondiscard={() => saved && setAdv(saved)} />
      </form>

      {#if now}
        <details data-testid="at-details">
          <summary class="cursor-pointer text-sm font-semibold">Level details</summary>
          <div class="mt-2 space-y-3">
            <p class="text-xs text-muted" data-testid="at-tuned">{tunedAtText(saved.advanced.levelTunedAt)}</p>
            {#each [{ key: 'rx', title: 'Your radio on the network', rows: now.rx }, { key: 'tx', title: 'Network on your radio', rows: now.tx }] as g (g.key)}
              <div data-testid="at-now-{g.key}">
                <p class="text-xs font-medium">{g.title}</p>
                <table class="w-full text-xs tabular-nums">
                  <caption class="sr-only">{g.title}, in dB</caption>
                  <thead class="text-muted"><tr><th class="py-0.5 pr-1 text-left font-normal" scope="col">{g.key === 'rx' ? 'Mode' : ''}</th><th class="px-1 text-right font-normal" scope="col">Aim</th><th class="px-1 text-right font-normal" scope="col">Yours</th><th class="px-1 text-right font-normal" scope="col">Fix</th><th class="pl-1 text-right font-normal" scope="col">Total</th></tr></thead>
                  <tbody>
                    {#each g.rows as r (r.label)}
                      <tr class="border-t border-line" data-testid="at-now-row">
                        <th class="py-0.5 pr-1 text-left font-normal" scope="row">{r.label}</th>
                        {#if r.fixed}
                          <td class="px-1 text-right text-muted" colspan="3">fixed in Advanced</td>
                        {:else}
                          <td class="px-1 text-right text-muted">{r.target}</td><td class="px-1 text-right">{signedText(r.adjust)}</td><td class="px-1 text-right">{signedText(r.correction)}</td>
                        {/if}
                        <td class="pl-1 text-right font-semibold">{r.total}</td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
                {#if targetText(inp?.levels, g.key as Direction)}<p class="mt-1 text-xs text-muted tabular-nums" data-testid="at-{g.key}-details">{targetText(inp?.levels, g.key as Direction)}</p>{/if}
              </div>
            {/each}
            {#if hat && (dmrHat || p25Hat)}<p class="text-xs text-muted tabular-nums" data-testid="at-hat-details">{p25Hat ? 'P25' : 'DMR network'} calls on your radio: the leveler aims at {levelerTargetLabel(levelerTargetOf(hat))}, then the Radio volume {voiceLevelLabel(voiceDb)} applies.</p>{/if}
            <p class="text-xs text-muted">Aim is what the node tries for. Yours is your own change. Fix is the small change the guided test adds for each kind of network. Total is the sum. All in dB.</p>
          </div>
        </details>
      {/if}

      <div class="space-y-2" data-testid="au-reset">
        <h3 class="text-sm font-semibold">Reset levels</h3>
        <p class="text-xs text-muted">Clears the two sliders, the fixes from the guided test and the date of the test. Fixed levels set here are kept.</p>
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn btn-sm btn-accent-outline" disabled={isDefault || resetting} onclick={() => (askReset = true)} data-testid="at-reset">{resetting ? 'Working…' : 'Reset to defaults'}</button>
          {#if undoSnap}<button type="button" class="btn btn-sm btn-accent-outline" disabled={resetting} onclick={undoReset} data-testid="at-reset-undo">Undo</button>{/if}
        </div>
      </div>
    </div>
  </details>
  <Confirm bind:open={askReset} title="Reset to defaults?" message="This clears your own changes, the fixes from the guided test and the date of the test. Fixed levels set in Advanced are kept. You can undo it." confirmLabel="Reset" onconfirm={resetAll} />
{/if}
