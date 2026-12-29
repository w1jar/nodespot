<script lang="ts">
  // The head of the audio panel (Dashboard and map): the title, one live meter and the close button. The meter shows what Listen plays, also
  // while it is muted (dimmed then), and the microphone while you talk or test it.
  import { silent } from '../lib/audioprefs';
  import { audio } from '../lib/audioprefs.svelte';
  import { listen } from '../lib/listen.svelte';
  import { check, ptt } from '../lib/ptt.svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import X from '@lucide/svelte/icons/x';

  let { onclose, closeTestid }: { onclose: () => void; closeTestid: string } = $props();

  const mic = $derived(ptt.slot >= 0 || check.running);
  const quiet = $derived(!mic && silent(audio));
  const level = $derived(Math.round(Math.min(1, mic ? (ptt.slot >= 0 ? ptt.level : check.level) : listen.status === 'on' ? listen.level : 0) * 100));
  const label = $derived(mic ? 'Microphone level' : quiet ? 'Listen level (muted)' : 'Listen level');
</script>

<div class="mb-1 flex items-center gap-3">
  <h2 class="text-base font-semibold">Audio</h2>
  <div class="flex min-w-0 flex-1 items-center gap-2" title={label} data-testid="audio-head" data-source={mic ? 'mic' : 'listen'}>
    <span class="shrink-0 {quiet ? 'text-warn' : 'text-muted'}" aria-hidden="true">{#if mic}<Mic size={16} />{:else if quiet}<VolumeX size={16} />{:else}<Volume2 size={16} />{/if}</span>
    <div class="h-2.5 min-w-0 flex-1 overflow-hidden rounded-full bg-black/10 dark:bg-white/10" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={level} data-testid="audio-head-meter">
      <div class="h-full rounded-full {mic && ptt.hot ? 'bg-warn' : quiet ? 'bg-muted' : 'bg-accent'}" style="width: {level}%"></div>
    </div>
  </div>
  <button type="button" class="-my-2 -mr-2 grid size-11 shrink-0 place-items-center rounded text-muted hover:text-fg" aria-label="Close the audio panel" title="Close" data-testid={closeTestid} onclick={onclose}><X size={20} aria-hidden="true" /></button>
</div>
