<script lang="ts">
  // The warning that Listen is on but plays nothing (muted, or the volume at 0), with Unmute: at the top of every page with the header, and as a
  // plate on the Now Calling map (`plate`: opaque, and the map's names keep clear of it).
  import { silent } from '../lib/audioprefs';
  import { audio, setMuted } from '../lib/audioprefs.svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import { applyVolume, listen } from '../lib/listen.svelte';
  import Notice from './Notice.svelte';
  import VolumeX from '@lucide/svelte/icons/volume-x';

  let { plate = false, cls = '' }: { plate?: boolean; cls?: string } = $props();
  function unmute(e: MouseEvent) { setMuted(false); applyVolume(); releaseAfterPointer(e); }
</script>

{#if listen.status !== 'off' && silent(audio)}
  <div class="{plate ? 'muted-plate rounded-md bg-surface shadow-lg' : ''} {cls}" data-over-map={plate ? '' : undefined}>
    <Notice testid="muted-notice">
      {#snippet icon()}<VolumeX size={16} />{/snippet}
      Listen is on, but its volume is muted.
      {#snippet action()}<button type="button" class="inline-flex min-h-11 items-center px-2 font-semibold text-warn underline-offset-2 hover:underline" onclick={unmute} data-testid="unmute">Unmute</button>{/snippet}
    </Notice>
  </div>
{/if}
