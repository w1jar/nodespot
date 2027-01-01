<script lang="ts">
  // The HD badge of the ASL tile: HD (Opus, 48 kHz) off for the links (the ASL mode's setting, saved at once) and for Listen in this browser.
  import { api } from '../lib/api';
  import { hdLinks, hdLinksValues } from '../lib/modes';
  import { isSplit, slotCards } from '../lib/hatsplit';
  import { app, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import Dialog from './Dialog.svelte';
  import HDListenSwitch from './HDListenSwitch.svelte';

  let { open = $bindable(false) }: { open?: boolean } = $props();
  const info = $derived(app.modes.find((m) => m.name === 'allstar'));
  const status = $derived(isSplit(app.node) ? slotCards(app.node!, app.modes).find((c) => c.mode === 'allstar')?.status : app.node?.active === 'allstar' ? app.node.mode : undefined);
  const linked = $derived(status?.state === 'connected' || status?.state === 'connecting' ? status.target : undefined);
  let busy = $state(false);

  async function setLinks(ev: Event) {
    const el = ev.currentTarget as HTMLInputElement, on = el.checked;
    busy = true;
    try {
      await api.saveMode('allstar', { values: hdLinksValues(info, on) });
      await refreshModes();
      toast(on ? 'HD connections on' : 'HD connections off');
    } catch (e) { el.checked = !on; toastError(e); } finally { busy = false; }
  }
</script>

<Dialog bind:open title="HD audio" testid="hd-dialog">
  <div class="set-rows">
    <label class="set-switch">
      <input type="checkbox" checked={hdLinks(info)} disabled={busy || !info} onchange={setLinks} data-testid="hd-links" />
      <span>HD connections<span class="block text-xs text-muted" data-testid="hd-links-help">For all ASL nodes that support it.{#if linked?.incoming}{' '}The node linked now called you: its link stays as it is, and the change counts from the next one.{:else if linked}{' '}Changing it reconnects the link.{/if}</span></span>
    </label>
    <HDListenSwitch />
  </div>
</Dialog>
