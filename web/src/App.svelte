<script lang="ts">
  import { app, stationSetupOpen } from './lib/store.svelte';
  import { router, navigate } from './lib/router.svelte';
  import { settingsRoute } from './lib/sysnav';
  import { pageTitle } from './lib/title';
  import { groups, defaultGroup } from './components/settings/sections';
  import Header from './components/Header.svelte';
  import HotspotBanner from './components/HotspotBanner.svelte';
  import Toasts from './components/Toasts.svelte';
  import RestartBanner from './components/RestartBanner.svelte';
  import Login from './components/Login.svelte';
  import Setup from './components/Setup.svelte';
  import NodeSetup from './components/NodeSetup.svelte';
  import Dashboard from './components/Dashboard.svelte';
  import QsoWindow from './components/QsoWindow.svelte';
  import ListenKeeper from './components/ListenKeeper.svelte';

  const settingsOpen = $derived(settingsRoute(router.path, groups.map((g) => ({ id: g.id, tabs: (g.tabs ?? []).map((t) => t.id) })), defaultGroup) !== null);

  // The one place that sets the tab title: callsign and short host name, live. Signed out, no host name is shown.
  const pageName = $derived(router.path === '/schedules' ? 'Schedules' : router.path === '/qso' ? 'QSO log' : settingsOpen ? 'Settings' : router.path === '/connections' ? 'Connections' : '');
  $effect(() => {
    if (!app.ready) return;
    document.title = app.user ? pageTitle(app.node?.callsign, app.system?.hostname, pageName) : pageTitle('');
  });

  $effect(() => {
    if (!app.ready) return;
    if (app.setupNeeded) { if (router.path !== '/setup') navigate('/setup'); }
    else if (!app.user) { if (router.path !== '/login') navigate('/login'); }
    else if (router.path === '/login' || router.path === '/setup') navigate('/');
  });
</script>

<HotspotBanner />
{#if !app.ready}
  <div class="grid min-h-dvh place-items-center text-sm text-muted" role="status">Loading…</div>
{:else if app.setupNeeded}
  <Setup />
{:else if !app.user}
  <Login />
{:else if stationSetupOpen()}
  <Header />
  <main class="mx-auto max-w-[1100px] px-3 py-2 sm:px-4"><NodeSetup /></main>
{:else}
  <Header />
  <main class="mx-auto max-w-[1100px] px-3 py-2 sm:px-4">
    {#if router.path === '/schedules'}{#await import('./components/Schedules.svelte') then m}<m.default />{/await}
    {:else if router.path === '/qso'}{#await import('./components/QsoLog.svelte') then m}<m.default />{/await}
    {:else if settingsOpen}{#await import('./components/settings/SettingsShell.svelte') then m}<m.default />{/await}
    {:else if router.path === '/connections'}{#await import('./components/Connections.svelte') then m}<m.default />{/await}
    {:else}<Dashboard />{/if}
  </main>
{/if}
{#if app.user && !app.setupNeeded}<QsoWindow /><ListenKeeper />{/if}
<Toasts />
<RestartBanner />
