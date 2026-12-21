<script lang="ts">
  // Settings > Station > Display: the screen (an OLED or a Nextion) and, under it, the Nextion pages map. Each card has its own Save.
  // The layout is chosen in the pages card; the screen card is told the saved one, as L3 HS fixes the speed.
  import DisplayCard from './DisplayCard.svelte';
  import NextionPages from './NextionPages.svelte';

  let nxLayout = $state<string | undefined>(undefined);
</script>

<DisplayCard layout={nxLayout} />
<NextionPages onlayout={(l) => (nxLayout = l)} />
