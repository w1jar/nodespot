<script lang="ts">
  // Shown when the node's clock is not NTP-synchronized: QSO times come from it. Not an error; logging still works.
  import { qsoState } from '../lib/qso.svelte';
</script>
{#if qsoState.defaults?.clockSynced === false}
  <p class="mt-2 rounded border border-warn/60 px-2 py-1 text-xs text-warn" role="status" data-testid="qso-clock-warn">The node's clock is not synchronized (NTP). QSO times may be wrong until it is; logging still works.</p>
{/if}
