<script lang="ts">
  // The Nextion map: the screen's layout, and the page and the text box of each field of a call, for each mode.
  // Saved in station.display.nextion.layout and .pages (only the rows that differ from the layout's defaults). The card starts
  // from the station as saved now and changes only those two, so the rest of the display settings are kept.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import {
    NEXTION_FIELDS, NEXTION_LAYOUTS, NEXTION_MAP_MODES, nextionLayoutOf, nextionPageError, nextionPagesConfig, nextionPagesDirty, nextionPagesError, nextionPagesForm, nextionTS1Shown, relayoutPages, withNextionPages, withoutTS1Clash,
  } from '../../lib/display';
  import type { NextionField, NextionPagesForm } from '../../lib/display';
  import type { ModemInfo, NextionPage } from '../../lib/types';
  import { changedNames, changedPaths } from '../../lib/draft';
  import SaveBar from './SaveBar.svelte';

  let saved = $state<Record<string, NextionPage> | undefined>(undefined), loaded = $state(false), nextionOn = $state(false);
  let { onlayout }: { onlayout?: (layout: string) => void } = $props(); // told the saved layout after each load
  let savedLayout = $state('standard'), layout = $state('standard');
  let f = $state<NextionPagesForm>(nextionPagesForm(undefined));
  let busy = $state(false);
  let mode = $state('dstar'); // the mode shown
  let ts1 = $state(false); // a duplex hat: DMR has TS1 boxes too
  const out = $derived(ts1 ? f : withoutTS1Clash(f)); // what is checked and saved

  const err = $derived(nextionPagesError(out));
  const dirty = $derived(loaded && (layout !== savedLayout || nextionPagesDirty(saved, out, layout)));
  // Compared as they would be saved, as nextionPagesDirty does.
  const changed = $derived.by(() => {
    if (!dirty) return [];
    const base = { layout: savedLayout, pages: nextionPagesConfig(nextionPagesForm(saved, layout), layout) };
    const labels: [string, string][] = [['layout', 'Layout'], ...NEXTION_MAP_MODES.map((m): [string, string] => [`pages.${m.key}`, `${m.label} page`])];
    const names = changedNames(changedPaths(base, { layout, pages: nextionPagesConfig(out, layout) }), labels);
    return names.length ? names : ['Other settings'];
  });
  const layoutHelp = $derived(NEXTION_LAYOUTS.find((c) => c.value === layout)?.help ?? '');
  const defaults = $derived(nextionPagesForm(undefined, layout));
  const rowDefault = (k: string) => JSON.stringify(f[k]) === JSON.stringify(defaults[k]);
  const shownMode = $derived(NEXTION_MAP_MODES.find((m) => m.key === mode) ?? NEXTION_MAP_MODES[0]);

  type Fd = (typeof NEXTION_FIELDS)[number];
  const byKey = (keys: NextionField[]) => keys.map((k) => NEXTION_FIELDS.find((x) => x.key === k) as Fd);
  // The fields in groups, as the form shows them. The talker alias is on every mode.
  type Group = { label: string; fields: Fd[] };
  const GROUPS: Group[] = [
    { label: 'Caller', fields: byKey(['caller', 'callsign', 'name', 'first']) },
    { label: 'Address', fields: byKey(['place', 'city', 'state', 'country', 'countryCode']) },
    { label: 'Call', fields: byKey(['dest', 'tgName', 'mode', 'alias']) },
  ];
  const TS1_GROUPS: Group[] = [
    { label: 'Caller', fields: byKey(['caller1', 'callsign1', 'name1', 'first1']) },
    { label: 'Address', fields: byKey(['place1', 'city1', 'state1', 'country1', 'countryCode1']) },
    { label: 'Call', fields: byKey(['dest1', 'tgName1', 'alias1']) },
  ];
  // DMR on a duplex hat has a section for each timeslot; everything else has one, with no title.
  type Section = { slot: 0 | 1 | 2; groups: Group[]; note: string };
  const sectionsOf = (key: string): Section[] => key !== 'dmr' ? [{ slot: 0, groups: GROUPS, note: '' }]
    : !ts1 ? [{ slot: 0, groups: GROUPS, note: 'DMR calls are on TS2 here. A duplex hat also has boxes for TS1.' }]
    : [
      { slot: 1, groups: TS1_GROUPS, note: 'With no TS1 caller line box, a TS1 call uses the TS2 boxes. An empty TS1 callsign, name, address, city, state, country, country code or talk group name uses the TS2 box.' },
      { slot: 2, groups: GROUPS, note: '' },
    ];

  async function load() {
    try {
      const st = await api.station();
      let modem: ModemInfo | null = null;
      try { modem = await api.modem(); } catch { /* not a hat, or not connected */ }
      ts1 = nextionTS1Shown(st, modem);
      savedLayout = layout = nextionLayoutOf(st.display?.nextion?.layout);
      saved = st.display?.nextion?.pages; f = nextionPagesForm(saved, layout); loaded = true;
      onlayout?.(savedLayout);
      nextionOn = st.display?.type === 'nextion' && !!st.display?.enabled;
    } catch (e) { toastError(e); }
  }
  // untrack: the parent's callback must not make this effect run again.
  $effect(() => { untrack(load); });

  function chooseLayout(next: string) {
    f = relayoutPages(f, layout, next);
    layout = next;
  }

  async function save(ev: Event) {
    ev.preventDefault();
    if (err) return;
    busy = true;
    try {
      const fresh = await api.station();
      await api.saveStation(withNextionPages(fresh, nextionPagesConfig(out, layout), layout));
      await refreshNode(); await load(); toast('Nextion layout and pages saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  const resetAll = () => { f = nextionPagesForm(undefined, layout); };
  const resetRow = (k: string) => { f[k] = { ...defaults[k] }; };
</script>

<section class="card mt-4 space-y-4 p-4" aria-label="Nextion pages" data-testid="nextion-pages-card">
  <div class="flex flex-wrap items-center gap-2">
    <h2 class="text-base font-semibold">Nextion pages</h2>
  </div>
  <p class="text-xs text-muted">The calls of each mode go to a page of the screen's layout, and each field of the call to a text box on it (t0, t1, ...). Leave a box empty when the page has none for that field. The M17, ASL and ECL pages are in layouts that have them; with a layout that does not, point those modes at another page, such as YSF. The defaults shown are those of the layout chosen here.</p>
  {#if loaded && !nextionOn}<p class="text-xs text-muted" data-testid="nx-pages-note">These are used when a Nextion screen is turned on in the display settings above.</p>{/if}

  {#if loaded}
    <form class="space-y-4" onsubmit={save}>
      <div class="set-rows">
      <div class="set-row">
        <label class="label" for="nx-layout">Layout</label>
        <select id="nx-layout" class="input" value={layout} onchange={(e) => chooseLayout(e.currentTarget.value)} data-testid="nx-layout">{#each NEXTION_LAYOUTS as c (c.value)}<option value={c.value}>{c.label}</option>{/each}</select>
        <p class="mt-1 text-xs text-muted">The layout must be the one flashed on the screen. {layoutHelp}</p>
      </div>
      </div>
      <div class="flex flex-wrap gap-2" role="group" aria-label="Mode" data-testid="nx-modes">
        {#each NEXTION_MAP_MODES as m (m.key)}
          {@const bad = !!nextionPageError(m.key, out[m.key])}
          <button type="button" class="btn btn-sm {mode === m.key ? 'btn-primary' : bad ? 'btn-bad-outline' : ''}" aria-pressed={mode === m.key} aria-controls="nx-panel"
            data-testid="nx-mode-btn-{m.key}" onclick={() => (mode = m.key)}>
            {m.label}{#if bad}<span class="sr-only"> (has a problem)</span>{:else if !rowDefault(m.key)}<span class="ml-1" title="Changed from the default" aria-label="changed">•</span>{/if}
          </button>
        {/each}
      </div>
      {#key shownMode.key}{@const m = shownMode}
        <div class="space-y-3 border-t border-line pt-3" role="region" id="nx-panel" aria-labelledby="nx-h-{m.key}" data-testid="nx-mode-{m.key}">
          <div class="flex flex-wrap items-center gap-3">
            <h3 id="nx-h-{m.key}" class="text-sm font-semibold">{m.label}</h3>
            <label class="flex items-center gap-2 text-sm"><span class="text-muted">Page</span>
              <input id="nx-{m.key}-page" class="input w-28 font-mono" bind:value={f[m.key].page} placeholder={defaults[m.key].page}
                aria-label="{m.label} page" autocomplete="off" spellcheck="false" data-testid="nx-{m.key}-page" />
            </label>
            <button class="btn btn-sm btn-accent-outline ml-auto" type="button" disabled={rowDefault(m.key)} onclick={() => resetRow(m.key)}
              aria-label="Reset {m.label} to the default" data-testid="nx-{m.key}-reset">Reset</button>
          </div>
          {#if m.key === 'other'}<p class="text-xs text-muted">Calls of any other mode, such as the echo test.</p>{/if}
          {#each sectionsOf(m.key) as sec (sec.slot)}
            <div class="space-y-3 {sec.slot ? 'border-t border-line pt-3' : ''}" role={sec.slot ? 'group' : undefined} aria-label={sec.slot ? `Timeslot TS${sec.slot}` : undefined}
              data-testid={sec.slot ? `nx-ts${sec.slot}` : undefined}>
              {#if sec.slot}<h4 class="text-sm font-semibold">TS{sec.slot}</h4>{/if}
              {#each sec.groups as g (g.label)}
                <div>
                  <p class="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted">{g.label}</p>
                  <div class="grid grid-cols-2 gap-x-3 gap-y-2 sm:grid-cols-3 lg:grid-cols-5">
                    {#each g.fields as fd (fd.key)}
                      <div>
                        <label class="block truncate text-xs" for="nx-{m.key}-{fd.key}" title="{fd.label}, such as {fd.help}">{fd.label}<span class="text-muted"> · {fd.help}</span></label>
                        <input id="nx-{m.key}-{fd.key}" class="input w-full font-mono" bind:value={f[m.key][fd.key]} placeholder={defaults[m.key][fd.key]}
                          autocomplete="off" spellcheck="false" data-testid="nx-{m.key}-{fd.key}" />
                      </div>
                    {/each}
                  </div>
                </div>
              {/each}
              {#if sec.note}<p class="text-xs text-muted">{sec.note}</p>{/if}
            </div>
          {/each}
        </div>
      {/key}
      <p class="text-xs text-muted">Reset to defaults fills every mode with the defaults (a dot marks a mode that differs); it is saved only when you press Save. Applies at once, no restart.</p>
      <SaveBar {changed} {busy} error={err} testid="nx-pages-save" ondiscard={() => { layout = savedLayout; f = nextionPagesForm(saved, savedLayout); }}>
        <button class="btn btn-accent-outline" type="button" disabled={busy} onclick={resetAll} data-testid="nx-pages-reset">Reset to defaults</button>
      </SaveBar>
    </form>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
</section>
