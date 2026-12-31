<script lang="ts">
  // The Dashboard's Radio levels sheet: the leveling of the node's radio by direction, only the rows of the mode that is on, with the live levels of an analog
  // radio. A short cut to the same saved values as Settings, Sound, Levels; a slider saves when let go. Nothing here is about this browser: that is the
  // Listen bar's panel. The sound chip's levels stay in Settings: they are set once, and a wrong transmit level over-deviates on the air.
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import { app, refreshNode } from '../lib/store.svelte';
  import { toastError } from '../lib/toast.svelte';
  import { audioBody, withKeys } from '../lib/audio';
  import { GAIN_HELP, GAIN_MAX, LEVEL_MAX, LEVEL_MIN, LEVEL_STEP, agcOnFor, fixedLevelText, gainDbText, gainFor, gainKey, groupsLabel, hatGroups, linkedNotice, offsetText, offsetWord, offsetsOf, radioVolumeShown, sheetRows, transmissionText, withOffsets, type Direction, type Offsets } from '../lib/audiolevels';
  import { HAT_LEVELER_NO_VOCODER, levelerTargetOf, targetDisabledReason } from '../lib/hatlevel';
  import { LEVELER_TARGET_MAX, LEVELER_TARGET_MIN, LEVELER_TARGET_STEP, OUT_LEVEL_MAX, OUT_LEVEL_MIN, OUT_LEVEL_STEP, VOICE_STOP_MAX, levelerBody, levelerTargetBody, levelerTargetLabel, outLevelBody, outLevelLabel, savedHatMode, voiceLevelBody, voiceLevelLabel, voiceStopDb, voiceStopOf } from '../lib/mmdvm';
  import { isSplit, modeOnSlot } from '../lib/hatsplit';
  import { linkedTargets, modeTitle, targetLine } from '../lib/modes';
  import { stationBody } from '../lib/station';
  import type { InputLevel, RadioLevels, Reading, Station, StationAdvanced } from '../lib/types';
  import LevelSlider from './settings/LevelSlider.svelte';
  import SwitchRow from './settings/SwitchRow.svelte';

  let saved = $state<Station | null>(null), lv = $state<RadioLevels | null>(null), inp = $state<InputLevel | null>(null), busy = $state(false);
  let edit = $state<Offsets>({ rx: 0, tx: 0 }), gain = $state<Offsets>({ rx: 0, tx: 0 }), voice = $state(VOICE_STOP_MAX), out = $state(0), target = $state(-38);
  async function load() {
    try {
      const [s, i] = await Promise.all([api.station(), api.radioInput()]);
      saved = s; inp = i; edit = offsetsOf(s.advanced); gain = { rx: gainFor(s.advanced, 'rx'), tx: gainFor(s.advanced, 'tx') };
      voice = voiceStopOf(s.radio.mmdvm?.voiceLevelDb ?? 0); out = i.hat?.outLevelDb ?? 0; target = levelerTargetOf(i.hat);
    } catch (e) { toastError(e); }
  }
  $effect(() => { untrack(load); });
  // The live figures: an analog radio's levels and the last transmission. The sliders keep their place.
  $effect(() => {
    const analog = !!app.node?.radio.present;
    let stop = false;
    const tick = () => {
      if (document.visibilityState === 'hidden') return;
      if (analog) api.radio().then((l) => { if (!stop) lv = l; }).catch(() => {});
      api.radioInput().then((i) => { if (!stop && !busy) inp = i; }).catch(() => {});
    };
    untrack(tick);
    const t = setInterval(tick, 2000);
    return () => { stop = true; clearInterval(t); };
  });
  const db = (r: Reading | undefined) => (r && Number.isFinite(r.RMSDb) && r.RMSDb > -120 ? `${r.RMSDb.toFixed(0)} dB` : '—');
  async function save(change: (s: Station) => Station) {
    busy = true;
    try { await api.saveStation(change(await api.station())); await refreshNode(); } catch (e) { toastError(e); } finally { await load(); busy = false; }
  }
  const adv = (f: (a: StationAdvanced) => StationAdvanced) => save((s) => audioBody(s, f(s.advanced), s.id));
  const hatSave = (f: (s: Station) => Station) => save((s) => stationBody(f(s), false));

  const node = $derived(app.node);
  const hat = $derived(inp?.hat);
  const isHat = $derived(node?.radio.kind === 'mmdvm' || !!hat);
  const hatMode = $derived(savedHatMode(saved?.radio.mmdvm));
  const on = $derived((isSplit(node) ? [modeOnSlot(node, 1), modeOnSlot(node, 2)] : [node?.active ?? '']).filter(Boolean));
  const rows = $derived(sheetRows(isHat, hatMode, on));
  const pass = $derived(rows.pass), bridge = $derived(rows.bridge);
  // Both rows (Split, or no mode on): each says which modes it is for, as on the Levels page.
  const passLabel = $derived(pass && bridge ? groupsLabel(hatGroups(hatMode).pass, app.modes) : '');
  const bridgeLabel = $derived(pass && bridge ? groupsLabel(hatGroups(hatMode).bridge, app.modes) : '');
  const modes = $derived(on.map((m) => modeTitle(m, app.modes)).join(' and '));
  const AGC = { rx: 'radioAgc', tx: 'modeAgc' } as const;
  // A level of the radio's audio applies to a live link at once.
  const linked = $derived.by(() => {
    if (!bridge) return false;
    const info = app.modes.find((m) => m.name === node?.active);
    return !!linkedNotice(node?.active ?? '', node?.mode?.state, info?.title ?? '', linkedTargets(node?.mode).map((t) => targetLine(t, info)));
  });
  const spoke = $derived(transmissionText(inp?.lastRx));
</script>

{#snippet head(id: string, title: string, what: 'RX' | 'TX', r: Reading | undefined)}
  <div class="flex flex-wrap items-baseline justify-between gap-x-3">
    <h3 {id} class="text-base font-semibold">{title}</h3>
    {#if lv}<span class="whitespace-nowrap text-xs text-muted" data-testid="rl-{what.toLowerCase()}-level">{what} level <b class="ml-1 inline-block min-w-[3.5rem] text-right font-mono text-sm font-semibold tabular-nums text-fg">{db(r)}</b></span>{/if}
  </div>
{/snippet}

{#snippet group(label: string)}{#if label}<h4 class="border-t border-line pt-3 text-sm font-semibold">{label}</h4>{/if}{/snippet}

{#snippet offset(dir: Direction, agcHelp: string, help = '')}
  {@const fixed = fixedLevelText(saved!.advanced, dir)}
  {@const off = !agcOnFor(saved!.advanced, dir)}
  {@const g = gainFor(saved!.advanced, dir)}
  {#if off}
    <!-- With no AGC there is no target to move: the fixed gain sets the level. -->
    <LevelSlider id="rl-gain-{dir}" label="Gain" testid="rl-gain-{dir}" min={-GAIN_MAX} max={GAIN_MAX} step={0.5} bind:value={gain[dir]} disabled={busy}
      valueText={gainDbText(gain[dir])} ends={['Quieter', 'No change', 'Louder']} help={GAIN_HELP[dir]} onchange={(v) => adv((a) => withKeys(a, { [gainKey(dir)]: v || undefined }, [gainKey(dir)]))} />
  {:else}
    <LevelSlider id="rl-{dir}" label="Level" testid="rl-{dir}" min={LEVEL_MIN} max={LEVEL_MAX} step={LEVEL_STEP} bind:value={edit[dir]} disabled={busy || !!fixed}
      valueText={fixed ? 'Fixed' : offsetText(edit[dir])} valuetext="{offsetWord(edit[dir])}, {offsetText(edit[dir])}" ends={['Quieter', 'Normal', 'Louder']} note={fixed} help={g ? `${help} A gain of ${gainDbText(g)} also works before the AGC.`.trim() : help} onchange={(v) => adv((a) => withOffsets(a, { ...offsetsOf(a), [dir]: v }))} />
  {/if}
  <SwitchRow label="AGC" checked={!off} disabled={busy} testid="rl-agc-{dir}" help={agcHelp} onchange={(v) => adv((a) => withKeys(a, { [AGC[dir]]: v }, [AGC[dir]]))} />
{/snippet}

<div class="space-y-4" data-testid="radio-levels">
  <p class="text-sm text-muted">Changes your radio, for everyone who uses this node. Browser sound is in the <b class="font-semibold text-fg">Listen</b> bar.</p>
  {#if saved && !pass && !bridge}
    <p class="text-sm" data-testid="rl-dstar">A D-Star hat passes calls as they are, so there is no level to set here.</p>
  {:else if saved}
    <section class="space-y-3 rounded-lg border border-line p-3" aria-labelledby="rl-in">
      <div>{@render head('rl-in', 'Network on your radio', 'TX', lv?.Tx)}<p class="text-xs text-muted">How other stations sound to you{modes ? ` on ${modes}` : ''}.</p></div>
      {#if radioVolumeShown(isHat, !!hat, hatMode)}
        <LevelSlider id="rl-volume" label="Radio volume" testid="rl-volume" min={0} max={VOICE_STOP_MAX} step={1} bind:value={voice} disabled={busy} valueText={voiceLevelLabel(voiceStopDb(voice))} ends={['Quieter', 'As received']} onchange={(v) => hatSave((s) => voiceLevelBody(s, voiceStopDb(v)))} />
      {/if}
      {#if pass && hat}
        {@render group(passLabel)}
        <SwitchRow label="Level incoming calls" checked={hat.levelerOn && !hat.vocoderMissing} disabled={busy || hat.vocoderMissing} note={hat.vocoderMissing ? HAT_LEVELER_NO_VOCODER : ''} help="Evens out loud and quiet stations." testid="rl-leveler" onchange={(v) => hatSave((s) => levelerBody(s, v))} />
        <LevelSlider id="rl-target" label="Target loudness" testid="rl-target" min={LEVELER_TARGET_MIN} max={LEVELER_TARGET_MAX} step={LEVELER_TARGET_STEP} bind:value={target} disabled={busy || !!targetDisabledReason(hat)} valueText={levelerTargetLabel(target)} ends={['Quieter', 'Louder']} note={targetDisabledReason(hat)}
          help="Judge it on your radio: Listen in the browser levels the sound again." onchange={(v) => hatSave((s) => levelerTargetBody(s, v))} />
      {/if}
      {#if bridge}{@render group(bridgeLabel)}{@render offset('tx', 'Evens out loud and quiet stations.')}{/if}
    </section>
    {#if !(pass && hatMode === 'p25' && !bridge)}
      <section class="space-y-3 rounded-lg border border-line p-3" aria-labelledby="rl-out">
        <div>{@render head('rl-out', 'Your radio on the network', 'RX', lv?.Rx)}<p class="text-xs text-muted">How you sound to others{modes ? ` on ${modes}` : ''}.{#if spoke}{' '}{spoke} last time.{/if}</p>
          {#if linked}<p class="mt-1 text-xs text-warn" data-testid="rl-linked">You are linked: other stations hear a change at once.</p>{/if}</div>
        {#if pass && hat && hatMode !== 'p25'}
          {@render group(passLabel)}
          <LevelSlider id="rl-out" label="Outgoing level" testid="rl-outlevel" min={OUT_LEVEL_MIN} max={OUT_LEVEL_MAX} step={OUT_LEVEL_STEP} bind:value={out} disabled={busy} valueText={outLevelLabel(out)} ends={['Quieter', 'Louder']} onchange={(v) => hatSave((s) => outLevelBody(s, v))} />
        {/if}
        {#if bridge}{@render group(bridgeLabel)}{@render offset('rx', 'Keeps your voice at one level.', 'Also moves your browser mic when it is on Auto level.')}{/if}
      </section>
    {/if}
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
  <p><a class="inline-block py-1 text-sm text-accent underline underline-offset-2" href="#/settings/sound/levels">{isHat ? 'All level settings and the guided test' : 'Sound chip, mic boost and the guided test'}</a></p>
</div>
