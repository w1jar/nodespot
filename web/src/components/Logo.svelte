<script lang="ts">
  // The nodespot mark: a hotspot (board with a stub antenna) sending radio
  // waves, on the blue tile. Same drawing as public/favicon.svg.
  let { size = 20, class: cls = '' }: { size?: number; class?: string } = $props();
</script>

<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width={size} height={size} class="shrink-0 {cls}" aria-hidden="true"><rect width="64" height="64" rx="14" fill="#0ea5e9"/><rect x="12" y="38" width="40" height="17" rx="5" fill="#fff"/><circle cx="43" cy="46.5" r="2.8" fill="#0ea5e9"/><path d="M32 38V22" stroke="#fff" stroke-width="5.5" stroke-linecap="round"/><path d="M18.14 27A16 16 0 0 1 18.89 9.82" fill="none" stroke="#fff" stroke-width="6" stroke-linecap="round"/><path d="M45.11 9.82A16 16 0 0 1 45.86 27" fill="none" stroke="#fff" stroke-width="6" stroke-linecap="round"/></svg>
