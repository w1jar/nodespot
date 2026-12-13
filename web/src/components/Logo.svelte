<script lang="ts">
  // The nodespot mark without its tile, for the header, login and setup: a
  // hotspot (board with a stub antenna) sending radio waves, drawn in the
  // accent colour so it follows the theme. The status light is cut out, so
  // any background shows through. public/favicon.svg is the same drawing on
  // the blue tile.
  let { size = 20, class: cls = 'text-accent' }: { size?: number; class?: string } = $props();
  const id = `logo-led-${Math.random().toString(36).slice(2, 8)}`;
</script>

<svg xmlns="http://www.w3.org/2000/svg" viewBox="8 4 48 54" width={size} height={size} class="shrink-0 {cls}" aria-hidden="true">
  <mask id={id}><rect x="8" y="4" width="48" height="54" fill="#fff" /><circle cx="43" cy="46.5" r="2.8" fill="#000" /></mask>
  <rect x="12" y="38" width="40" height="17" rx="5" fill="currentColor" mask="url(#{id})" />
  <g fill="none" stroke="currentColor" stroke-linecap="round">
    <path d="M32 38V22" stroke-width="5.5" />
    <path d="M18.14 27A16 16 0 0 1 18.89 9.82" stroke-width="6" />
    <path d="M45.11 9.82A16 16 0 0 1 45.86 27" stroke-width="6" />
  </g>
</svg>
