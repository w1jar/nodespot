<script lang="ts">
  // Radio > Interface and Radio > Channel: two pages of one form, since one save writes the whole radio setup (the node checks the two together).
  // `part` is the open page; the draft and the save bar are shared, so the bar names the changes of both. The levels and AGC are under Sound.
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { stationBody, validateStation } from '../../lib/station';
  import { SA818_FILTER_KEYS, TAIL_CHOICES, filterOn, programmedText, sa818Body, sa818VolumeError, tailChoice, tailValue } from '../../lib/audio';
  import { k4h818Body, k4h818Error } from '../../lib/k4h818';
  import { BG_32BIT_NOTE, hasSA818, hasK4H818, autoPreset, lowPassNote, pinError, sa818PortError, portLabel, portName, radioBody, resolveInterface } from '../../lib/radio';
  import { CWID_LEVEL_DEFAULT, CWID_LEVEL_HELP, AIR_STEP_MS, CALL_GAP_DEFAULT, CALL_GAP_HELP, CALL_GAP_MAX, RADIO_DELAY_DEFAULT, RADIO_DELAY_HELP, RADIO_DELAY_MAX, MMDVM_BAUDS, MMDVM_DEFAULT_DEVICE, TIMESLOTS_CONFIRM, TIMESLOTS_CONFIRM_TITLE, TIMESLOTS_HELP, TIMESLOTS_SIMPLEX_ONLY, TIMESLOT_CHOICES, timeslotDisabled, timeslotMode, timeslotsChanged, timeslotsShown, setTimeslotMode, simplexBoard, hatModeChoices, hatModeOf, isMMDVM, mmdvmConfig, mmdvmError, mmdvmForm, mmdvmModemFreq, mmdvmFreqError } from '../../lib/mmdvm';
  import { changedNames, changedPaths, mergeDraft } from '../../lib/draft';
  import type { ModemInfo, RadioInfo, Station } from '../../lib/types';
  import StationFields from '../StationFields.svelte';
  import RadioPicker from '../RadioPicker.svelte';
  import K4H818Card from './K4H818Card.svelte';
  import SwitchRow from './SwitchRow.svelte';
  import ModemCard from './ModemCard.svelte';
  import SaveBar from './SaveBar.svelte';
  import Confirm from '../Confirm.svelte';

  let { part }: { part: string } = $props();

  // `base` is the station as saved, `st` the edited copy (with `mf` for the hat's own settings).
  let base = $state.raw<Station | null>(null), st = $state<Station | null>(null), info = $state<RadioInfo | null>(null);
  let err = $state(''), busy = $state(false), prog = $state(false);
  const iface = $derived(st && info ? resolveInterface(st.radio, info.presets, autoPreset(info)) : undefined);
  // Without the info (an old node) the SA818 port decides, as before presets existed.
  const sa818 = $derived(info ? hasSA818(iface) : !!st?.radio.sa818Port);
  // A K4H818 board (untested on hardware): its own card in place of the SA818 fields.
  const k4h = $derived(hasK4H818(iface));
  let k4Refresh = $state(0);
  // The MMDVM hat: its settings are edited in a form of their own (frequencies in MHz) and saved as radio.mmdvm.
  const mmdvm = $derived(isMMDVM(iface?.preset ?? st?.radio.preset));
  let mf = $state(mmdvmForm(undefined)), baseMf = $state.raw(mmdvmForm(undefined));
  const hat = $derived(hatModeOf(mf.hatMode));
  // What the node says about the board (admin; an old node, a failure or no modem leaves it unknown).
  let modem = $state<ModemInfo | null>(null);
  const formOf = (s: Station): Station => ({ ...s, fallbackId: s.fallbackId ?? 'station', radio: { ...s.radio, k4h818: { ...s.radio.k4h818 } }, id: { ...s.id } });
  /** `keep` leaves the unsaved edits, on top of what is saved now. */
  async function load(keep = false) {
    try {
      const s = formOf(await api.station());
      try { modem = await api.modem(); } catch { modem = null; }
      const m = mmdvmForm(s.radio.mmdvm, modem);
      const draft = keep && base && st ? mergeDraft(base, $state.snapshot(st) as Station, s) : null, draftMf = draft && mergeDraft(baseMf, $state.snapshot(mf), m);
      base = s; baseMf = m;
      st = draft ?? structuredClone(s); mf = draftMf ?? { ...m };
    } catch (e) { toastError(e); }
    try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
  }
  $effect(() => { load(); });
  function discard() { if (base) { st = structuredClone(base); mf = { ...baseMf }; err = ''; } }

  const IFACE_LABELS: [string, string][] = [['radio.preset', 'Radio interface'], ['advanced.wideAudio', 'Radio interface'], ['radio.sa818Port', 'SA818 serial port'], ['radio.k4h818.port', 'K4H818 serial port'], ['radio.k4h818.reset', 'K4H818 reset'],
    ['radio.pttGpio', 'PTT pin'], ['radio.pttActiveLow', 'Invert PTT'], ['radio.cosSource', 'Squelch input'], ['radio.cosActiveLow', 'Carrier polarity'], ['radio.ctcssSource', 'CTCSS input'], ['radio.ctcssActiveLow', 'Invert CTCSS'],
    ['radio.sa818', 'Program an SA818'], ['singleMode', 'Background modes']];
  const CHANNEL_LABELS: [string, string][] = [['radio.frequencyMHz', 'Frequency'], ['radio.tone', 'CTCSS / DCS'], ['radio.squelch', 'Squelch'], ['radio.narrow', 'FM bandwidth'], ['radio.fmAudioHz', 'FM bandwidth'], ['radio.sa818Volume', 'Volume'], ['radio.sa818Tail', 'Tail tone'], ['radio.sa818Filter', 'Filters'],
    ['radio.k4h818.rxMHz', 'Receive frequency'], ['radio.k4h818.txMHz', 'Transmit frequency'], ['radio.k4h818.rxTone', 'Receive tone'], ['radio.k4h818.txTone', 'Transmit tone'], ['radio.k4h818.rxSte', 'Tail elimination'], ['radio.k4h818.txSte', 'Tail elimination'],
    ['radio.k4h818.squelch', 'Squelch'], ['radio.k4h818.volume', 'Volume'], ['radio.k4h818.txGain', 'TX gain'], ['radio.k4h818.filters', 'Filters'], ['fallbackId', 'Source ID']];
  const MM_IFACE_LABELS: [string, string][] = [['device', 'Serial port'], ['baud', 'Baud rate'], ['resetGpio', 'Reset GPIO'], ['duplex', 'Timeslots'], ['split', 'Timeslots']];
  const MM_CHANNEL_LABELS: [string, string][] = [['rxMHz', 'Receive frequency'], ['txMHz', 'Transmit frequency'], ['rfPower', 'RF power'], ['colorCode', 'Color code'], ['hatMode', 'MMDVM mode'], ['p25Nac', 'P25 NAC'], ['nxdnRan', 'NXDN RAN'],
    ['dmrRxOffsetHz', 'Receive offset'], ['ysfRxOffsetHz', 'Receive offset'], ['nxdnRxOffsetHz', 'Receive offset'], ['p25RxOffsetHz', 'Receive offset'], ['dstarRxOffsetHz', 'Receive offset'], ['experimentalModes', 'Experimental modes'], ['cwId', 'CW ID'], ['cwIdLevel', 'CW ID level'], ['callGapMs', 'Gap between calls'], ['radioDelayMs', 'Radio delay']];
  const stPaths = $derived(base && st ? changedPaths(base, st) : []);
  const mfPaths = $derived(mmdvm && base ? changedPaths(baseMf, mf) : []);
  const pick = (paths: string[], labels: [string, string][]) => paths.filter((p) => labels.some(([k]) => p === k || p.startsWith(k + '.')));
  const ifaceNames = $derived.by(() => {
    // Another interface also clears the pins set by hand: that is the one change to name.
    const p = stPaths.includes('radio.preset') ? ['radio.preset', ...stPaths.filter((x) => x === 'singleMode')] : pick(stPaths, IFACE_LABELS);
    return [...changedNames(p, IFACE_LABELS), ...changedNames(pick(mfPaths, MM_IFACE_LABELS), MM_IFACE_LABELS)];
  });
  const channelNames = $derived([...changedNames(stPaths.filter((p) => !pick([p], IFACE_LABELS).length), CHANNEL_LABELS), ...changedNames(mfPaths.filter((p) => !pick([p], MM_IFACE_LABELS).length), MM_CHANNEL_LABELS)]);
  const dirtyPages = $derived([...(ifaceNames.length ? ['interface'] : []), ...(channelNames.length ? ['channel'] : [])]);

  /** The radio these settings choose; the merged settings can choose another one than the draft on the screen. */
  function kindOf(s: Station) {
    const i = info ? resolveInterface(s.radio, info.presets, autoPreset(info)) : undefined;
    return { iface: i, sa: info ? hasSA818(i) : !!s.radio.sa818Port, k4: hasK4H818(i), mm: isMMDVM(i?.preset ?? s.radio.preset) };
  }
  /** What is wrong with these settings, or ''. */
  function problem(s: Station, m: typeof mf): string {
    const k = kindOf(s);
    return validateStation(s, k.sa) || (k.sa ? sa818VolumeError(s.radio.sa818Volume) : '') || (info ? pinError(k.iface) : '') || (k.sa ? sa818PortError(s.radio.sa818Port) : '') || (k.mm ? mmdvmError(m) : '') || (k.k4 ? k4h818Error(s.radio.k4h818) : '');
  }
  async function save(ev?: Event) {
    ev?.preventDefault();
    if (!st || !base || busy) return;
    err = problem(st, mf);
    if (err) return;
    // Only the changes made here go on top of what is saved now: another page may have saved since this one loaded.
    busy = true;
    try {
      const fresh = formOf(await api.station());
      const s = mergeDraft(base, $state.snapshot(st) as Station, fresh), m = mergeDraft(baseMf, $state.snapshot(mf), mmdvmForm(fresh.radio.mmdvm, modem));
      err = problem(s, m);
      if (err) return;
      ready = { s, m, saved: fresh.radio.mmdvm };
    } catch (e) { toastError(e); return; } finally { busy = false; }
    // Switching Duplex and Split disconnects every mode: ask first.
    if (kindOf(ready.s).mm && timeslotsChanged(ready.m, ready.saved)) { askSplit = true; return; }
    await commit();
  }
  let askSplit = $state(false);
  let ready: { s: Station; m: typeof mf; saved: Station['radio']['mmdvm'] } | null = null;
  async function commit() {
    if (!ready) return;
    const { s, m, saved: k } = ready, is = kindOf(s);
    ready = null; busy = true;
    try { const body = stationBody(s, is.sa);
      if (is.sa) body.radio = sa818Body(body.radio);
      { const k4 = k4h818Body(body.radio.k4h818); if (k4) body.radio.k4h818 = k4; else delete body.radio.k4h818; }
      if (info) body.radio = radioBody(body.radio, info.presets, autoPreset(info));
      if (is.mm) body.radio.mmdvm = { ...mmdvmConfig(m), ...(k?.txInvert !== undefined && { txInvert: k.txInvert }), ...(k?.rxLevel !== undefined && { rxLevel: k.rxLevel }), ...(k?.txLevel !== undefined && { txLevel: k.txLevel }) };
      await api.saveStation(body); await refreshNode(); await load(); k4Refresh++; toast('Radio settings saved'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  // The frequency rules as a live message (the node checks the same rules); nothing else changes while it shows.
  const mmFreqMsg = $derived.by(() => { const hz = mmdvm ? mmdvmModemFreq(mf) : null; return hz ? mmdvmFreqError(hz.rx, hz.tx, mf.duplex) : ''; });
  // Split runs one mode per slot: the background switch shows off and cannot be changed (the saved value stays).
  const splitOn = $derived(mmdvm && timeslotsShown(mf) && timeslotMode(mf) === 'split');
  const FLAG_LABELS = { emphasis: 'Pre/de-emphasis', highPass: 'High-pass (removes PL tone)', lowPass: 'Low-pass' } as const;
  const FLAG_HELP = { emphasis: 'Off by default.', highPass: 'On by default.', lowPass: 'On by default.' } as const;
  function setFilter(k: (typeof SA818_FILTER_KEYS)[number], on: boolean) { if (st) st.radio.sa818Filter = { ...st.radio.sa818Filter, [k]: on }; }
  async function program() {
    prog = true;
    try { await api.radioProgram(); toast('Radio programmed'); try { info = await api.radioInfo(); } catch { /* keep the old info */ } } catch (e) { toastError(e); } finally { prog = false; k4Refresh++; }
  }
</script>

{#snippet hatWiring()}
  <div class="set-row">
    <label class="label" for="rt-mm-device">Serial port</label>
    <input id="rt-mm-device" class="input font-mono" bind:value={mf.device} placeholder={MMDVM_DEFAULT_DEVICE} autocomplete="off" spellcheck="false" />
    <p class="text-xs text-muted">Empty is {MMDVM_DEFAULT_DEVICE}, the Pi's UART on the GPIO header.</p>
  </div>
  <div class="set-row">
    <label class="label" for="rt-mm-baud">Baud rate</label>
    <select id="rt-mm-baud" class="input" bind:value={mf.baud}>
      {#each MMDVM_BAUDS as b (b)}<option value={b}>{b}</option>{/each}
    </select>
    <p class="text-xs text-muted">Most hats answer at 115200.</p>
  </div>
  <div class="set-row">
    <label class="label" for="rt-mm-gpio">Reset GPIO (optional)</label>
    <input id="rt-mm-gpio" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="1023" step="1" bind:value={mf.resetGpio} placeholder="Not wired" />
  </div>
  {#if timeslotsShown(mf)}
    <div class="set-row" data-testid="mm-timeslots">
      <span class="label" id="rt-mm-ts-l">Timeslots</span>
      <div class="ctl">
        <div class="inline-flex overflow-hidden rounded border border-edge" role="group" aria-labelledby="rt-mm-ts-l">
          {#each TIMESLOT_CHOICES as c (c.value)}
            <button type="button" class="min-h-10 px-4 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-50 {timeslotMode(mf) === c.value ? 'bg-accent/10 text-accent' : 'text-muted hover:bg-surface-2'}" aria-pressed={timeslotMode(mf) === c.value} data-ts={c.value} disabled={timeslotDisabled(modem, mf, c.value)} onclick={() => setTimeslotMode(mf, c.value)}>{c.label}</button>
          {/each}
        </div>
      </div>
      <ul class="space-y-0.5 text-xs text-muted">{#each TIMESLOT_CHOICES as c (c.value)}<li><span class="font-medium">{c.label}:</span> {TIMESLOTS_HELP[c.value]}</li>{/each}</ul>
      {#if simplexBoard(modem)}<p class="text-xs text-muted" data-testid="mm-ts-simplex-only">{TIMESLOTS_SIMPLEX_ONLY}</p>{/if}
    </div>
  {/if}
{/snippet}

{#snippet hatCards()}
  <section class="card space-y-3 p-4" aria-label="Frequency and power">
    <h3 class="text-base font-semibold">Frequency and power</h3>
    <div class="set-rows">
      <div class="set-row">
        <label class="label" for="rt-mm-rx">Receive frequency (MHz)</label>
        <input id="rt-mm-rx" class="input tabular-nums" type="number" inputmode="decimal" min="100" max="1000" step="0.0001" bind:value={mf.rxMHz} />
        <p class="text-xs text-muted">Where the hat listens: the frequency your radio transmits on.</p>
      </div>
      <div class="set-row">
        <label class="label" for="rt-mm-tx">Transmit frequency (MHz)</label>
        <input id="rt-mm-tx" class="input tabular-nums" type="number" inputmode="decimal" min="100" max="1000" step="0.0001" bind:value={mf.txMHz} />
      </div>
      <div class="set-row">
        <label class="label" for="rt-mm-power">RF power (%)</label>
        <input id="rt-mm-power" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={mf.rfPower} placeholder="100" />
        <p class="text-xs text-muted">0 makes the hat listen only. It never transmits. Empty is 100.</p>
      </div>
    </div>
    {#if mmFreqMsg}<p class="text-sm text-danger" role="alert" data-testid="mm-freq-error">{mmFreqMsg}. The node cannot save this until it is changed.</p>{/if}
    <p class="text-xs text-muted">The hat transmits network calls once the callsign, DMR ID and frequencies are set, at this RF power; test into a dummy load at a low power first, and only transmit where your license allows. After a restore the hat only listens until you press Save.</p>
  </section>

  <section class="card space-y-3 p-4" aria-label="MMDVM mode">
    <h3 class="text-base font-semibold">MMDVM mode</h3>
    <div class="set-rows">
      <div class="set-row">
        <label class="label" for="rt-mm-hat">MMDVM mode</label>
        <select id="rt-mm-hat" class="input" bind:value={mf.hatMode} data-testid="mm-hat">
          {#each hatModeChoices(mf.experimentalModes) as h (h.value)}<option value={h.value}>{h.label}</option>{/each}
        </select>
        <p class="text-xs text-muted">The hat runs one mode, in simplex. {#if mf.hatMode === 'dstar'}A D-Star radio reaches the D-Star mode only. The radio needs your callsign and a module letter in RPT1, and CQCQCQ in UR to talk. From your own callsign, REF001CL in UR links to module C of REF001 when you unkey, and U unlinks. Start at a low RF power.{:else}A radio of any of them reaches every mode except D-Star.{/if}</p>
      </div>
      <div class="set-row">
        <label class="label" for="rt-mm-cc">Color code</label>
        <input id="rt-mm-cc" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="15" step="1" bind:value={mf.colorCode} placeholder="1" />
        <p class="text-xs text-muted">Used in DMR only.</p>
      </div>
      {#if mf.hatMode === 'p25'}
        <div class="set-row">
          <label class="label" for="rt-mm-nac">P25 NAC (hex)</label>
          <input id="rt-mm-nac" class="input tabular-nums" type="text" maxlength="3" autocomplete="off" spellcheck="false" bind:value={mf.p25Nac} placeholder="293" />
          <p class="text-xs text-muted">As your radio shows it, usually 293. F7E receives any NAC.</p>
        </div>
      {/if}
      {#if mf.hatMode === 'nxdn'}
        <div class="set-row">
          <label class="label" for="rt-mm-ran">NXDN RAN</label>
          <input id="rt-mm-ran" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="63" step="1" bind:value={mf.nxdnRan} placeholder="0" />
        </div>
      {/if}
      <div class="set-row">
        <label class="label" for="rt-mm-hatoff" data-find="Receive offset">{hat.label} receive offset (Hz)</label>
        <input id="rt-mm-hatoff" class="input tabular-nums" type="number" inputmode="numeric" min="-100000" max="100000" step="1" bind:value={mf[hat.offset]} placeholder="0" data-testid="mm-hat-offset" />
        <p class="text-xs text-muted">Trims the frequency error between the hat and your radio. Used in {hat.label} only: each MMDVM mode has its own.{#if mf.hatMode !== 'dstar'}{' '}The receive tuner finds it.{/if}</p>
      </div>
      {#if mf.hatMode === 'dmr' && st}
        <div class="set-row">
          <label class="label" for="rt-mm-fallbackid">Source ID on the air for non-DMR callers</label>
          <select id="rt-mm-fallbackid" class="input" bind:value={st.fallbackId} data-testid="mm-fallback-id">
            <option value="station">My station ID</option>
            <option value="zero">0 (none)</option>
          </select>
          <p class="text-xs text-muted">Some radios show 0 or a blank, so test it on your radio.</p>
        </div>
      {/if}
      <label class="set-switch"><input type="checkbox" bind:checked={mf.experimentalModes} onchange={() => { if (!mf.experimentalModes && hat.experimental) mf.hatMode = 'dmr'; }} data-testid="mm-experimental" /><span>Experimental modes<span class="block text-xs text-muted">Adds D-Star to the MMDVM modes above. It has been tried with one radio so far.</span></span></label>
    </div>
  </section>

  <section class="card space-y-3 p-4" aria-label="ID and timing">
    <h3 class="text-base font-semibold">ID and timing</h3>
    <div class="set-rows">
      <label class="set-switch"><input type="checkbox" bind:checked={mf.cwId} data-testid="mm-cwid" /><span>CW ID on the hat<span class="block text-xs text-muted">Off by default. The modem sends your callsign in Morse within the ID interval after the hat transmits, in a quiet moment, and at the end of activity. A DMR radio does not decode it; it is for station identification. Applied at once.</span></span></label>
      {#if mf.cwId}
        <div class="set-row">
          <label class="label" for="rt-mm-cwlevel">CW ID level (%)</label>
          <input id="rt-mm-cwlevel" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={mf.cwIdLevel} placeholder={String(CWID_LEVEL_DEFAULT)} data-testid="mm-cwid-level" />
          <p class="text-xs text-muted">{CWID_LEVEL_HELP}</p>
        </div>
      {/if}
      <details class="text-sm" data-testid="mm-advanced">
        <summary class="cursor-pointer font-medium">Advanced timing</summary>
        <div class="set-rows mt-3">
          <div class="set-row">
            <label class="label" for="rt-mm-gap">Gap between calls (ms)</label>
            <input id="rt-mm-gap" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={CALL_GAP_MAX} step={AIR_STEP_MS} bind:value={mf.callGapMs} placeholder={String(CALL_GAP_DEFAULT)} data-testid="mm-call-gap" />
            <p class="text-xs text-muted">{CALL_GAP_HELP} Default {CALL_GAP_DEFAULT} ms.</p>
          </div>
          <div class="set-row">
            <label class="label" for="rt-mm-delay">Radio delay (ms)</label>
            <input id="rt-mm-delay" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={RADIO_DELAY_MAX} step={AIR_STEP_MS} bind:value={mf.radioDelayMs} placeholder={String(RADIO_DELAY_DEFAULT)} data-testid="mm-radio-delay" />
            <p class="text-xs text-muted">{RADIO_DELAY_HELP} Default {RADIO_DELAY_DEFAULT} ms.</p>
          </div>
        </div>
        <p class="mt-2 text-xs text-muted">These two apply at once, without a restart.</p>
      </details>
    </div>
  </section>
{/snippet}

{#if st}
  <form class="space-y-4" onsubmit={save}>
    {#if part === 'interface'}
      {#if info}
        <section class="card p-4" aria-label="Interface">
          <div class="set-rows">
            <RadioPicker bind:st {info} idPrefix="rt" onprogram={program} programming={prog} />
            {#if mmdvm}{@render hatWiring()}{/if}
            <SwitchRow label="Keep modes running in the background" checked={!splitOn && !st.singleMode} disabled={splitOn} testid="single-mode-switch" onchange={(on) => { if (st) st.singleMode = !on; }}>
              <p class="text-xs text-muted">{splitOn ? 'Split timeslots run one mode on each slot: none stays in the background.' : 'A mode you switch away from stays connected, muted, so you can see its calls. Off: switching stops the old mode.'}{#if !splitOn && info.audioUnsupported} {BG_32BIT_NOTE}{/if}</p>
            </SwitchRow>
          </div>
          {#if info.restartRequired}<p class="mt-3 text-sm text-muted">The node restarts to use the saved interface settings.</p>{/if}
        </section>
      {:else}<p class="text-sm text-muted">The node did not report its radio interface.</p>{/if}
    {:else if part === 'channel'}
      {#if sa818}
        <section class="card space-y-3 p-4" aria-label="Frequency and tone">
          <h3 class="text-base font-semibold">Frequency and tone</h3>
          <StationFields bind:st radio callsign={false} idToggle={false} idPrefix="rt" />
        </section>
        <section class="card space-y-3 p-4" aria-label="SA818 module">
          <h3 class="text-base font-semibold">SA818 module</h3>
          <div class="set-rows">
            <div class="set-row">
              <label class="label" for="rt-sa-volume">Volume (1 to 8)</label>
              <input id="rt-sa-volume" class="input tabular-nums" type="number" inputmode="numeric" min="1" max="8" step="1" bind:value={st.radio.sa818Volume} placeholder="8" />
              <p class="text-xs text-muted">The module's speaker output level. Empty is 8.</p>
            </div>
            <div class="set-row">
              <label class="label" for="rt-sa-tail">Tail tone</label>
              <select id="rt-sa-tail" class="input" value={tailChoice(st.radio.sa818Tail)} onchange={(e) => (st!.radio.sa818Tail = tailValue(e.currentTarget.value))}>
                {#each TAIL_CHOICES as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
              </select>
              <p class="text-xs text-muted">Open adds the module's squelch tail tone at the end of each transmission; Closed does not. Leave as is changes nothing.</p>
            </div>
            {#each SA818_FILTER_KEYS as k (k)}
              {@const note = k === 'lowPass' ? lowPassNote(st.radio) : ''}
              <label class="set-switch"><input type="checkbox" checked={!note && filterOn(st.radio.sa818Filter, k)} disabled={!!note} onchange={(e) => setFilter(k, e.currentTarget.checked)} /><span>{FLAG_LABELS[k]}<span class="block text-xs text-muted">{note || FLAG_HELP[k]}</span></span></label>
            {/each}
          </div>
          <div class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line pt-3">
            <div class="min-w-60 flex-1 space-y-1 text-xs text-muted">
              <p data-testid="sa818-programmed">{programmedText(info ?? undefined)}</p>
              <p>{#if info?.sa818Device}SA818 serial port in use: <span data-testid="sa818-device">{portName(info.sa818Device)}</span>{iface?.sa818Port && !iface.sa818Port.startsWith('/dev/') ? ` (${portLabel(iface.sa818Port)})` : ''}.{:else if info?.sa818DeviceError}<span class="text-warn">SA818 serial port: {info.sa818DeviceError}.</span>{:else if st.radio.sa818Port}SA818 on <span class="font-mono">{portLabel(st.radio.sa818Port)}</span>.{:else}The node finds the SA818's serial port itself.{/if}</p>
            </div>
            <button class="btn" type="button" onclick={program} disabled={prog}>{prog ? 'Programming…' : 'Program the SA818'}</button>
          </div>
        </section>
      {:else if k4h}
        <section class="card space-y-3 p-4" aria-label="K4H818">
          <K4H818Card bind:st refresh={k4Refresh} />
          <button class="btn" type="button" onclick={program} disabled={prog} data-testid="k4h818-program">{prog ? 'Programming…' : 'Program the K4H818'}</button>
        </section>
      {:else if mmdvm}
        {@render hatCards()}
      {:else}
        <p class="card p-4 text-sm text-muted">The frequency and tone are set on the radio itself: nodespot does not program this interface. An SA818 or K4H818 board, or an MMDVM hat, is chosen under <a class="text-accent underline" href="#/settings/radio/interface">Interface</a>.</p>
      {/if}
    {/if}
    <SaveBar changed={[...ifaceNames, ...channelNames]} pages={dirtyPages} {busy} always={mmdvm} error={err} testid="iface-save" ondiscard={discard}
      label={(sa818 || k4h) && (part === 'channel' || channelNames.length > 0) ? 'Save and program' : 'Save'}
      note={mmdvm ? 'Saving restarts the node to reopen the modem, except for the changes marked as applied at once.' : part !== 'channel' && !channelNames.length ? '' : sa818 ? 'Saving programs the radio when a module value changed.' : k4h ? 'Saving programs the module when a value changed. The node also programs it at start when the saved values differ from what it last wrote.' : ''} />
  </form>
  {#if part === 'channel' && mmdvm}<ModemCard onsaved={() => load(true)} />{/if}
{:else}<p class="text-sm text-muted">Loading…</p>{/if}

<Confirm bind:open={askSplit} title={TIMESLOTS_CONFIRM_TITLE} message={TIMESLOTS_CONFIRM} confirmLabel="Switch" onconfirm={commit} />
