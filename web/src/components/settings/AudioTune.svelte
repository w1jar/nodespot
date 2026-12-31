<script lang="ts">
  // Sound > Levels, arranged by direction. From the top: the linked warning, the guided test (a sound chip: listen and talk; a DMR hat: listen
  // only, which sets the leveler's target loudness and the Radio volume), "Network on your radio" (how others sound to you) and "Your radio on the network" (how you sound to others),
  // each with a row for each group of modes, the live receive meter and the sound chip (analog radio only). Advanced is AudioAdvanced.svelte.
  // Saving: the level offsets (station.advanced rxLevelDb, txLevelDb), the hat's controls, the sound chip's
  // mixer and the gain sliders save when let go. Everything applies without a restart.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { app, refreshNode } from '../../lib/store.svelte';
  import { router } from '../../lib/router.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { hasSA818, autoPreset, resolveInterface } from '../../lib/radio';
  import { wantsAutosetFocus } from '../../lib/tuning';
  import { AGC_DEFAULTS, GAIN_FIELDS, audioBody, withKeys } from '../../lib/audio';
  import { audioSaved } from '../../lib/audiosaved.svelte';
  import { GAIN_HELP, GAIN_MAX, agcOnFor, gainDbText, gainFor, gainKey, DIRECTIONS, LEVEL_MAX, LEVEL_MIN, LEVEL_STEP, fixedLevelText, groupsLabel, hatGroups, levelsNow, linkedNotice, offsetText, offsetWord, offsetsDirty, offsetsOf, parrotAvailable, radioVolumeShown, speechLevelText, totalText, totalWithVolume, transmissionDetail, transmissionText, withOffsets } from '../../lib/audiolevels';
  import type { Direction, Offsets } from '../../lib/audiolevels';
  import { autosetRunning, autosetText, barPercent, dbText, fractionStep, hasSteps, isHot, levelAvailable, levelFraction, levelPercent, levelText, reportSummary, rxDetails, rxVerdict, stepFraction, stepText, targetBand } from '../../lib/levels';
  import { HAT_LEVELER_HELP, P25_LEVELER_HELP, HAT_LEVELER_LABEL, HAT_LEVELER_NO_VOCODER, HAT_OUT_HELP, HAT_OUT_LABEL, HAT_SAMPLE_HELP, HAT_SAMPLE_LABEL, HAT_TARGET_HELP, HAT_TARGET_LABEL, levelerTargetOf, sampleDisabledReason, targetDisabledReason } from '../../lib/hatlevel';
  import { LEVELER_TARGET_MAX, LEVELER_TARGET_MIN, LEVELER_TARGET_STEP, levelerTargetBody, levelerTargetLabel } from '../../lib/mmdvm';
  import { HAT_BRIDGE_TRIM_HELP, MMDVM_VOICE_LEVEL_HELP, P25_BRIDGE_TRIM_HELP, OUT_LEVEL_MAX, RADIO_VOLUME_LABEL, OUT_LEVEL_MIN, OUT_LEVEL_STEP, VOICE_STOP_MAX, isMMDVM, levelerBody, outLevelBody, outLevelLabel, savedHatMode, voiceLevelBody, voiceLevelLabel, voiceStopDb, voiceStopOf } from '../../lib/mmdvm';
  import { linkedTargets, modeTitle, targetLine } from '../../lib/modes';
  import { stationBody } from '../../lib/station';
  import type { AutosetStatus, InputLevel, RadioInfo, RadioLevels, Station, StationAdvanced } from '../../lib/types';
  import GuidedTune from './GuidedTune.svelte';
  import HatLevelCard from './HatLevelCard.svelte';
  import HatDetails from './HatDetails.svelte';
  import LevelSlider from './LevelSlider.svelte';
  import SwitchRow from './SwitchRow.svelte';
  import VocoderAction from '../VocoderAction.svelte';
  import SampleButton from './SampleButton.svelte';

  let lv = $state<RadioLevels | null>(null), info = $state<RadioInfo | null>(null), saved = $state<Station | null>(null);
  let edit = $state<Offsets>({ rx: 0, tx: 0 }), inp = $state<InputLevel | null>(null);
  let offBusy = $state(false), hatBusy = $state(false), toneBusy = $state(false), sw = $state(false);
  const present = $derived(app.node?.radio.present ?? false);
  const offDirty = $derived(!!saved && offsetsDirty(saved.advanced, edit));
  const now = $derived(saved ? levelsNow(saved.advanced) : null);
  const capture = $derived(!!lv && levelAvailable(lv.CaptureVolume));
  const playback = $derived(!!lv && levelAvailable(lv.PlaybackVolume));
  const mmdvm = $derived(!!saved && isMMDVM((info ? resolveInterface(saved.radio, info.presets, autoPreset(info))?.preset : undefined) ?? saved.radio.preset));
  // A hat: the radio's calls pass as digital frames, so there is no sound chip, no test tone and no guided test.
  const hat = $derived(inp?.hat);
  const isHat = $derived(mmdvm || !!hat);
  // On a hat the AGC and static gains apply to the calls the node bridges as audio (AllStar, EchoLink, P25, M17; on a P25 hat every mode but P25).
  const hatMode = $derived(savedHatMode(saved?.radio.mmdvm));
  const dmrHat = $derived(hatMode === 'dmr');
  const p25Hat = $derived(hatMode === 'p25');
  const showVolume = $derived(radioVolumeShown(isHat, !!hat, hatMode));
  const tone = $derived(!!app.node?.radio.testTone);
  const echoActive = $derived(app.node?.active === 'echotest');

  // Each row is titled by the groups of its modes that are set up, and left out when none is.
  const passLabel = $derived(groupsLabel(hatGroups(hatMode).pass, app.modes));
  const bridgeLabel = $derived(groupsLabel(hatGroups(hatMode).bridge, app.modes));
  const showPass = $derived(isHat && !!passLabel);
  // A P25 radio's own calls go out as they are: the node neither measures nor shifts them.
  const showPassOut = $derived(showPass && !p25Hat);
  const showBridge = $derived(isHat ? !!bridgeLabel : true);
  const bridgeTitle = $derived(isHat ? bridgeLabel : 'All modes');

  // ---- Loading. A slider being moved keeps its place when something else saved meanwhile.
  function setEdit(s: Station) { edit = offsetsOf(s.advanced); }
  async function loadLevels() { try { lv = await api.radio(); } catch { /* the radio may be absent */ } }
  async function load(reset = false) {
    try {
      const s = await api.station(), keep = !!saved && offDirty && !reset;
      saved = s;
      if (!keep) setEdit(s);
    } catch (e) { toastError(e); }
    try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
    await loadLevels();
  }
  $effect(() => { untrack(() => load(true)); const t = setInterval(loadLevels, 2000); return () => clearInterval(t); });

  // Advanced saved: a fixed level there turns a slider off here, and a reset moves them.
  $effect(() => { if (audioSaved.count('advanced')) untrack(() => { load(true); poll(); }); });

  // The live bar and the node's summary of the last transmission, kept until the next one: polled fast only while the node hears the
  // radio, and only while the page is visible.
  const band = targetBand();
  const lastRx = $derived(inp?.lastRx ?? app.node?.radio.lastRx);
  const agcOn = $derived(saved?.advanced.radioAgc ?? AGC_DEFAULTS.radioAgc);
  const agcMax = $derived(Number(saved?.advanced.agcMaxDb) > 0 ? Number(saved?.advanced.agcMaxDb) : 18);
  const atBottom = $derived(!!lv && levelAvailable(lv.CaptureVolume) && lv.CaptureVolume <= 0);
  const verdict = $derived(rxVerdict(lastRx, agcOn, { atBottom, boost: !!lv?.BoostAvailable && !!lv.Boost, module: !!(info?.interface?.sa818 || info?.interface?.k4h818) }));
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
    audioSaved.mark('levels'); await refreshNode(); await load(true); await poll();
  }
  // A slider saves when let go: only its own direction changes, over the station as stored now. On an error it goes back to the saved value.
  async function saveOffset(dir: Direction, v: number) {
    offBusy = true;
    try { await put((a) => withOffsets(a, { ...offsetsOf(a), [dir]: v })); toast('Audio level saved'); } catch (e) { toastError(e); if (saved) setEdit(saved); } finally { offBusy = false; }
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
    try { await api.saveStation(stationBody(change(await api.station()), false)); audioSaved.mark('levels'); await refreshNode(); await load(); await poll(); toast(done); return true; } catch (e) { toastError(e); return false; } finally { hatBusy = false; }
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
  // Opened from the dashboard reminder ("Tune now", #/settings/sound/levels?tune=1): Auto-set scrolls into view and is highlighted for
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
    const before = saved;
    if (!before) return;
    saved = { ...before, advanced: withKeys(before.advanced, { [key]: v || undefined }, [key]) }; // back to the stored value on an error
    try {
      const fresh = await api.station();
      const body = audioBody(fresh, withKeys(fresh.advanced, { [key]: v || undefined }, [key]), fresh.id);
      await api.saveStation(body); saved = { ...fresh, advanced: body.advanced }; audioSaved.mark('levels');
    } catch (e) { toastError(e); saved = before; }
  }
  const gainOf = (key: 'rxGainDb' | 'txGainDb') => { const n = Number(saved?.advanced[key] ?? 0); return Number.isFinite(n) ? n : 0; };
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

  const verdictClass = (k: string) => (k === 'good' ? 'text-ok' : k === 'none' ? 'text-muted' : 'text-warn');
</script>

{#snippet gainSlider(key: 'rxGainDb' | 'txGainDb', label: string)}
  {@const f = GAIN_FIELDS.find((x) => x.key === key)!}
  <label class="label" for="au-{key}">{label}: {gainText(gainOf(key))}</label>
  <input id="au-{key}" class="w-full accent-[var(--accent)]" type="range" min={f.min} max={f.max} step={f.step} value={gainOf(key)} onchange={(e) => setGain(key, +e.currentTarget.value)} />
{/snippet}

<!-- One level offset (-6 to +6 dB on the node's target), or its fixed level when one is set in Advanced; with the AGC off, the fixed gain. -->
{#snippet offsetSlider(dir: Direction)}
  {#if saved && now}
    {@const fixed = fixedLevelText(saved.advanced, dir)}
    {@const off = !agcOnFor(saved.advanced, dir)}
    {#if off}
      <!-- The AGC of this direction is off (Advanced): there is no target to move, so the fixed gain takes the slider's place. -->
      {@const g = gainFor(saved.advanced, dir)}
      <LevelSlider id="au-{dir}-gain" label="Gain (AGC is off)" testid="au-{dir}-gain" min={-GAIN_MAX} max={GAIN_MAX} step={0.5} value={g} valueText={gainDbText(g)} ends={['Quieter', 'No change', 'Louder']} help={GAIN_HELP[dir]} onchange={(v) => setGain(gainKey(dir), v)} />
    {:else}
    <LevelSlider id="au-{dir}-range" label="Level" testid="au-{dir}" min={LEVEL_MIN} max={LEVEL_MAX} step={LEVEL_STEP} bind:value={edit[dir]} disabled={!!fixed || offBusy}
      valueText={fixed ? 'Fixed' : dir === 'tx' && hat && dmrHat ? totalWithVolume(totalText(now[dir]), voiceDb) : totalText(now[dir])} valuetext="{offsetWord(edit[dir])}, {offsetText(edit[dir])}" ends={['Quieter', 'Normal', 'Louder']}
      note={fixed} onchange={(v) => saveOffset(dir, v)} />
    {/if}
  {/if}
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
    <div class="card p-4" data-testid="au-guided"><GuidedTune hat={isHat} peakDb={inp?.peakDb ?? -90} {receiving} onchange={() => { audioSaved.mark('levels'); load(true); refreshNode(); poll(); }} /></div>
  {/if}

  {#if !saved}
    <p class="text-sm text-muted">Loading…</p>
  {:else}
    <div class="space-y-4" data-testid="au-levels">
      {#if showPass || showBridge || showVolume}
        <section class="card space-y-4 p-4" aria-label="Network on your radio" data-testid="au-box-in">
          <div>
            <h2 class="text-base font-semibold">Network on your radio</h2>
            <p class="text-xs text-muted">How other stations sound to you.</p>
          </div>
          {#if showVolume}
            <!-- The hat driver applies this to everything it sends to the radio, every mode, so it sits above both rows. A YSF or NXDN hat has no such shift. -->
            <LevelSlider id="au-vlevel" label={RADIO_VOLUME_LABEL} testid="au-volume" sliderTestid="mm-vlevel" min={0} max={VOICE_STOP_MAX} step={1} bind:value={voiceStop} disabled={hatBusy}
              valueText={voiceLevelLabel(voiceDb)} ends={['Quieter', 'As received']} help={MMDVM_VOICE_LEVEL_HELP} onchange={saveVoice} />
          {/if}
          {#if showPass}
            <div class="space-y-3 border-t border-line pt-3" data-testid="au-row-in-pass">
              <h3 class="text-sm font-semibold">{passLabel}</h3>
              {#if hat}
                <SwitchRow label={HAT_LEVELER_LABEL} checked={hat.levelerOn && !hat.vocoderMissing} disabled={hatBusy || hat.vocoderMissing} note={hat.vocoderMissing ? HAT_LEVELER_NO_VOCODER : ''} help={p25Hat ? P25_LEVELER_HELP : HAT_LEVELER_HELP} testid="hat-leveler-toggle" onchange={toggleLeveler}>
                  {#if hat.vocoderMissing}<div class="flex flex-wrap items-center gap-2 py-1"><VocoderAction /></div>{/if}
                </SwitchRow>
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
              {#if hat && (dmrHat || p25Hat)}<p class="text-xs text-muted" data-testid="au-bridge-trim-help">{p25Hat ? P25_BRIDGE_TRIM_HELP : HAT_BRIDGE_TRIM_HELP}</p>{/if}
            </div>
          {/if}
          {#if hat}
            <details class="border-t border-line pt-3" data-testid="au-leveler-details">
              <summary class="cursor-pointer text-sm font-medium">Auto-leveler details</summary>
              <div class="mt-3"><HatDetails {hat} own={!p25Hat} onchange={() => { load(); poll(); }} /></div>
            </details>
          {/if}
        </section>
      {/if}

      {#if showPassOut || showBridge}
        <section class="card space-y-4 p-4" aria-label="Your radio on the network" data-testid="au-box-out">
          <div>
            <h2 class="text-base font-semibold">Your radio on the network</h2>
            <p class="text-xs text-muted">How you sound to other stations.</p>
          </div>
          {#if showPassOut}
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

    </div>

    <!-- The one live meter of the page; the guided test has its own, inside the test. -->
    {#if (present && !isHat) || (isHat && hat && !p25Hat)}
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
  {/if}
</div>
