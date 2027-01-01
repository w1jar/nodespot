<script lang="ts">
  // The Dashboard's "a new nodespot is out" banner. Louder than the Notice strips on purpose: the header badge alone is easy to miss.
  import { api } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import { navigate } from '../lib/router.svelte';
  import { toastError } from '../lib/toast.svelte';
  import { UPDATE_TITLE, canUpdateNow, showUpdateBanner, updateMessage } from '../lib/updatebanner';
  import Confirm from './Confirm.svelte';
  import Download from '@lucide/svelte/icons/download';

  const PAGE = '/settings/system/updates';
  let busy = $state(false), open = $state(false), candidate = $state('');

  async function updateNow() {
    busy = true;
    try {
      const u = await api.updates();
      if (!canUpdateNow(u)) { navigate(PAGE); return; }
      candidate = u.candidate; open = true;
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  async function apply() {
    busy = true;
    try {
      const target = candidate;
      await api.applyUpdate();
      app.updating = { from: app.version, target };
      navigate(PAGE); // it polls the job and shows the log
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  async function later() {
    busy = true;
    try { app.updates = await api.updateLater(app.updates.nodespotVersion); } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if showUpdateBanner(app.updates, app.updating)}
  <!-- On a phone the text has its own line and the buttons go below it. -->
  <section class="flex flex-col gap-2 rounded-md border border-warn bg-warn/10 p-3 text-sm sm:flex-row sm:items-center" role="status" aria-label="nodespot update" data-testid="update-banner">
    <p class="flex min-w-0 flex-1 items-center gap-2.5"><Download size={20} class="shrink-0 text-warn" aria-hidden="true" /><strong>nodespot {app.updates.nodespotVersion} is available</strong></p>
    <div class="flex flex-wrap gap-2">
      <button type="button" class="btn min-h-11 border-transparent bg-warn text-accent-fg hover:bg-warn hover:opacity-90" disabled={busy} data-testid="update-now" onclick={updateNow}>Update now</button>
      <a class="btn min-h-11" href={'#' + PAGE} data-testid="update-notes">What's new</a>
      <button type="button" class="btn min-h-11" disabled={busy} title="Hide this until the next version" data-testid="update-later" onclick={later}>Later</button>
    </div>
  </section>
{/if}
<!-- Outside the banner's test, so a badge change does not close the question under the user's finger. -->
<Confirm bind:open title={UPDATE_TITLE} message={updateMessage(candidate)} confirmLabel="Update" onconfirm={apply} />
