<script lang="ts">
  // The answers of the guided test's Listen step, the same for a sound chip and a hat.
  let { busy = false, comfortable = false, onanswer }: { busy?: boolean; comfortable?: boolean; onanswer: (v: 'comfortable' | 'quiet' | 'loud') => void } = $props();
</script>

<div class="flex flex-wrap items-center gap-2" role="group" aria-label="How did it sound?">
  <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => onanswer('quiet')} data-testid="gt-quiet">Too quiet</button>
  <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => onanswer('comfortable')} data-testid="gt-comfortable">Comfortable</button>
  <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} onclick={() => onanswer('loud')} data-testid="gt-loud">Too loud</button>
  {#if comfortable}<span class="badge border-ok text-ok" role="status">Comfortable</span>{/if}
</div>
