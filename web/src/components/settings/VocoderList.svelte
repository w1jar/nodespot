<script lang="ts">
  // The vocoders of this computer (its AMBE server): the list being edited, with the live status of each.
  import Trash from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';
  import type { Snippet } from 'svelte';
  import { AMBE_BAUDS, MAX_ENCODERS, deviceOptions, fitPorts, freeDevice, newEncoder, portsOf, portText, statusOf, statusText, toRow, type EncoderRow } from '../../lib/ambe';
  import type { AmbeDevice, AmbeEncoderStatus } from '../../lib/types';
  import SwitchRow from './SwitchRow.svelte';

  let { rows = $bindable(), onlist, status, devices, uses, mayFind, used, shareNew = false, offer }: {
    rows: EncoderRow[];
    /** The list gets another row, one less, or a stick with other ports. */
    onlist: (rows: EncoderRow[]) => void; status: AmbeEncoderStatus[]; devices: AmbeDevice[]; uses: Record<string, string>; mayFind: boolean;
    /** What the node of this computer uses a row for ('' for nothing). */
    used?: (r: EncoderRow) => string;
    /** Under the switch of a vocoder that was just given to other computers, when this node has none left. */
    offer?: Snippet;
    /** New ones are for other computers too. */
    shareNew?: boolean;
  } = $props();
  let given = $state(0);
  const TONE = { ok: 'text-ok', warn: 'text-warn', muted: 'text-muted' } as const;

  const add = (type: 'software' | 'stick') => onlist([...rows, toRow(newEncoder(rows, type, type === 'stick' ? freeDevice(rows, devices, uses, mayFind) : '', shareNew), false)]);
  /** A change of the ports a row has. */
  const change = (r: EncoderRow, to: Partial<EncoderRow>) => onlist(rows.map((x) => (x.key === r.key ? { ...x, ...to } : x)));
  /** The port of a row was typed: the other channels of a stick get ports next to it, and no two have the same. */
  const moved = (r: EncoderRow) => { if (rows.some((x) => x.more)) onlist(fitPorts(rows, r)); };
  const setType = (r: EncoderRow, type: 'software' | 'stick') => change(r, { type, more: undefined, ...(type === 'stick' && !r.device ? { device: freeDevice(rows, devices, uses, mayFind) } : {}) });
</script>

<div class="space-y-2" data-testid="ambe-encoders">
  {#each rows as r, i (r.key)}
    {@const mine = used?.(r) ?? ''}
    {@const lines = statusOf(r, status)}
    {@const ports = portsOf(r)}
    <div class="space-y-2 rounded-md border border-line p-3" role="group" aria-label={r.name || `Vocoder ${i + 1}`} data-testid="ambe-encoder">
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
          <input id="amb-port-{r.key}" class="input font-mono" type="number" min="1024" max="65535" bind:value={r.port} onchange={() => moved(r)} />
        </div>
        <button type="button" class="btn btn-icon" aria-label="Remove {r.name}" title="Remove {r.name}" onclick={() => onlist(rows.filter((x) => x.key !== r.key))}><Trash size={15} /></button>
      </div>
      {#if r.type === 'stick'}
        <div>
          <label class="label" for="amb-dev-{r.key}">Serial port</label>
          <select id="amb-dev-{r.key}" class="input" value={r.device ?? ''} onchange={(e) => change(r, { device: e.currentTarget.value, more: undefined })}>
            {#if !r.device}<option value="">Choose a port</option>{/if}
            {#each deviceOptions(rows, r, devices, uses, mayFind) as o (o.value)}<option value={o.value} disabled={o.disabled}>{o.label}</option>{/each}
          </select>
        </div>
        {#if ports.length > 1}<p class="text-xs text-muted" data-testid="ambe-ports">{ports.length} channels, on UDP ports {portText(ports)}</p>{/if}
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
        {#if mine}<span class="badge" data-testid="ambe-used">{mine}</span>{/if}
        {#each lines as s (s.channel)}
          {@const t = statusText(s)}
          <span class="min-w-0 break-words" data-testid="ambe-status">{#if s.channels > 1}<span class="text-muted">Channel {s.channel}:{' '}</span>{/if}<span class={TONE[t.tone]}>{t.text}</span></span>
        {:else}<span class="text-muted">{r.was === undefined ? 'Not saved yet' : 'No status'}</span>{/each}
        {#if lines[0]?.chip}<span class="text-xs text-muted">{lines[0].chip}</span>{/if}
      </div>
      <SwitchRow label="Let other computers use it" checked={!!r.share} testid="ambe-share" onchange={(on) => { given = on ? r.key : 0; change(r, { share: on }); }} help={r.share ? `On the other computer, choose "Another AMBE server": ${location.hostname}, ${ports.length > 1 ? 'ports' : 'port'} ${portText(ports)}.` : ''} />
      {#if offer && r.share && r.key === given}{@render offer()}{/if}
    </div>
  {:else}<p class="text-sm font-medium text-danger" data-testid="ambe-none">No vocoders.</p>{/each}
  {#if rows.some((r) => r.share)}<p class="text-xs text-muted">Other computers need no password: use this only on your own network.</p>{/if}
  <div class="flex flex-wrap gap-2">
    <button type="button" class="btn" disabled={rows.length >= MAX_ENCODERS} data-testid="ambe-add-software" onclick={() => add('software')}><Plus size={14} />Add software vocoder</button>
    <button type="button" class="btn" disabled={rows.length >= MAX_ENCODERS} data-testid="ambe-add-stick" onclick={() => add('stick')}><Plus size={14} />Add stick</button>
  </div>
</div>
