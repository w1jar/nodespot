import { needsModesRefresh, setModeTitles, trackModeTitles } from './modes';
import { api, probeServer, setUnauthorizedHandler } from './api';
import type { FirstRun, NowCalling, ManualAction, SchedulesSnapshot, UpdatesBadge, Favorite, Heard, ModeInfo, NodeJSON, NodeEvent, SystemInfo, User } from './types';
import { navigate } from './router.svelte';
import { applySettings } from './settings.svelte';
import { toast, toastError } from './toast.svelte';
import type { Settings } from './types';
import { loadTGIF, tgifShared } from './tgifstate.svelte';
import { RELOADED_KEY, shouldReloadForVersion } from './reload';

export const app = $state<{
  ready: boolean; user: User | null;
  /** Nobody has ever signed in to this node (GET /api/setup); only for wording. */
  setupNeeded: boolean;
  /** Sign-in is with a Linux user of the machine, else with nodespot's own account (GET /api/setup). */
  linuxLogin: boolean;
  /** ... but there is no Linux user who could (GET /api/setup). */
  nobody: boolean;
  /** A restore runs from the station setup page: keep its result up although the node now has a callsign. */
  restoreHold: boolean;
  /** Id of the server process (SSE hello); changes when the panel restarts. */
  instance: string;
  node: NodeJSON | null; modes: ModeInfo[]; heard: Heard[]; events: NodeEvent[];
  favorites: Favorite[]; schedules: SchedulesSnapshot | null; nowcalling: NowCalling | null; system: SystemInfo | null;
  conn: 'connecting' | 'live' | 'reconnecting' | 'offline'; stateAt: number; version: string; haveFavorites: boolean;
  /** Set while an nodespot update is installing; cleared when the server returns with a new version. */
  updating: { from: string; target: string } | null;
  /** Admins only: what the header badge and the Updates tab show (SSE "updates"). */
  updates: UpdatesBadge;
  /** Set while the panel or the node restarts: the page waits for the server and reloads. */
  restarting: { kind: 'nodespot' | 'reboot'; since: number } | null;
  /** This page was opened over the setup hotspot (GET /api/setup): a login typed here is not encrypted. */
  hotspot: boolean;
  /** The first start of an image is still going on (GET /api/setup). */
  firstRun: FirstRun | null;
  /** Settings > Sound: push-to-talk from the browser is on (GET /api/audio/ptt); off until read. */
  pttOn: boolean;
}>({
  ready: false, setupNeeded: false, linuxLogin: false, nobody: false, restoreHold: false, user: null, instance: '', node: null, modes: [], heard: [], events: [], favorites: [], schedules: null, nowcalling: null, system: null,
  conn: 'offline', stateAt: Date.now(), version: '', haveFavorites: false, updating: null,
  updates: { nodespot: false, nodespotVersion: '', os: 0, security: 0, reboot: false }, restarting: null,
  hotspot: false, firstRun: null, pttOn: false,
});

/** Ticking clock (ms) so durations advance between updates. */
export const clock = $state<{ now: number }>({ now: Date.now() });
setInterval(() => { clock.now = Date.now(); }, 1000);

let es: EventSource | null = null;
let retry = 0;
let retryTimer: ReturnType<typeof setTimeout> | undefined;

let nodeEvents = 0; // counts the SSE events "node"
function setNode(n: NodeJSON) {
  app.node = n; app.stateAt = Date.now();
}
/** Takes the node's status from a request, unless an event brought one meanwhile: the answer may be the older of the two, and would stay until the next event. */
export async function readNode(get: () => Promise<NodeJSON>) {
  const before = nodeEvents, n = await get();
  if (before === nodeEvents || !app.node) setNode(n);
}

/** Re-read the Last heard rows (after a call ends) at most once a second. A pending re-read is not pushed back by later calls, so a busy node still gets one. */
let heardTimer: ReturnType<typeof setTimeout> | undefined;
export function refreshHeard(now = false) {
  // The whole log (HeardMax, 200), so the Active mode filter still fills the list when background modes are busy.
  const go = () => { heardTimer = undefined; api.heard(200).then((h) => { app.heard = h ?? []; }).catch(() => {}); };
  if (now) { clearTimeout(heardTimer); go(); } else if (!heardTimer) heardTimer = setTimeout(go, 800);
}
/** The newest finished call of Now calling's recent list: when it changes, a call ended and the node's log has a new row. */
let lastRecent = '';
/** The mode list with its settings. */
export async function refreshModes() { const l = (await api.modes()) ?? []; setModeTitles(l); app.modes = l; }
trackModeTitles(() => { void app.modes; });
export async function refreshNode() { await readNode(api.node); }

/**
 * The panel or the node restarts. Poll the session until the server answers
 * with a different instance id (or answers again after having been down), then
 * reload (this also loads a new UI after an upgrade). A reboot is retried for
 * as long as it takes; a panel restart gives up after a minute.
 */
/**
 * `before` is the server instance captured BEFORE the restart request was sent:
 * the panel can restart (and the event stream reconnect with the new instance)
 * before that request even returns.
 */
export function awaitRestart(kind: 'nodespot' | 'reboot', before: string = app.instance) {
  if (app.restarting) return;
  const since = Date.now();
  app.restarting = { kind, since };
  restartFrom = before;
  let sawDown = false;
  const tick = async () => {
    if (!app.restarting) return;
    try {
      const r = await probeServer(4000);
      if (r.status === 401) { location.reload(); return; }
      if (sawDown || (r.instance && before && r.instance !== before)) { location.reload(); return; }
    } catch {
      sawDown = true;
    }
    if (kind === 'nodespot' && Date.now() - since > 60000) {
      app.restarting = null; restartFrom = '';
      toastError(new Error('nodespot did not restart. Check `journalctl -u nodespot`.'));
      return;
    }
    setTimeout(tick, 2000);
  };
  setTimeout(tick, 1000);
}
let restartFrom = '';

export function startEvents() {
  stopEvents();
  app.conn = retry === 0 ? 'connecting' : 'reconnecting';
  es = new EventSource('/api/events');
  const parse = <T>(e: Event) => JSON.parse((e as MessageEvent).data) as T;
  es.addEventListener('hello', (e) => {
    retry = 0; app.conn = 'live';
    const h = parse<{ user: User; version: string; instance?: string; settings?: Settings }>(e);
    if (app.restarting && h.instance && restartFrom && h.instance !== restartFrom) { location.reload(); return; }
    if (h.instance) app.instance = h.instance;
    if (app.updating && h.version && h.version !== app.updating.from) {
      // The server came back running the new version: reload to get the new UI.
      try { sessionStorage.setItem('nodespot-updated', h.version); } catch { /* ignore */ }
      location.reload();
      return;
    }
    let reloadedFor: string | null = null;
    try { reloadedFor = sessionStorage.getItem(RELOADED_KEY); } catch { /* ignore */ }
    if (shouldReloadForVersion(app.version, h.version, reloadedFor)) {
      // Installed outside the panel (apt, dpkg): this tab runs the old UI, so reload once for this version.
      try { sessionStorage.setItem(RELOADED_KEY, h.version); sessionStorage.setItem('nodespot-updated', h.version); } catch { /* ignore */ }
      location.reload();
      return;
    }
    app.version = h.version; if (h.user) app.user = h.user;
    if (h.settings) applySettings(h.settings);
  });
  es.addEventListener('node', (e) => {
    app.conn = 'live';
    const before = app.node;
    nodeEvents++;
    setNode(parse<NodeJSON>(e));
    if (app.node && needsModesRefresh(before, app.node, app.modes.length > 0)) void refreshModes().catch(() => {});
  });
  es.addEventListener('nodeevent', (e) => {
    const ev = parse<NodeEvent>(e);
    // The TGIF card changed (a read finished) or the config was saved (a token set or removed): read the card again once a mode sheet has loaded it.
    if (ev.kind === 'tgif' || ev.kind === 'config') { if (tgifShared.st) void loadTGIF(); if (ev.kind === 'tgif') return; }
    // An RF call ended and its Last heard row now has BER and loss: read the log again.
    // The AMBE chip went down or up, or its pin moved: read the status again.
    if (ev.kind === 'vocoder') { void refreshNode().catch(() => {}); return; }
    if (ev.kind === 'rfquality') { refreshHeard(); return; }
    app.events = [ev, ...app.events].slice(0, 50);
  });
  es.addEventListener('settings', (e) => { applySettings(parse<Settings>(e)); });
  es.addEventListener('updates', (e) => { app.updates = parse<UpdatesBadge>(e); });
  es.addEventListener('system', (e) => { app.system = parse<SystemInfo>(e); });
  es.addEventListener('favorites', (e) => { app.favorites = parse<Favorite[]>(e); app.haveFavorites = true; });
  es.addEventListener('schedules', (e) => { app.schedules = parse<SchedulesSnapshot>(e); });
  es.addEventListener('nowcalling', (e) => {
    app.nowcalling = parse<NowCalling>(e);
    // A call ended (of any mode): read the log again, else the row lives only as long as it stays in the short recent list.
    const r = app.nowcalling?.recent?.[0];
    const k = r ? `${r.id}|${r.end ?? ''}` : '';
    if (k !== lastRecent) { lastRecent = k; refreshHeard(); }
  });
  es.onerror = () => {
    es?.close(); es = null;
    app.conn = 'reconnecting';
    // If the session expired the stream fails with 401; check before looping.
    api.session().then(() => {
      const delay = Math.min(15000, 1000 * 2 ** retry++) + Math.random() * 400;
      retryTimer = setTimeout(startEvents, delay);
    }).catch((err) => {
      if (err?.status === 401) { app.user = null; stopEvents(); navigate('/login'); }
      else { const delay = Math.min(15000, 1000 * 2 ** retry++); retryTimer = setTimeout(startEvents, delay); }
    });
  };
}
export function stopEvents() {
  clearTimeout(retryTimer);
  es?.close(); es = null; app.conn = 'offline';
}

export async function refreshSchedules() { app.schedules = await api.schedules(); }
/** The global switch. The response is the new snapshot. */
export async function setSchedulesEnabled(on: boolean) { app.schedules = await api.setSchedulesEnabled(on); }
/** What a manual connect/disconnect does to the schedules. */
export async function setManualAction(m: ManualAction) { app.schedules = await api.setScheduleSettings(m); }

export async function refreshPtt() { try { app.pttOn = (await api.pttSetting()).enabled === true; } catch { app.pttOn = false; } }
export async function refreshFavorites() { app.favorites = (await api.favorites()) ?? []; app.haveFavorites = true; }

export async function logout() {
  try { await api.logout(); } catch { /* ignore */ }
  stopEvents(); app.user = null; app.node = null; setModeTitles([]); app.modes = []; app.heard = []; app.events = []; app.favorites = []; app.schedules = null; app.nowcalling = null; app.haveFavorites = false;
  navigate('/login');
}

export function onLoggedIn(u: User) {
  app.user = u; app.setupNeeded = false; retry = 0; startEvents();
  api.favorites().then((f) => { app.favorites = f ?? []; app.haveFavorites = true; }).catch(() => {});
  api.schedules().then((s) => { app.schedules = s; }).catch(() => {});
  api.nowcalling().then((n) => { app.nowcalling = n; }).catch(() => {});
  refreshNode().catch(() => {});
  refreshModes().catch(() => {});
  refreshHeard(true);
  api.settings().then(applySettings).catch(() => {});
  api.system().then((s) => { app.system = s; }).catch(() => {});
  void refreshPtt();
}

export async function boot() {
  setUnauthorizedHandler(() => { if (app.user) { app.user = null; stopEvents(); } navigate('/login'); });
  try {
    const s = await api.setupNeeded();
    app.setupNeeded = s.needed;
    app.hotspot = !!s.hotspot;
    app.linuxLogin = !!s.linuxLogin;
    app.nobody = !!s.nobody;
    app.firstRun = s.firstRun ?? null;
  } catch { /* backend down: fall through to login */ }
  try { onLoggedIn(await api.session()); } catch { if (!app.firstRun) navigate('/login'); }
  app.ready = true;
  try {
    const v = sessionStorage.getItem('nodespot-updated');
    if (v) { sessionStorage.removeItem('nodespot-updated'); toast(`Updated to ${v}`); }
  } catch { /* ignore */ }
}

/** The first-run station setup is open: someone is signed in and the node has no callsign yet (or its restore result is still up). */
export const stationSetupOpen = () => !!app.user && !app.node?.ambeOnly && (!!app.node?.setupNeeded || app.restoreHold);
