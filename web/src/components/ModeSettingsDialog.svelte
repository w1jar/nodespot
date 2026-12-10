<script lang="ts">
  // The settings of one mode in a popup (the old Connections page's "<Mode> settings"): hide or show it, the vocoder notice, the mode's fields.
  // Opened by openModeSettings(mode): the Dashboard's mode row in Edit mode, the tuner's gear, the alerts, and #/?mode=<mode> (which is also what
  // the old #/connections?mode=<mode> links become). Works for any mode, running or not. Mounted once, in App.
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import { router, navigate } from '../lib/router.svelte';
  import { app, refreshModes } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { modeTitle, needsVocoder, rfNotPassedText, toggleHidden, vocoderBusy } from '../lib/modes';
  import { settingsModeParam } from '../lib/dashboard';
  import { hostSlot, isSplit } from '../lib/hatsplit';
  import { modeSettings, openModeSettings } from '../lib/modesettings.svelte';
  import { bmKey } from '../lib/bmkey.svelte';
  import { setVocoder, trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import Dialog from './Dialog.svelte';
  import ModeSettings from './ModeSettings.svelte';
  import Toggle from './Toggle.svelte';
  import VocoderBanner from './VocoderBanner.svelte';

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

  const sel = $derived(modeSettings.mode);
  const info = $derived(app.modes.find((m) => m.name === sel));
  const title = $derived(info?.title || modeTitle(sel, app.modes));
  const hidden = $derived(settings.hiddenModes ?? []);
  const split = $derived(isSplit(app.node));
  const isActive = $derived(split ? hostSlot(app.node, sel) > 0 : !!sel && sel === (app.node?.active ?? ''));
  const voc = $derived(vocoder.status);
  const preset = $derived(app.node?.radio.preset);
  const hat = $derived(app.node?.radio.hatMode);
  const vocNeeded = $derived(needsVocoder(info, voc, preset));
  let hideBusy = $state(false);
  async function setHidden(name: string, hide: boolean) {
    if (hideBusy) return;
    hideBusy = true;
    try {
      const s = await api.setHiddenModes(toggleHidden(hidden, name, hide));
      settings.hiddenModes = s.hiddenModes ?? [];
      toast(`${modeTitle(name, app.modes)} ${hide ? 'hidden' : 'shown'}`);
    } catch (e) { toastError(e); } finally { hideBusy = false; }
  }
</script>

<Dialog bind:open={modeSettings.open} title="{title} settings" sheet wide testid="mode-settings-dialog">
  {#if info}
    <div class="space-y-3" data-testid="settings-section" data-mode={sel}>
      <div class="flex flex-wrap items-center gap-1.5 empty:hidden">
        {#if hidden.includes(sel)}<span class="badge text-muted" data-testid="hidden-badge">Hidden</span>{/if}
        {#if !info.configured}<span class="badge text-muted">Set up</span>{:else if rfNotPassedText(info, preset, hat)}<span class="badge text-muted" data-testid="rf-badge">{rfNotPassedText(info, preset, hat)}</span>{:else if vocNeeded}<span class="badge border-warn text-warn">{vocoderBusy(voc) ? 'Installing vocoder…' : 'Needs vocoder'}</span>{/if}
      </div>
      <VocoderBanner />
      <div class="flex items-center gap-2 text-sm" data-testid="hide-switch">
        <Toggle checked={hidden.includes(sel)} disabled={hideBusy} label="Hide {title}" onchange={(v) => setHidden(sel, v)} />
        <span>Hide this mode<span class="block text-xs text-muted">{hidden.includes(sel) ? `${title} is hidden from the Dashboard's mode row and the pickers${isActive ? ' (it shows while active)' : ''}.` : "Remove it from the Dashboard's mode row and the pickers. Settings, favorites and schedules stay."}</span></span>
      </div>
      {#if sel === 'echotest'}
        <p class="text-xs text-muted">The echo test has no settings of its own. Its codec is picked in its sheet on the Dashboard.</p>
      {:else}
        {#key sel}<ModeSettings {info} vocoder={voc} {preset} onvocoder={setVocoder} />{/key}
      {/if}
    </div>
  {:else}
    <p class="text-sm text-muted" role="status">{app.modes.length ? 'This mode does not exist.' : 'Loading…'}</p>
  {/if}
</Dialog>
