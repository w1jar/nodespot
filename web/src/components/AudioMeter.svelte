<script lang="ts">
  // The live meter in the head of the audio controls (the Dashboard's card, open or closed, and the map's panel): what Listen plays, also while
  // it is muted (dimmed then), and the microphone while you talk or test it.
  import { silent } from '../lib/audioprefs';
  import { audio } from '../lib/audioprefs.svelte';
  import { listen } from '../lib/listen.svelte';
  import { check, ptt } from '../lib/ptt.svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';

  const mic = $derived(ptt.slot >= 0 || check.running);
  const quiet = $derived(!mic && silent(audio));
  const level = $derived(Math.round(Math.min(1, mic ? (ptt.slot >= 0 ? ptt.level : check.level) : listen.status === 'on' ? listen.level : 0) * 100));
  const label = $derived(mic ? 'Microphone level' : quiet ? 'Listen level (muted)' : 'Listen level');
</script>

<div class="flex min-w-0 flex-1 items-center gap-2" title={label} data-testid="audio-head" data-source={mic ? 'mic' : 'listen'}>
  <span class="shrink-0 {quiet ? 'text-warn' : 'text-muted'}" aria-hidden="true">{#if mic}<Mic size={16} />{:else if quiet}<VolumeX size={16} />{:else}<Volume2 size={16} />{/if}</span>
  <!-- See-through, so it does not draw the eye; not while the microphone is too loud. -->
  <div class="{mic && ptt.hot ? '' : 'opacity-40'} h-2.5 min-w-0 flex-1 overflow-hidden rounded-full bg-black/10 dark:bg-white/10" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={level} data-testid="audio-head-meter">
    <div class="h-full rounded-full {mic && ptt.hot ? 'bg-warn' : quiet ? 'bg-muted' : 'bg-accent'}" style="width: {level}%"></div>
  </div>
</div>
