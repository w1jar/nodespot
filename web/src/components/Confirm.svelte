<script lang="ts">
  import { tick } from 'svelte';
  import Dialog from './Dialog.svelte';
  let { open = $bindable(false), title, message, confirmLabel = 'Confirm', onconfirm, focusConfirm = false }: {
    open: boolean; title: string; message: string; confirmLabel?: string; onconfirm: () => void;
    /** Put the cursor on the confirm button, so Enter confirms (Escape and Cancel still cancel). */ focusConfirm?: boolean;
  } = $props();
  let okEl: HTMLButtonElement | undefined = $state();
  $effect(() => { if (open && focusConfirm) void tick().then(() => okEl?.focus()); });
</script>
<Dialog bind:open {title}>
  <p class="text-sm">{message}</p>
  {#snippet footer()}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
    <button class="btn btn-primary" bind:this={okEl} onclick={() => { open = false; onconfirm(); }}>{confirmLabel}</button>
  {/snippet}
</Dialog>
