<script lang="ts">
  // The Audio tab, arranged by direction. From the top: the linked warning, the guided test (a sound chip: listen and talk; a DMR hat: listen
  // only, which sets the leveler's target loudness and the Radio volume), "Network on your radio" (how others sound to you) and "Your radio on the network" (how you sound to others),
  // each with a row for each group of modes, the live receive meter, the sound chip (analog radio only) and Advanced (filters, AGC, a
  // fixed level, the level details and Reset to defaults).
  // Saving: the level offsets (station.advanced rxLevelDb, txLevelDb), the hat's controls, the sound chip's
  // mixer and the gain sliders save when let go; Advanced has its own Save and Revert. Everything applies without a restart.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { router } from '../../lib/router.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { hasSA818, autoPreset, resolveInterface } from '../../lib/radio';
  import { wantsAutosetFocus } from '../../lib/tuning';
  import { AGC_DEFAULTS, AGC_FIELDS, AGC_TARGET_FIELDS, AUDIO_ADV_KEYS, GAIN_FIELDS, audioBody, audioDirty, audioError, effectiveFlat, effectivePL, fieldError, sa818EmphasisOn, withKeys } from '../../lib/audio';
  import type { NumField } from '../../lib/audio';
  import { BRIDGE_GROUPS, DIRECTIONS, LEVEL_MAX, LEVEL_MIN, LEVEL_STEP, PASS_GROUPS, fixedLevelText, groupsLabel, levelSnapshot, levelsAreDefault, levelsNow, linkedNotice, offsetText, offsetWord, offsetsDirty, offsetsOf, overrideTarget, parrotAvailable, resetLevels, restoreLevels, signedText, speechLevelText, targetText, totalText, totalWithVolume, transmissionDetail, transmissionText, tunedAtText, withOffsets } from '../../lib/audiolevels';
  import type { Direction, LevelSnapshot, Offsets } from '../../lib/audiolevels';
  import { autosetRunning, autosetText, barPercent, dbText, fractionStep, hasSteps, isHot, levelAvailable, levelFraction, levelPercent, levelText, reportSummary, rxDetails, rxVerdict, stepFraction, stepText, targetBand } from '../../lib/levels';
  import { HAT_LEVELER_HELP, HAT_LEVELER_LABEL, HAT_LEVELER_NO_VOCODER, HAT_OUT_HELP, HAT_OUT_LABEL, HAT_SAMPLE_HELP, HAT_SAMPLE_LABEL, HAT_TARGET_HELP, HAT_TARGET_LABEL, levelerTargetOf, sampleDisabledReason, targetDisabledReason } from '../../lib/hatlevel';
  import { LEVELER_TARGET_MAX, LEVELER_TARGET_MIN, LEVELER_TARGET_STEP, levelerTargetBody, levelerTargetLabel } from '../../lib/mmdvm';
  import { HAT_BRIDGE_TRIM_HELP, MMDVM_VOICE_LEVEL_HELP, OUT_LEVEL_MAX, RADIO_VOLUME_LABEL, OUT_LEVEL_MIN, OUT_LEVEL_STEP, VOICE_STOP_MAX, isMMDVM, levelerBody, outLevelBody, outLevelLabel, voiceLevelBody, voiceLevelLabel, voiceStopDb, voiceStopOf } from '../../lib/mmdvm';
  import { linkedTargets, modeTitle, targetLine } from '../../lib/modes';
  import { stationBody } from '../../lib/station';
  import type { AutosetStatus, InputLevel, RadioInfo, RadioLevels, Station, StationAdvanced } from '../../lib/types';
  import GuidedTune from './GuidedTune.svelte';
  import HatLevelCard from './HatLevelCard.svelte';
  import HatDetails from './HatDetails.svelte';
  import Confirm from '../Confirm.svelte';
  import LevelSlider from './LevelSlider.svelte';
  import SwitchRow from './SwitchRow.svelte';
  import SampleButton from './SampleButton.svelte';
  import BrowserMic from './BrowserMic.svelte';

  let lv = $state<RadioLevels | null>(null), info = $state<RadioInfo | null>(null), saved = $state<Station | null>(null), adv = $state<StationAdvanced>({});
  let edit = $state<Offsets>({ rx: 0, tx: 0 }), fixedOn = $state({ rx: false, tx: false }), inp = $state<InputLevel | null>(null);
  let err = $state(''), busy = $state(false), offBusy = $state(false), hatBusy = $state(false), toneBusy = $state(false), sw = $state(false);
  const present = $derived(app.node?.radio.present ?? false);
  const chk = 'mt-0.5 size-4 accent-[var(--accent)]';
  const dirty = $derived(!!saved && audioDirty(saved, withKeys(saved.advanced, adv, AUDIO_ADV_KEYS), saved.id));
  const offDirty = $derived(!!saved && offsetsDirty(saved.advanced, edit));
  const now = $derived(saved ? levelsNow(saved.advanced) : null);
  const capture = $derived(!!lv && levelAvailable(lv.CaptureVolume));
  const playback = $derived(!!lv && levelAvailable(lv.PlaybackVolume));
  const mmdvm = $derived(!!saved && isMMDVM((info ? resolveInterface(saved.radio, info.presets, autoPreset(info))?.preset : undefined) ?? saved.radio.preset));
  // A hat: the radio's calls pass as digital frames, so there is no sound chip, no test tone and no guided test.
  const hat = $derived(inp?.hat);
  const isHat = $derived(mmdvm || !!hat);
  // In DMR hat mode the AGC and static gains apply to the calls the hat bridges through the software AMBE vocoder (AllStar, EchoLink, P25, M17).
  const dmrHat = $derived(!saved?.radio.mmdvm?.experimentalModes || !saved.radio.mmdvm.hatMode || saved.radio.mmdvm.hatMode === 'dmr');
  const agcShown = $derived(!isHat || dmrHat);
  // The static gain fields not used as a slider of the sound chip.
  const gainFields = $derived(isHat ? GAIN_FIELDS : GAIN_FIELDS.filter((f) => (f.key === 'rxGainDb' ? capture : playback)));
  const advFields = $derived([...gainFields, ...AGC_FIELDS.filter((f) => !AGC_TARGET_FIELDS.includes(f))]);
  const tone = $derived(!!app.node?.radio.testTone);
  const echoActive = $derived(app.node?.active === 'echotest');

  // Each row is titled by the groups of its modes that are set up, and left out when none is.
  const passLabel = $derived(groupsLabel(PASS_GROUPS, app.modes));
  const bridgeLabel = $derived(groupsLabel(BRIDGE_GROUPS, app.modes));
  const showPass = $derived(isHat && !!passLabel);
  const showBridge = $derived(isHat ? !!bridgeLabel : true);
  const bridgeTitle = $derived(isHat ? bridgeLabel : 'All modes');

  // Without the radio info (an old node) the SA818 port decides, as in the radio card.
  const sa818 = $derived(saved ? (info ? hasSA818(resolveInterface(saved.radio, info.presets, autoPreset(info))) : !!saved.radio.sa818Port) : false);
  const plOn = $derived(effectivePL(adv, sa818));
  const listenEmphOn = $derived(adv.listenEmphasis !== false); // unset is on
  // Unset is automatic: on for an SA818 whose own emphasis (as saved) is off, as the node decides it.
  const flatOn = $derived(effectiveFlat(adv, sa818, saved?.radio.sa818Filter?.emphasis === true));
  // Software emphasis on top of the SA818's own (as last programmed) would apply it twice.
  const doubleEmphasis = $derived(sa818 && flatOn && sa818EmphasisOn(info));

  // ---- Loading. A form with unsaved edits keeps them when something else saved meanwhile.
  function setAdv(s: Station) { adv = { ...s.advanced }; fixedOn = { rx: overrideTarget(s.advanced, 'rx') !== undefined, tx: overrideTarget(s.advanced, 'tx') !== undefined }; err = ''; }
  function setEdit(s: Station) { edit = offsetsOf(s.advanced); }
  async function loadLevels() { try { lv = await api.radio(); } catch { /* the radio may be absent */ } }
  async function load(reset: 'adv' | 'off' | 'all' | '' = '') {
    try {
      const s = await api.station();
      const keepAdv = !!saved && dirty && reset !== 'adv' && reset !== 'all', keepOff = !!saved && offDirty && reset !== 'off' && reset !== 'all';
      saved = s;
      if (!keepAdv) setAdv(s);
      if (!keepOff) setEdit(s);
    } catch (e) { toastError(e); }
    try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
    await loadLevels();
  }
  $effect(() => { untrack(() => load('all')); const t = setInterval(loadLevels, 2000); return () => clearInterval(t); });

  // The live bar and the node's summary of the last transmission, kept until the next one: polled fast only while the node hears the
  // radio, and only while the page is visible.
  const band = targetBand();
  const lastRx = $derived(inp?.lastRx ?? app.node?.radio.lastRx);
  const agcOn = $derived((adv.radioAgc as boolean | undefined) ?? AGC_DEFAULTS.radioAgc);
  const agcMax = $derived(Number(adv.agcMaxDb) > 0 ? Number(adv.agcMaxDb) : 18);
  const atBottom = $derived(!!lv && levelAvailable(lv.CaptureVolume) && lv.CaptureVolume <= 0);
  const verdict = $derived(rxVerdict(lastRx, agcOn, { atBottom, boost: !!lv?.BoostAvailable && !!lv.Boost, module: sa818 || !!info?.interface?.k4h818 }));
  const receiving = $derived(!!(app.node?.radio.cos || inp?.cos));
  const speech = $derived(transmissionText(lastRx));
  const speechTech = $derived([transmissionDetail(lastRx), speechLevelText(lastRx)].filter(Boolean).join(' · '));
  let visible = $state(typeof document === 'undefined' || document.visibilityState !== 'hidden');
  $effect(() => { const f = () => (visible = document.visibilityState !== 'hidden'); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });
  async function poll() { try { inp = await api.radioInput(); } catch { /* no radio, or the node is down */ } }
  $effect(() => { if (!visible) return; poll(); const t = setInterval(poll, receiving ? 250 : 2000); return () => clearInterval(t); });

  // ---- The linked warning: level changes reach the other end at once.
  const active = $derived(app.node?.active ?? '');
  const modeInfo = $derived(app.modes.find((m) => m.name === active));
  const link = $derived(linkedNotice(active, app.node?.mode?.state, modeInfo?.title || modeTitle(active, app.modes), linkedTargets(app.node?.mode).map((t) => targetLine(t, modeInfo))));
  const parrot = $derived(parrotAvailable(app.modes));
  let switching = $state(false);
  async function toParrot() { switching = true; try { await api.select('echotest'); toast('Parrot is active'); } catch (e) { toastError(e); } finally { switching = false; } }

  // ---- The level offsets: only these keys change, over the station as saved now.
  async function put(change: (a: StationAdvanced) => StationAdvanced) {
    const fresh = await api.station();
    await api.saveStation(audioBody(fresh, change(fresh.advanced), fresh.id));
    await refreshNode(); await load('off'); await poll();
  }
  // A slider saves when let go: only its own direction changes, over the station as stored now. On an error it goes back to the saved value.
  async function saveOffset(dir: Direction, v: number) {
    offBusy = true;
    try { await put((a) => withOffsets(a, { ...offsetsOf(a), [dir]: v })); toast('Audio level saved'); } catch (e) { toastError(e); if (saved) setEdit(saved); } finally { offBusy = false; }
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

  // ---- The hat's controls save when let go, each over the station as stored now, and apply from the next call.
  let voiceStop = $state(VOICE_STOP_MAX), out = $state(0), target = $state(-38), sampleBusy = $state(false);
  const savedVoice = $derived(saved?.radio.mmdvm?.voiceLevelDb ?? 0);
  $effect(() => { voiceStop = voiceStopOf(savedVoice); });
  // The guided test can save a volume between the slider's stops: it is shown as saved until the slider is moved.
  const voiceDb = $derived(voiceStop === voiceStopOf(savedVoice) ? savedVoice : voiceStopDb(voiceStop));
  $effect(() => { out = hat?.outLevelDb ?? 0; });
  $effect(() => { target = levelerTargetOf(hat); });
  const targetOff = $derived(hat ? targetDisabledReason(hat) : '');
  async function saveTarget(db: number) {
    if (!(await hatSave((s) => levelerTargetBody(s, db), `Target loudness ${levelerTargetLabel(db)}`))) target = levelerTargetOf(hat);
  }
  // Play sample: the guided test's sample voice through the hat as a DMR call, at the saved target and Radio volume.
  async function playSample(stop = false) {
    sampleBusy = true;
    try { const h = stop ? await api.hatSampleStop() : await api.hatSample(); if (inp) inp = { ...inp, hat: h }; } catch (e) { toastError(e); } finally { sampleBusy = false; }
    await poll();
  }
  // While the sample plays, its state comes from the level poll.
  $effect(() => { if (!hat?.samplePlaying) return; const t = setInterval(poll, 500); return () => clearInterval(t); });
  async function hatSave(change: (s: Station) => Station, done: string) {
    hatBusy = true;
    try { await api.saveStation(stationBody(change(await api.station()), false)); await refreshNode(); await load(); await poll(); toast(done); return true; } catch (e) { toastError(e); return false; } finally { hatBusy = false; }
  }
  async function saveVoice() {
    const db = voiceStopDb(voiceStop);
    if (!(await hatSave((s) => voiceLevelBody(s, db), 'Radio volume saved'))) voiceStop = voiceStopOf(saved?.radio.mmdvm?.voiceLevelDb ?? 0);
  }
  async function toggleLeveler(on: boolean, box: HTMLInputElement) {
    if (!(await hatSave((s) => levelerBody(s, on), on ? 'Leveler on' : 'Leveler off'))) box.checked = hat?.levelerOn ?? false;
  }
  async function saveOut(db: number) {
    if (!(await hatSave((s) => outLevelBody(s, db), db ? `Outgoing level ${outLevelLabel(db)}` : 'Outgoing level unchanged'))) out = hat?.outLevelDb ?? 0;
  }

  // ---- The sound chip: the receive auto-set, in which the node listens to one transmission and sets the capture step.
  let auto = $state<AutosetStatus | null>(null);
  const autoRunning = $derived(autosetRunning(auto));
  async function pollAuto() {
    try {
      // A finished run from before this page opened is not shown again.
      const was = autoRunning, st = await api.radioAutoset();
      auto = was || autosetRunning(st) ? st : null;
      if (was && !autosetRunning(st)) { await loadLevels(); await refreshNode(); }
    } catch { /* the node may be down */ }
  }
  $effect(() => { if (present) untrack(pollAuto); });
  $effect(() => { if (!autoRunning) return; const t = setInterval(pollAuto, 500); return () => clearInterval(t); });
  // Opened from the dashboard reminder ("Tune now", #/settings/station/audio?tune=1): Auto-set scrolls into view and is highlighted for
  // a few seconds once it is drawn (it needs the chip's levels, which load after the page).
  const focusAuto = wantsAutosetFocus(untrack(() => router.query));
  let autoBtn = $state<HTMLButtonElement | null>(null), emphasize = $state(false);
  $effect(() => {
    if (!focusAuto || !autoBtn) return;
    const b = autoBtn;
    b.scrollIntoView({ block: 'center', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
    b.focus({ preventScroll: true });
    emphasize = true;
    const t = setTimeout(() => (emphasize = false), 4000);
    return () => clearTimeout(t);
  });
  async function startAuto() { try { auto = await api.startAutoset(); } catch (e) { toastError(e); } }
  async function cancelAuto() { try { auto = await api.cancelAutoset(); } catch (e) { toastError(e); } }

  // The sound chip's sliders sit on its hardware steps; while one is dragged its label shows the step.
  const rxSteps = $derived(lv && capture && hasSteps(lv.CaptureSteps) ? lv.CaptureSteps : 0);
  const txSteps = $derived(lv && playback && hasSteps(lv.PlaybackSteps) ? lv.PlaybackSteps : 0);
  let rxDrag = $state<number | null>(null), txDrag = $state<number | null>(null);

  async function setLevel(p: { rxVolume?: number; txVolume?: number; rxBoost?: boolean }) { try { lv = await api.setRadio(p); await refreshNode(); } catch (e) { toastError(e); } }
  // A gain slider (a chip without a mixer) saves that one key at once, over the station as saved now.
  async function setGain(key: 'rxGainDb' | 'txGainDb', v: number) {
    adv[key] = v || undefined;
    try {
      const fresh = await api.station();
      const body = audioBody(fresh, withKeys(fresh.advanced, { [key]: v || undefined }, [key]), fresh.id);
      await api.saveStation(body); saved = { ...fresh, advanced: body.advanced };
    } catch (e) { toastError(e); }
  }
  const gainOf = (key: 'rxGainDb' | 'txGainDb') => { const n = Number(adv[key] ?? 0); return Number.isFinite(n) ? n : 0; };
  const gainText = (n: number) => `${n > 0 ? '+' : ''}${n.toFixed(1)} dB`;

  async function sendTone() {
    toneBusy = true;
    try { await api.testTone(5); await refreshNode(); } catch (e) { toastError(e); } finally { toneBusy = false; }
  }
  async function stopTone() {
    toneBusy = true;
    try { await api.stopTestTone(); await refreshNode(); } catch (e) { toastError(e); } finally { toneBusy = false; }
  }
  async function useEcho() {
    sw = true;
    try { await api.select('echotest'); await refreshNode(); toast('Parrot is active. Key up, talk, and listen to the playback.'); } catch (e) { toastError(e); } finally { sw = false; }
  }

  // ---- Advanced: a fixed level in every mode, the AGC, the filters and the static gains. One Save and Revert.
  function fixedToggle(dir: Direction, on: boolean) {
    const f = AGC_TARGET_FIELDS[dir === 'rx' ? 0 : 1]!;
    fixedOn[dir] = on;
    if (!on) adv[f.key] = undefined;
    else if (!Number(adv[f.key])) adv[f.key] = f.def;
  }
  async function save(ev: Event) {
    ev.preventDefault();
    if (!saved) return;
    err = audioError(adv, saved.id);
    if (err) return;
    busy = true;
    try {
      // Only these keys change, over the station as saved now.
      const fresh = await api.station();
      await api.saveStation(audioBody(fresh, withKeys(fresh.advanced, adv, AUDIO_ADV_KEYS), fresh.id));
      await refreshNode(); await load('adv'); toast('Audio settings saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  const verdictClass = (k: string) => (k === 'good' ? 'text-ok' : k === 'none' ? 'text-muted' : 'text-warn');
</script>

{#snippet num(f: NumField, o: Record<string, unknown>, p: string)}
  <div>
    <label class="label" for="{p}-{f.key}">{f.label} ({f.unit})</label>
    <input id="{p}-{f.key}" class="input tabular-nums" type="number" inputmode="numeric" min={f.min} max={f.max} step={f.step} bind:value={o[f.key] as number | undefined} placeholder={String(f.def)} />
    <p class="mt-1 text-xs text-muted">{f.help}</p>
  </div>
{/snippet}

{#snippet gainSlider(key: 'rxGainDb' | 'txGainDb', label: string)}
  {@const f = GAIN_FIELDS.find((x) => x.key === key)!}
  <label class="label" for="au-{key}">{label}: {gainText(gainOf(key))}</label>
  <input id="au-{key}" class="w-full accent-[var(--accent)]" type="range" min={f.min} max={f.max} step={f.step} value={gainOf(key)} onchange={(e) => setGain(key, +e.currentTarget.value)} />
{/snippet}

<!-- One level offset (-6 to +6 dB on the node's target), or its fixed level when one is set in Advanced. -->
{#snippet offsetSlider(dir: Direction)}
  {#if saved && now}
    {@const fixed = fixedLevelText(saved.advanced, dir)}
    <LevelSlider id="au-{dir}-range" label="Level" testid="au-{dir}" min={LEVEL_MIN} max={LEVEL_MAX} step={LEVEL_STEP} bind:value={edit[dir]} disabled={!!fixed || offBusy}
      valueText={fixed ? 'Fixed' : dir === 'tx' && hat && dmrHat ? totalWithVolume(totalText(now[dir]), voiceDb) : totalText(now[dir])} valuetext="{offsetWord(edit[dir])}, {offsetText(edit[dir])}" ends={['Quieter', 'Normal', 'Louder']}
      note={fixed} onchange={(v) => saveOffset(dir, v)} />
  {/if}
{/snippet}

{#snippet saveRow(on: boolean, reverts: () => void, pending: boolean)}
  <div class="flex flex-wrap items-center gap-2">
    <button class="btn btn-primary" type="submit" disabled={pending || !on}>{pending ? 'Saving…' : 'Save'}</button>
    <button class="btn btn-accent-outline" type="button" disabled={pending || !on} onclick={reverts}>Revert</button>
    {#if on}<span class="badge" role="status">Unsaved changes</span>{/if}
  </div>
{/snippet}

<div class="space-y-4">
  {#if link}
    <div class="card flex flex-wrap items-center gap-2 border-warn p-3" data-testid="at-linked">
      <p class="min-w-0 flex-1 text-sm text-warn" role="status">{link}</p>
      {#if parrot}<button type="button" class="btn btn-sm btn-accent-outline" disabled={switching} onclick={toParrot} data-testid="at-parrot">{switching ? 'Switching…' : 'Switch to Parrot'}</button>{/if}
    </div>
  {/if}

  <!-- The guided test comes first. On a hat it plays its sample as a DMR call, so a YSF or NXDN hat has none (the node answers "hat"). -->
  {#if (present && !isHat) || (hat && dmrHat)}
    <div class="card p-4" data-testid="au-guided"><GuidedTune hat={isHat} peakDb={inp?.peakDb ?? -90} {receiving} onchange={() => { load('all'); refreshNode(); poll(); }} /></div>
  {/if}

  {#if !saved}
    <p class="text-sm text-muted">Loading…</p>
  {:else}
    <div class="space-y-4" data-testid="au-levels">
      {#if showPass || showBridge}
        <section class="card space-y-4 p-4" aria-label="Network on your radio" data-testid="au-box-in">
          <div>
            <h2 class="text-base font-semibold">Network on your radio</h2>
            <p class="text-xs text-muted">How other stations sound to you.</p>
          </div>
          {#if hat && dmrHat}
            <!-- The hat driver applies this to everything it sends to the radio, every mode, so it sits above both rows. A YSF or NXDN hat has no such shift. -->
            <LevelSlider id="au-vlevel" label={RADIO_VOLUME_LABEL} testid="au-volume" sliderTestid="mm-vlevel" min={0} max={VOICE_STOP_MAX} step={1} bind:value={voiceStop} disabled={hatBusy}
              valueText={voiceLevelLabel(voiceDb)} ends={['Quieter', 'As received']} help={MMDVM_VOICE_LEVEL_HELP} onchange={saveVoice} />
          {/if}
          {#if showPass}
            <div class="space-y-3 border-t border-line pt-3" data-testid="au-row-in-pass">
              <h3 class="text-sm font-semibold">{passLabel}</h3>
              {#if hat}
                <SwitchRow label={HAT_LEVELER_LABEL} checked={hat.levelerOn && !hat.vocoderMissing} disabled={hatBusy || hat.vocoderMissing} note={hat.vocoderMissing ? HAT_LEVELER_NO_VOCODER : ''} help={HAT_LEVELER_HELP} testid="hat-leveler-toggle" onchange={toggleLeveler} />
                <!-- The leveler's target loudness: not the radio level check's target for your own transmissions, which stays at -38 dBov. -->
                <LevelSlider id="hat-target" label={HAT_TARGET_LABEL} testid="hat-target" sliderTestid="hat-target-slider" min={LEVELER_TARGET_MIN} max={LEVELER_TARGET_MAX} step={LEVELER_TARGET_STEP} bind:value={target}
                  disabled={hatBusy || !!targetOff} valueText={levelerTargetLabel(target)} ends={['Quieter', 'Louder']} note={targetOff} help={HAT_TARGET_HELP} onchange={saveTarget}>
                  {#if dmrHat}
                    <div class="space-y-1 pt-1" data-testid="hat-sample">
                      <SampleButton label={HAT_SAMPLE_LABEL} playing={!!hat.samplePlaying} busy={sampleBusy} reason={sampleDisabledReason(hat)} testid="hat-sample-btn" onplay={() => playSample()} onstop={() => playSample(true)} />
                      {#if hat.sampleError && !hat.samplePlaying}<p class="text-xs text-warn" role="status" data-testid="hat-sample-error">{hat.sampleError}</p>{/if}
                      <p class="text-xs text-muted">{HAT_SAMPLE_HELP}</p>
                    </div>
                  {/if}
                </LevelSlider>
              {/if}
            </div>
          {/if}
          {#if showBridge}
            <div class="space-y-3 border-t border-line pt-3" data-testid="au-row-in-bridge">
              <h3 class="text-sm font-semibold">{bridgeTitle}</h3>
              {@render offsetSlider('tx')}
              {#if hat && dmrHat}<p class="text-xs text-muted" data-testid="au-bridge-trim-help">{HAT_BRIDGE_TRIM_HELP}</p>{/if}
            </div>
          {/if}
          {#if hat}
            <details class="border-t border-line pt-3" data-testid="au-leveler-details">
              <summary class="cursor-pointer text-sm font-medium">Auto-leveler details</summary>
              <div class="mt-3"><HatDetails {hat} onchange={() => { load(); poll(); }} /></div>
            </details>
          {/if}
        </section>
      {/if}

      {#if showPass || showBridge}
        <section class="card space-y-4 p-4" aria-label="Your radio on the network" data-testid="au-box-out">
          <div>
            <h2 class="text-base font-semibold">Your radio on the network</h2>
            <p class="text-xs text-muted">How you sound to other stations.</p>
          </div>
          {#if showPass}
            <div class="space-y-3 border-t border-line pt-3" data-testid="au-row-out-pass">
              <h3 class="text-sm font-semibold">{passLabel}</h3>
              {#if hat}
                <LevelSlider id="hat-out-level" label={HAT_OUT_LABEL} testid="hat-out" sliderTestid="hat-out-slider" min={OUT_LEVEL_MIN} max={OUT_LEVEL_MAX} step={OUT_LEVEL_STEP} bind:value={out} disabled={hatBusy}
                  valueText={outLevelLabel(out)} ends={['Quieter', 'Louder']} help={HAT_OUT_HELP} onchange={saveOut} />
              {/if}
            </div>
          {/if}
          {#if showBridge}
            <div class="space-y-3 border-t border-line pt-3" data-testid="au-row-out-bridge">
              <h3 class="text-sm font-semibold">{bridgeTitle}</h3>
              {@render offsetSlider('rx')}
            </div>
          {/if}
        </section>
      {/if}

      <!-- The browser's own microphone (push-to-talk from the browser): per browser, so it is not a node setting. -->
      <BrowserMic targetDb={inp?.levels?.rxTargetDb} {agcOn} />
    </div>

    <!-- The one live meter of the page; the guided test has its own, inside the test. -->
    {#if (present && !isHat) || (isHat && hat)}
      <section class="card space-y-3 p-4" aria-label="Receive meter" data-testid="au-live">
        <h2 class="text-base font-semibold">Last transmission</h2>
        {#if isHat}
          {#if hat}<HatLevelCard {hat} {lastRx} {receiving} />{/if}
        {:else}
          <p class="text-sm">Key up a handheld and talk.</p>
          <div class="relative h-4 overflow-hidden rounded bg-black/10 dark:bg-white/10" role="meter" aria-label="Radio receive level" aria-valuemin={-60} aria-valuemax={0} aria-valuenow={Math.round(inp?.peakDb ?? -60)}>
            <div class="absolute inset-y-0 bg-green-500/30" style="left: {band.left}%; width: {band.width}%"></div>
            <div class="absolute inset-y-0 left-0 {isHot(inp?.peakDb ?? -90) ? 'bg-red-500' : 'bg-accent'}" style="width: {barPercent(inp?.peakDb ?? -90)}%"></div>
          </div>
          <div class="rounded border border-line p-3" data-testid="rx-card">
            <p class="text-xs text-muted">{lastRx ? `Last transmission (${(lastRx.durationMs / 1000).toFixed(1)} s)` : 'Last transmission'}</p>
            <p class="mt-1 text-sm font-semibold {verdictClass(verdict.kind)}" role="status" data-testid="tune-verdict" data-kind={verdict.kind}>{verdict.kind === 'good' ? '✓ ' : verdict.kind === 'none' ? '' : '⚠ '}{verdict.text}</p>
            {#if speech}<p class="mt-1 text-sm tabular-nums" data-testid="at-speech">{speech}</p>{/if}
            {#if lastRx}
              <details class="mt-2" data-testid="rx-details">
                <summary class="cursor-pointer text-xs text-muted">Details</summary>
                <ul class="mt-1 space-y-0.5 text-xs text-muted tabular-nums">{#each rxDetails(lastRx, agcOn, agcMax) as line (line)}<li>{line}</li>{/each}{#if speechTech}<li data-testid="at-last-details">{speechTech}</li>{/if}</ul>
              </details>
            {/if}
          </div>
        {/if}
      </section>
    {/if}

    {#if !isHat}
      <section class="card space-y-4 p-4" aria-label="Sound chip" data-testid="au-chip">
        <h2 class="text-base font-semibold">Sound chip</h2>
        {#if !present}
          <p class="text-sm text-muted">This node has no radio audio.</p>
        {:else}
          <div class="space-y-2">
            <h3 class="text-sm font-semibold">Receive</h3>
            {#if lv && capture}
              {#if rxSteps}
                {@const cur = fractionStep(lv.CaptureVolume, rxSteps)}
                <label class="label" for="au-rx">Receive level (sound chip): {rxDrag === null ? stepText(cur, rxSteps, lv.CaptureDb) : stepText(rxDrag, rxSteps)}</label>
                <input id="au-rx" class="w-full accent-[var(--accent)]" type="range" min="0" max={rxSteps} step="1" disabled={autoRunning} value={cur}
                  oninput={(e) => (rxDrag = +e.currentTarget.value)} onchange={(e) => { rxDrag = null; setLevel({ rxVolume: stepFraction(+e.currentTarget.value, rxSteps) }); }} />
              {:else}
                <label class="label" for="au-rx">Receive level (sound chip): {levelText(lv.CaptureVolume)}</label>
                <input id="au-rx" class="w-full accent-[var(--accent)]" type="range" min="0" max="100" step="1" disabled={autoRunning} value={levelPercent(lv.CaptureVolume)} onchange={(e) => setLevel({ rxVolume: levelFraction(+e.currentTarget.value) })} />
              {/if}
            {:else}
              {@render gainSlider('rxGainDb', 'Receive gain')}
            {/if}
            {#if lv?.BoostAvailable}
              <SwitchRow label="Mic boost" checked={!!lv.Boost} disabled={autoRunning} testid="au-boost" onchange={(on) => setLevel({ rxBoost: on })}
                help="A fixed gain in the sound chip, about 20 dB, before the slider. Turn it off if you are too loud with the slider at the bottom. Press Auto-set after you change it." />
            {/if}
            {#if rxSteps}
              <div class="flex flex-wrap items-center gap-2">
                {#if autoRunning}
                  <button type="button" class="btn btn-bad-outline" onclick={cancelAuto}>Cancel</button>
                {:else}
                  <button type="button" class="btn btn-primary {emphasize ? 'ring-2 ring-accent ring-offset-2 ring-offset-bg motion-safe:animate-pulse' : ''}" data-testid="autoset-btn" data-emphasis={emphasize ? 'on' : undefined} bind:this={autoBtn} onclick={startAuto}>Auto-set</button>
                {/if}
                {#if autosetText(auto)}<span class="text-sm {auto?.state === 'failed' ? 'text-warn' : 'text-muted'}" role="status" data-testid="autoset-status">{autosetText(auto)}</span>{/if}
              </div>
            {/if}
          </div>
          <div class="space-y-2 border-t border-line pt-3">
            <h3 class="text-sm font-semibold">Transmit</h3>
            <div class="flex flex-wrap items-center gap-2">
              {#if tone}
                <button type="button" class="btn btn-bad-outline" disabled={toneBusy} onclick={stopTone}>Stop</button>
                <span class="text-sm text-muted" role="status">Sending a 1 kHz tone…</span>
              {:else}
                <button type="button" class="btn btn-primary" disabled={toneBusy} onclick={sendTone}>Send test tone</button>
                <span class="text-xs text-muted">1 kHz for 5 seconds.</span>
              {/if}
            </div>
            {#if lv && playback}
              {#if txSteps}
                {@const cur = fractionStep(lv.PlaybackVolume, txSteps)}
                <label class="label" for="au-tx">Transmit level (sound chip): {txDrag === null ? stepText(cur, txSteps, lv.PlaybackDb) : stepText(txDrag, txSteps)}</label>
                <input id="au-tx" class="w-full accent-[var(--accent)]" type="range" min="0" max={txSteps} step="1" value={cur}
                  oninput={(e) => (txDrag = +e.currentTarget.value)} onchange={(e) => { txDrag = null; setLevel({ txVolume: stepFraction(+e.currentTarget.value, txSteps) }); }} />
              {:else}
                <label class="label" for="au-tx">Transmit level (sound chip): {levelText(lv.PlaybackVolume)}</label>
                <input id="au-tx" class="w-full accent-[var(--accent)]" type="range" min="0" max="100" step="1" value={levelPercent(lv.PlaybackVolume)} onchange={(e) => setLevel({ txVolume: levelFraction(+e.currentTarget.value) })} />
              {/if}
            {:else}
              {@render gainSlider('txGainDb', 'Transmit gain')}
            {/if}
            <p class="text-xs text-muted">Listen on a handheld or run the parrot; set it so the tone is clear and as loud as other stations. There is no Auto-set here: the node cannot hear what it sends.</p>
            <div class="flex flex-wrap items-center gap-2">
              {#if !echoActive}
                <button type="button" class="btn btn-sm" disabled={sw} onclick={useEcho}>Switch to parrot</button>
              {:else}<span class="text-xs text-muted">The parrot is active. Pick another mode on the Dashboard when done.</span>{/if}
            </div>
            {#if app.node?.echoTest}<p class="text-xs text-muted tabular-nums" data-testid="echo-report">Last parrot: {reportSummary(app.node.echoTest)}</p>{/if}
          </div>
          {#if lv}
            <div class="space-y-1 border-t border-line pt-3 text-xs text-muted tabular-nums" data-testid="chip-levels">
              <p>Sound chip mixer: receive {levelText(lv.CaptureVolume)}, transmit {levelText(lv.PlaybackVolume)}.</p>
              <p>Receive {dbText(lv.Rx.RMSDb)} RMS, peak {dbText(lv.Rx.PeakDb)}{#if lv.Rx.Clipped}, clipped {lv.Rx.Clipped}{/if}. Transmit {dbText(lv.Tx.RMSDb)} RMS, peak {dbText(lv.Tx.PeakDb)}{#if lv.Tx.Clipped}, clipped {lv.Tx.Clipped}{/if}.</p>
              {#if lv.DroppedRx || lv.DroppedTx || lv.Xruns}<p>Dropped frames: receive {lv.DroppedRx}, transmit {lv.DroppedTx}. Audio underruns: {lv.Xruns}.</p>{/if}
            </div>
          {/if}
        {/if}
      </section>
    {/if}

    <details class="card" data-testid="audio-advanced">
      <summary class="cursor-pointer px-4 py-3 text-sm font-semibold">Advanced</summary>
      <div class="space-y-6 border-t border-line p-4">
        <form class="space-y-6" onsubmit={save}>
          {#if present && !isHat}
            <fieldset class="space-y-3" data-testid="au-filters">
              <legend class="text-sm font-semibold">Filters</legend>
              <p class="text-xs text-muted">How the radio's audio is wired. The defaults suit an SA818 radio board or a radio's speaker and mic jacks.</p>
              <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} checked={flatOn} onchange={(e) => (adv.flatAudio = e.currentTarget.checked)} /><span>Software pre- and de-emphasis<span class="block text-xs text-muted">Adds pre-emphasis to the audio sent to the radio and de-emphasis to the audio received from it, 6 dB per octave as on two-way radios. Use it when the radio's own emphasis is off: a data port or discriminator, or a SHARI or other SA818 radio with the SA818's emphasis off (the SHARI manual's setup). {sa818 ? 'On by default for an SA818, unless its own emphasis is on.' : 'Off by default.'}</span></span></label>
              {#if doubleEmphasis}<p class="text-sm text-warn" role="alert" data-testid="double-emphasis">The SA818's emphasis is on too: the audio gets emphasis twice. Turn one of them off.</p>{/if}
              <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} checked={plOn} onchange={(e) => (adv.plFilter = e.currentTarget.checked)} /><span>PL filter (receive)<span class="block text-xs text-muted">A 300 Hz high-pass that removes the PL tone from received audio. {sa818 ? 'Off by default for an SA818, which filters it itself.' : 'On by default.'}</span></span></label>
            </fieldset>
          {/if}

          {#if isHat}
            <fieldset class="space-y-3" data-testid="au-hat-filters">
              <legend class="text-sm font-semibold">Filters</legend>
              <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} checked={listenEmphOn} onchange={(e) => (adv.listenEmphasis = e.currentTarget.checked)} data-testid="au-listen-emphasis" /><span>Brighter Listen audio (emphasis)<span class="block text-xs text-muted">Adds the same treble lift an analog radio's Listen has. Listen in the browser only; the air is not changed. On by default.</span></span></label>
            </fieldset>
          {/if}

          {#if agcShown}
            <fieldset class="space-y-3" data-testid="au-agc">
              <legend class="text-sm font-semibold">AGC</legend>
              <p class="text-xs text-muted">Evens out loud and quiet stations to a target speech level, each way. It works on audio: {isHat ? 'on a hat, the calls bridged through the software AMBE vocoder (AllStar, EchoLink, P25 and M17), not the DMR network calls, which pass as digital frames.' : 'every call through an analog radio, in any mode, including DMR+, YSF and the other digital modes decoded by the software AMBE vocoder.'} Both are on by default.</p>
              {#each [{ key: 'radioAgc', label: 'Your radio on the network' }, { key: 'modeAgc', label: 'Network on your radio' }] as row (row.key)}
                {@const on = (adv[row.key] as boolean | undefined) ?? AGC_DEFAULTS[row.key as 'radioAgc' | 'modeAgc']}
                <SwitchRow label={row.label} checked={on} testid="au-{row.key}" onchange={(v) => (adv[row.key] = v)} />
              {/each}
            </fieldset>

            <fieldset class="space-y-3" data-testid="au-fixed">
              <legend class="text-sm font-semibold">Use one fixed level in every mode</legend>
              <p class="text-xs text-muted">Instead of the target the node picks for each mode. The slider for that direction is then off. Targets are -40 to -6 dBFS; empty is -22.</p>
              {#each [{ dir: 'rx' as Direction, label: 'Your radio on the network', f: AGC_TARGET_FIELDS[0]! }, { dir: 'tx' as Direction, label: 'Network on your radio', f: AGC_TARGET_FIELDS[1]! }] as row (row.dir)}
                <div class="grid items-center gap-2 sm:grid-cols-[1fr_12rem]">
                  <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} checked={fixedOn[row.dir]} onchange={(e) => fixedToggle(row.dir, e.currentTarget.checked)} data-testid="au-fixed-{row.dir}" /><span>{row.label}</span></label>
                  <div class="flex items-center gap-2">
                    <label class="sr-only" for="au-{row.f.key}">{row.label}, fixed level (dBFS)</label>
                    <input id="au-{row.f.key}" class="input tabular-nums" type="number" inputmode="numeric" min={row.f.min} max={row.f.max} step={row.f.step} disabled={!fixedOn[row.dir]} bind:value={adv[row.f.key] as number | undefined} placeholder={String(row.f.def)} aria-invalid={!!fieldError(row.f, adv[row.f.key])} />
                    <span class="shrink-0 text-xs text-muted">dBFS</span>
                  </div>
                </div>
              {/each}
            </fieldset>
          {/if}

          {#if agcShown}
            <fieldset class="space-y-3">
              <legend class="text-sm font-semibold">Gain</legend>
              <p class="text-xs text-muted">Fixed gain and the AGC's limit. The defaults suit most radios.</p>
              <div class="grid gap-3 sm:grid-cols-2">{#each advFields as f (f.key)}{@render num(f, adv, 'au')}{/each}</div>
            </fieldset>
          {/if}

          {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
          {@render saveRow(dirty, () => saved && setAdv(saved), busy)}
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
              {#if hat && dmrHat}<p class="text-xs text-muted tabular-nums" data-testid="at-hat-details">DMR network calls on your radio: the leveler aims at {levelerTargetLabel(levelerTargetOf(hat))}, then the Radio volume {voiceLevelLabel(voiceDb)} applies.</p>{/if}
              <p class="text-xs text-muted">Aim is what the node tries for. Yours is your own change. Fix is the small change the guided test adds for each kind of network. Total is the sum. All in dB.</p>
            </div>
          </details>
        {/if}

        <div class="space-y-2" data-testid="au-reset">
          <h3 class="text-sm font-semibold">Reset levels</h3>
          <p class="text-xs text-muted">Clears the two sliders, the fixes from the guided test and the date of the test. Fixed levels set here are kept.</p>
          <div class="flex flex-wrap items-center gap-2">
            <button type="button" class="btn btn-sm btn-accent-outline" disabled={isDefault || resetting || offBusy} onclick={() => (askReset = true)} data-testid="at-reset">{resetting ? 'Working…' : 'Reset to defaults'}</button>
            {#if undoSnap}<button type="button" class="btn btn-sm btn-accent-outline" disabled={resetting} onclick={undoReset} data-testid="at-reset-undo">Undo</button>{/if}
          </div>
        </div>
      </div>
    </details>
    <Confirm bind:open={askReset} title="Reset to defaults?" message="This clears your own changes, the fixes from the guided test and the date of the test. Fixed levels set in Advanced are kept. You can undo it." confirmLabel="Reset" onconfirm={resetAll} />
  {/if}
</div>
