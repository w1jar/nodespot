// The Settings area: THE one list. Five groups, each with its pages (#/settings/<group>/<page>), as the sidebar shows them.
// A page is one or more units (components), stacked in this order. A new page is one component plus one line here; the shell does not change.
import type { Component } from 'svelte';

type Loader = () => Promise<{ default: Component<any> }>;

export interface SettingsUnit {
  /** Unique among the units. Two pages that name the same key share one component; it gets the open page's id as `part`. */
  key: string;
  /** Heading above the component, where a page stacks several and this one draws none itself. */
  title?: string;
  /** Lazy, so a page's code loads only when it is opened. */
  load: Loader;
}

export interface SettingsTab {
  /** URL part: #/settings/<group>/<id>. Lowercase letters, digits and hyphens. */
  id: string;
  label: string;
  units: SettingsUnit[];
}

export interface SettingsGroup {
  /** URL part: #/settings/<id>. */
  id: string;
  label: string;
  /** The first page opens when the URL names none. */
  tabs: SettingsTab[];
}

// The AMBE card: on a node under Radio, on a machine that is only an AMBE server a group of its own (groupsFor).
const ambe: SettingsUnit = { key: 'ambe', load: () => import('./AmbeCard.svelte') };

// Interface and Channel are one saved form (one save writes the whole radio setup), so they are one component.
const radioTune: SettingsUnit = { key: 'radio-tune', load: () => import('./RadioTune.svelte') };

export const groups: SettingsGroup[] = [
  { id: 'station', label: 'Station', tabs: [
    { id: 'callsign', label: 'Callsign and ID', units: [{ key: 'station', load: () => import('./Station.svelte') }] },
    { id: 'lookup', label: 'Caller lookup', units: [{ key: 'lookup', load: () => import('./CallerLookup.svelte') }] },
    { id: 'hostlists', label: 'Host lists', units: [{ key: 'hostlists', load: () => import('./HostLists.svelte') }] },
  ] },
  { id: 'radio', label: 'Radio', tabs: [
    { id: 'interface', label: 'Interface', units: [radioTune, ambe] },
    { id: 'channel', label: 'Channel', units: [radioTune] },
    { id: 'timing', label: 'Timing', units: [{ key: 'timing', load: () => import('./RadioTimers.svelte') }] },
    { id: 'dial-plan', label: 'Dial plan', units: [{ key: 'dial-plan', load: () => import('./DialPlanCard.svelte') }] },
    { id: 'display', label: 'Display', units: [{ key: 'display', load: () => import('./DisplayTune.svelte') }] },
  ] },
  { id: 'sound', label: 'Sound', tabs: [
    { id: 'levels', label: 'Levels', units: [
      { key: 'levels', load: () => import('./AudioTune.svelte') },
      { key: 'audio-advanced', load: () => import('./AudioAdvanced.svelte') },
    ] },
    { id: 'mic', label: 'Browser mic and PTT', units: [{ key: 'mic', load: () => import('./MicPtt.svelte') }] },
  ] },
  { id: 'network', label: 'Network', tabs: [
    { id: 'connection', label: 'Connection', units: [{ key: 'network', load: () => import('./Network.svelte') }] },
    { id: 'wifi', label: 'WiFi', units: [{ key: 'wifi', load: () => import('./Wifi.svelte') }] },
    { id: 'web', label: 'Web page', units: [
      { key: 'web-port', load: () => import('./WebPort.svelte') },
      { key: 'https', title: 'Secure page (HTTPS)', load: () => import('./Https.svelte') },
    ] },
  ] },
  { id: 'system', label: 'System', tabs: [
    { id: 'overview', label: 'Overview', units: [{ key: 'overview', load: () => import('./Overview.svelte') }] },
    { id: 'updates', label: 'Updates', units: [{ key: 'updates', load: () => import('./Updates.svelte') }] },
    { id: 'backup', label: 'Backup and restore', units: [{ key: 'backup', load: () => import('../Backup.svelte') }] },
    { id: 'services', label: 'Services and logs', units: [
      { key: 'node-service', title: 'Node service', load: () => import('./NodeService.svelte') },
      { key: 'logs', load: () => import('./LogsServices.svelte') },
      { key: 'audit', title: 'Audit log', load: () => import('./AuditLog.svelte') },
    ] },
    { id: 'diagnostics', label: 'Diagnostics', units: [{ key: 'diagnostics', load: () => import('./Diagnostics.svelte') }] },
    { id: 'terminal', label: 'Terminal', units: [{ key: 'terminal', load: () => import('./Terminal.svelte') }] },
    { id: 'account', label: 'Account and about', units: [
      { key: 'account', load: () => import('./Account.svelte') },
      { key: 'about', load: () => import('./About.svelte') },
    ] },
  ] },
];

/** Every unit once, in sidebar order. */
export const units: SettingsUnit[] = [...new Map(groups.flatMap((g) => g.tabs.flatMap((t) => t.units)).map((u) => [u.key, u])).values()];

/** Where "#/settings" lands. */
export const defaultGroup = 'station';

// A machine that is only an AMBE server has no station, radio, modes or audio. The AMBE page keeps the address it has on a node, so links still work.
const ambeOnlyGroups: SettingsGroup[] = [
  { id: 'radio', label: 'AMBE', tabs: [{ id: 'interface', label: 'Encoders', units: [ambe] }] },
  ...groups.filter((g) => g.id === 'network' || g.id === 'system').map((g) => ({
    ...g, tabs: g.tabs.map((t) => ({ ...t, units: t.units.filter((u) => u.key !== 'node-service') })),
  })),
];

/** The groups this machine shows, and where "#/settings" lands on it. */
export const groupsFor = (ambeOnly: boolean): SettingsGroup[] => (ambeOnly ? ambeOnlyGroups : groups);
export const defaultGroupFor = (ambeOnly: boolean): string => (ambeOnly ? ambeOnlyGroups[0]!.id : defaultGroup);
