<script lang="ts">
  // The toast stack. It is a manual popover, so it sits in the top layer like the modal <dialog>s do; and it is shown again whenever a dialog opens or
  // the list changes, which moves it back above them. Without this a toast is hidden behind (or dimmed by) an open dialog or bottom sheet.
  import { onMount } from 'svelte';
  import { toasts, dismiss } from '../lib/toast.svelte';
  import Check from '@lucide/svelte/icons/circle-check';
  import Alert from '@lucide/svelte/icons/circle-alert';
  import Info from '@lucide/svelte/icons/info';
  import Busy from '@lucide/svelte/icons/loader-circle';
  let el: HTMLDivElement | undefined = $state();
  let home: Element | null = null;
  const stack: HTMLDialogElement[] = []; // open dialogs, the last opened last
  // A modal dialog makes everything outside it inert, a popover in the top layer included: the toasts could be seen but not clicked. So they live inside
  // the topmost open dialog while there is one (and back in the page when none is), and are shown again to sit above it.
  function raise() {
    if (!el) return;
    home ??= el.parentElement;
    const top = stack.filter((d) => d.open && d.isConnected).pop();
    const to = top ?? home;
    try {
      if (el.matches(':popover-open')) el.hidePopover();
      if (to && el.parentElement !== to) to.appendChild(el);
      el.showPopover();
    } catch { /* not connected yet */ }
  }
  $effect(() => { toasts.list.length; raise(); });
  onMount(() => {
    const mo = new MutationObserver((ms) => {
      for (const m of ms) {
        const d = m.target;
        if (!(d instanceof HTMLDialogElement)) continue;
        const i = stack.indexOf(d);
        if (i >= 0) stack.splice(i, 1);
        if (d.open) stack.push(d);
      }
      raise();
    });
    mo.observe(document.body, { subtree: true, attributes: true, attributeFilter: ['open'] });
    return () => mo.disconnect();
  });
</script>
<div bind:this={el} popover="manual" class="pointer-events-none fixed inset-x-0 bottom-[calc(0.75rem+var(--listen-bar,0px))] top-auto m-0 h-auto w-auto overflow-visible border-0 bg-transparent p-0 px-3 text-fg" aria-live="polite" role="status" data-testid="toasts">
  <div class="flex flex-col items-center gap-2">
  {#each toasts.list as t (t.id)}
    <button onclick={() => dismiss(t.id)} class="pointer-events-auto flex max-w-md items-start gap-2 rounded-lg border border-line bg-surface px-3 py-2 text-left text-sm shadow-lg">
      {#if t.kind === 'ok'}<Check size={16} class="mt-0.5 shrink-0 text-ok" />{:else if t.kind === 'busy'}<Busy size={16} class="mt-0.5 shrink-0 animate-spin text-muted motion-reduce:animate-none" />{:else if t.kind === 'error'}<Alert size={16} class="mt-0.5 shrink-0 text-danger" />{:else}<Info size={16} class="mt-0.5 shrink-0 text-accent" />{/if}
      <span class="sr-only">{t.kind === 'error' ? 'Error:' : ''}</span>{t.text}
    </button>
  {/each}
  </div>
</div>
