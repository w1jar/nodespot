<script lang="ts">
  import { app, logout } from '../lib/store.svelte';
  import { router, navigate } from '../lib/router.svelte';
  import { isSettingsPath } from '../lib/sysnav';
  import { theme, cycleTheme } from '../lib/theme.svelte';
  import { auto, setArmPtt, setAuto } from '../lib/listen.svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import { clickOutside } from '../lib/outsideclick';
  import Headphones from '@lucide/svelte/icons/headphones';
  import Mic from '@lucide/svelte/icons/mic';
  import Logo from './Logo.svelte';
  import Sun from '@lucide/svelte/icons/sun';
  import Moon from '@lucide/svelte/icons/moon';
  import Monitor from '@lucide/svelte/icons/monitor';
  import Wifi from '@lucide/svelte/icons/wifi';
  import WifiOff from '@lucide/svelte/icons/wifi-off';
  import User from '@lucide/svelte/icons/user';
  import LogOut from '@lucide/svelte/icons/log-out';
  import MenuIcon from '@lucide/svelte/icons/menu';
  import X from '@lucide/svelte/icons/x';
  import { fade, fly } from 'svelte/transition';
  import NowCalling from './NowCalling.svelte';

  // The map is a display of its own: it opens in a new tab, and this one stays as it is.
  const tab = (path: string) => (path === '/map' ? { target: '_blank', rel: 'noopener' } : {});
  const nav = $derived([['/', 'Dashboard'], ['/map', 'Map'], ['/schedules', 'Schedules'], ['/qso', 'QSO log'], ['/settings', 'Settings']] as [string, string][]);
  // Counts only (SSE "updates"); security updates or a reboot use the warn color.
  const updCount = $derived((app.updates.nodespot || (app.system?.updateAvailable ?? false) ? 1 : 0) + app.updates.os);
  const updWarn = $derived(app.updates.security > 0 || app.updates.reboot);
  const updTitle = $derived([app.updates.nodespot || app.system?.updateAvailable ? 'nodespot update' : '', app.updates.os ? `${app.updates.os} system package${app.updates.os === 1 ? '' : 's'}${app.updates.security ? ` (${app.updates.security} security)` : ''}` : '', app.updates.reboot ? 'reboot required' : ''].filter(Boolean).join(', '));
  let menu = $state(false);
  // Phone menu: the tab row only fits from the xl breakpoint (80rem) up, so below it the tabs live in a panel.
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
    const mq = matchMedia('(min-width: 80rem)');
    const f = () => { if (mq.matches) open = false; };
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
  const nextTheme = $derived(theme.value === 'dark' ? 'light' : theme.value === 'light' ? 'system' : 'dark');
  const autoLabel = $derived(`Auto Listen: ${auto.on ? 'on' : 'off'}. Keeps listening while you change reflector or mode.`);
  const armShown = $derived(app.pttOn); // PTT stays the Settings > Station switch's call; always shown then, so the header does not shift
  const armOff = $derived(!auto.on); // disabled until Auto Listen is on
  const armLabel = $derived(armOff ? 'Arm PTT: turn on Auto Listen to arm push-to-talk.' : `Arm PTT: ${auto.ptt ? 'on' : 'off'}. Lets the push-to-talk buttons work while Auto Listen follows the tiles.`);
  const themeLabel = $derived(`Theme: ${theme.value}. Switch to ${nextTheme}.`);
</script>

<svelte:window onclick={(e) => { if (menu && clickOutside(e, (t) => !(t as HTMLElement).closest?.('[data-usermenu]'))) menu = false; }} onkeydown={onKey} />

{#if open}
  <div class="fixed inset-0 z-20 cursor-pointer bg-black/50 xl:hidden" aria-hidden="true" onclick={() => (open = false)} transition:fade={{ duration: dur() }}></div>
{/if}

<header class="sticky top-0 z-30 border-b border-line bg-surface/90 backdrop-blur">
  <div class="relative">
  <div class="mx-auto flex max-w-[1100px] items-center gap-2 px-3 py-1 sm:px-4 xl:gap-3">
    <!-- The name and the page name sit on one baseline (items-baseline), whatever the font's metrics; the logo is centred on the name. -->
    <div class="flex min-w-0 flex-1 items-baseline gap-2 xl:flex-none">
      <a href="#/" class="flex shrink-0 items-baseline gap-1.5 font-bold tracking-tight"><Logo size={20} class="self-center text-accent" /><span class="text-base">nodespot</span></a>
      <span class="min-w-0 flex-1 truncate text-sm font-medium text-muted xl:hidden" data-pagename>{pageName}</span>
    </div>
    <nav class="-my-1 hidden items-stretch gap-0.5 self-stretch xl:flex" aria-label="Main">
      {#each nav as [path, label]}
        {@const here = isHere(path)}
        <a href={'#' + path} {...tab(path)} aria-current={here ? 'page' : undefined}
          class="relative flex items-center px-2.5 text-sm font-semibold {here ? 'text-accent' : 'text-muted hover:text-fg'}">{label}{#if here}<span class="absolute inset-x-1 bottom-1 h-0.5 rounded-full bg-accent" aria-hidden="true"></span>{/if}</a>
      {/each}
    </nav>
    <div class="flex items-center gap-1.5 xl:ml-auto">
      {#if (updCount > 0 || app.updates.reboot) && !app.updating}
        <a href="#/settings/system/updates" class="badge hidden xl:inline-flex {updWarn ? 'text-warn' : 'text-accent'}" title={updTitle}>{app.updates.reboot && updCount === 0 ? 'Reboot needed' : `${updCount} update${updCount === 1 ? '' : 's'}`}</a>
      {/if}
      <span class="badge {app.conn === 'live' ? 'text-ok' : 'text-warn'}" role="status" aria-label="Connection: {connLabel}">
        {#if app.conn === 'live'}<Wifi size={13} />{:else}<WifiOff size={13} />{/if}{connLabel}
      </span>
      <button class="btn btn-sm btn-icon hidden xl:inline-flex {auto.on ? 'btn-primary' : ''}" onclick={(e) => { setAuto(!auto.on); releaseAfterPointer(e); }} aria-pressed={auto.on} aria-label="Auto Listen" title={autoLabel} data-testid="header-auto">
        <Headphones size={16} />
      </button>
      {#if armShown}
        <button class="btn btn-sm btn-icon hidden xl:inline-flex {auto.ptt && !armOff ? 'btn-bad' : ''}" disabled={armOff} onclick={(e) => { setArmPtt(!auto.ptt); releaseAfterPointer(e); }} aria-pressed={auto.ptt && !armOff} aria-label="Arm PTT" title={armLabel} data-testid="header-arm">
          <Mic size={16} />
        </button>
      {/if}
      <button class="btn btn-sm btn-icon hidden xl:inline-flex" onclick={cycleTheme} aria-label={themeLabel} title={themeLabel}>
        {#if theme.value === 'dark'}<Moon size={16} />{:else if theme.value === 'light'}<Sun size={16} />{:else}<Monitor size={16} />{/if}
      </button>
      <div class="relative hidden xl:block" data-usermenu>
        <button class="btn btn-sm" aria-haspopup="menu" aria-expanded={menu} onclick={() => (menu = !menu)}>
          <User size={15} /><span>{app.user?.username}</span>
        </button>
        {#if menu}
          <div role="menu" class="absolute right-0 mt-1 w-48 rounded border border-line bg-surface p-1 shadow-md">
            <div class="px-3 py-1.5 text-xs text-muted">{app.user?.username}</div>
            <button role="menuitem" class="btn w-full justify-start border-transparent" onclick={() => { menu = false; navigate('/settings/account'); }}>Account</button>
            <button role="menuitem" class="btn w-full justify-start border-transparent" onclick={() => { menu = false; navigate('/settings/about'); }}>About</button>
            <button role="menuitem" class="btn w-full justify-start border-transparent" onclick={logout}><LogOut size={15} />Sign out</button>
          </div>
        {/if}
      </div>
      <button bind:this={menuBtn} class="btn relative -mr-1 size-11 shrink-0 px-0 xl:hidden" aria-label="Menu" aria-expanded={open} aria-controls="mobile-menu" aria-describedby={showDot ? 'menu-dot-desc' : undefined} onclick={() => (open = !open)}>
        {#if open}<X size={20} />{:else}<MenuIcon size={20} />{/if}
        {#if showDot}<span class="absolute right-1.5 top-1.5 size-2.5 rounded-full ring-2 ring-surface {updWarn ? 'bg-warn' : 'bg-accent'}" aria-hidden="true"></span>{/if}
      </button>
      {#if showDot}<span id="menu-dot-desc" class="sr-only">{updTitle}</span>{/if}
    </div>
  </div>
  {#if open}
    {@const item = (here: boolean) => `flex min-h-11 w-full items-center justify-between gap-2 rounded px-3 text-left text-sm font-medium ${here ? 'bg-surface-2 text-accent' : 'text-muted hover:bg-surface-2 hover:text-fg'}`}
    <div id="mobile-menu" class="absolute inset-x-0 top-full z-10 max-h-[calc(100dvh-3rem)] overflow-y-auto overscroll-contain border-b border-line bg-surface shadow-md xl:hidden" transition:fly={{ y: -8, duration: dur() }}>
      <div class="mx-auto max-w-[1100px] px-3 py-2 sm:px-4">
        <nav class="sm:ml-auto sm:max-w-xs" aria-label="Main">
          {#if (updCount > 0 || app.updates.reboot) && !app.updating}
            <a href="#/settings/system/updates" onclick={() => (open = false)} class="badge mb-1 min-h-11 w-full justify-center rounded-md text-sm {updWarn ? 'text-warn' : 'text-accent'}" title={updTitle}>{app.updates.reboot && updCount === 0 ? 'Reboot needed' : `${updCount} update${updCount === 1 ? '' : 's'}`}</a>
          {/if}
          {#each nav as [path, label]}
            <a href={'#' + path} {...tab(path)} onclick={() => (open = false)} aria-current={isHere(path) ? 'page' : undefined} class={item(isHere(path))}>{label}</a>
          {/each}
          <div class="mt-2 border-t border-line pt-2">
            <a href="#/settings/account" onclick={() => (open = false)} aria-current={router.path === '/settings/account' ? 'page' : undefined} class={item(router.path === '/settings/account')}>Account</a>
            <a href="#/settings/about" onclick={() => (open = false)} aria-current={router.path === '/settings/about' ? 'page' : undefined} class={item(router.path === '/settings/about')}>About</a>
          </div>
        </nav>
        <div class="mt-2 border-t border-line pt-2 sm:ml-auto sm:max-w-xs">
          <button class={item(false)} onclick={(e) => { setAuto(!auto.on); releaseAfterPointer(e); }} aria-pressed={auto.on} aria-label="Auto Listen" title={autoLabel} data-testid="menu-auto">
            <span class="flex items-center gap-2"><Headphones size={16} />Auto Listen</span>
            <span class="text-xs {auto.on ? 'rounded-full bg-accent px-2 py-0.5 font-medium text-accent-fg' : ''}">{auto.on ? 'On' : 'Off'}</span>
          </button>
          {#if armShown}
            <button class="{item(false)} disabled:cursor-not-allowed disabled:opacity-45" disabled={armOff} onclick={(e) => { setArmPtt(!auto.ptt); releaseAfterPointer(e); }} aria-pressed={auto.ptt && !armOff} aria-label="Arm PTT" title={armLabel} data-testid="menu-arm">
              <span class="flex items-center gap-2"><Mic size={16} />Arm PTT</span>
              <span class="text-xs {auto.ptt && !armOff ? 'rounded-full bg-danger px-2 py-0.5 font-medium text-accent-fg' : ''}">{auto.ptt && !armOff ? 'On' : 'Off'}</span>
            </button>
          {/if}
          <button class={item(false)} onclick={cycleTheme} aria-label={themeLabel}>
            <span class="flex items-center gap-2">{#if theme.value === 'dark'}<Moon size={16} />{:else if theme.value === 'light'}<Sun size={16} />{:else}<Monitor size={16} />{/if}Theme</span>
            <span class="text-xs capitalize">{theme.value}</span>
          </button>
          <p class="flex min-h-11 items-center gap-2 px-3 text-xs text-muted"><User size={15} />{app.user?.username}</p>
          <button class={item(false)} onclick={logout}><span class="flex items-center gap-2"><LogOut size={16} />Sign out</span></button>
        </div>
      </div>
    </div>
  {/if}
  </div>
  {#if app.user}<NowCalling />{/if}
</header>
