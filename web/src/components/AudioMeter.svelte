<script lang="ts">
  // The live meter of the Listen bar: what Listen plays, and the microphone while you talk or test it.
  import { listen } from '../lib/listen.svelte';
  import { check, ptt } from '../lib/ptt.svelte';

  const mic = $derived(ptt.slot >= 0 || check.running);
  const level = $derived(Math.round(Math.min(1, mic ? (ptt.slot >= 0 ? ptt.level : check.level) : listen.status === 'on' ? listen.level : 0) * 100));
  const label = $derived(mic ? 'Microphone level' : 'Listen level');
</script>

<!-- See-through, so it does not draw the eye; not while the microphone is too loud. -->
<div class="{mic && ptt.hot ? '' : 'opacity-40'} h-2.5 min-w-0 flex-1 overflow-hidden rounded-full bg-black/10 dark:bg-white/10" role="meter" aria-label={label} title={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={level} data-testid="listen-meter" data-source={mic ? 'mic' : 'listen'}>
  <div class="h-full rounded-full {mic && ptt.hot ? 'bg-warn' : mic ? 'bg-danger' : 'bg-accent'}" style="width: {level}%"></div>
</div>
