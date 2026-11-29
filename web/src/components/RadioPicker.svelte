<script lang="ts">
  // The radio interface: the preset picker, the detected chip, the SA818 board's serial port and the pin settings (advanced, collapsed).
  import type { RadioInfo, Sa818SerialCheck, Station } from '../lib/types';
  import { api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import {
    CARRIER_FROM, COS_SOURCES, audioWarning, CTCSS_SOURCES, PTT_PINS, SA818_PORTS, autoPreset, canonicalPreset, carrierFrom, cosActiveLowFrom,
    detectedLabel, findPreset, groupPresets, pickPreset, pinError, presetName, resolveInterface, serialState, usesUART,
  } from '../lib/radio';
  let { st = $bindable(), info, idPrefix = 'rp' }: { st: Station; info: RadioInfo; idPrefix?: string } = $props();
  const id = (k: string) => `${idPrefix}-${k}`;
  const chk = 'size-4 accent-[var(--accent)]';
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
  function onPreset(v: string) { pickPreset(st.radio, v); }

  // The SA818's serial port. The Pi's serial port needs preparing once (enabled, the login console off, a reboot);
  // the card shows its state when the SA818 is on it: the PiHat preset, or a port choice that can be the Pi's.
  const portChoice = $derived(iface?.sa818Port || 'auto');
  const customPort = $derived(SA818_PORTS.some((p) => p.value === portChoice) ? '' : portChoice);
  const onUART = $derived(!!iface?.audio && iface.sa818 && (name === 'shari-pihat' || (usesUART(portChoice) && !(portChoice === 'auto' && info.serialBridge))));
  let serial = $state<Sa818SerialCheck | null>(null), serialBusy = $state(false), rebootNote = $state(false);
  const sstate = $derived(serialState(serial));
  async function checkSerial() {
    try { serial = await api.sa818SerialCheck(); } catch { serial = null; /* no helper (or an old node): no card */ }
  }
  $effect(() => { if (onUART) checkSerial(); });
  async function prepareSerial() {
    serialBusy = true;
    try {
      const r = await api.sa818SerialPrepare();
      rebootNote = r.rebootNeeded;
      toast(r.rebootNeeded ? 'Serial port prepared. Reboot to apply.' : 'The serial port was already prepared');
      await checkSerial();
    } catch (e) { toastError(e); } finally { serialBusy = false; }
  }
</script>

<div class="space-y-3">
  <div class="max-w-md">
    <label class="label" for={id('preset')}>Radio interface</label>
    <select id={id('preset')} class="input" value={canonicalPreset(st.radio.preset)} onchange={(e) => onPreset(e.currentTarget.value)}>
      <option value="">Automatic ({auto})</option>
      {#each groups as g (g.group + g.presets[0]!.name)}
        {#if g.group}
          <optgroup label={g.group}>{#each g.presets as p (p.name)}<option value={p.name}>{p.title}</option>{/each}</optgroup>
        {:else}
          {#each g.presets as p (p.name)}<option value={p.name}>{p.title}</option>{/each}
        {/if}
      {/each}
    </select>
    {#if preset}<p class="mt-1 text-xs text-muted">{preset.description}</p>{/if}
    {#if warn32}<p class="mt-2 text-sm text-warn" role="alert" data-testid="audio-unsupported">{warn32}</p>{/if}
    <p class="mt-1 text-xs text-muted" data-testid="detected">{found ? `Detected: ${found}${info.product ? ', ' + info.product : ''}` : 'No USB radio interface detected.'}{#if guess} Looks like: {guess.title}.{/if}</p>
  </div>
  {#if name === 'sa818' && iface?.audio}
    <div class="grid max-w-2xl gap-3 sm:grid-cols-2">
      <div>
        <label class="label" for={id('port')}>SA818 serial port</label>
        <select id={id('port')} class="input" value={portChoice} onchange={(e) => (st.radio.sa818Port = e.currentTarget.value)}>
          {#each SA818_PORTS as p (p.value)}<option value={p.value}>{p.label}</option>{/each}
          {#if customPort}<option value={customPort}>{customPort}</option>{/if}
        </select>
      </div>
      <div>
        <label class="label" for={id('carrier')}>Carrier polarity (carrierfrom)</label>
        <select id={id('carrier')} class="input" value={carrierFrom(iface.cosActiveLow)} disabled={iface.cos === 'none' || iface.cos === 'always'} onchange={(e) => (st.radio.cosActiveLow = cosActiveLowFrom(e.currentTarget.value))}>
          {#each CARRIER_FROM as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
        </select>
        <p class="mt-1 text-xs text-muted">As in AllStar's simpleusb: the level at the sound chip's input pin. If the node hears a carrier only when the channel is quiet, pick the other one.</p>
      </div>
    </div>
  {/if}
  {#if onUART && serial}
    <div class="rounded-md border border-border p-3 text-sm" data-testid="sa818-serial">
      <p class="font-medium">Raspberry Pi serial port <span class="font-mono text-xs">{serial.device}{serial.target ? ` (${serial.target})` : ''}</span></p>
      {#if sstate === 'ready'}
        <p class="mt-1 text-muted">Ready for the SA818.</p>
      {:else if sstate === 'reboot' || rebootNote}
        <p class="mt-1 text-warn" role="status">The serial port is prepared. Reboot the Pi to apply it, then the node can program the SA818.</p>
      {:else if sstate === 'prepare'}
        <p class="mt-1 text-muted">The SA818 is programmed over the Pi's serial port, which is not ready yet. Preparing turns the port on and the login console on it off; a reboot is needed afterward.</p>
        <button class="btn btn-sm btn-accent-outline mt-2" type="button" onclick={prepareSerial} disabled={serialBusy}>{serialBusy ? 'Preparing…' : 'Prepare serial port'}</button>
      {:else}
        <p class="mt-1 text-muted">This is not a Raspberry Pi, so there is nothing to prepare.</p>
      {/if}
      {#if serial.problems?.length && sstate !== 'ready'}<ul class="mt-2 list-disc pl-5 text-xs text-muted">{#each serial.problems as p}<li>{p}</li>{/each}</ul>{/if}
    </div>
  {/if}
  {#if iface?.audio}
    <details class="rounded-md border border-border p-3">
      <summary class="cursor-pointer text-sm font-medium">Advanced: pins and polarity</summary>
      <div class="mt-3 space-y-3">
        <div class="grid gap-3 sm:grid-cols-3">
          <div>
            <label class="label" for={id('ptt')}>PTT pin</label>
            <select id={id('ptt')} class="input" value={iface.pttPin} onchange={(e) => (st.radio.pttGpio = +e.currentTarget.value)}>
              {#each PTT_PINS as n}<option value={n}>GPIO {n}</option>{/each}
            </select>
            <label class="mt-2 flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" class={chk} checked={iface.pttActiveLow} onchange={(e) => (st.radio.pttActiveLow = e.currentTarget.checked)} />Invert PTT (low transmits)</label>
          </div>
          <div>
            <label class="label" for={id('cos')}>Squelch (COS) input</label>
            <select id={id('cos')} class="input" value={iface.cos} onchange={(e) => (st.radio.cosSource = e.currentTarget.value)}>
              {#each COS_SOURCES as s}<option value={s.value}>{s.label}</option>{/each}
            </select>
            <label class="mt-2 flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" class={chk} checked={iface.cosActiveLow} disabled={iface.cos === 'none' || iface.cos === 'always'} onchange={(e) => (st.radio.cosActiveLow = e.currentTarget.checked)} />Invert COS (low is carrier)</label>
          </div>
          <div>
            <label class="label" for={id('ctcss')}>CTCSS (tone) input</label>
            <select id={id('ctcss')} class="input" value={iface.ctcss} onchange={(e) => (st.radio.ctcssSource = e.currentTarget.value)}>
              {#each CTCSS_SOURCES as s}<option value={s.value}>{s.label}</option>{/each}
            </select>
            <label class="mt-2 flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" class={chk} checked={iface.ctcssActiveLow} disabled={iface.ctcss === 'none'} onchange={(e) => (st.radio.ctcssActiveLow = e.currentTarget.checked)} />Invert CTCSS</label>
          </div>
        </div>
        <label class="flex cursor-pointer items-start gap-2 text-sm"><input type="checkbox" class="mt-0.5 {chk}" checked={iface.sa818} onchange={(e) => (st.radio.sa818 = e.currentTarget.checked)} /><span>Program an SA818 radio module<span class="block text-xs text-muted">Off when the radio is set up by hand; the frequency and tone are then hidden.</span></span></label>
        {#if bad}<p class="text-sm text-danger" role="alert">{bad}</p>{/if}
        <p class="text-xs text-muted">Pin changes take effect after the node restarts, which it does by itself when you save.</p>
      </div>
    </details>
  {/if}
</div>
