<script lang="ts">
  // The settings of one mode in a popup (the old Connections page's "<Mode> settings"): the vocoder notice, the mode's fields. Save reads Close while nothing is changed.
  // Opened by openModeSettings(mode): the Dashboard's mode row in Edit mode, the tuner's gear, the alerts, and #/?mode=<mode> (which is also what
  // the old #/connections?mode=<mode> links become). Works for any mode, running or not. Mounted once, in App.
  import { untrack } from 'svelte';
  import { router, navigate } from '../lib/router.svelte';
  import { app, refreshModes } from '../lib/store.svelte';
  import { modeTitle, needsVocoder, rfNotPassedText, vocoderBusy } from '../lib/modes';
  import { settingsModeParam } from '../lib/dashboard';
  import { firstRun, modeSettings, openModeSettings } from '../lib/modesettings.svelte';
  import { bmKey } from '../lib/bmkey.svelte';
  import { trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import { chipSwitch } from '../lib/slotactions.svelte';
  import Dialog from './Dialog.svelte';
  import ModeSettings from './ModeSettings.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import EchoCodec from './EchoCodec.svelte';

  // #/?mode=<mode> opens the popup and drops the query again.
  $effect(() => {
    if (router.path !== '/') return;
    const m = settingsModeParam(router.query);
    if (!m) return;
    untrack(() => { openModeSettings(m); navigate('/'); });
  });
  // "Set API key" (BrandMeister) asks for the BrandMeister settings with the key block revealed.
  $effect(() => {
    bmKey.reveal;
    if (bmKey.pending) untrack(() => openModeSettings('bm'));
  });
  $effect(() => { if (modeSettings.open) trackVocoder(); });
  $effect(() => { if (modeSettings.open && !app.modes.length) refreshModes().catch(() => {}); });

  // First run: a mode added from "Add mode" starts once its settings are saved for the first time; closing the popup unsaved drops the wish.
  $effect(() => {
    const name = firstRun.mode;
    if (!name) return;
    if (app.modes.find((m) => m.name === name)?.configured) { firstRun.mode = ''; untrack(() => { chipSwitch(name); }); }
    else if (!modeSettings.open) firstRun.mode = '';
  });

  const sel = $derived(modeSettings.mode);
  const info = $derived(app.modes.find((m) => m.name === sel));
  const title = $derived(info?.title || modeTitle(sel, app.modes));
  const voc = $derived(vocoder.status);
  const preset = $derived(app.node?.radio.preset);
  const hat = $derived(app.node?.radio.hatMode);
  const vocNeeded = $derived(needsVocoder(info, voc, preset, app.node?.vocoder));
</script>

<Dialog bind:open={modeSettings.open} title="{title} settings" sheet xl testid="mode-settings-dialog">
  {#if info}
    <div class="space-y-3" data-testid="settings-section" data-mode={sel}>
      <div class="flex flex-wrap items-center gap-1.5 empty:hidden">
        {#if info.experimental}<span class="badge" data-testid="experimental-badge">Experimental</span>{/if}
        {#if !info.configured}<span class="badge text-muted">Set up</span>{:else if rfNotPassedText(info, preset, hat)}<span class="badge text-muted" data-testid="rf-badge">{rfNotPassedText(info, preset, hat)}</span>{:else if vocNeeded}<a class="badge border-warn text-warn" href="#/settings/vocoders" onclick={() => (modeSettings.open = false)}>{vocoderBusy(voc) ? 'Installing vocoder…' : 'Needs vocoder'}</a>{/if}
      </div>
      <VocoderBanner onleave={() => (modeSettings.open = false)} />
      {#if sel === 'echotest'}
        <EchoCodec id="echo-codec-settings" />
      {:else}
        {#key sel}<ModeSettings {info} vocoder={voc} {preset} onclose={() => (modeSettings.open = false)} />{/key}
      {/if}
    </div>
  {:else}
    <p class="text-sm text-muted" role="status">{app.modes.length ? 'This mode does not exist.' : 'Loading…'}</p>
  {/if}
</Dialog>
