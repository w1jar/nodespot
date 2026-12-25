<script lang="ts">
  // The display: the small I2C OLED many MMDVM hats carry (128x64, SSD1306 or SH1106), or a Nextion serial screen.
  // Saved in station.display with its own Save: the node applies a save at once, with no restart (only turning I2C on needs a reboot).
  // The card starts from the station as saved now and changes only `display`, so the other settings are kept; the Nextion layout and pages (the card below it) are carried over.
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import {
    DISPLAY_ADDRESSES, DISPLAY_BRIGHTNESS, DISPLAY_CONTROLLERS, DISPLAY_IDLE_ACTIONS, DISPLAY_TYPES, MAX_DISPLAY_BUS, MAX_IDLE_MINUTES,
    NEXTION_BAUDS, NEXTION_L3HS_BAUD, NEXTION_MODEM_PORT, NEXTION_PORTS,
    displayConfig, displayDirty, displayError, displayForm, displayStatusLine, i2cPrepareText, keepNextionMap, withDisplay,
  } from '../../lib/display';
  import type { DisplayForm } from '../../lib/display';
  import { changedNames, changedPaths } from '../../lib/draft';
  import SaveBar from './SaveBar.svelte';
  import type { DisplayConfig, DisplayStatus, I2CDeviceCheck, I2CPrepareResult } from '../../lib/types';

  // `layout` is the saved Nextion layout, chosen in the Nextion pages card.
  let { onsaved, layout }: { onsaved?: () => void; layout?: string } = $props();
  let saved = $state<DisplayConfig | undefined>(undefined), loaded = $state(false), mmdvm = $state(false);
  let f = $state<DisplayForm>(displayForm(undefined));
  let status = $state<DisplayStatus | null>(null), bus = $state<I2CDeviceCheck | null>(null), prep = $state<I2CPrepareResult | null>(null);
  let err = $state(''), busy = $state('');

  const dirty = $derived(loaded && displayDirty(saved, f));
  const LABELS: [string, string][] = [
    ['enabled', 'Use the display'], ['type', 'Kind of display'],
    ['nextion.port', 'Port'], ['nextion.baud', 'Speed (baud)'], ['nextion.brightness', 'Brightness (0-100)'],
    ['nextion.idleBrightness', 'Idle brightness (0-100)'], ['nextion.hangSeconds', 'Listening hang (seconds)'], ['nextion.clock', 'Show the date and time when idle'],
    ['controller', 'Chip'], ['address', 'Address'], ['bus', 'I2C bus'], ['brightness', 'Brightness'],
    ['idleMinutes', 'Idle after (minutes)'], ['idleAction', 'Then'], ['rotate180', 'Rotate 180 degrees'], ['invert', 'Invert (dark on light)'],
  ];
  // Compared as they would be saved, as displayDirty does.
  const changed = $derived.by(() => {
    if (!dirty) return [];
    const names = changedNames(changedPaths(displayConfig(displayForm(saved)), displayConfig(f)), LABELS);
    return names.length ? names : ['Other settings'];
  });
  const line = $derived(displayStatusLine(status, bus));
  const reboot = $derived(!!prep?.rebootNeeded || !!bus?.rebootNeeded);
  const chip = $derived(DISPLAY_CONTROLLERS.find((c) => c.value === f.controller));
  const nextion = $derived(f.type === 'nextion');
  const highSpeed = $derived(layout === 'l3hs' && f.nextion.port !== NEXTION_MODEM_PORT);
  const ports = $derived(mmdvm ? [NEXTION_MODEM_PORT, ...NEXTION_PORTS] : NEXTION_PORTS);

  async function load() {
    try {
      const st = await api.station();
      saved = st.display; f = displayForm(saved); err = ''; loaded = true; mmdvm = st.radio?.preset === 'mmdvm';
    } catch (e) { toastError(e); }
    await poll(); await checkBus();
  }
  async function poll() { try { status = await api.display(); } catch { status = null; } }
  async function checkBus() { try { bus = (await api.radioDeviceCheck()).i2c ?? null; } catch { bus = null; } }
  $effect(() => {
    load();
    const t = setInterval(poll, 3000);
    return () => clearInterval(t);
  });

  async function save(ev: Event) {
    ev.preventDefault();
    err = displayError(f);
    if (err) return;
    busy = 'save';
    try {
      const fresh = await api.station();
      await api.saveStation(withDisplay(fresh, keepNextionMap(displayConfig(f), fresh.display)));
      await refreshNode(); await load(); onsaved?.(); toast('Display settings saved');
    } catch (e) { toastError(e); } finally { busy = ''; }
  }
  async function test() {
    busy = 'test';
    try { status = await api.displayTest(); toast(nextion ? 'Showing the test message for about 10 seconds' : 'Showing the test pattern for about 10 seconds'); }
    catch (e) { toastError(e); } finally { busy = ''; }
  }
  async function prepare() {
    busy = 'prepare';
    try { prep = await api.displayPrepare(); toast(i2cPrepareText(prep), prep.rebootNeeded ? 'info' : 'ok', 7000); await checkBus(); }
    catch (e) { toastError(e); } finally { busy = ''; }
  }
</script>

<section class="card mt-4 space-y-4 p-4" aria-label="Display" data-testid="display-card">
  <div class="flex flex-wrap items-center gap-2">
    <h2 class="text-base font-semibold">Display</h2>
  </div>
  <p class="text-xs text-muted">A small I2C OLED (128x64) or a Nextion screen that shows the callsign, the time and the mode, and who is talking during a call. Wiring, the Nextion layouts and the other kinds of displays are in docs/DISPLAY.md.</p>
  {#if nextion}<p class="text-xs text-muted" data-testid="display-nextion-note">The Nextion screen has not been tested yet.</p>{/if}
  <p class="text-sm" class:text-ok={line.tone === 'ok'} class:text-warn={line.tone === 'warn'} class:text-danger={line.tone === 'bad'} class:text-muted={line.tone === 'muted'} role="status" data-testid="display-status">{line.text}</p>
  {#if reboot && !nextion}<p class="text-sm text-warn" role="status" data-testid="display-reboot">Reboot the Pi to turn on the I2C bus.</p>{/if}

  {#if loaded}
    <form class="space-y-4" onsubmit={save}>
      <fieldset>
        <div class="set-rows">
          <label class="set-switch"><input type="checkbox" bind:checked={f.enabled} data-testid="display-enabled" /><span>Use the display<span class="block text-xs text-muted">Off by default. Applies at once.</span></span></label>

          <div class="set-row">
          <label class="label" for="dp-type">Kind of display</label>
          <select id="dp-type" class="input" bind:value={f.type}>{#each DISPLAY_TYPES as c (c.value)}<option value={c.value}>{c.label}</option>{/each}</select>
          <p class="mt-1 text-xs text-muted">{DISPLAY_TYPES.find((c) => c.value === f.type)?.help}</p>
          </div>

          {#if nextion}
          <div class="set-row">
            <label class="label" for="dp-port">Port</label>
            <input id="dp-port" class="input font-mono" list="dp-ports" bind:value={f.nextion.port} placeholder={mmdvm ? 'modem' : '/dev/ttyUSB0'} autocomplete="off" spellcheck="false" />
            <datalist id="dp-ports">{#each ports as p (p)}<option value={p}></option>{/each}</datalist>
            <p class="mt-1 text-xs text-muted">
              {#if mmdvm}<span class="font-mono">modem</span> sends through the MMDVM hat's own serial port (the header the screen plugs into).{" "}{/if}A port of the Pi or a USB serial adapter is a device such as <span class="font-mono">/dev/ttyAMA0</span> or <span class="font-mono">/dev/ttyUSB0</span>; it must not be the modem's own port.
            </p>
          </div>
          <div class="set-row">
            <label class="label" for="dp-baud">Speed (baud)</label>
            {#if highSpeed}
              <select id="dp-baud" class="input tabular-nums" value={NEXTION_L3HS_BAUD} disabled><option value={NEXTION_L3HS_BAUD}>{NEXTION_L3HS_BAUD}</option></select>
              <p class="mt-1 text-xs text-muted">The L3 HS layout always runs at {NEXTION_L3HS_BAUD} baud.</p>
            {:else}
              <select id="dp-baud" class="input tabular-nums" bind:value={f.nextion.baud} disabled={f.nextion.port === NEXTION_MODEM_PORT}>{#each NEXTION_BAUDS as b (b)}<option value={b}>{b}</option>{/each}</select>
            {/if}
          </div>
          <div class="set-row">
            <label class="label" for="dp-nb">Brightness (0-100)</label>
            <input id="dp-nb" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={f.nextion.brightness} placeholder="50" />
          </div>
          <div class="set-row">
            <label class="label" for="dp-nib">Idle brightness (0-100)</label>
            <input id="dp-nib" class="input tabular-nums" type="number" inputmode="numeric" min="0" max="100" step="1" bind:value={f.nextion.idleBrightness} placeholder="20" />
          </div>
          <div class="set-row">
            <label class="label" for="dp-nhang">Listening hang (seconds)</label>
            <input id="dp-nhang" class="input tabular-nums" type="number" inputmode="numeric" min="1" max="600" step="1" bind:value={f.nextion.hangSeconds} placeholder="20" />
            <p class="mt-1 text-xs text-muted">Brightness is used during a call, idle brightness while nothing is happening. The listening hang is how long the call stays on the screen with "Listening" after it ends, before the idle page. The layout's own scripts (last heard lines, flags) act on the "Listening". It only changes the screen, never the radio.</p>
          </div>
          <label class="set-switch"><input type="checkbox" bind:checked={f.nextion.clock} /><span>Show the date and time when idle</span></label>
          {:else}
          <div class="set-row">
            <label class="label" for="dp-chip">Chip</label>
            <select id="dp-chip" class="input" bind:value={f.controller}>{#each DISPLAY_CONTROLLERS as c (c.value)}<option value={c.value}>{c.label}</option>{/each}</select>
            {#if chip?.help}<p class="mt-1 text-xs text-muted">{chip.help} Find the address with <span class="font-mono">sudo i2cdetect -y 1</span>.</p>{/if}
          </div>
          <div class="set-row">
            <label class="label" for="dp-addr">Address</label>
            <select id="dp-addr" class="input font-mono" bind:value={f.address}>{#each DISPLAY_ADDRESSES as a (a)}<option value={a}>{a}</option>{/each}</select>
          </div>
          <div class="set-row">
            <label class="label" for="dp-bus">I2C bus</label>
            <input id="dp-bus" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={MAX_DISPLAY_BUS} step="1" bind:value={f.bus} placeholder="1" />
          </div>
          <div class="set-row">
            <label class="label" for="dp-bright">Brightness</label>
            <select id="dp-bright" class="input" bind:value={f.brightness}>{#each DISPLAY_BRIGHTNESS as c (c.value)}<option value={c.value}>{c.label}</option>{/each}</select>
          </div>
          <div class="set-row">
            <label class="label" for="dp-idle">Idle after (minutes)</label>
            <input id="dp-idle" class="input tabular-nums" type="number" inputmode="numeric" min="0" max={MAX_IDLE_MINUTES} step="1" bind:value={f.idleMinutes} placeholder="0" />
            <p class="mt-1 text-xs text-muted">Dimming or turning the display off after a quiet time protects the screen from burn-in. A call wakes it. 0 keeps it as it is.</p>
          </div>
          <div class="set-row">
            <label class="label" for="dp-action">Then</label>
            <select id="dp-action" class="input" bind:value={f.idleAction} disabled={f.idleMinutes === '' || f.idleMinutes === 0}>{#each DISPLAY_IDLE_ACTIONS as c (c.value)}<option value={c.value}>{c.label}</option>{/each}</select>
          </div>

          <label class="set-switch"><input type="checkbox" bind:checked={f.rotate180} /><span>Rotate 180 degrees</span></label>
          <label class="set-switch"><input type="checkbox" bind:checked={f.invert} /><span>Invert (dark on light)</span></label>
          {/if}
        </div>
      </fieldset>

      <div class="flex flex-wrap items-center gap-2">
        <button class="btn btn-sm btn-accent-outline" type="button" disabled={!!busy || !status?.enabled || dirty} onclick={test} data-testid="display-test">{busy === 'test' ? 'Showing…' : nextion ? 'Show test message' : 'Show test pattern'}</button>
        {#if !nextion}<button class="btn btn-sm btn-accent-outline" type="button" disabled={!!busy || !bus} onclick={prepare} data-testid="display-prepare">{busy === 'prepare' ? 'Preparing…' : 'Prepare I2C'}</button>{/if}
      </div>
      {#if nextion}
        <p class="text-xs text-muted">The test message needs the screen to be on and saved. If the screen shows nothing or the wrong things, check the speed and that the layout in the Nextion pages card matches the one flashed.</p>
      {:else}
        <p class="text-xs text-muted">If the picture is shifted or garbled, switch the chip. The test pattern needs the display to be on and saved. Prepare I2C turns the Pi's I2C bus on and loads its driver at boot; it changes nothing when that is done, and a reboot is needed once.</p>
      {/if}
      <!-- A test or a prepare in progress holds the save bar too. -->
      <fieldset class="contents" disabled={busy === 'test' || busy === 'prepare'}>
        <SaveBar {changed} busy={busy === 'save'} error={err} testid="display-save" ondiscard={() => { f = displayForm(saved); err = ''; }} />
      </fieldset>
    </form>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
</section>
