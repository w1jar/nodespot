<script lang="ts">
  // The encoders of this computer's AMBE server: the list being edited, with the live status of each.
  import Trash from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';
  import { AMBE_BAUDS, CHANNELS, MAX_ENCODERS, deviceOptions, freeDevice, newEncoder, statusOf, statusText, timeslotLabel, toRow, type EncoderRow } from '../../lib/ambe';
  import type { AmbeDevice, AmbeEncoderStatus } from '../../lib/types';

  let { rows = $bindable(), status, devices, uses, mayFind, timeslots }: {
    rows: EncoderRow[]; status: AmbeEncoderStatus[]; devices: AmbeDevice[]; uses: Record<string, string>; mayFind: boolean;
    /** Say which encoders the node of this computer uses for its timeslots. */
    timeslots: boolean;
  } = $props();
  const TONE = { ok: 'text-ok', warn: 'text-warn', muted: 'text-muted' } as const;

  const add = (type: 'software' | 'stick') => (rows = [...rows, toRow(newEncoder(rows, type, type === 'stick' ? freeDevice(rows, devices, uses, mayFind) : ''), false)]);
  function setType(r: EncoderRow, type: 'software' | 'stick') {
    r.type = type;
    if (type === 'stick' && !r.device) r.device = freeDevice(rows, devices, uses, mayFind);
  }
</script>

<div class="space-y-2" data-testid="ambe-encoders">
  <h3 class="text-sm font-medium">Encoders of this computer</h3>
  {#each rows as r, i (r.key)}
    {@const slot = timeslots ? timeslotLabel(rows, i) : ''}
    {@const lines = statusOf(r, status)}
    <div class="space-y-2 rounded-md border border-line p-3" role="group" aria-label={r.name || `Encoder ${i + 1}`} data-testid="ambe-encoder">
      <div class="flex flex-wrap items-end gap-2">
        <div class="min-w-40 flex-1">
          <label class="label" for="amb-name-{r.key}">Name</label>
          <input id="amb-name-{r.key}" class="input" bind:value={r.name} maxlength="40" autocomplete="off" />
        </div>
        <div>
          <label class="label" for="amb-type-{r.key}">Type</label>
          <select id="amb-type-{r.key}" class="input" value={r.type} onchange={(e) => setType(r, e.currentTarget.value as 'software' | 'stick')}>
            <option value="software">Software</option><option value="stick">Stick</option>
          </select>
        </div>
        <div class="w-24">
          <label class="label" for="amb-port-{r.key}">UDP port</label>
          <input id="amb-port-{r.key}" class="input font-mono" type="number" min="1024" max="65535" bind:value={r.port} />
        </div>
        <button type="button" class="btn btn-icon" aria-label="Remove {r.name}" title="Remove {r.name}" onclick={() => (rows = rows.filter((x) => x.key !== r.key))}><Trash size={15} /></button>
      </div>
      {#if r.type === 'stick'}
        <div>
          <label class="label" for="amb-dev-{r.key}">Serial port</label>
          <select id="amb-dev-{r.key}" class="input" value={r.device ?? ''} onchange={(e) => (r.device = e.currentTarget.value)}>
            {#if !r.device}<option value="">Choose a port</option>{/if}
            {#each deviceOptions(rows, r, devices, uses, mayFind) as o (o.value)}<option value={o.value} disabled={o.disabled}>{o.label}</option>{/each}
          </select>
        </div>
        <label class="flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" class="size-4 accent-[var(--accent)]" checked={!!r.split} onchange={(e) => (r.split = e.currentTarget.checked)} />3 channels, each with its own port{r.split ? ` (${r.port} to ${r.port + CHANNELS - 1})` : ''}</label>
        <details>
          <summary class="cursor-pointer text-xs text-muted">Advanced</summary>
          <div class="mt-2 max-w-48">
            <label class="label" for="amb-baud-{r.key}">Speed (baud)</label>
            <select id="amb-baud-{r.key}" class="input" value={r.baud ?? 0} onchange={(e) => (r.baud = Number(e.currentTarget.value))}>
              <option value={0}>Automatic</option>
              {#each AMBE_BAUDS as b (b)}<option value={b}>{b}</option>{/each}
            </select>
          </div>
        </details>
      {/if}
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        {#if slot}<span class="badge">{slot}</span>{/if}
        {#each lines as s (s.channel)}
          {@const t = statusText(s)}
          <span class="min-w-0 break-words" data-testid="ambe-status">{#if s.channels > 1}<span class="text-muted">Channel {s.channel}:{' '}</span>{/if}<span class={TONE[t.tone]}>{t.text}</span></span>
        {:else}<span class="text-muted">{r.was === undefined ? 'Not saved yet' : 'No status'}</span>{/each}
        {#if lines[0]?.chip}<span class="text-xs text-muted">{lines[0].chip}</span>{/if}
      </div>
    </div>
  {:else}<p class="text-sm text-muted">No encoders.</p>{/each}
  <div class="flex flex-wrap gap-2">
    <button type="button" class="btn" disabled={rows.length >= MAX_ENCODERS} data-testid="ambe-add-software" onclick={() => add('software')}><Plus size={14} />Add software encoder</button>
    <button type="button" class="btn" disabled={rows.length >= MAX_ENCODERS} data-testid="ambe-add-stick" onclick={() => add('stick')}><Plus size={14} />Add stick</button>
  </div>
</div>
