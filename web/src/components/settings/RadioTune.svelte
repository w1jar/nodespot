<script lang="ts">
  // The radio: the interface, the SA818 card (channel, volume, tail tone, filters), and the timing and ID. Whatever mode is active, audio goes to this radio.
  // The levels and AGC are on the Audio tab (AudioTune.svelte).
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { stationBody, validateStation } from '../../lib/station';
  import { SA818_FILTER_KEYS, TAIL_CHOICES, filterOn, programmedText, sa818Body, sa818VolumeError, tailChoice, tailValue } from '../../lib/audio';
  import { hasSA818, autoPreset, pinError, portLabel, portName, radioBody, resolveInterface } from '../../lib/radio';
  import { MMDVM_BAUDS, MMDVM_DEFAULT_DEVICE, MMDVM_HAT_MODES, SLOT_DEFAULT_DIAL_PREFIX, SLOT_DEFAULT_REFLECTOR_TG, SLOT_DEFAULT_STICK_S, SLOT_DEFAULT_UNLINK_TG, SLOT_DESTS, SLOT_REFLECTOR_MODES, hatLabel, hatSelectable, isMMDVM, mmdvmConfig, mmdvmError, mmdvmForm, mmdvmModemFreq, mmdvmFreqError, slotDialText, slotError, slotReachesReflectors, slotWarnings } from '../../lib/mmdvm';
  import type { RadioInfo, Station } from '../../lib/types';
  import StationFields from '../StationFields.svelte';
  import RadioPicker from '../RadioPicker.svelte';
  import RadioTimers from './RadioTimers.svelte';
  import DisplayCard from './DisplayCard.svelte';
  import ModemCard from './ModemCard.svelte';

  let st = $state<Station | null>(null), info = $state<RadioInfo | null>(null);
  let err = $state(''), busy = $state(false), prog = $state(false);
  const iface = $derived(st && info ? resolveInterface(st.radio, info.presets, autoPreset(info)) : undefined);
  // Without the info (an old node) the SA818 port decides, as before presets existed.
  const sa818 = $derived(info ? hasSA818(iface) : !!st?.radio.sa818Port);
  // The MMDVM hat: its settings are edited in a form of their own (frequencies in MHz) and saved as radio.mmdvm.
  const mmdvm = $derived(isMMDVM(iface?.preset ?? st?.radio.preset));
  let mf = $state(mmdvmForm(undefined));
  async function load() {
    try { const s = await api.station(); st = { ...s, radio: { ...s.radio }, id: { ...s.id } }; mf = mmdvmForm(s.radio.mmdvm); } catch (e) { toastError(e); }
    try { info = await api.radioInfo(); } catch { /* an old node has no info */ }
  }
  $effect(() => { load(); });

  async function save(ev: Event) {
    ev.preventDefault();
    if (!st) return;
    err = validateStation(st, sa818) || (sa818 ? sa818VolumeError(st.radio.sa818Volume) : '') || (info ? pinError(iface) : '') || (mmdvm ? mmdvmError(mf) : '');
    if (err) return;
    busy = true;
    try { const body = stationBody(st, sa818);
      if (sa818) body.radio = sa818Body(body.radio);
      if (info) body.radio = radioBody(body.radio, info.presets, autoPreset(info));
      if (mmdvm) { const k = st.radio.mmdvm; body.radio.mmdvm = { ...mmdvmConfig(mf), ...(k?.txInvert !== undefined && { txInvert: k.txInvert }), ...(k?.rxLevel !== undefined && { rxLevel: k.rxLevel }), ...(k?.txLevel !== undefined && { txLevel: k.txLevel }) }; }
      await api.saveStation(body); await refreshNode(); await load(); toast('Radio settings saved'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  // The frequency rules as a live message (the node checks the same rules); nothing else changes while it shows.
  const mmFreqMsg = $derived.by(() => { const hz = mmdvm ? mmdvmModemFreq(mf) : null; return hz ? mmdvmFreqError(hz.rx, hz.tx, mf.duplex) : ''; });
  const chk = 'mt-0.5 size-4 accent-[var(--accent)]';
  // A simplex hat has one slot (slot 2); a duplex hat has both.
  const slotNums = $derived(mf.duplex ? ([1, 2] as const) : ([2] as const));
  const FLAG_LABELS = { emphasis: 'Pre/de-emphasis', highPass: 'High-pass (removes PL tone)', lowPass: 'Low-pass' } as const;
  const FLAG_HELP = { emphasis: 'Off by default.', highPass: 'On by default.', lowPass: 'On by default.' } as const;
  function setFilter(k: (typeof SA818_FILTER_KEYS)[number], on: boolean) { if (st) st.radio.sa818Filter = { ...st.radio.sa818Filter, [k]: on }; }
  async function program() {
    prog = true;
    try { await api.radioProgram(); toast('Radio programmed'); try { info = await api.radioInfo(); } catch { /* keep the old info */ } } catch (e) { toastError(e); } finally { prog = false; }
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
      <input id="rt-mm-rxoff" class="input tabular-nums" type="number" inputmode="numeric" min="-100000" max="100000" step="1" bind:value={mf.rxOffsetHz} placeholder="100" />
    </div>
    <div>
      <label class="label" for="rt-mm-txoff">Transmit offset (Hz)</label>
      <input id="rt-mm-txoff" class="input tabular-nums" type="number" inputmode="numeric" min="-100000" max="100000" step="1" bind:value={mf.txOffsetHz} placeholder="100" />
    </div>
    <div>
      <label class="label" for="rt-mm-power">RF power (%)</label>
      <input id="rt-mm-power" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={mf.rfPower} placeholder="100" />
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
      <p class="mt-1 text-xs text-muted">The hat runs one mode, in simplex. YSF, NXDN and P25 are implemented but not tested on the air.</p>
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
    {/if}
  </div>
  <p class="text-xs text-muted">The DMR receive level is on the <a class="text-accent underline" href="#/settings/station/audio">Audio</a> tab.</p>
  <p class="text-xs text-muted">The offsets trim the board's frequency error. Set the receive frequency to listen. With Allow transmit off the node only receives: it sends the hat the frequency with the transmit power at 0, so it never transmits. With it on (DMR hat only; YSF, NXDN and P25 never transmit), the RF power below is what the hat transmits at; test into a dummy load at a low power first.</p>
  {#if mmFreqMsg}<p class="text-sm text-danger" role="alert" data-testid="mm-freq-error">{mmFreqMsg}. The node cannot save this until it is changed.</p>{/if}
  <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} bind:checked={mf.duplex} /><span>Duplex (both DMR time slots)<span class="block text-xs text-muted">For a dual hat. On by default. A duplex hat hears a handheld only while it transmits, so with Allow transmit off the node listens in simplex on slot 2 only; turn Allow transmit on for duplex. A duplex hat takes UHF only.</span></span></label>
  <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class={chk} bind:checked={mf.allowTx} data-testid="mm-allow-tx" /><span>Allow transmit<span class="block text-xs text-muted">Off by default, and turned off when a backup is restored. When on, calls from the network are sent over the hat on their slot (DMR hat only; YSF, NXDN and P25 stay receive only) (a transmitter on the air: use a dummy load and low power to test).</span></span></label>
  {#if mf.hatMode === 'dmr'}
    <fieldset class="space-y-3" data-testid="mm-slots">
      <legend class="text-sm font-semibold">Where calls from your radio go</legend>
      <p class="text-xs text-muted">{mf.duplex ? 'Each time slot can go to its own place. With the same DMR network on both slots, the node keeps one connection and both slots work as on a duplex hotspot; with different networks, each sees a one-slot hotspot. Calls pass on one slot at a time: the slot of the selected mode.' : 'A simplex hat has one slot.'} When a call comes in, the slot stays with it while frames keep coming and for the stick time after; calls from elsewhere meanwhile are dropped and shown on the modem card.</p>
      {#each slotNums as n (n)}
        {@const sl = mf.slots[n - 1]}
        {@const se = slotError(sl, n)}
        {@const warn = slotWarnings(sl, sl.dest)}
        {@const how = slotDialText(sl)}
        <div class="space-y-2 rounded border border-line p-3" data-testid={`mm-slot-${n}`}>
          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="label" for={`rt-mm-s${n}-dest`}>{mf.duplex ? `Slot ${n} goes to` : 'Calls go to'}</label>
              <select id={`rt-mm-s${n}-dest`} class="input" bind:value={sl.dest}>
                {#each SLOT_DESTS as d (d.value)}<option value={d.value}>{d.label}</option>{/each}
              </select>
            </div>
            {#if sl.dest === 'ysf' || sl.dest === 'nxdn'}
              <div>
                <label class="label" for={`rt-mm-s${n}-ref`}>Reflector number</label>
                <input id={`rt-mm-s${n}-ref`} class="input tabular-nums" inputmode="numeric" bind:value={sl.reflector} placeholder="12345" autocomplete="off" />
              </div>
            {:else if sl.dest !== 'none'}
              <div>
                <label class="label" for={`rt-mm-s${n}-rm`}>Reach reflectors too</label>
                <select id={`rt-mm-s${n}-rm`} class="input" bind:value={sl.reflectorMode}>
                  {#each SLOT_REFLECTOR_MODES as r (r.value)}<option value={r.value}>{r.label}</option>{/each}
                </select>
              </div>
            {/if}
          </div>
          {#if slotReachesReflectors(sl)}
            <div class="grid gap-3 sm:grid-cols-4">
              <div>
                <label class="label" for={`rt-mm-s${n}-ref`}>Reflector</label>
                <input id={`rt-mm-s${n}-ref`} class="input tabular-nums" inputmode="numeric" bind:value={sl.reflector} placeholder="None" autocomplete="off" />
              </div>
              <div>
                <label class="label" for={`rt-mm-s${n}-rtg`}>Its talkgroup</label>
                <input id={`rt-mm-s${n}-rtg`} class="input tabular-nums" type="number" inputmode="numeric" min="0" step="1" bind:value={sl.reflectorTg} placeholder={String(SLOT_DEFAULT_REFLECTOR_TG)} />
              </div>
              <div>
                <label class="label" for={`rt-mm-s${n}-pre`}>Dial prefix</label>
                <input id={`rt-mm-s${n}-pre`} class="input tabular-nums" type="number" inputmode="numeric" min="0" max="166" step="1" bind:value={sl.dialPrefix} placeholder={String(SLOT_DEFAULT_DIAL_PREFIX)} />
              </div>
              <div>
                <label class="label" for={`rt-mm-s${n}-ul`}>Drop-link talkgroup</label>
                <input id={`rt-mm-s${n}-ul`} class="input tabular-nums" type="number" inputmode="numeric" min="0" step="1" bind:value={sl.unlinkTg} placeholder={String(SLOT_DEFAULT_UNLINK_TG)} />
              </div>
            </div>
            <p class="text-xs text-muted">0 turns a talkgroup off.</p>
          {/if}
          {#if sl.dest !== 'none'}
            <div class="max-w-48">
              <label class="label" for={`rt-mm-s${n}-stick`}>Stick time (seconds)</label>
              <input id={`rt-mm-s${n}-stick`} class="input tabular-nums" type="number" inputmode="numeric" min="1" max="300" step="1" bind:value={sl.stickS} placeholder={String(SLOT_DEFAULT_STICK_S)} />
            </div>
          {/if}
          {#if how}<p class="text-xs text-muted">{how}</p>{/if}
          {#each warn as w (w)}<p class="text-xs text-warn" data-testid={`mm-slot-${n}-warning`}>{w}</p>{/each}
          {#if se}<p class="text-sm text-danger" role="alert">{se}</p>{/if}
        </div>
      {/each}
    </fieldset>
  {/if}
  <p class="text-xs text-muted">Saving a change here restarts the node to reopen the modem, except a change to where the slots go, which applies at once.</p>
{/snippet}

{#if st && info}
  <section class="card space-y-3 p-4" aria-label="Interface">
    <h2 class="text-base font-semibold">Interface</h2>
    <RadioPicker bind:st {info} idPrefix="rt" onprogram={program} programming={prog} />
    {#if info.restartRequired}<p class="text-sm text-muted">The node restarts to use the saved interface settings.</p>{/if}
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
      {:else if mmdvm}
        {@render modemFields()}
      {:else}
        <p class="text-sm text-muted">The frequency and tone are set on the radio itself. Save to keep the interface settings above.</p>
      {/if}
      {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
      <div class="flex flex-wrap gap-2">
        <button class="btn btn-primary" type="submit" disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
        {#if sa818}<button class="btn" type="button" onclick={program} disabled={prog}>{prog ? 'Programming…' : 'Program the SA818'}</button>{/if}
      </div>
      {#if sa818}<p class="text-xs text-muted">{#if info?.sa818Device}SA818 serial port in use: <span data-testid="sa818-device">{portName(info.sa818Device)}</span>{iface?.sa818Port && !iface.sa818Port.startsWith('/dev/') ? ` (${portLabel(iface.sa818Port)})` : ''}.{:else if info?.sa818DeviceError}<span class="text-warn">SA818 serial port: {info.sa818DeviceError}.</span>{:else if st.radio.sa818Port}SA818 on <span class="font-mono">{portLabel(st.radio.sa818Port)}</span>.{:else}The node finds the SA818's serial port itself.{/if} Saving programs the radio when a module value changed.</p>{/if}
    </form>
  </section>
{/if}

{#if st && mmdvm}<ModemCard />{/if}

<RadioTimers onsaved={load} />
<DisplayCard onsaved={load} />

<p class="mt-4 text-xs text-muted">Receive and transmit levels, the test tone and the AGC are on the <a class="text-accent underline" href="#/settings/station/audio">Audio</a> tab.</p>
