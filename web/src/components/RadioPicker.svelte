<script lang="ts">
  // The radio interface: the preset picker, the detected chip, the SA818 board's serial port and the pin settings (advanced, collapsed).
  import type { RadioInfo, Station } from '../lib/types';
  import SerialSetup from './SerialSetup.svelte';
  import {
    CARRIER_FROM, COS_SOURCES, NO_RADIO, NO_RADIO_TEXT, NO_RADIO_TITLE, noRadio, pickInterface, audioWarning, CTCSS_SOURCES, PTT_PINS, SA818_PORTS, autoPreset, canonicalPreset, carrierFrom, cosActiveLowFrom,
    detectedLabel, findPreset, groupPresets, pinError, sa818PortError, presetName, resolveInterface, usesUART, K4H818_RESETS, hasK4H818,
  } from '../lib/radio';
  let { st = $bindable(), info, idPrefix = 'rp', onprogram, programming = false }: {
    st: Station; info: RadioInfo; idPrefix?: string;
    /** The page's Program button, for step 3 of the PiHat setup; without it that step points to the page's save button. */
    onprogram?: () => void | Promise<void>; programming?: boolean;
  } = $props();
  const id = (k: string) => `${idPrefix}-${k}`;
  const autoName = $derived(autoPreset(info));
  const name = $derived(presetName(st.radio.preset, autoName));
  const preset = $derived(findPreset(info.presets, name));
  const iface = $derived(resolveInterface(st.radio, info.presets, autoName));
  const groups = $derived(groupPresets(info.presets));
  const guess = $derived(info.guess && info.guess !== 'none' ? findPreset(info.presets, info.guess) : undefined);
  const found = $derived(detectedLabel(info));
  const bad = $derived(pinError(iface));
  const warn32 = $derived(audioWarning(info, iface));
  // The picker shows "Automatic" for an empty preset, so a node saved before presets existed keeps its behavior.
  const auto = $derived(findPreset(info.presets, autoName)?.title ?? 'None');
  // A USB sound device with no radio: the uri preset with a setting of its own, shown as an entry of its own.
  const silent = $derived(noRadio(iface, st.advanced));

  // The SA818's serial port. The Pi's serial port needs setting up once (turned on, the login screen off, a restart);
  // the guided steps show when the SA818 is on it: the PiHat preset, or a port choice that can be the Pi's.
  const portChoice = $derived(iface?.sa818Port || 'auto');
  const savedPort = $derived((st.radio.sa818Port ?? '').trim());
  const isSA818 = $derived(!!iface?.audio && iface.sa818);
  // "Other device…" stays chosen while the box is empty or being typed in; a saved path opens it by itself.
  let otherPort = $state(false);
  const showOther = $derived(otherPort || (!!savedPort && !SA818_PORTS.some((p) => p.value === savedPort.toLowerCase())));
  const portSelect = $derived(showOther ? 'other' : ['usb', 'uart'].includes(savedPort.toLowerCase()) ? savedPort.toLowerCase() : '');
  const ownPort = $derived(name === 'sa818' ? '' : (preset?.defaults.sa818Port ?? ''));
  const ownLabel = $derived(SA818_PORTS.find((p) => p.value === ownPort)?.label ?? ownPort);
  const portErr = $derived(sa818PortError(st.radio.sa818Port) || (showOther && !savedPort ? 'Type the device, such as /dev/ttyUSB1.' : ''));
  function onPort(v: string) {
    otherPort = v === 'other';
    st.radio.sa818Port = otherPort ? (showOther ? st.radio.sa818Port : '') : v;
  }
  const onUART = $derived(isSA818 && (name === 'shari-pihat' || (usesUART(portChoice) && !(portChoice === 'auto' && info.serialBridge))));
  // The K4H818 boards: the module's serial port and how it is reset into setup mode.
  const k4h = $derived(hasK4H818(iface));
  const k4Port = $derived(iface?.k4h818Port || 'auto');
  const k4Custom = $derived(SA818_PORTS.some((p) => p.value === k4Port) ? '' : k4Port);
  const k4UART = $derived(k4h && (name === 'k4h818-pihat' || (usesUART(k4Port) && !(k4Port === 'auto' && info.serialBridge))));
  function setK4(key: 'port' | 'reset', v: string) { st.radio.k4h818 = { ...st.radio.k4h818, [key]: v }; }
</script>

<div class="set-rows">
  <div class="set-row">
    <label class="label" for={id('preset')}>Radio interface</label>
    <select id={id('preset')} class="input" value={silent ? NO_RADIO : canonicalPreset(st.radio.preset)} onchange={(e) => pickInterface(st, e.currentTarget.value)}>
      <option value="">Automatic ({auto})</option>
      {#each groups as g (g.group + g.presets[0]!.name)}
        {#if g.group}
          <optgroup label={g.group}>{#each g.presets as p (p.name)}<option value={p.name}>{p.title}</option>{/each}</optgroup>
        {:else}
          {#each g.presets as p (p.name)}<option value={p.name}>{p.title}</option>{#if p.name === 'uri'}<option value={NO_RADIO}>{NO_RADIO_TITLE}</option>{/if}{/each}
        {/if}
      {/each}
    </select>
    {#if preset}<p class="mt-1 text-xs text-muted">{silent ? NO_RADIO_TEXT : preset.description}</p>{/if}
    {#if warn32 && !onUART}<p class="mt-2 text-sm text-warn" role="alert" data-testid="audio-unsupported">{warn32}</p>{/if}
    {#if name !== 'mmdvm'}<p class="mt-1 text-xs text-muted" data-testid="detected">{found ? `Detected: ${found}${info.product ? ', ' + info.product : ''}` : 'No USB radio interface detected.'}{#if guess}{found ? '. ' : ' '}Looks like: {guess.title}.{/if}</p>{/if}
  </div>
  {#if isSA818}
    <div class="set-rows">
      <div class="set-row">
        <label class="label" for={id('port')}>SA818 serial port</label>
        <select id={id('port')} class="input" value={portSelect} onchange={(e) => onPort(e.currentTarget.value)}>
          <option value="">{name === 'sa818' ? SA818_PORTS[0]!.label : `Board default (${ownLabel})`}</option>
          {#each SA818_PORTS.filter((p) => p.value !== 'auto') as p (p.value)}<option value={p.value}>{p.label}</option>{/each}
          <option value="other">Other device…</option>
        </select>
        <p class="mt-1 text-xs text-muted">The SA818 is programmed on this port. Pick the device only if the automatic choice finds the wrong one, for example with two USB serial adapters.</p>
        {#if portErr && !showOther}<p class="mt-1 text-sm text-danger" role="alert" data-testid="sa818-port-error">{portErr}</p>{/if}
      </div>
      {#if showOther}
        <div class="set-row">
          <label class="label" for={id('portdev')}>Device</label>
          <input id={id('portdev')} class="input font-mono" value={st.radio.sa818Port ?? ''} oninput={(e) => (st.radio.sa818Port = e.currentTarget.value)} placeholder="/dev/ttyUSB1" autocomplete="off" spellcheck="false" />
          {#if portErr}<p class="mt-1 text-sm text-danger" role="alert" data-testid="sa818-port-error">{portErr}</p>{/if}
          <p class="text-xs text-muted">The serial adapter of the SA818, a path under /dev.</p>
        </div>
      {/if}
      {#if name === 'sa818'}
        <div class="set-row">
          <label class="label" for={id('carrier')}>Carrier polarity (carrierfrom)</label>
          <select id={id('carrier')} class="input" value={carrierFrom(iface!.cosActiveLow)} disabled={iface!.cos === 'none' || iface!.cos === 'always'} onchange={(e) => (st.radio.cosActiveLow = cosActiveLowFrom(e.currentTarget.value))}>
            {#each CARRIER_FROM as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
          </select>
          <p class="mt-1 text-xs text-muted">As in AllStar's simpleusb: the level at the sound chip's input pin. If the node hears a carrier only when the channel is quiet, pick the other one.</p>
        </div>
      {/if}
    </div>
  {/if}
  {#if k4h}
    <div class="set-rows" data-testid="k4h818-wiring">
      <div class="set-row">
        <label class="label" for={id('k4port')}>K4H818 serial port</label>
        <select id={id('k4port')} class="input" value={k4Port} onchange={(e) => setK4('port', e.currentTarget.value)}>
          {#each SA818_PORTS as p (p.value)}<option value={p.value}>{p.label}</option>{/each}
          {#if k4Custom}<option value={k4Custom}>{k4Custom}</option>{/if}
        </select>
      </div>
      <div class="set-row">
        <label class="label" for={id('k4reset')}>K4H818 reset</label>
        <select id={id('k4reset')} class="input" value={iface?.k4h818Reset || 'auto'} onchange={(e) => setK4('reset', e.currentTarget.value)}>
          {#each K4H818_RESETS as r (r.value)}<option value={r.value}>{r.label}</option>{/each}
        </select>
        <p class="mt-1 text-xs text-muted">The module takes settings only for a moment after a reset. The node resets it, programs it and resets it again.</p>
      </div>
    </div>
  {/if}
  {#if k4UART}<SerialSetup pihat={name === 'k4h818-pihat'} note32={warn32} probe={false} programmed={false} {onprogram} {programming} />{/if}
  {#if onUART}<SerialSetup pihat={name === 'shari-pihat'} note32={warn32} programmed={!!info.sa818Programmed} {onprogram} {programming} />{/if}
  {#if iface?.audio}
    <details>
      <summary class="cursor-pointer text-sm font-medium">Advanced: pins and polarity</summary>
      <div class="mt-3 space-y-3">
        <div class="set-rows">
          {#if !silent}<div class="set-row">
            <label class="label" for={id('ptt')}>PTT pin</label>
            <select id={id('ptt')} class="input" value={iface.pttPin} onchange={(e) => (st.radio.pttGpio = +e.currentTarget.value)}>
              {#each PTT_PINS as n}<option value={n}>GPIO {n}</option>{/each}
            </select>
          </div>
          <label class="set-switch"><input type="checkbox" checked={iface.pttActiveLow} onchange={(e) => (st.radio.pttActiveLow = e.currentTarget.checked)} /><span>Invert PTT (low transmits)</span></label>{/if}
          <div class="set-row">
            <label class="label" for={id('cos')}>Squelch (COS) input</label>
            <select id={id('cos')} class="input" value={iface.cos} onchange={(e) => (st.radio.cosSource = e.currentTarget.value)}>
              {#each COS_SOURCES as s}<option value={s.value}>{s.label}</option>{/each}
            </select>
          </div>
          <label class="set-switch"><input type="checkbox" checked={iface.cosActiveLow} disabled={iface.cos === 'none' || iface.cos === 'always'} onchange={(e) => (st.radio.cosActiveLow = e.currentTarget.checked)} /><span>Invert COS (low is carrier)</span></label>
          <div class="set-row">
            <label class="label" for={id('ctcss')}>CTCSS (tone) input</label>
            <select id={id('ctcss')} class="input" value={iface.ctcss} onchange={(e) => (st.radio.ctcssSource = e.currentTarget.value)}>
              {#each CTCSS_SOURCES as s}<option value={s.value}>{s.label}</option>{/each}
            </select>
          </div>
          <label class="set-switch"><input type="checkbox" checked={iface.ctcssActiveLow} disabled={iface.ctcss === 'none'} onchange={(e) => (st.radio.ctcssActiveLow = e.currentTarget.checked)} /><span>Invert CTCSS</span></label>
        </div>
        {#if !k4h && !silent}<label class="set-switch"><input type="checkbox" checked={iface.sa818} onchange={(e) => (st.radio.sa818 = e.currentTarget.checked)} /><span>Program an SA818 radio module<span class="block text-xs text-muted">Off when the radio is set up by hand; the frequency and tone are then hidden.</span></span></label>{/if}
        {#if bad}<p class="text-sm text-danger" role="alert">{bad}</p>{/if}
        <p class="text-xs text-muted">Pin changes take effect after the node restarts, which it does by itself when you save.</p>
      </div>
    </details>
  {/if}
</div>
