<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import type { Component } from 'svelte';
  import Radio from '@lucide/svelte/icons/radio';
  import RadioTower from '@lucide/svelte/icons/radio-tower';
  import AudioLines from '@lucide/svelte/icons/audio-lines';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import Network from '@lucide/svelte/icons/network';
  import Server from '@lucide/svelte/icons/server';
  import Search from '@lucide/svelte/icons/search';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import { api } from '../../lib/api';
  import { router, navigate } from '../../lib/router.svelte';
  import { app } from '../../lib/store.svelte';
  import { settingsRoute } from '../../lib/sysnav';
  import { listRows } from '../../lib/hostlists';
  import { dirtyCount, pageDirty, unitDirty } from '../../lib/settingsdirty.svelte';
  import { searchSettings } from '../../lib/settingsearch';
  import { findSetting } from '../../lib/settingsfind';
  import { channelValue, displayValue, interfaceValue } from '../../lib/settingsvalues';
  import type { Station } from '../../lib/types';
  import { groupsFor, defaultGroupFor, units } from './sections';
  import SettingsUnit from './SettingsUnit.svelte';

  const icons: Record<string, Component<any>> = { station: RadioTower, radio: Radio, vocoders: AudioLines, sound: Volume2, network: Network, system: Server };

  const ambeOnly = $derived(!!app.node?.ambeOnly);
  const groups = $derived(groupsFor(ambeOnly)), defaultGroup = $derived(defaultGroupFor(ambeOnly));

  const route = $derived(settingsRoute(router.path, groups.map((g) => ({ id: g.id, tabs: g.tabs.map((t) => t.id) })), defaultGroup) ?? { group: defaultGroup, tab: null });
  const grp = $derived(groups.find((g) => g.id === route.group) ?? groups[0]);
  const page = $derived(grp.tabs.find((t) => t.id === route.tab) ?? grp.tabs[0]);
  // On a phone "#/settings" is the list of pages, and a page is on its own; from md up both are side by side.
  const listOnly = $derived(/^\/settings\/?$/.test(router.path));
  // A page left with unsaved changes stays loaded, hidden, so they are still there on the way back.
  const here = $derived(new Set(groups.flatMap((g) => g.tabs.flatMap((t) => t.units))));
  const shown = $derived(units.filter((u) => here.has(u) && (page.units.includes(u) || unitDirty(u.key))));

  let station = $state<Station | null>(null), lists = $state(''), lookup = $state('');
  $effect(() => {
    void page.id; void dirtyCount();
    if (ambeOnly) return; // no node: no station
    untrack(() => { api.station().then((s) => { station = s; }, () => {}); });
  });
  onMount(() => {
    api.hostListsStatus().then((s) => { const n = listRows(s).filter((r) => r.count > 0).length; lists = n ? n + ' ready' : ''; }, () => {});
  });
  $effect(() => {
    void page.id;
    api.userList().then((s) => { lookup = s.enabled ? 'On' : 'Off'; }, () => {});
  });
  const updCount = $derived((app.updates.nodespot || (app.system?.updateAvailable ?? false) ? 1 : 0) + app.updates.os);
  const updWarn = $derived(app.updates.security > 0 || app.updates.reboot);
  const updText = $derived(app.updates.reboot && !updCount ? 'Reboot needed' : updCount ? `${updCount} new` : '');
  const values = $derived<Record<string, string>>(ambeOnly ? { 'system/overview': app.system?.hostname ?? '', 'system/updates': updText } : {
    'station/callsign': app.node?.callsign ?? '',
    'station/lookup': lookup,
    'station/hostlists': lists,
    'radio/interface': interfaceValue(station, app.node),
    'radio/channel': channelValue(station, app.node),
    'radio/display': displayValue(station),
    'vocoders/vocoders': app.node?.vocoder?.none ? 'None' : app.node?.vocoder?.down ? 'Not working' : '',
    'sound/mic': app.pttOn ? 'PTT on' : 'Off',
    'system/overview': app.system?.hostname ?? '',
    'system/updates': updText,
  });

  let q = $state(''), missing = $state(''), root = $state<HTMLElement>();
  const hits = $derived(searchSettings(q, ambeOnly));
  const name = (path: string) => { const [g, t] = path.split('/'), gr = groups.find((x) => x.id === g); const tab = gr?.tabs.find((x) => x.id === t)?.label; return tab === gr?.label ? `${tab}` : `${gr?.label} › ${tab}`; };
  const href = (h: { page: string; label: string }) => '/settings/' + h.page + '?find=' + encodeURIComponent(h.label);
  function openFirst(e: Event) { e.preventDefault(); if (hits.length) { location.hash = href(hits[0]); q = ''; } }

  $effect(() => {
    const want = new URLSearchParams(router.query).get('find');
    void page.id;
    if (!want || !root) return;
    missing = '';
    const at = root;
    return untrack(() => findSetting(at, want, (found) => {
      if (!found) missing = want;
      // Without the query the same search can be opened again, and a reload does not jump.
      history.replaceState(history.state, '', '#' + router.path);
      router.query = '';
    }));
  });
  // On a low screen the sidebar scrolls by itself: the open page's name is kept in view.
  let side = $state<HTMLElement | null>(null);
  $effect(() => {
    void page.id;
    const a = side?.querySelector<HTMLElement>('[aria-current=page]');
    if (!side || !a) return;
    const s = side.getBoundingClientRect(), r = a.getBoundingClientRect();
    if (r.bottom > s.bottom) side.scrollTop += r.bottom - s.bottom + 8; else if (r.top < s.top) side.scrollTop -= s.top - r.top + 8;
  });
  // Another page starts at its top, unless the link names a place on it.
  let last = '';
  $effect(() => {
    const p = listOnly ? '' : grp.id + '/' + page.id;
    untrack(() => {
      if (last !== p && !router.query) { missing = ''; window.scrollTo(0, 0); }
      last = p;
    });
  });
</script>

<div class="settings md:grid md:grid-cols-[15rem_minmax(0,1fr)] md:items-start md:gap-6">
  <div bind:this={side} class="md:sticky md:top-16 md:max-h-[calc(100dvh-5rem)] md:overflow-y-auto md:pb-2 {listOnly ? '' : 'max-md:hidden'}">
    <form class="relative p-0.5" role="search" onsubmit={openFirst}>
      <Search size={15} class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted" />
      <input class="input !pl-8" type="search" placeholder="Find a setting" aria-label="Find a setting" autocomplete="off" bind:value={q} onkeydown={(e) => { if (e.key === 'Escape') q = ''; }} data-testid="settings-search" />
    </form>
    {#if q.trim()}
      <ul class="mt-2 space-y-0.5" aria-label="Settings found" data-testid="settings-hits">
        {#each hits as h (h.page + h.label)}
          <li><a class="block rounded px-2.5 py-1.5 hover:bg-surface-2 pointer-coarse:py-2.5" href={'#' + href(h)} onclick={() => { q = ''; }}>
            <span class="block text-sm font-medium">{h.label}</span><span class="block text-xs text-muted">{name(h.page)}</span>
          </a></li>
        {:else}<li class="px-2.5 py-1.5 text-sm text-muted" role="status">No setting found.</li>{/each}
      </ul>
    {:else}
      <nav aria-label="Settings pages">
        {#each groups as g (g.id)}
          {@const Icon = icons[g.id]}
          <!-- A group with one page of the same name is one line, with the group's icon. -->
          {@const single = g.tabs.length === 1 && g.tabs[0].label === g.label}
          {#if !single}<h2 class="mt-3 flex items-center gap-2 px-2.5 pb-0.5 text-[13px] font-semibold"><Icon size={15} />{g.label}</h2>{/if}
          <ul class="{single ? 'mt-3' : ''} max-md:divide-y max-md:divide-line max-md:rounded-md max-md:border max-md:border-line max-md:bg-surface">
            {#each g.tabs as t (t.id)}
              {@const on = g.id === grp.id && t.id === page.id}
              {@const dirty = pageDirty(t.id, t.units.map((u) => u.key))}
              {@const value = values[g.id + '/' + t.id]}
              <li><a href={'#/settings/' + g.id + '/' + t.id} aria-current={on && !listOnly ? 'page' : undefined}
                class="flex min-h-[1.8rem] items-center gap-2 rounded px-2.5 py-0.5 text-sm pointer-coarse:min-h-11 {on ? 'md:bg-surface-2 md:font-semibold md:shadow-[inset_3px_0_0_var(--accent)]' : 'hover:bg-surface-2'}">
                {#if single}<span class="flex shrink-0 items-center gap-2 text-[13px] font-semibold"><Icon size={15} />{t.label}</span>{:else}<span class="shrink-0">{t.label}</span>{/if}
                {#if dirty}<span class="ml-auto text-xs font-medium text-warn">Not saved</span>
                {:else if value}<span class="ml-auto truncate text-xs {(t.id === 'updates' && updWarn) || (t.id === 'vocoders' && !app.node?.vocoder?.noVocoder) ? 'font-medium text-warn' : 'font-normal text-muted'}" title={value}>{value}</span>{/if}
                <ChevronRight size={15} class="shrink-0 text-muted md:hidden {dirty || value ? '' : 'ml-auto'}" />
              </a></li>
            {/each}
          </ul>
        {/each}
      </nav>
    {/if}
  </div>

  <section class="min-w-0 space-y-4 {listOnly ? 'max-md:hidden' : ''}" aria-label="{grp.label}, {page.label}" bind:this={root}>
    <div>
      <button type="button" class="-ml-1 inline-flex min-h-11 items-center gap-1 text-sm font-medium text-accent md:hidden" onclick={() => navigate('/settings')}><ChevronLeft size={16} />Settings</button>
      <h2 class="text-xl font-semibold" data-testid="settings-title">{page.label}</h2>
      {#if missing}<p class="mt-1 text-sm text-warn" role="status">“{missing}” is not shown with the present radio and settings.</p>{/if}
    </div>
    {#each shown as u (u.key)}
      <SettingsUnit unit={u} part={page.units.includes(u) ? page.id : ''} />
    {/each}
  </section>
</div>
