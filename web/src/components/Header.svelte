<script lang="ts">
  import { app, logout } from '../lib/store.svelte';
  import { router, navigate } from '../lib/router.svelte';
  import { isSettingsPath } from '../lib/sysnav';
  import { theme, themeLabel, toggleTheme } from '../lib/theme.svelte';
  import { clickOutside } from '../lib/outsideclick';
  import ListenButton from './ListenButton.svelte';
  import Logo from './Logo.svelte';
  import Sun from '@lucide/svelte/icons/sun';
  import Moon from '@lucide/svelte/icons/moon';
  import Wifi from '@lucide/svelte/icons/wifi';
  import WifiOff from '@lucide/svelte/icons/wifi-off';
  import User from '@lucide/svelte/icons/user';
  import LogOut from '@lucide/svelte/icons/log-out';
  import MenuIcon from '@lucide/svelte/icons/menu';
  import X from '@lucide/svelte/icons/x';
  import MapIcon from '@lucide/svelte/icons/map';
  import CalendarClock from '@lucide/svelte/icons/calendar-clock';
  import NotebookPen from '@lucide/svelte/icons/notebook-pen';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import { fade, fly } from 'svelte/transition';
  import NowCalling from './NowCalling.svelte';

  // The map is a display of its own: it opens in a new tab, and this one stays as it is.
  const tab = (path: string) => (path === '/map' ? { target: '_blank', rel: 'noopener' } : {});
  const ambeOnly = $derived(!!app.node?.ambeOnly);
  const nav = $derived((ambeOnly ? [['/', 'AMBE server'], ['/settings', 'Settings']] : [['/', 'Dashboard'], ['/map', 'Map'], ['/schedules', 'Schedules'], ['/qso', 'QSO log'], ['/settings', 'Settings']]) as [string, string][]);
  // Counts only (SSE "updates"); security updates or a reboot use the warn color.
  const updCount = $derived((app.updates.nodespot || (app.system?.updateAvailable ?? false) ? 1 : 0) + app.updates.os);
  const updWarn = $derived(app.updates.security > 0 || app.updates.reboot);
  const updTitle = $derived([app.updates.nodespot || app.system?.updateAvailable ? 'nodespot update' : '', app.updates.os ? `${app.updates.os} system package${app.updates.os === 1 ? '' : 's'}${app.updates.security ? ` (${app.updates.security} security)` : ''}` : '', app.updates.reboot ? 'reboot required' : ''].filter(Boolean).join(', '));
  let menu = $state(false);
  // The desktop row only fits from the lg breakpoint (64rem) up. Below it the header is a row of named buttons, one per page, then Listen and More (the panel with
  // the account, the theme and sign out). An AMBE server has two pages: it keeps the name, the connection and a menu button that opens the same panel.
  const LG = '(min-width: 64rem)';
  let wide = $state(matchMedia(LG).matches);
  const buttons = $derived(!wide && !ambeOnly);
  const pages: [string, string, typeof MapIcon | typeof Logo][] = [['/', 'Home', Logo], ['/map', 'Map', MapIcon], ['/schedules', 'Schedules', CalendarClock], ['/qso', 'Log', NotebookPen], ['/settings', 'Settings', SettingsIcon]];
  let open = $state(false);
  let menuBtn: HTMLButtonElement | undefined = $state();
  const showDot = $derived(updCount > 0 || app.updates.reboot);
  const pageName = $derived(isSettingsPath(router.path) ? 'Settings' : (nav.find(([p]) => p === router.path)?.[1] ?? ''));
  const dur = () => (matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 150);
  const inSettings = $derived(isSettingsPath(router.path));
  // The Settings item is lit on every settings route.
  const isHere = (path: string) => (path === '/settings' ? inSettings : router.path === path);
  $effect(() => { void router.path; open = false; });
  $effect(() => {
    const mq = matchMedia(LG);
    const f = () => { wide = mq.matches; if (wide) open = false; };
    mq.addEventListener('change', f);
    return () => mq.removeEventListener('change', f);
  });
  $effect(() => {
    if (!open) return;
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => { document.body.style.overflow = prev; };
  });
  function onKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return;
    menu = false;
    if (open) { open = false; menuBtn?.focus(); }
  }
  const connLabel = $derived({ live: 'Live', connecting: 'Connecting…', reconnecting: 'Reconnecting…', offline: 'Offline' }[app.conn]);
  // The button row has no "Live" badge: a lost connection gets a line of its own, after a second, so a page load does not flash it.
  let lost = $state(false);
  $effect(() => {
    if (app.conn === 'live') { lost = false; return; }
    const t = setTimeout(() => (lost = true), 1000);
    return () => clearTimeout(t);
  });
  // A button is as wide as its name plus an equal share of what is left, so "Schedules" fits on a small phone.
  const cell = 'relative flex h-12 min-w-0 flex-auto flex-col items-center justify-center gap-1 rounded text-[10px] font-semibold leading-3 max-[375px]:text-[9px]';
</script>

<svelte:window onclick={(e) => { if (menu && clickOutside(e, (t) => !(t as HTMLElement).closest?.('[data-usermenu]'))) menu = false; }} onkeydown={onKey} />

{#if open}
  <div class="fixed inset-0 z-20 cursor-pointer bg-black/50 lg:hidden" aria-hidden="true" onclick={() => (open = false)} transition:fade={{ duration: dur() }}></div>
{/if}

<header class="sticky top-0 z-30 border-b border-line bg-surface/90 backdrop-blur">
  <div class="relative">
  {#if buttons}
  <div class="mx-auto flex max-w-[40rem] gap-0.5 px-1.5 py-1" data-testid="header-buttons">
    <nav class="flex min-w-0 flex-[5_1_auto] gap-0.5" aria-label="Main">
      {#each pages as [path, label, Icon] (path)}
        <a href={'#' + path} {...tab(path)} aria-current={isHere(path) ? 'page' : undefined} class="{cell} {isHere(path) ? 'bg-surface-2 text-accent' : 'text-muted hover:text-fg'}"><Icon size={20} class={path === '/' ? 'text-accent' : ''} />{label}</a>
      {/each}
    </nav>
    <span class="mx-0.5 my-2 w-px shrink-0 bg-line" aria-hidden="true"></span>
    <div class="flex min-w-0 flex-[2_1_auto] gap-0.5">
      <ListenButton cls={cell} />
      <button bind:this={menuBtn} class="{cell} {open ? 'bg-surface-2 text-fg' : 'text-muted hover:text-fg'}" aria-expanded={open} aria-controls="mobile-menu" aria-describedby={showDot ? 'menu-dot-desc' : undefined} onclick={() => (open = !open)}>
        <span class="relative">{#if open}<X size={20} />{:else}<MenuIcon size={20} />{/if}{#if showDot}<span class="absolute -right-1.5 -top-1 size-2.5 rounded-full ring-2 ring-surface {updWarn ? 'bg-warn' : 'bg-accent'}" aria-hidden="true"></span>{/if}</span>More
      </button>
      {#if showDot}<span id="menu-dot-desc" class="sr-only">{updTitle}</span>{/if}
    </div>
  </div>
  <div role="status">{#if lost && app.conn !== 'live'}<p class="flex items-center justify-center gap-1.5 border-t border-line py-1 text-xs font-medium text-warn" data-testid="conn-lost"><WifiOff size={13} />{connLabel}</p>{/if}</div>
  {:else}
  <div class="mx-auto flex max-w-[1100px] items-center gap-2 px-3 py-1 sm:px-4 lg:gap-3">
    <!-- The name and the page name sit on one baseline (items-baseline), whatever the font's metrics; the logo is centred on the name. -->
    <div class="flex min-w-0 flex-1 items-baseline gap-2 lg:flex-none">
      <a href="#/" class="flex shrink-0 items-baseline gap-1.5 font-bold tracking-tight"><Logo size={20} class="self-center text-accent" /><span class="text-base">nodespot</span></a>
      <span class="min-w-0 flex-1 truncate text-sm font-medium text-muted lg:hidden" data-pagename>{pageName}</span>
    </div>
    <nav class="-my-1 hidden items-stretch gap-0.5 self-stretch lg:flex" aria-label="Main">
      {#each nav as [path, label]}
        {@const here = isHere(path)}
        <a href={'#' + path} {...tab(path)} aria-current={here ? 'page' : undefined}
          class="relative flex items-center px-2.5 text-sm font-semibold {here ? 'text-accent' : 'text-muted hover:text-fg'}">{label}{#if here}<span class="absolute inset-x-1 bottom-1 h-0.5 rounded-full bg-accent" aria-hidden="true"></span>{/if}</a>
      {/each}
    </nav>
    <div class="flex items-center gap-1.5 lg:ml-auto">
      {#if (updCount > 0 || app.updates.reboot) && !app.updating}
        <a href="#/settings/system/updates" class="badge hidden lg:inline-flex {updWarn ? 'text-warn' : 'text-accent'}" title={updTitle}>{app.updates.reboot && updCount === 0 ? 'Reboot needed' : `${updCount} update${updCount === 1 ? '' : 's'}`}</a>
      {/if}
      <span class="badge {app.conn === 'live' ? 'text-ok' : 'text-warn'}" role="status" aria-label="Connection: {connLabel}">
        {#if app.conn === 'live'}<Wifi size={13} />{:else}<WifiOff size={13} />{/if}{connLabel}
      </span>
      {#if !ambeOnly}<ListenButton />{/if}
      <button class="btn btn-sm btn-icon hidden lg:inline-flex" onclick={toggleTheme} aria-label={themeLabel()} title={themeLabel()}>
        {#if theme.value === 'dark'}<Moon size={16} />{:else}<Sun size={16} />{/if}
      </button>
      <div class="relative hidden lg:block" data-usermenu>
        <button class="btn btn-sm" aria-haspopup="menu" aria-expanded={menu} onclick={() => (menu = !menu)}>
          <User size={15} /><span>{app.user?.username}</span>
        </button>
        {#if menu}
          <div role="menu" class="absolute right-0 mt-1 w-48 rounded border border-line bg-surface p-1 shadow-md">
            <div class="px-3 py-1.5 text-xs text-muted">{app.user?.username}</div>
            <button role="menuitem" class="btn w-full justify-start border-transparent" onclick={() => { menu = false; navigate('/settings/system/account'); }}>Account</button>
            <button role="menuitem" class="btn w-full justify-start border-transparent" onclick={() => { menu = false; navigate('/settings/system/account?find=About'); }}>About</button>
            <button role="menuitem" class="btn w-full justify-start border-transparent" onclick={logout}><LogOut size={15} />Sign out</button>
          </div>
        {/if}
      </div>
      <button bind:this={menuBtn} class="btn relative -mr-1 size-11 shrink-0 px-0 lg:hidden" aria-label="Menu" aria-expanded={open} aria-controls="mobile-menu" aria-describedby={showDot ? 'menu-dot-desc' : undefined} onclick={() => (open = !open)}>
        {#if open}<X size={20} />{:else}<MenuIcon size={20} />{/if}
        {#if showDot}<span class="absolute right-1.5 top-1.5 size-2.5 rounded-full ring-2 ring-surface {updWarn ? 'bg-warn' : 'bg-accent'}" aria-hidden="true"></span>{/if}
      </button>
      {#if showDot}<span id="menu-dot-desc" class="sr-only">{updTitle}</span>{/if}
    </div>
  </div>
  {/if}
  {#if open}
    {@const item = (here: boolean) => `flex min-h-11 w-full items-center justify-between gap-2 rounded px-3 text-left text-sm font-medium ${here ? 'bg-surface-2 text-accent' : 'text-muted hover:bg-surface-2 hover:text-fg'}`}
    <div id="mobile-menu" class="absolute inset-x-0 top-full z-10 max-h-[calc(100dvh-3.5rem)] overflow-y-auto overscroll-contain border-b border-line bg-surface shadow-md lg:hidden" transition:fly={{ y: -8, duration: dur() }}>
      <div class="mx-auto max-w-[1100px] px-3 py-2 sm:px-4">
        <nav class="sm:ml-auto sm:max-w-xs" aria-label={buttons ? 'More' : 'Main'}>
          {#if (updCount > 0 || app.updates.reboot) && !app.updating}
            <a href="#/settings/system/updates" onclick={() => (open = false)} class="badge mb-1 min-h-11 w-full justify-center rounded-md text-sm {updWarn ? 'text-warn' : 'text-accent'}" title={updTitle}>{app.updates.reboot && updCount === 0 ? 'Reboot needed' : `${updCount} update${updCount === 1 ? '' : 's'}`}</a>
          {/if}
          {#if !buttons}{#each nav as [path, label]}
            <a href={'#' + path} {...tab(path)} onclick={() => (open = false)} aria-current={isHere(path) ? 'page' : undefined} class={item(isHere(path))}>{label}</a>
          {/each}{/if}
          <div class={buttons ? '' : 'mt-2 border-t border-line pt-2'}>
            <a href="#/settings/system/account" onclick={() => (open = false)} aria-current={router.path === '/settings/system/account' ? 'page' : undefined} class={item(router.path === '/settings/system/account')}>Account</a>
            <a href="#/settings/system/account?find=About" onclick={() => (open = false)} class={item(false)}>About</a>
          </div>
        </nav>
        <div class="mt-2 border-t border-line pt-2 sm:ml-auto sm:max-w-xs">
          <button class={item(false)} onclick={toggleTheme} aria-label={themeLabel()}>
            <span class="flex items-center gap-2">{#if theme.value === 'dark'}<Moon size={16} />{:else}<Sun size={16} />{/if}Theme</span>
            <span class="text-xs capitalize">{theme.value}</span>
          </button>
          <p class="flex min-h-11 items-center gap-2 px-3 text-xs text-muted"><User size={15} />{app.user?.username}</p>
          <button class={item(false)} onclick={logout}><span class="flex items-center gap-2"><LogOut size={16} />Sign out</span></button>
        </div>
      </div>
    </div>
  {/if}
  </div>
  {#if app.user && !ambeOnly}<NowCalling />{/if}
</header>
