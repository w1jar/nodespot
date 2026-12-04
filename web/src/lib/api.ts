import type {
  About, BackupInfo, BackupSelection, Favorite, HostList, HostListsStatus, HostPatch, HostStatus, Heard, ManualAction, ModeInfo, ModeSettings, NodeJSON, NodeService,
  AutosetStatus, TuneAction, TuneStatus, DMRStatic, DialPlan, DialPlanInfo, DisplayStatus, I2CPrepareResult, HatLevel, HatOutTune, LevelParams, ReviewList, ReviewPlay, ReviewRating, InputLevel, ModemInfo, BMState, NowCalling, RFDeviceCheck, RFPrepareResult, RadioInfo, RadioLevels, RestoreApplyResult, RestoreResult, RestoreUpload, Sa818SerialCheck, Sa818SerialPrepare, Schedule, ScheduleInput, SchedulesSnapshot,
  Settings, Station, SysLogs, SysNetwork, SysServices, SystemInfo, Target, TerminalSessionInfo, TerminalStatus, TerminalTicket, UpdateInfo, DevInfo, User,
  UserListStatus, Vocoder, HamDBStatus, DiagPlan, AuditPage, WifiScan, WifiState, NodeInfo, EchoSearch,
} from './types';
import type { WebPortStatus } from './svcweb';
import { tuneLeaveRequest } from './tuning';

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public body?: Record<string, unknown>) { super(message); }
}

let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) { onUnauthorized = fn; }

async function req<T>(method: string, path: string, body?: unknown, opts: { noAuthRedirect?: boolean } = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (method !== 'GET') headers['X-nodespot'] = '1';
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  let res: Response;
  try {
    res = await fetch('/api' + path, { method, headers, credentials: 'same-origin', body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new ApiError(0, 'network', 'Cannot reach the server');
  }
  if (res.status === 401 && !opts.noAuthRedirect) onUnauthorized();
  if (!res.ok) {
    let code = 'error', msg = `${res.status} ${res.statusText}`, extra: Record<string, unknown> | undefined;
    try { const j = await res.json(); if (j.error) msg = j.error; if (j.code) code = j.code; extra = j; } catch { /* not json */ }
    throw new ApiError(res.status, code, msg, extra);
  }
  if (res.status === 204 || res.status === 202 && !res.headers.get('content-type')?.includes('json')) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** One GET /api/session with a timeout; resolves with the HTTP status and the server instance id, rejects when unreachable. */
export async function probeServer(timeoutMs = 4000): Promise<{ status: number; instance: string }> {
  const ac = new AbortController();
  const t = setTimeout(() => ac.abort(), timeoutMs);
  try {
    const res = await fetch('/api/session', { headers: { Accept: 'application/json' }, credentials: 'same-origin', cache: 'no-store', signal: ac.signal });
    return { status: res.status, instance: res.headers.get('X-nodespot-Instance') ?? '' };
  } finally { clearTimeout(t); }
}

const q = encodeURIComponent;

/** Largest backup the server accepts (docs/BACKUP.md). */
export const MAX_BACKUP_BYTES = 256 * 1024 * 1024;

/** Saves a successful download response through an object URL, named by Content-Disposition; an error response becomes an ApiError. */
async function saveDownload(res: Response, fallback: string): Promise<string> {
  if (res.status === 401) onUnauthorized();
  if (!res.ok) {
    let code = 'error', msg = `${res.status} ${res.statusText}`;
    try { const j = await res.json(); if (j.error) msg = j.error; if (j.code) code = j.code; } catch { /* not json */ }
    throw new ApiError(res.status, code, msg);
  }
  const cd = res.headers.get('content-disposition') ?? '';
  const name = decodeURIComponent(/filename\*=UTF-8''([^;]+)/i.exec(cd)?.[1] ?? /filename="?([^";]+)"?/i.exec(cd)?.[1] ?? fallback);
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = name; document.body.appendChild(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
  return name;
}

/** POST /api/backup: fetch as a blob and save it through an object URL, named by Content-Disposition. `secrets` keeps the network passwords in the file. */
async function downloadBackup(sel: BackupSelection): Promise<string> {
  let res: Response;
  try {
    res = await fetch('/api/backup', { method: 'POST', credentials: 'same-origin', headers: { 'X-nodespot': '1', 'Content-Type': 'application/json', Accept: 'application/gzip' }, body: JSON.stringify(sel) });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  return saveDownload(res, 'nodespot-backup.tar.gz');
}

/** GET /api/system/diagnostics/bundle: the diagnostics .tar.gz, saved like a backup. */
async function downloadDiagnostics(maskIdentity: boolean): Promise<string> {
  let res: Response;
  try {
    res = await fetch(`/api/system/diagnostics/bundle?mask=${maskIdentity ? 1 : 0}`, { credentials: 'same-origin', headers: { Accept: 'application/gzip' } });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  return saveDownload(res, 'nodespot-diagnostics.tar.gz');
}

/** POST /api/radio/hat/review/export: the level review as a JSON or CSV file (numbers only, no audio, no identities), saved like a backup. */
async function downloadReview(format: 'json' | 'csv', params?: LevelParams, limit = 0): Promise<string> {
  let res: Response;
  try {
    res = await fetch(`/api/radio/hat/review/export?format=${format}`, { method: 'POST', credentials: 'same-origin', headers: { 'X-nodespot': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ params, limit }) });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  return saveDownload(res, `level-review.${format}`);
}

/** POST /api/radio/hat/review/{id}/wav: a recorded call at the settings, rendered by the node, as an audio Blob. */
async function reviewWav(id: string, params?: LevelParams): Promise<Blob> {
  let res: Response;
  try {
    res = await fetch(`/api/radio/hat/review/${id}/wav`, { method: 'POST', credentials: 'same-origin', headers: { 'X-nodespot': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ params }) });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  if (res.status === 401) onUnauthorized();
  if (!res.ok) {
    let code = 'error', msg = `${res.status} ${res.statusText}`;
    try { const j = await res.json(); if (j.error) msg = j.error; if (j.code) code = j.code; } catch { /* not json */ }
    throw new ApiError(res.status, code, msg);
  }
  return res.blob();
}

/** POST /api/restore/upload with progress (fetch cannot report upload progress). */
function restoreUpload(file: File, auth: { password?: string; code?: string }, onProgress: (frac: number) => void): Promise<RestoreUpload> {
  return new Promise((resolve, reject) => {
    const fd = new FormData();
    fd.append('file', file, file.name);
    if (auth.password !== undefined) fd.append('password', auth.password);
    if (auth.code !== undefined) fd.append('code', auth.code);
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/restore/upload');
    xhr.setRequestHeader('X-nodespot', '1');
    xhr.setRequestHeader('Accept', 'application/json');
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress(e.loaded / e.total); };
    xhr.onerror = () => reject(new ApiError(0, 'network', 'Cannot reach the server'));
    xhr.onabort = () => reject(new ApiError(0, 'aborted', 'Upload canceled'));
    xhr.onload = () => {
      let j: any = null;
      try { j = JSON.parse(xhr.responseText); } catch { /* not json */ }
      if (xhr.status >= 200 && xhr.status < 300 && j) return resolve(j as RestoreUpload);
      reject(new ApiError(xhr.status, j?.code ?? 'error', j?.error ?? `${xhr.status} ${xhr.statusText}`, j ?? undefined));
    };
    xhr.send(fd);
  });
}
/** The target of a select or connect: the ID, and for hosts the address the pickers resolved. */
export type TargetBody = { target: string; name?: string; host?: string; port?: number; slot?: number; private?: boolean };

export const api = {
  setupNeeded: () => req<{ needed: boolean; hotspot?: boolean; station?: boolean }>('GET', '/setup', undefined, { noAuthRedirect: true }),
  setup: (code: string, username: string, password: string) => req<void>('POST', '/setup', { code, username, password }, { noAuthRedirect: true }),
  login: (username: string, password: string) => req<User>('POST', '/login', { username, password }, { noAuthRedirect: true }),
  logout: () => req<void>('POST', '/logout', undefined, { noAuthRedirect: true }),
  session: () => req<User>('GET', '/session', undefined, { noAuthRedirect: true }),
  password: (current: string, next: string) => req<void>('POST', '/password', { current, new: next }),

  // The node: status, modes, station, the one active mode.
  node: () => req<NodeJSON>('GET', '/node'),
  nodeReload: () => req<NodeJSON>('POST', '/node/reload'),
  modes: () => req<ModeInfo[]>('GET', '/modes'),
  saveMode: (mode: string, s: ModeSettings) => req<ModeInfo[]>('PUT', `/modes/${q(mode)}`, s),
  deleteMode: (mode: string) => req<void>('DELETE', `/modes/${q(mode)}`),
  vocoder: () => req<Vocoder>('GET', '/vocoder'),
  installVocoder: () => req<Vocoder>('POST', '/vocoder/install'),
  station: () => req<Station>('GET', '/station'),
  saveStation: (s: Station) => req<NodeJSON>('PUT', '/station', s),
  dialPlan: () => req<DialPlanInfo>('GET', '/dialplan'),
  saveDialPlan: (p: DialPlan) => req<DialPlanInfo>('PUT', '/dialplan', p),
  /** Makes `mode` the active one (and connects `t` when given); an empty mode makes the node idle. */
  select: (mode: string, t?: TargetBody) => req<NodeJSON>('POST', '/select', { mode, ...(t ?? {}) }),
  connect: (t: TargetBody) => req<NodeJSON>('POST', '/connect', t),
  /** Drops every link, or only `slot` (1 or 2) of a mode that holds a talkgroup per slot. */
  disconnect: (slot?: number) => req<NodeJSON>('POST', '/disconnect', slot === 1 || slot === 2 ? { slot } : undefined),
  heard: (limit = 50) => req<Heard[]>('GET', `/heard?limit=${limit}`),
  radio: () => req<RadioLevels>('GET', '/radio'),
  setRadio: (p: { rxVolume?: number; txVolume?: number; rxBoost?: boolean }) => req<RadioLevels>('PUT', '/radio', p),
  radioAutoset: () => req<AutosetStatus>('GET', '/radio/autoset'),
  startAutoset: () => req<AutosetStatus>('POST', '/radio/autoset'),
  cancelAutoset: () => req<AutosetStatus>('DELETE', '/radio/autoset'),
  /** The guided Audio Tune test. Admin. */
  tuneStatus: () => req<TuneStatus>('GET', '/radio/tune'),
  tuneStart: () => req<TuneStatus>('POST', '/radio/tune'),
  tuneCancel: () => req<TuneStatus>('DELETE', '/radio/tune'),
  /** Cancels the test as the page goes away: fire and forget, kept alive past the unload. */
  tuneLeave: () => { const r = tuneLeaveRequest(); try { void fetch(r.url, r.init).catch(() => {}); } catch { /* the page is going away */ } },
  tuneStep: (a: TuneAction) => req<TuneStatus>('POST', '/radio/tune/step', a),
  tuneApply: () => req<TuneStatus>('POST', '/radio/tune/apply'),
  /** Dismisses the "tune your audio" reminder for the radio in use. */
  dismissTuning: () => req<NodeJSON>('POST', '/radio/tuning/dismiss'),
  radioInput: () => req<InputLevel>('GET', '/radio/input'),
  /** Empties the DMR leveler's station memory; answers the radio level check's new state. */
  hatForget: () => req<HatLevel>('POST', '/radio/hat/leveler/forget'),
  /** The guided test of the hat's outgoing level: its state, Start (the node switches to the Parrot), Apply (saves the level) and End (Cancel or Done: the previous mode comes back). */
  hatOutTune: () => req<HatOutTune>('GET', '/radio/hat/outtune'),
  hatOutStart: () => req<HatOutTune>('POST', '/radio/hat/outtune'),
  hatOutApply: () => req<HatOutTune>('POST', '/radio/hat/outtune/apply'),
  /** The level review: the recorded calls, replayed at `params` (the live settings when absent). The node never sends a callsign or an ID. */
  reviewList: (limit = 0) => req<ReviewList>('GET', `/radio/hat/review${limit ? `?limit=${limit}` : ''}`),
  reviewReplay: (params?: LevelParams, limit = 0) => req<ReviewList>('POST', '/radio/hat/review/replay', { params, limit }),
  reviewPlay: (id: string, params?: LevelParams) => req<ReviewPlay>('POST', `/radio/hat/review/${id}/play`, { params }),
  reviewRate: (id: string, verdict: string, note: string, params?: LevelParams) => req<ReviewRating>('POST', `/radio/hat/review/${id}/rate`, { verdict, note, params }),
  reviewDelete: (id: string) => req<{ deleted: number }>('DELETE', `/radio/hat/review/${id}`),
  reviewDeleteAll: () => req<{ deleted: number }>('DELETE', '/radio/hat/review'),
  hatOutEnd: () => req<HatOutTune>('DELETE', '/radio/hat/outtune'),
  radioInfo: () => req<RadioInfo>('GET', '/radio/info'),
  radioProgram: () => req<NodeJSON>('POST', '/radio/program'),
  /** The MMDVM modem (mmdvm preset); reset closes its serial port and opens it again. Admin. */
  modem: () => req<ModemInfo>('GET', '/radio/modem'),
  modemReset: () => req<ModemInfo>('POST', '/radio/modem/reset'),
  /** The BrandMeister card (Homebrew connection). Admin. The mutations answer with the fresh state. */
  bm: () => req<BMState>('GET', '/bm'),
  bmAddStatic: (slot: number, group: number) => req<BMState>('POST', '/bm/static', { slot, group }),
  bmRemoveStatic: (slot: number, group: number) => req<BMState>('DELETE', `/bm/static/${slot}/${group}`),
  bmDropDynamic: (slot: number) => req<BMState>('POST', '/bm/drop-dynamic', { slot }),
  bmDropCallRoute: (slot: number) => req<BMState>('POST', '/bm/drop-call-route', { slot }),
  bmSetKey: (key: string) => req<BMState>('PUT', '/bm/key', { key }),
  bmClearKey: () => req<BMState>('DELETE', '/bm/key'),
  /** DMR+ static talkgroups. The node saves the list and logs in again, so the link drops for a moment. */
  dmrAddStatic: (slot: number, group: number) => req<{ duplex: boolean; statics: DMRStatic[] }>('POST', '/dmr/static', { slot, group }),
  dmrRemoveStatic: (slot: number, group: number) => req<{ duplex: boolean; statics: DMRStatic[] }>('DELETE', `/dmr/static/${slot}/${group}`),
  /** Frees the Pi's UART for an MMDVM hat; says whether a reboot is needed. Admin. */
  radioPrepare: () => req<RFPrepareResult>('POST', '/radio/prepare'),
  radioDeviceCheck: () => req<RFDeviceCheck>('GET', '/radio/device-check'),
  /** The small I2C display: found or not, and why. Admin. */
  display: () => req<DisplayStatus>('GET', '/display'),
  /** Shows the test pattern for about ten seconds; refused while the display is off in the settings. Admin. */
  displayTest: () => req<DisplayStatus>('POST', '/display/test'),
  /** Turns the Pi's I2C bus on; says whether a reboot is needed. Admin. */
  displayPrepare: () => req<I2CPrepareResult>('POST', '/display/prepare'),
  /** Whether the Pi's serial port is ready for an SA818; probe also asks the module (only when the port is ready). */
  sa818SerialCheck: (probe = false) => req<Sa818SerialCheck>('GET', `/radio/sa818/serial${probe ? '?probe=1' : ''}`),
  /** Turns the Pi's serial port on and its console off; a reboot is needed afterward. */
  sa818SerialPrepare: () => req<Sa818SerialPrepare>('POST', '/radio/sa818/serial/prepare'),
  /** Keys the transmitter with a 1 kHz tone for `seconds` (1 to 10; unset is 5). Admin. */
  testTone: (seconds?: number) => req<NodeJSON>('POST', '/radio/tone', seconds ? { seconds } : undefined),
  stopTestTone: () => req<NodeJSON>('DELETE', '/radio/tone'),
  hostLists: (mode: string) => req<HostList>('GET', `/hostlists?mode=${q(mode)}`),
  hostListsStatus: () => req<HostListsStatus>('GET', '/hostlists/status'),
  refreshHostLists: () => req<HostListsStatus>('POST', '/hostlists/refresh'),
  nodeService: () => req<NodeService>('GET', '/system/node-service'),
  restartNodeService: () => req<{ ok: boolean }>('POST', '/system/node-service/restart'),

  favorites: (mode = '') => req<Favorite[]>('GET', `/favorites${mode ? '?mode=' + q(mode) : ''}`),
  addFavorite: (f: { mode: string; target: string; label?: string; group?: string; slot?: number }) => req<Favorite>('POST', '/favorites', f),
  updateFavorite: (id: number, f: { target?: string; label?: string; group?: string; pinned?: boolean; slot?: number }) => req<Favorite>('PUT', `/favorites/${id}`, f),
  deleteFavorite: (id: number) => req<void>('DELETE', `/favorites/${id}`),
  reorder: (mode: string, ids: number[]) => req<void>('POST', '/favorites/reorder', { mode, ids }),

  schedules: () => req<SchedulesSnapshot>('GET', '/schedules'),
  addSchedule: (s: ScheduleInput) => req<Schedule>('POST', '/schedules', s),
  updateSchedule: (id: number, s: ScheduleInput) => req<Schedule>('PUT', `/schedules/${id}`, s),
  deleteSchedule: (id: number) => req<void>('DELETE', `/schedules/${id}`),
  setSchedulesEnabled: (enabled: boolean) => req<SchedulesSnapshot>('PUT', '/schedules/enabled', { enabled }),
  setScheduleSettings: (manualAction: ManualAction) => req<SchedulesSnapshot>('PUT', '/schedules/settings', { manualAction }),

  lookup: (node: string) => req<NodeInfo>('GET', `/lookup/${q(node)}`),
  search: (text: string, limit = 50) => req<NodeInfo[]>('GET', `/lookup?q=${q(text)}&limit=${limit}`),
  echolinkSearch: (text: string, limit = 50) => req<EchoSearch>('GET', `/echolink/search?q=${q(text)}&limit=${limit}`),
  settings: () => req<Settings>('GET', '/settings'),
  setHiddenModes: (hiddenModes: string[]) => req<Settings>('PUT', '/settings/hidden-modes', { hiddenModes }),
  system: () => req<SystemInfo>('GET', '/system'),
  about: () => req<About>('GET', '/about'),
  updates: () => req<UpdateInfo>('GET', '/updates'),
  checkUpdates: () => req<UpdateInfo>('POST', '/updates/check'),
  applyUpdate: () => req<UpdateInfo>('POST', '/updates/apply'),
  devBuild: (commit: string) => req<DevInfo>('GET', `/updates/dev?commit=${q(commit)}`),
  installDevBuild: (commit: string) => req<UpdateInfo>('POST', '/updates/dev', { commit }),
  osCheck: () => req<UpdateInfo>('POST', '/updates/os/check'),
  osApply: () => req<UpdateInfo>('POST', '/updates/os/apply'),
  setUpdateChannel: (channel: 'stable' | 'beta') => req<UpdateInfo>('PUT', '/updates/channel', { channel }),
  reboot: () => req<{ ok: boolean }>('POST', '/system/reboot'),
  poweroff: () => req<void>('POST', '/system/poweroff'),
  restartNodespot: () => req<{ ok: boolean }>('POST', '/system/restart-nodespot'),
  sysHost: () => req<HostStatus>('GET', '/system/host'),
  setSysHost: (p: HostPatch) => req<HostStatus>('PUT', '/system/host', p),
  sysTimezones: () => req<{ timezones: string[] }>('GET', '/system/timezones'),
  sysLogUnits: () => req<{ units: string[] }>('GET', '/system/logs'),
  sysLogs: (unit: string, lines: number, since: string) => req<SysLogs>('GET', `/system/logs?unit=${q(unit)}&lines=${lines}${since ? '&since=' + q(since) : ''}`),
  sysServices: () => req<SysServices>('GET', '/system/services'),
  sysNetwork: () => req<SysNetwork>('GET', '/system/network'),
  webPort: () => req<WebPortStatus>('GET', '/system/web-port'),
  setWebPort: (action: 'move' | 'back' | 'confirm') => req<WebPortStatus>('PUT', '/system/web-port', { action }),
  wifi: () => req<WifiState>('GET', '/system/wifi'),
  wifiScan: () => req<WifiScan>('POST', '/system/wifi/scan'),
  wifiAdd: (ssid: string, password: string, hidden: boolean) => req<{ wifi: WifiState }>('POST', '/system/wifi/networks', { ssid, password, hidden }),
  wifiForget: (id: string) => req<WifiState>('DELETE', `/system/wifi/networks/${q(id)}`),
  wifiOrder: (order: string[]) => req<WifiState>('PUT', '/system/wifi/order', { order }),
  wifiHotspot: (enabled: boolean, delaySeconds = 0) => req<WifiState>('PUT', '/system/wifi/hotspot', { enabled, delaySeconds }),
  terminal: () => req<TerminalStatus>('GET', '/system/terminal'),
  setTerminal: (enabled: boolean) => req<TerminalStatus>('PUT', '/system/terminal', { enabled }),
  terminalTicket: (session?: string) => req<TerminalTicket>('POST', '/system/terminal/ticket', session ? { session } : undefined),
  terminalSessions: () => req<{ sessions: TerminalSessionInfo[] }>('GET', '/system/terminal/sessions'),
  endTerminalSession: (id: string) => req<{ ok: boolean }>('POST', `/system/terminal/sessions/${id}/end`),
  diagPlan: () => req<DiagPlan>('GET', '/system/diagnostics'),
  diagBundle: downloadDiagnostics,
  reviewExport: downloadReview,
  reviewWav,
  audit: (o: { before?: number; limit?: number; user?: string; action?: string } = {}) => req<AuditPage>('GET', `/audit?limit=${o.limit ?? 50}${o.before ? '&before=' + o.before : ''}${o.user ? '&user=' + q(o.user) : ''}${o.action ? '&action=' + q(o.action) : ''}`),

  nowcalling: () => req<NowCalling>('GET', '/nowcalling'),
  userList: () => req<UserListStatus>('GET', '/dv/userlist'),
  setUserList: (enabled: boolean) => req<UserListStatus>('PUT', '/dv/userlist', { enabled }),
  downloadUserList: () => req<UserListStatus>('POST', '/dv/userlist/download', {}),
  hamdb: () => req<HamDBStatus>('GET', '/dv/hamdb'),
  setHamDB: (enabled: boolean) => req<HamDBStatus>('PUT', '/dv/hamdb', { enabled }),


  backupInfo: () => req<BackupInfo>('GET', '/backup/info'),
  backup: downloadBackup,
  restoreUpload,
  restoreApply: (id: string, code?: string) => req<RestoreApplyResult>('POST', `/restore/${q(id)}/apply`, code ? { code } : {}, { noAuthRedirect: true }),
  restoreCancel: (id: string) => req<void>('DELETE', `/restore/${q(id)}`, undefined, { noAuthRedirect: true }),
  restoreResult: () => req<RestoreResult>('GET', '/restore/result', undefined, { noAuthRedirect: true }),
};

/** True when a request failed without an HTTP answer (the server went away mid-request, e.g. while restarting). */
export const lostConnection = (e: unknown) => !(e instanceof ApiError);
