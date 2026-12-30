<script lang="ts">
  // The live meter of the Listen bar: a line along its top edge that grows from the middle, above the talk button. What Listen plays is blue, the
  // microphone (while you talk or test it) red, and yellow while it is too loud.
  import { listen } from '../lib/listen.svelte';
  import { check, ptt } from '../lib/ptt.svelte';

  const mic = $derived(ptt.slot >= 0 || check.running);
  const level = $derived(Math.round(Math.min(1, mic ? (ptt.slot >= 0 ? ptt.level : check.level) : listen.status === 'on' ? listen.level : 0) * 100));
  const label = $derived(mic ? 'Microphone level' : 'Listen level');
</script>

<div class="absolute inset-x-0 -top-px h-1" role="meter" aria-label={label} title={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={level} data-testid="listen-meter" data-source={mic ? 'mic' : 'listen'}>
  <div class="mx-auto h-full rounded-b-full {mic && ptt.hot ? 'bg-warn' : mic ? 'bg-danger' : 'bg-accent'}" style="width: {level}%"></div>
</div>
