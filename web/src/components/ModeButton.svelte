<script lang="ts">
  // One mode as a button: the check when it runs, "on TS1" in Split timeslots, the status dot and chip text, and the
  // "RF calls not passed" / "Needs vocoder" badges. The mode row of the Connections page and the Dashboard's mode switch sheet.
  import { app } from '../lib/store.svelte';
  import { modeChip, modeTitle, needsVocoder, notReadyShort, rfNotPassedText, vocoderBusy } from '../lib/modes';
  import { hostSlot, isSplit, tsName } from '../lib/hatsplit';
  import { vocoder } from '../lib/vocoder.svelte';
  import type { ModeInfo } from '../lib/types';
  import Check from '@lucide/svelte/icons/check';

  let { m, pressed = false, wide = false, disabled = false, note = '', onclick, testid }: {
    m: ModeInfo; pressed?: boolean; /** A full-width row (the switch sheet) instead of a chip. */ wide?: boolean; disabled?: boolean;
    /** A short muted note after the chip text ("on TS1", "Current"). */ note?: string; onclick: () => void; testid?: string;
  } = $props();

  const DOT = { ok: 'bg-ok', err: 'bg-danger', warn: 'bg-warn', off: 'bg-muted', unset: 'bg-muted/40' } as const;
  const TXT = { ok: 'text-ok', err: 'text-danger', warn: 'text-warn', off: 'text-muted', unset: 'text-muted' } as const;
  const split = $derived(isSplit(app.node));
  const active = $derived(app.node?.active ?? '');
  const on = $derived(split ? hostSlot(app.node, m.name) > 0 : !!m.name && m.name === active);
  const c = $derived(split ? modeChip(m, m.active ? m.name : '', m.status?.state) : modeChip(m, active, app.node?.mode?.state));
  const preset = $derived(app.node?.radio.preset);
  const rf = $derived(rfNotPassedText(m, preset, app.node?.radio.hatMode));
  const voc = $derived(needsVocoder(m, vocoder.status, preset));
</script>

<button type="button" class="btn min-w-0 gap-1.5 !px-2.5 {wide ? 'w-full !min-h-12 justify-start text-left' : '!min-h-10 grow sm:grow-0'} {pressed ? 'border-accent bg-accent/10 ring-1 ring-accent' : ''}" aria-pressed={pressed} data-mode={m.name} data-active={on} data-testid={testid}
  {disabled} title={m.configured ? '' : notReadyShort(m)} {onclick}>
  {#if on}<Check size={14} strokeWidth={3} class="shrink-0 text-ok" aria-hidden="true" />{/if}{#if split && hostSlot(app.node, m.name)}<span class="badge !px-1.5 !py-0 text-[11px]" data-testid="mode-slot-badge">on {tsName(hostSlot(app.node, m.name))}</span>{/if}
  <span class="size-2 shrink-0 rounded-full {DOT[c.tone]}" aria-hidden="true"></span>
  <span class="font-medium {wide ? 'min-w-0 truncate' : ''}">{m.title || modeTitle(m.name)}</span>
  <span class="text-xs {TXT[c.tone]}">{c.text}</span>
  {#if note}<span class="text-xs text-muted">{note}</span>{/if}
  {#if rf}<span class="badge !px-1.5 !py-0 text-[11px] text-muted {wide ? 'ml-auto' : ''}" data-testid="mode-rf-badge">{rf}</span>{:else if voc}<span class="badge border-warn !px-1.5 !py-0 text-[11px] text-warn {wide ? 'ml-auto' : ''}" data-testid="mode-vocoder-badge">{vocoderBusy(vocoder.status) ? 'Installing vocoder…' : 'Needs vocoder'}</span>{/if}
</button>
