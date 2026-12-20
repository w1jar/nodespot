<script lang="ts">
  // The Nextion map: the page of the screen's layout and the text boxes each mode's calls go to.
  // Saved in station.display.nextion.pages, only the rows that differ from the defaults. The card starts from the station as
  // saved now and changes only the pages, so the rest of the display settings are kept.
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import {
    DEFAULT_NEXTION_PAGES, NEXTION_MAP_MODES, nextionPagesConfig, nextionPagesDirty, nextionPagesError, nextionPagesForm, withNextionPages,
  } from '../../lib/display';
  import type { NextionPageForm, NextionPagesForm } from '../../lib/display';
  import type { NextionPage } from '../../lib/types';

  let saved = $state<Record<string, NextionPage> | undefined>(undefined), loaded = $state(false), nextionOn = $state(false);
  let f = $state<NextionPagesForm>(nextionPagesForm(undefined));
  let busy = $state(false);

  const err = $derived(nextionPagesError(f));
  const dirty = $derived(loaded && nextionPagesDirty(saved, f));
  const defaults = nextionPagesForm(undefined);

  type Field = keyof NextionPageForm;
  const COLS: { key: Field; label: string }[] = [
    { key: 'page', label: 'Page' }, { key: 'caller', label: 'Caller' }, { key: 'dest', label: 'Destination' },
    { key: 'name', label: 'Name' }, { key: 'title', label: 'Title' },
  ];
  const DMR_COLS: { key: Field; label: string }[] = [{ key: 'caller1', label: 'TS1 caller' }, { key: 'dest1', label: 'TS1 destination' }];
  const rowDefault = (k: string) => JSON.stringify(f[k]) === JSON.stringify(defaults[k]);

  async function load() {
    try {
      const st = await api.station();
      saved = st.display?.nextion?.pages; f = nextionPagesForm(saved); loaded = true;
      nextionOn = st.display?.type === 'nextion' && !!st.display?.enabled;
    } catch (e) { toastError(e); }
  }
  $effect(() => { load(); });

  async function save(ev: Event) {
    ev.preventDefault();
    if (err) return;
    busy = true;
    try {
      const fresh = await api.station();
      await api.saveStation(withNextionPages(fresh, nextionPagesConfig(f)));
      await refreshNode(); await load(); toast('Nextion pages saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  const resetAll = () => { f = nextionPagesForm(undefined); };
  const resetRow = (k: string) => { f[k] = { ...defaults[k] }; };
</script>

<section class="card mt-4 space-y-4 p-4" aria-label="Nextion pages" data-testid="nextion-pages-card">
  <div class="flex flex-wrap items-center gap-2">
    <h2 class="text-base font-semibold">Nextion pages</h2>
    {#if dirty}<span class="badge" role="status">Unsaved changes</span>{/if}
  </div>
  <p class="text-xs text-muted">The calls of each mode go to a page of the screen's layout. The boxes are the layout's text box names (t0, t1, ...); leave a box empty when the page has none. The M17, ASL and ECL pages are in layouts that have them; with a layout that does not, point those modes at another page, such as YSF. A row is taken whole: change what a page needs and the defaults stay for the other modes.</p>
  {#if loaded && !nextionOn}<p class="text-xs text-muted" data-testid="nx-pages-note">These are used when a Nextion screen is turned on in the display settings above.</p>{/if}

  {#if loaded}
    <form class="space-y-4" onsubmit={save}>
      <div class="overflow-x-auto">
        <table class="w-full text-sm" data-testid="nx-pages-table">
          <thead>
            <tr class="text-left text-xs text-muted">
              <th class="py-1 pr-2 font-medium">Mode</th>
              {#each COLS as c (c.key)}<th class="px-1 py-1 font-medium">{c.label}</th>{/each}
              <th class="px-1 py-1"><span class="sr-only">Reset</span></th>
            </tr>
          </thead>
          <tbody>
            {#each NEXTION_MAP_MODES as m (m.key)}
              <tr class="border-t border-line align-top" data-testid="nx-row-{m.key}">
                <th scope="row" class="py-2 pr-2 text-left font-medium">{m.label}</th>
                {#each COLS as c (c.key)}
                  <td class="px-1 py-1.5">
                    <input id="nx-{m.key}-{c.key}" class="input w-24 font-mono" bind:value={f[m.key][c.key]} placeholder={DEFAULT_NEXTION_PAGES[m.key][c.key] ?? ''}
                      aria-label="{m.label} {c.label.toLowerCase()}" autocomplete="off" spellcheck="false" data-testid="nx-{m.key}-{c.key}" />
                  </td>
                {/each}
                <td class="px-1 py-1.5">
                  <button class="btn btn-sm btn-accent-outline" type="button" disabled={rowDefault(m.key)} onclick={() => resetRow(m.key)} aria-label="Reset {m.label} to the default" data-testid="nx-{m.key}-reset">Reset</button>
                </td>
              </tr>
              {#if m.key === 'dmr'}
                <tr data-testid="nx-row-dmr-ts1">
                  <th scope="row" class="pb-2 pr-2 text-left text-xs font-normal text-muted">DMR TS1 (a duplex hat's second slot)</th>
                  {#each DMR_COLS as c (c.key)}
                    <td class="px-1 pb-2">
                      <label class="block text-xs text-muted" for="nx-dmr-{c.key}">{c.label}</label>
                      <input id="nx-dmr-{c.key}" class="input w-24 font-mono" bind:value={f.dmr[c.key]} placeholder={DEFAULT_NEXTION_PAGES.dmr[c.key] ?? ''}
                        aria-label="DMR {c.label}" autocomplete="off" spellcheck="false" data-testid="nx-dmr-{c.key}" />
                    </td>
                  {/each}
                  <td colspan="3" class="px-1 pb-2 text-xs text-muted">The Caller and Destination of the DMR row are TS2. With no TS1 caller, a TS1 call uses the TS2 boxes.</td>
                </tr>
              {/if}
            {/each}
          </tbody>
        </table>
      </div>

      <p class="min-h-5 text-sm text-danger" role="alert" data-testid="nx-pages-error">{err}</p>

      <div class="flex flex-wrap items-center gap-2">
        <button class="btn btn-primary btn-sm" type="submit" disabled={busy || !dirty || !!err} data-testid="nx-pages-save">{busy ? 'Saving…' : 'Save'}</button>
        <button class="btn btn-sm btn-bad-outline" type="button" disabled={busy || !dirty} onclick={() => { f = nextionPagesForm(saved); }}>Revert</button>
        <button class="btn btn-sm btn-accent-outline" type="button" disabled={busy} onclick={resetAll} data-testid="nx-pages-reset">Reset to defaults</button>
      </div>
      <p class="text-xs text-muted">Reset to defaults fills the table with the defaults; it is saved only when you press Save. Applies at once, no restart.</p>
    </form>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
</section>
