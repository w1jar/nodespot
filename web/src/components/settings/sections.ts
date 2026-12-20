// The Settings area: THE one list. Six groups (#/settings/<group>); a group is either a page of stacked cards or a
// set of tabs (#/settings/<group>/<tab>). A new page is one component plus one line here; the shell does not change.
import type { Component } from 'svelte';

type Loader = () => Promise<{ default: Component<any> }>;

export interface SettingsTab {
  /** URL part: #/settings/<group>/<id>. Lowercase letters, digits and hyphens. */
  id: string;
  label: string;
  /** Longer name of the page; the shell draws no heading, so the page uses it itself if it wants one. */
  title?: string;
  /** The component draws its own heading, so the shell adds none. */
  bare?: boolean;
  /** Props for the page component. */
  props?: Record<string, unknown>;
  /** Lazy, so a page's code loads only when it is opened. */
  load: Loader;
}

export interface SettingsGroup {
  /** URL part: #/settings/<id>. */
  id: string;
  label: string;
  /** Tabbed group: a tab bar, one page per tab. The first visible tab opens when the URL names none. */
  tabs?: SettingsTab[];
  /** Single-page group: these components, stacked in this order. */
  pages?: Loader[];
}

export const groups: SettingsGroup[] = [
  { id: 'station', label: 'Station', tabs: [
    { id: 'station', label: 'Station', title: 'Station', bare: true, load: () => import('./Station.svelte') },
    { id: 'radio', label: 'Radio', bare: true, load: () => import('./RadioTune.svelte') },
    { id: 'audio', label: 'Audio', bare: true, load: () => import('./AudioTune.svelte') },
    { id: 'lookup', label: 'Caller lookup', bare: true, load: () => import('./CallerLookup.svelte') },
    { id: 'hostlists', label: 'Host lists', bare: true, load: () => import('./HostLists.svelte') },
  ] },
  { id: 'display', label: 'Display', tabs: [
    { id: 'screen', label: 'Screen', bare: true, load: () => import('./DisplayCard.svelte') },
    { id: 'nextion', label: 'Nextion pages', bare: true, load: () => import('./NextionPages.svelte') },
  ] },
  { id: 'system', label: 'System', tabs: [
    { id: 'overview', label: 'Overview', title: 'Host and time', load: () => import('./Overview.svelte') },
    { id: 'updates', label: 'Updates', bare: true, load: () => import('./Updates.svelte') },
    { id: 'network', label: 'Network', load: () => import('./Network.svelte') },
    { id: 'wifi', label: 'WiFi', load: () => import('./Wifi.svelte') },
    { id: 'web-port', label: 'Web port', title: 'Web port of nodespot', load: () => import('./WebPort.svelte') },
    { id: 'https', label: 'Secure page', title: 'Secure page (HTTPS)', load: () => import('./Https.svelte') },
    { id: 'node', label: 'Node service', load: () => import('./NodeService.svelte') },
    { id: 'terminal', label: 'Terminal', load: () => import('./Terminal.svelte') },
  ] },
  { id: 'maintenance', label: 'Maintenance', tabs: [
    { id: 'backup', label: 'Backup & restore', load: () => import('../Backup.svelte') },
    { id: 'logs', label: 'Logs & services', load: () => import('./LogsServices.svelte') },
    { id: 'diagnostics', label: 'Diagnostics', load: () => import('./Diagnostics.svelte') },
    { id: 'audit', label: 'Audit log', load: () => import('./AuditLog.svelte') },
  ] },
  { id: 'about', label: 'About', pages: [() => import('./About.svelte')] },
  { id: 'account', label: 'Account', pages: [() => import('./Account.svelte')] },
];

/** Where "#/settings" lands. */
export const defaultGroup = 'station';

/** A group's tabs. */
export function visibleTabs(g: SettingsGroup): SettingsTab[] {
  return g.tabs ?? [];
}
