<script lang="ts">
  import { app, stationSetupOpen } from './lib/store.svelte';
  import { router, navigate } from './lib/router.svelte';
  import { settingsRoute } from './lib/sysnav';
  import { pageTitle } from './lib/title';
  import { groupsFor, defaultGroupFor } from './components/settings/sections';
  import Header from './components/Header.svelte';
  import HotspotBanner from './components/HotspotBanner.svelte';
  import Toasts from './components/Toasts.svelte';
  import RestartBanner from './components/RestartBanner.svelte';
  import Login from './components/Login.svelte';
  import FirstRun from './components/FirstRun.svelte';
  import NodeSetup from './components/NodeSetup.svelte';
  import Dashboard from './components/Dashboard.svelte';
  import UpdateBanner from './components/UpdateBanner.svelte';
  import QsoWindow from './components/QsoWindow.svelte';
  import ListenKeeper from './components/ListenKeeper.svelte';
  import ModeSettingsDialog from './components/ModeSettingsDialog.svelte';
  import ListenBar from './components/ListenBar.svelte';
  import { listen } from './lib/listen.svelte';
  import { qsoState } from './lib/qso.svelte';

  // A machine that is only an AMBE server: no dashboard, map, schedules or QSO log; the vocoders are its main page.
  const ambeOnly = $derived(!!app.node?.ambeOnly);
  const settingsOpen = $derived(settingsRoute(router.path, groupsFor(ambeOnly).map((g) => ({ id: g.id, tabs: g.tabs.map((t) => t.id) })), defaultGroupFor(ambeOnly)) !== null);

  const onMap = $derived(!ambeOnly && router.path === '/map');

  // The one place that sets the tab title: callsign and short host name, live. Signed out, no host name is shown.
  const pageName = $derived(settingsOpen ? 'Settings' : ambeOnly ? 'AMBE server' : router.path === '/schedules' ? 'Schedules' : router.path === '/qso' ? 'QSO log' : router.path === '/map' ? 'Map' : '');
  $effect(() => {
    if (!app.ready) return;
    document.title = app.user ? pageTitle(app.node?.callsign, app.system?.hostname, pageName) : pageTitle('');
  });

  $effect(() => {
    if (!app.ready || (app.firstRun && !app.user)) return;
    // '/setup' is gone; an old setup link lands on the sign-in page or the dashboard.
    if (!app.user) { if (router.path !== '/login') navigate('/login'); }
    else if (router.path === '/login' || router.path === '/setup') navigate('/');
  });
</script>

<HotspotBanner />
{#if !app.ready}
  <div class="grid min-h-dvh place-items-center text-sm text-muted" role="status">Loading…</div>
{:else if app.firstRun && !app.user}
  <FirstRun />
{:else if !app.user}
  <Login />
{:else if stationSetupOpen()}
  <Header />
  <main class="page mx-auto max-w-[1100px] px-3 pt-2 sm:px-4"><NodeSetup /></main>
{:else if onMap}
  {#await import('./components/CallerMap.svelte') then m}<m.default />{/await}
{:else}
  <Header />
  <main class="page mx-auto max-w-[1100px] px-3 pt-2 sm:px-4">
    {#if ambeOnly}
      {#if settingsOpen}{#await import('./components/settings/SettingsShell.svelte') then m}<m.default />{/await}
      {:else}{#await import('./components/settings/Vocoders.svelte') then m}<div class="space-y-3"><UpdateBanner /><m.default /></div>{/await}{/if}
    {:else if router.path === '/schedules'}{#await import('./components/Schedules.svelte') then m}<m.default />{/await}
    {:else if router.path === '/qso'}{#await import('./components/QsoLog.svelte') then m}<m.default />{/await}
    {:else if settingsOpen}{#await import('./components/settings/SettingsShell.svelte') then m}<m.default />{/await}
    {:else if !app.node}<p class="py-6 text-center text-sm text-muted" role="status">Loading…</p>
    {:else}<Dashboard />{/if}
  </main>
{/if}
<!-- The map is a display nobody types at: the QSO window stays with the pages that have the Header, until Log QSO is pressed on the map. -->
{#if app.user && !ambeOnly}{#if !onMap || qsoState.used}<QsoWindow />{/if}<ListenKeeper />{#if listen.status !== 'off'}<ListenBar />{/if}<ModeSettingsDialog />{/if}
<Toasts />
<RestartBanner />
