<script lang="ts">
  // A one-line notice on the Dashboard (audio not tuned, the guided test running, a radio level hint, an alert): an icon, the text (it wraps on a
  // phone), one action and an optional dismiss ×. Quiet: a tinted strip, no border.
  import type { Snippet } from 'svelte';
  import X from '@lucide/svelte/icons/x';
  let { tone = 'warn', icon, children, action, ondismiss, dismissLabel = 'Dismiss', testid, label, role = 'status', clamp = '' }: {
    tone?: 'warn' | 'danger' | 'info'; icon?: Snippet; children: Snippet; /** The action (a link or a button), styled by the caller. */ action?: Snippet;
    ondismiss?: () => void; dismissLabel?: string; testid?: string; label?: string; role?: 'status' | 'alert';
    /** Text of a message that may run long (a mode's error, from the node): shown in at most two lines, the whole of it as the tooltip. */ clamp?: string;
  } = $props();
  const T = { warn: 'bg-warn/10 text-warn', danger: 'bg-danger/10 text-danger', info: 'bg-accent/10 text-accent' } as const;
</script>

<section class="flex min-h-12 items-center gap-2.5 rounded-xl pl-3 pr-1 text-sm {T[tone]}" aria-label={label} {role} data-testid={testid}>
  {#if icon}<span class="shrink-0" aria-hidden="true">{@render icon()}</span>{/if}
  <p class="min-w-0 flex-1 py-2 leading-snug text-fg {clamp ? 'line-clamp-2' : ''}" title={clamp || undefined}>{@render children()}</p>
  {#if action}<span class="flex shrink-0 items-center">{@render action()}</span>{/if}
  {#if ondismiss}<button type="button" class="grid size-11 shrink-0 place-items-center rounded-lg text-muted hover:bg-black/10 hover:text-fg" aria-label={dismissLabel} title={dismissLabel} data-testid={testid ? `${testid}-dismiss` : undefined} onclick={ondismiss}><X size={16} aria-hidden="true" /></button>{:else}<span class="w-2"></span>{/if}
</section>
