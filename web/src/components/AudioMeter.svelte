<script lang="ts">
  // The live meter of the Listen bar: what Listen plays, and the microphone while you talk or test it.
  import { listen } from '../lib/listen.svelte';
  import { check, ptt } from '../lib/ptt.svelte';

  /** Standing up, beside the speaker button of the bar on a phone. */
  let { tall = false }: { tall?: boolean } = $props();
  const mic = $derived(ptt.slot >= 0 || check.running);
  const level = $derived(Math.round(Math.min(1, mic ? (ptt.slot >= 0 ? ptt.level : check.level) : listen.status === 'on' ? listen.level : 0) * 100));
  const label = $derived(mic ? 'Microphone level' : 'Listen level');
</script>

<!-- See-through, so it does not draw the eye; not while the microphone is too loud. -->
<div class="{mic && ptt.hot ? '' : tall ? 'opacity-70' : 'opacity-40'} {tall ? 'flex h-8 w-1.5 shrink-0 flex-col justify-end' : 'h-2.5 min-w-0 flex-1'} overflow-hidden rounded-full bg-black/10 dark:bg-white/10" role="meter" aria-label={label} title={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={level} data-testid={tall ? 'listen-meter-tall' : 'listen-meter'} data-source={mic ? 'mic' : 'listen'}>
  <div class="{tall ? 'w-full' : 'h-full'} rounded-full {mic && ptt.hot ? 'bg-warn' : mic ? 'bg-danger' : 'bg-accent'}" style="{tall ? 'height' : 'width'}: {level}%"></div>
</div>
