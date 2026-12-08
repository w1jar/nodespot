<script lang="ts">
  // The station's two optional digital IDs, shared by the first-run setup and Settings. Modes use them when their own
  // ID is empty. Leave a field empty for none.
  import type { Station } from '../lib/types';
  import { MAX_DMR_ID, MAX_NXDN_ID } from '../lib/station';
  let { st = $bindable(), idPrefix = 'st', essid = false, showFallbackId = false }: { st: Station; idPrefix?: string; essid?: boolean; showFallbackId?: boolean } = $props();
  const id = (k: string) => `${idPrefix}-${k}`;
</script>

<div class="grid gap-3 sm:grid-cols-2">
  <div>
    <label class="label" for={id('dmrid')}>DMR ID <span class="font-normal text-muted">(optional)</span></label>
    <input id={id('dmrid')} class="input tabular-nums" type="number" inputmode="numeric" min="1" max={MAX_DMR_ID} step="1" bind:value={st.dmrId} placeholder="1234567" autocomplete="off" />
    <p class="mt-1 text-xs text-muted">Used by the DMR+, BM, TGIF and Beacon modes.</p>
  </div>
  <div>
    <label class="label" for={id('nxdnid')}>NXDN ID <span class="font-normal text-muted">(optional)</span></label>
    <input id={id('nxdnid')} class="input tabular-nums" type="number" inputmode="numeric" min="1" max={MAX_NXDN_ID} step="1" bind:value={st.nxdnId} placeholder="12345" autocomplete="off" />
    <p class="mt-1 text-xs text-muted">Used by NXDN.</p>
  </div>
</div>
{#if essid}
  <div class="mt-3 sm:w-1/2 sm:pr-1.5">
    <label class="label" for={id('essid')}>ESSID <span class="font-normal text-muted">(optional)</span></label>
    <input id={id('essid')} class="input tabular-nums" inputmode="numeric" maxlength="2" placeholder="Empty: the DMR ID" bind:value={st.essid} autocomplete="off" data-testid="essid" />
    <p class="mt-1 text-xs text-muted">Two digits, 01 to 99, added to the DMR ID to give this hotspot its own ID. Empty uses the DMR ID.</p>
  </div>
{/if}
{#if showFallbackId}
<div class="mt-3">
  <label class="label" for={id('fallbackid')}>ID for callers without a DMR ID</label>
  <select id={id('fallbackid')} class="input" bind:value={st.fallbackId}>
    <option value="station">My station ID</option>
    <option value="zero">0 (none)</option>
  </select>
  <p class="mt-1 text-xs text-muted">Some radios show 0 or a blank, so test it on your radio.</p>
</div>
{/if}
