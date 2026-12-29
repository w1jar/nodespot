<script lang="ts">
  // The vocoders of this computer one by one (its AMBE server's list): UDP ports, a stick's speed, and more of them for other nodes. Closed by default.
  import Trash from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';
  import { addSoftware, addStick, AMBE_BAUDS, fitPorts, isF, MAX_ENCODERS, otherDevices, portsOf, portText, statusOf, statusText, stickOptions, type EncoderRow } from '../../lib/ambe';
  import type { AmbeDevice, AmbeEncoderStatus } from '../../lib/types';

  let { rows, idle = $bindable(), devices, uses, status, onrows, onremove }: {
    rows: EncoderRow[]; idle: number; devices: AmbeDevice[]; uses: Record<string, string>; status: AmbeEncoderStatus[];
    onrows: (rows: EncoderRow[]) => void; onremove: (row: EncoderRow) => void;
  } = $props();
  const TONE = { ok: 'text-ok', warn: 'text-warn', muted: 'text-muted' } as const;
  const soft = $derived(rows.filter((r) => r.type === 'software'));
  const sticks = $derived(stickOptions(rows, devices, uses, status));
  const label = (r: EncoderRow) => (r.type === 'stick' ? sticks.find((s) => s.row?.key === r.key)?.label ?? r.name : soft.length > 1 ? `Software ${soft.indexOf(r) + 1}` : 'Software');
  const free = $derived(sticks.filter((s) => !s.row)), other = $derived(otherDevices(rows, devices, uses));
  const full = $derived(rows.length >= MAX_ENCODERS);
  /** An edited row is the owner's: another choice does not undo it. */
  function change(r: EncoderRow, to: Partial<EncoderRow>) {
    const next = rows.map((x) => { if (x.key !== r.key) return x; const { auto: _a, from: _f, ...y } = x; return { ...y, ...to }; });
    onrows(to.port && next.some((x) => x.more) ? fitPorts(next, next.find((x) => x.key === r.key)) : next);
  }
</script>

<div class="space-y-3" data-testid="ambe-encoders">
  <p class="text-xs text-muted">The vocoders on this computer. Each one works for one call at a time.</p>
  {#each rows as r (r.key)}
    {@const ports = portsOf(r)}
    <div class="flex flex-wrap items-end gap-2 rounded-md border border-line p-3" role="group" aria-label={label(r)} data-testid="ambe-encoder">
      <div class="min-w-40 flex-1 self-center text-sm">
        <p class="break-words font-medium">{label(r)}</p>
        {#each statusOf(r, status) as s (s.channel)}
          {@const t = statusText(s)}
          <p class="break-words text-xs {TONE[t.tone]}" data-testid="ambe-status">{s.channels > 1 ? `Channel ${s.channel}: ` : ''}{t.text}</p>
        {/each}
        {#if ports.length > 1}<p class="text-xs text-muted" data-testid="ambe-ports">UDP ports {portText(ports)}</p>{/if}
      </div>
      {#if r.type === 'stick'}
        <div>
          <label class="label" for="amb-baud-{r.key}">Speed (baud)</label>
          <select id="amb-baud-{r.key}" class="input" value={r.baud ?? 0} onchange={(e) => change(r, { baud: Number(e.currentTarget.value) })}>
            <option value={0}>Automatic ({AMBE_BAUDS[0]} first)</option>
            {#each AMBE_BAUDS as b (b)}<option value={b}>{b}</option>{/each}
          </select>
        </div>
      {/if}
      <div class="w-24">
        <label class="label" for="amb-port-{r.key}">UDP port</label>
        <input id="amb-port-{r.key}" class="input font-mono" type="number" min="1024" max="65535" value={r.port} onchange={(e) => change(r, { port: Number(e.currentTarget.value) })} />
      </div>
      <button type="button" class="btn btn-icon" aria-label="Remove {label(r)}" title="Remove {label(r)}" onclick={() => onremove(r)}><Trash size={15} /></button>
      {#if isF(r, status)}
        <label class="set-switch w-full"><input type="checkbox" checked={!r.ownName} onchange={(e) => change(r, { ownName: !e.currentTarget.checked })} data-testid="ambe-as-r" /><span>Report as AMBE3000R<span class="block text-xs text-muted">This stick has an AMBE3000F chip. Some programs, such as older Analog_Bridge versions, only accept an AMBE3000R. On by default.</span></span></label>
      {/if}
    </div>
  {/each}
  <div class="flex flex-wrap gap-2">
    <button type="button" class="btn btn-sm" disabled={full} data-testid="ambe-add-software" onclick={() => onrows(addSoftware(rows))}><Plus size={14} />Software</button>
    {#each free as s (s.device)}<button type="button" class="btn btn-sm" disabled={full} data-testid="ambe-add-stick" onclick={() => onrows(addStick(rows, s.device))}><Plus size={14} />{s.label}</button>{/each}
    {#if other.length}
      <select class="input w-auto py-1 text-sm" aria-label="Stick on another serial port" disabled={full} value="" data-testid="ambe-add-other" onchange={(e) => { const d = e.currentTarget.value; e.currentTarget.value = ''; if (d) onrows(addStick(rows, d)); }}>
        <option value="">Stick on another serial port…</option>
        {#each other as d (d.path)}<option value={d.path}>{d.name || d.path}</option>{/each}
      </select>
    {/if}
  </div>
  <div class="max-w-60">
    <label class="label" for="amb-idle">Free a vocoder after (seconds)</label>
    <input id="amb-idle" class="input" type="number" min="1" max="3600" bind:value={idle} />
    <p class="mt-1 text-xs text-muted">How long a node must be quiet before another one gets its vocoder.</p>
  </div>
</div>
