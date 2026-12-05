<script lang="ts">
  // The numbered steps of a guided test (the sound chip's and the hat's guided test, and "Set my outgoing level"): done steps get a
  // check mark, the current one is highlighted.
  let { steps, step, testid }: { steps: readonly string[]; step: number; testid?: string } = $props();
</script>

<ol class="flex flex-wrap gap-x-4 gap-y-1 text-xs" aria-label="Steps" data-testid={testid}>
  {#each steps as name, i (name)}
    <li class={i === step ? 'font-semibold text-accent' : i < step ? 'text-ok' : 'text-muted'} aria-current={i === step ? 'step' : undefined}>{i < step ? '✓ ' : `${i + 1}. `}{name}</li>
  {/each}
</ol>
