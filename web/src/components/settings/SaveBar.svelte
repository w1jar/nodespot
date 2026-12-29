<script lang="ts">
  // The one save bar of a settings card group: what is not saved, Discard and Save. It stays in view at the bottom while there is something to save.
  import { onDestroy, untrack } from 'svelte';
  import type { Snippet } from 'svelte';
  import { reporter } from '../../lib/settingsdirty.svelte';

  let { changed, pages, busy = false, always = false, label = 'Save', error = '', note = '', testid, onsave, ondiscard, children }: {
    /** Names of the changed settings; empty when nothing changed. */
    changed: string[];
    /** The pages with a changed setting, for a form that is on several. */
    pages?: string[];
    busy?: boolean;
    /** Save works with nothing changed too. */
    always?: boolean;
    label?: string; error?: string; note?: string; testid?: string;
    /** Without it Save submits the form around the bar. */
    onsave?: (ev: Event) => void; ondiscard: () => void; children?: Snippet;
  } = $props();
  const r = reporter();
  $effect(() => { const names = [...changed], on = pages && [...pages]; untrack(() => r.report(names, on)); });
  onDestroy(r.drop);
  const dirty = $derived(changed.length > 0);
</script>

<div class="z-10 rounded-md border bg-surface p-3 {dirty ? 'sticky bottom-[calc(0.5rem+var(--listen-bar,0px))] border-accent shadow-lg' : 'border-line'}" data-testid="save-bar">
  {#if error}<p class="mb-2 text-sm text-danger" role="alert">{error}</p>{/if}
  <div class="flex flex-wrap items-center gap-2">
    <p class="min-w-40 flex-1 text-sm {dirty ? '' : 'text-muted'}" role="status">{dirty ? `Not saved: ${changed.join(', ')}` : 'Nothing to save.'}</p>
    <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
    {@render children?.()}
    <button class="btn" type="button" disabled={busy || !dirty} onclick={ondiscard}>Discard</button>
    <button class="btn btn-primary" type={onsave ? 'button' : 'submit'} disabled={busy || (!dirty && !always)} onclick={onsave} data-testid={testid}>{busy ? 'Saving…' : label}</button>
    </div>
  </div>
  {#if note}<p class="mt-2 text-xs text-muted">{note}</p>{/if}
</div>
