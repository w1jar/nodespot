<script lang="ts">
  // A play button for a sample on the radio (the guided test's Listen clips, the hat's Play sample): "▶ label", "■ Stop" while it plays,
  // and the reason it cannot play under it.
  let { label, playing, busy = false, reason = '', testid, onplay, onstop }: {
    label: string; playing: boolean; busy?: boolean; reason?: string; testid?: string; onplay: () => void; onstop: () => void;
  } = $props();
</script>

<span class="inline-flex flex-col gap-1">
  <button type="button" class="btn btn-sm btn-accent-outline self-start" disabled={busy || (!playing && !!reason)} onclick={() => (playing ? onstop() : onplay())} data-testid={testid}>{playing ? '■ Stop' : `▶ ${label}`}</button>
  {#if reason && !playing}<span class="text-xs text-muted" role="status" data-testid={testid ? `${testid}-reason` : undefined}>{reason}</span>{/if}
</span>
