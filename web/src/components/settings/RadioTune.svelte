<script lang="ts">
  // The radio: the interface, the SA818 card (channel, volume, tail tone, filters), and the timing and ID. Whatever mode is active, audio goes to this radio.
  // The levels and AGC are on the Audio tab (AudioTune.svelte).
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { stationBody, validateStation } from '../../lib/station';
  import { SA818_FILTER_KEYS, TAIL_CHOICES, filterOn, programmedText, sa818Body, sa818VolumeError, tailChoice, tailValue } from '../../lib/audio';
  import { k4h818Body, k4h818Error } from '../../lib/k4h818';
  import { BG_32BIT_NOTE, hasSA818, hasK4H818, autoPreset, pinError, sa818PortError, portLabel, portName, radioBody, resolveInterface } from '../../lib/radio';
  import { CWID_LEVEL_DEFAULT, CWID_LEVEL_HELP, AIR_STEP_MS, CALL_GAP_DEFAULT, CALL_GAP_HELP, CALL_GAP_MAX, RADIO_DELAY_DEFAULT, RADIO_DELAY_HELP, RADIO_DELAY_MAX, MMDVM_BAUDS, MMDVM_DEFAULT_DEVICE, TIMESLOTS_CONFIRM, TIMESLOTS_CONFIRM_TITLE, TIMESLOTS_HELP, TIMESLOTS_SIMPLEX_ONLY, TIMESLOT_CHOICES, timeslotDisabled, timeslotMode, timeslotsChanged, timeslotsShown, setTimeslotMode, simplexBoard, MMDVM_HAT_MODES, hatLabel, hatSelectable, isMMDVM, mmdvmConfig, mmdvmError, mmdvmForm, mmdvmModemFreq, mmdvmFreqError } from '../../lib/mmdvm';
    import type { ModemInfo, RadioInfo, Station } from '../../lib/types';
  import StationFields from '../StationFields.svelte';
  import RadioPicker from '../RadioPicker.svelte';
  import K4H818Card from './K4H818Card.svelte';
  import RadioTimers from './RadioTimers.svelte';
  import VocoderCard from './VocoderCard.svelte';
  import SwitchRow from './SwitchRow.svelte';
  import ModemCard from './ModemCard.svelte';
  import DialPlanCard from './DialPlanCard.svelte';
  import Confirm from '../Confirm.svelte';

  let st = $state<Station | null>(null), info = $state<RadioInfo | null>(null);
  let err = $state(''), busy = $state(false), prog = $state(false);
  const iface = $derived(st && info ? resolveInterface(st.radio, info.presets, autoPreset(info)) : undefined);
  // Without the info (an old node) the SA818 port decides, as before presets existed.
  const sa818 = $derived(info ? hasSA818(iface) : !!st?.radio.sa818Port);
  // A K4H818 board (untested on hardware): its own card in place of the SA818 fields.
  const k4h = $derived(hasK4H818(iface));
  let k4Refresh = $state(0);
  // The MMDVM hat: its settings are edited in a form of their own (frequencies in MHz) and saved as radio.mmdvm.
  const mmdvm = $derived(isMMDVM(iface?.preset ?? st?.radio.preset));
  let mf = $state(mmdvmForm(undefined));
  // What the node says about the board (admin; an old node, a failure or no modem leaves it unknown).
  let modem = $state<ModemInfo | null>(null);
  async function load() {
    try { const s = await api.station(); st = { ...s, fallbackId: s.fallbackId ?? 'station', radio: { ...s.radio, k4h818: { ...s.radio.k4h818 } }, id: { ...s.id } }; try { modem = await api.modem(); } catch { modem = null; } mf = mmdvmForm(s.radio.mmdvm, modem); } catch (e) { toastError(e); }
    try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
  }
  $effect(() => { load(); });

  async function save(ev: Event) {
    ev.preventDefault();
    if (!st) return;
    err = validateStation(st, sa818) || (sa818 ? sa818VolumeError(st.radio.sa818Volume) : '') || (info ? pinError(iface) : '') || (sa818 ? sa818PortError(st.radio.sa818Port) : '') || (mmdvm ? mmdvmError(mf) : '') || (k4h ? k4h818Error(st.radio.k4h818) : '');
    if (err) return;
    // Switching Duplex and Split disconnects every mode: ask first.
    if (mmdvm && timeslotsChanged(mf, st.radio.mmdvm)) { askSplit = true; return; }
    await commit();
  }
  let askSplit = $state(false);
  async function commit() {
    if (!st) return;
    busy = true;
    try { const body = stationBody(st, sa818);
      if (sa818) body.radio = sa818Body(body.radio);
      { const k = k4h818Body(body.radio.k4h818); if (k) body.radio.k4h818 = k; else delete body.radio.k4h818; }
      if (info) body.radio = radioBody(body.radio, info.presets, autoPreset(info));
      if (mmdvm) { const k = st.radio.mmdvm; body.radio.mmdvm = { ...mmdvmConfig(mf), ...(k?.txInvert !== undefined && { txInvert: k.txInvert }), ...(k?.rxLevel !== undefined && { rxLevel: k.rxLevel }), ...(k?.txLevel !== undefined && { txLevel: k.txLevel }) }; }
      await api.saveStation(body); await refreshNode(); await load(); k4Refresh++; toast('Radio settings saved'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  // The frequency rules as a live message (the node checks the same rules); nothing else changes while it shows.
  const mmFreqMsg = $derived.by(() => { const hz = mmdvm ? mmdvmModemFreq(mf) : null; return hz ? mmdvmFreqError(hz.rx, hz.tx, mf.duplex) : ''; });
  // Split runs one mode per slot: the background switch shows off and cannot be changed (the saved value stays).
  const splitOn = $derived(mmdvm && timeslotsShown(mf) && timeslotMode(mf) === 'split');
  const chk = 'mt-0.5 size-4 accent-[var(--accent)]';
  const FLAG_LABELS = { emphasis: 'Pre/de-emphasis', highPass: 'High-pass (removes PL tone)', lowPass: 'Low-pass' } as const;
  const FLAG_HELP = { emphasis: 'Off by default.', highPass: 'On by default.', lowPass: 'On by default.' } as const;
  function setFilter(k: (typeof SA818_FILTER_KEYS)[number], on: boolean) { if (st) st.radio.sa818Filter = { ...st.radio.sa818Filter, [k]: on }; }
  async function program() {
    prog = true;
    try { await api.radioProgram(); toast('Radio programmed'); try { info = await api.radioInfo(); } catch { /* keep the old info */ } } catch (e) { toastError(e); } finally { prog = false; k4Refresh++; }
  }
</script>

{#snippet modemFields()}
  <div class="grid gap-3 sm:grid-cols-2">
    <div>
      <label class="label" for="rt-mm-device">Serial port</label>
      <input id="rt-mm-device" class="input font-mono" bind:value={mf.device} placeholder={MMDVM_DEFAULT_DEVICE} autocomplete="off" spellcheck="false" />
      <p class="mt-1 text-xs text-muted">Empty is {MMDVM_DEFAULT_DEVICE}, the Pi's UART on the GPIO header.</p>
    </div>
    <div>
      <label class="label" for="rt-mm-baud">Baud rate</label>
      <select id="rt-mm-baud" class="input" bind:value={mf.baud}>
        {#each MMDVM_BAUDS as b (b)}<option value={b}>{b}</option>{/each}
      </select>
      <p class="mt-1 text-xs text-muted">Most hats answer at 115200.</p>
    </div>
    <div>
      <label class="label" for="rt-mm-rx">Receive frequency (MHz)</label>
      <input id="rt-mm-rx" class="input tabular-nums" type="number" inputmode="decimal" min="100" max="1000" step="0.0001" bind:value={mf.rxMHz} />
    </div>
    <div>
      <label class="label" for="rt-mm-tx">Transmit frequency (MHz)</label>
      <input id="rt-mm-tx" class="input tabular-nums" type="number" inputmode="decimal" min="100" max="1000" step="0.0001" bind:value={mf.txMHz} />
    </div>
    <div>
      <label class="label" for="rt-mm-rxoff">Receive offset (Hz)</label>
      <input id="rt-mm-rxoff" class="input tabular-nums" type="number" inputmode="numeric" min="-100000" max="100000" step="1" bind:value={mf.rxOffsetHz} placeholder="0" />
    </div>
    <div>
      <label class="label" for="rt-mm-txoff">Transmit offset (Hz)</label>
      <input id="rt-mm-txoff" class="input tabular-nums" type="number" inputmode="numeric" min="-100000" max="100000" step="1" bind:value={mf.txOffsetHz} placeholder="0" />
    </div>
    <div>
      <label class="label" for="rt-mm-power">RF power (%)</label>
      <input id="rt-mm-power" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={mf.rfPower} placeholder="100" />
      <p class="mt-1 text-xs text-muted">0 makes the hat listen only. It never transmits. Empty is 100.</p>
    </div>
    <div>
      <label class="label" for="rt-mm-cc">Color code</label>
      <input id="rt-mm-cc" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="15" step="1" bind:value={mf.colorCode} placeholder="1" />
    </div>
    <div>
      <label class="label" for="rt-mm-gpio">Reset GPIO (optional)</label>
      <input id="rt-mm-gpio" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="1023" step="1" bind:value={mf.resetGpio} placeholder="Not wired" />
    </div>
  </div>
  <div class="grid gap-3 sm:grid-cols-3">
    <div>
      <label class="label" for="rt-mm-hat">Hat mode</label>
      <select id="rt-mm-hat" class="input" bind:value={mf.hatMode} data-testid="mm-hat">
        {#each MMDVM_HAT_MODES as h (h.value)}<option value={h.value} disabled={!hatSelectable(h.value, mf.experimental) && h.value !== mf.hatMode}>{hatLabel(h)}</option>{/each}
      </select>
      <p class="mt-1 text-xs text-muted">The hat runs one mode, in simplex. NXDN and P25 are experimental. A radio of any of them reaches every mode except D-Star.</p>
      <label class="mt-2 flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} bind:checked={mf.experimental} onchange={() => { if (!mf.experimental && !hatSelectable(mf.hatMode, false)) mf.hatMode = 'dmr'; }} data-testid="mm-experimental" /><span>Experimental modes<span class="block text-xs text-muted">Lets you choose NXDN or P25, which are not tested on the air yet. They transmit network calls like DMR does: start at a low RF power into a dummy load.</span></span></label>
    </div>
    {#if mf.hatMode === 'p25'}
    <div>
      <label class="label" for="rt-mm-nac">P25 NAC</label>
      <input id="rt-mm-nac" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="4095" step="1" bind:value={mf.p25Nac} placeholder="659" />
    </div>
    {/if}
    {#if mf.hatMode === 'nxdn'}
    <div>
      <label class="label" for="rt-mm-ran">NXDN RAN</label>
      <input id="rt-mm-ran" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="63" step="1" bind:value={mf.nxdnRan} placeholder="0" />
    </div>
    <div>
      <label class="label" for="rt-mm-nxdnoff">NXDN receive offset (Hz)</label>
      <input id="rt-mm-nxdnoff" class="input tabular-nums" type="number" inputmode="numeric" min="-100000" max="100000" step="1" bind:value={mf.nxdnRxOffsetHz} placeholder={String(mf.rxOffsetHz || 0)} data-testid="mm-nxdn-offset" />
      <p class="mt-1 text-xs text-muted">Used in NXDN only. Empty uses the receive offset above.</p>
    </div>
    {/if}
  </div>
  <p class="text-xs text-muted">The radio volume is on the <a class="text-accent underline" href="#/settings/station/audio">Audio</a> tab.</p>
  <p class="text-xs text-muted">The offsets trim the board's frequency error. Set the receive frequency to listen. The hat transmits network calls once the callsign, DMR ID and frequencies are set, at the RF power below; test into a dummy load at a low power first, and only transmit where your license allows. After a restore the hat only listens until you press Save.</p>
  {#if mmFreqMsg}<p class="text-sm text-danger" role="alert" data-testid="mm-freq-error">{mmFreqMsg}. The node cannot save this until it is changed.</p>{/if}
  {#if mf.hatMode === 'dmr' && st}
    <div class="max-w-xs">
      <label class="label" for="rt-mm-fallbackid">Source ID on the air for non-DMR callers</label>
      <select id="rt-mm-fallbackid" class="input" bind:value={st.fallbackId} data-testid="mm-fallback-id">
        <option value="station">My station ID</option>
        <option value="zero">0 (none)</option>
      </select>
      <p class="mt-1 text-xs text-muted">Some radios show 0 or a blank, so test it on your radio.</p>
    </div>
  {/if}
  <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} bind:checked={mf.cwId} data-testid="mm-cwid" /><span>CW ID on the hat<span class="block text-xs text-muted">Off by default. The modem sends your callsign in Morse within the ID interval after the hat transmits, in a quiet moment, and at the end of activity. A DMR radio does not decode it; it is for station identification. Applied at once.</span></span></label>
  {#if mf.cwId}
    <div class="max-w-xs">
      <label class="label" for="rt-mm-cwlevel">CW ID level (%)</label>
      <input id="rt-mm-cwlevel" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={mf.cwIdLevel} placeholder={String(CWID_LEVEL_DEFAULT)} data-testid="mm-cwid-level" />
      <p class="mt-1 text-xs text-muted">{CWID_LEVEL_HELP}</p>
    </div>
  {/if}
  <details class="text-sm" data-testid="mm-advanced">
    <summary class="cursor-pointer">Advanced timing</summary>
    <div class="mt-2 grid gap-3 sm:grid-cols-2">
      <div>
        <label class="label" for="rt-mm-gap">Gap between calls (ms)</label>
        <input id="rt-mm-gap" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={CALL_GAP_MAX} step={AIR_STEP_MS} bind:value={mf.callGapMs} placeholder={String(CALL_GAP_DEFAULT)} data-testid="mm-call-gap" />
        <p class="mt-1 text-xs text-muted">{CALL_GAP_HELP} Default {CALL_GAP_DEFAULT} ms.</p>
      </div>
      <div>
        <label class="label" for="rt-mm-delay">Radio delay (ms)</label>
        <input id="rt-mm-delay" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={RADIO_DELAY_MAX} step={AIR_STEP_MS} bind:value={mf.radioDelayMs} placeholder={String(RADIO_DELAY_DEFAULT)} data-testid="mm-radio-delay" />
        <p class="mt-1 text-xs text-muted">{RADIO_DELAY_HELP} Default {RADIO_DELAY_DEFAULT} ms.</p>
      </div>
    </div>
    <p class="mt-1 text-xs text-muted">These two apply at once, without a restart.</p>
  </details>
  <p class="text-xs text-muted">Saving any other change here restarts the node to reopen the modem.</p>
{/snippet}

{#if st && info}
  <section class="card space-y-3 p-4" aria-label="Interface">
    <h2 class="text-base font-semibold">Interface</h2>
    <RadioPicker bind:st {info} idPrefix="rt" onprogram={program} programming={prog} />
    {#if mmdvm && timeslotsShown(mf)}
      <div data-testid="mm-timeslots">
        <span class="label" id="rt-mm-ts-l">Timeslots</span>
        <div class="inline-flex overflow-hidden rounded border border-line" role="group" aria-labelledby="rt-mm-ts-l">
          {#each TIMESLOT_CHOICES as c (c.value)}
            <button type="button" class="min-h-10 px-4 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-50 {timeslotMode(mf) === c.value ? 'bg-accent/10 text-accent' : 'text-muted hover:bg-surface-2'}" aria-pressed={timeslotMode(mf) === c.value} data-ts={c.value} disabled={timeslotDisabled(modem, mf, c.value)} onclick={() => setTimeslotMode(mf, c.value)}>{c.label}</button>
          {/each}
        </div>
        <ul class="mt-1 space-y-0.5 text-xs text-muted">{#each TIMESLOT_CHOICES as c (c.value)}<li><span class="font-medium">{c.label}:</span> {TIMESLOTS_HELP[c.value]}</li>{/each}</ul>
        {#if simplexBoard(modem)}<p class="mt-1 text-xs text-muted" data-testid="mm-ts-simplex-only">{TIMESLOTS_SIMPLEX_ONLY}</p>{/if}
      </div>
    {/if}
    <SwitchRow label="Keep modes running in the background" checked={!splitOn && !st.singleMode} disabled={splitOn} testid="single-mode-switch" onchange={(on) => { if (st) st.singleMode = !on; }}>
      <p class="text-xs text-muted">{splitOn ? 'Split timeslots run one mode on each slot: none stays in the background.' : 'A mode you switch away from stays connected, muted, so you can see its calls. Off: switching stops the old mode. Press Save to apply.'}{#if !splitOn && info.audioUnsupported} {BG_32BIT_NOTE}{/if}</p>
    </SwitchRow>
    {#if info.restartRequired}<p class="text-sm text-muted">The node restarts to use the saved interface settings.</p>{/if}
    {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
    <div class="flex flex-wrap gap-2">
      <button class="btn btn-primary" type="button" disabled={busy} onclick={save} data-testid="iface-save">{busy ? 'Saving…' : 'Save'}</button>
    </div>
    <p class="text-xs text-muted">Saves this card and the Channel card together.</p>
  </section>
{/if}

{#if st && (sa818 || info)}
  <section class="card mt-4 space-y-3 p-4" aria-label="Channel">
    <h2 class="text-base font-semibold">Channel</h2>
    <form class="space-y-3" onsubmit={save}>
      {#if sa818}
        <StationFields bind:st radio callsign={false} idToggle={false} idPrefix="rt" />
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label class="label" for="rt-sa-volume">Volume (1 to 8)</label>
            <input id="rt-sa-volume" class="input tabular-nums" type="number" inputmode="numeric" min="1" max="8" step="1" bind:value={st.radio.sa818Volume} placeholder="8" />
            <p class="mt-1 text-xs text-muted">The module's speaker output level. Empty is 8.</p>
          </div>
          <div>
            <label class="label" for="rt-sa-tail">Tail tone</label>
            <select id="rt-sa-tail" class="input" value={tailChoice(st.radio.sa818Tail)} onchange={(e) => (st!.radio.sa818Tail = tailValue(e.currentTarget.value))}>
              {#each TAIL_CHOICES as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
            </select>
            <p class="mt-1 text-xs text-muted">Open adds the module's squelch tail tone at the end of each transmission; Closed does not. Leave as is changes nothing.</p>
          </div>
        </div>
        <fieldset class="space-y-2">
          <legend class="text-sm font-medium">Filters</legend>
          <div class="grid gap-2 sm:grid-cols-3">
            {#each SA818_FILTER_KEYS as k (k)}
              <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} checked={filterOn(st.radio.sa818Filter, k)} onchange={(e) => setFilter(k, e.currentTarget.checked)} /><span>{FLAG_LABELS[k]}<span class="block text-xs text-muted">{FLAG_HELP[k]}</span></span></label>
            {/each}
          </div>
        </fieldset>
        <p class="text-xs text-muted" data-testid="sa818-programmed">{programmedText(info ?? undefined)}</p>
      {:else if k4h}
        <K4H818Card bind:st refresh={k4Refresh} />
      {:else if mmdvm}
        {@render modemFields()}
      {:else}
        <p class="text-sm text-muted">The frequency and tone are set on the radio itself. Save to keep the interface settings above.</p>
      {/if}
      {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
      <div class="flex flex-wrap gap-2">
        <button class="btn btn-primary" type="submit" disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
        {#if sa818}<button class="btn" type="button" onclick={program} disabled={prog}>{prog ? 'Programming…' : 'Program the SA818'}</button>{/if}
        {#if k4h}<button class="btn" type="button" onclick={program} disabled={prog} data-testid="k4h818-program">{prog ? 'Programming…' : 'Program the K4H818'}</button>{/if}
      </div>
      <p class="text-xs text-muted">Saves this card and the Interface card together.</p>
      {#if k4h}<p class="text-xs text-muted">Saving programs the module when a value changed. The node also programs it at start when the saved values differ from what it last wrote.</p>{/if}
      {#if sa818}<p class="text-xs text-muted">{#if info?.sa818Device}SA818 serial port in use: <span data-testid="sa818-device">{portName(info.sa818Device)}</span>{iface?.sa818Port && !iface.sa818Port.startsWith('/dev/') ? ` (${portLabel(iface.sa818Port)})` : ''}.{:else if info?.sa818DeviceError}<span class="text-warn">SA818 serial port: {info.sa818DeviceError}.</span>{:else if st.radio.sa818Port}SA818 on <span class="font-mono">{portLabel(st.radio.sa818Port)}</span>.{:else}The node finds the SA818's serial port itself.{/if} Saving programs the radio when a module value changed.</p>{/if}
    </form>
  </section>
{/if}

{#if st && mmdvm}<ModemCard onsaved={load} /><DialPlanCard />{:else if st && info}<DialPlanCard />{/if}

<Confirm bind:open={askSplit} title={TIMESLOTS_CONFIRM_TITLE} message={TIMESLOTS_CONFIRM} confirmLabel="Switch" onconfirm={commit} />
<RadioTimers onsaved={load} />
<VocoderCard />

<p class="mt-4 text-xs text-muted">Receive and transmit levels, the test tone and the AGC are on the <a class="text-accent underline" href="#/settings/station/audio">Audio</a> tab.</p>
