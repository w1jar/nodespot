import type {
  About, BackupInfo, BackupSelection, Favorite, HostList, HostListsStatus, HostPatch, HostStatus, Heard, ManualAction, ModeInfo, ModeSettings, NodeJSON, NodeService,
  AutosetStatus, TuneAction, TuneStatus, Connection, ConnectionPreset, DMRStatic, DialPlan, DialPlanInfo, DisplayStatus, I2CPrepareResult, HatLevel, InputLevel, ModemInfo, RXTune, BMState, TGIFState, NowCalling, RFDeviceCheck, RFPrepareResult, K4H818Info, K4H818Result, RadioInfo, RadioLevels, RestoreApplyResult, RestoreResult, RestoreUpload, Sa818SerialCheck, Sa818SerialPrepare, Schedule, ScheduleInput, SchedulesSnapshot, Qso, QsoInput, QsoPage, QsoImportResult, QsoDefaults, QsoLookup, QsoQuery,
  Settings, Station, SysLogs, SysNetwork, SysServices, SystemInfo, Target, TerminalSessionInfo, TerminalStatus, TerminalTicket, UpdateInfo, UpdatesBadge, DevInfo, User, AmbeSettings, AmbeStatus,
  UserListStatus, IPSC3Server, Vocoder, HamDBStatus, DiagPlan, AuditPage, WifiScan, WifiState, NodeInfo, EchoSearch,
  DStarRec, VoiceRec, SetupStatus,
} from './types';
import type { HttpsStatus, WebPortStatus } from './svcweb';
import { tuneLeaveRequest } from './tuning';

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public body?: Record<string, unknown>) { super(message); }
}

let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) { onUnauthorized = fn; }

async function req<T>(method: string, path: string, body?: unknown, opts: { noAuthRedirect?: boolean; signal?: AbortSignal } = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (method !== 'GET') headers['X-nodespot'] = '1';
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  let res: Response;
  try {
    res = await fetch('/api' + path, { method, headers, credentials: 'same-origin', body: body === undefined ? undefined : JSON.stringify(body), signal: opts.signal });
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

/** The query string of the QSO list and export filters ("" when empty). */
function qsoQuery(f: QsoQuery, extra: Record<string, string> = {}): string {
  const p = new URLSearchParams();
  if (f.q) p.set('q', f.q);
  if (f.call) p.set('call', f.call);
  if (f.mode) p.set('mode', f.mode);
  if (f.from) p.set('from', f.from);
  if (f.to) p.set('to', f.to);
  if (f.open) p.set('open', '1');
  if (f.ended) p.set('ended', '1');
  if (f.since) p.set('since', 'last');
  if (f.noband) p.set('noband', '1');
  if (f.skipNoBand) p.set('skipNoBand', '1');
  if (f.limit) p.set('limit', String(f.limit));
  if (f.offset) p.set('offset', String(f.offset));
  for (const [k, v] of Object.entries(extra)) p.set(k, v);
  const s = p.toString();
  return s ? `?${s}` : '';
}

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

/** POST /api/backup: fetch as a blob and save it through an object URL, named by Content-Disposition. `secrets` keeps the network passwords in the file; `encrypt` with an encryption `password` of its own makes a `.tar.gz.enc` (too short is `400 bad_encryption_password`). */
async function downloadBackup(sel: BackupSelection): Promise<string> {
  let res: Response;
  try {
    res = await fetch('/api/backup', { method: 'POST', credentials: 'same-origin', headers: { 'X-nodespot': '1', 'Content-Type': 'application/json', Accept: sel.encrypt ? 'application/octet-stream' : 'application/gzip' }, body: JSON.stringify(sel) });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  return saveDownload(res, sel.encrypt ? 'nodespot-backup.tar.gz.enc' : 'nodespot-backup.tar.gz');
}

/** GET /api/system/diagnostics/bundle: the diagnostics .tar.gz, saved like a backup. */
async function downloadDiagnostics(maskIdentity: boolean): Promise<string> {
  let res: Response;
  try {
    res = await fetch(`/api/system/diagnostics/bundle?mask=${maskIdentity ? 1 : 0}`, { credentials: 'same-origin', headers: { Accept: 'application/gzip' } });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  return saveDownload(res, 'nodespot-diagnostics.tar.gz');
}

/** GET /api/voice/record/zip, /api/dstar/record/zip: a recorder's files, saved like a backup (the D-Star one is test only, to be removed before 1.8.0). */
async function downloadRecordings(kind: 'voice' | 'dstar'): Promise<string> {
  let res: Response;
  try {
    res = await fetch(`/api/${kind}/record/zip`, { credentials: 'same-origin', headers: { Accept: 'application/zip' } });
  } catch { throw new ApiError(0, 'network', 'Cannot reach the server'); }
  return saveDownload(res, `nodespot-${kind}.zip`);
}

/** POST /api/restore/upload with progress (fetch cannot report upload progress). `backupPassword` opens an encrypted backup (`400 backup_password_required` without it, `403 bad_backup_password` when wrong). */
function restoreUpload(file: File, backupPassword: string | undefined, onProgress: (frac: number) => void): Promise<RestoreUpload> {
  return new Promise((resolve, reject) => {
    const fd = new FormData();
    fd.append('file', file, file.name);
    if (backupPassword) fd.append('backupPassword', backupPassword);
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
  setupNeeded: (timeoutMs?: number) => req<SetupStatus>('GET', '/setup', undefined, { noAuthRedirect: true, signal: timeoutMs ? AbortSignal.timeout(timeoutMs) : undefined }),
  /** Ends a first run that is offline or failed: 'continue' skips the update. */
  firstRunAction: (action: 'retry' | 'continue') => req<void>('POST', '/setup/first-run', { action }, { noAuthRedirect: true, signal: AbortSignal.timeout(10000) }),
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
  /** Frees the chip's pinned timeslot. */
  releaseVocoder: () => req<NodeJSON>('POST', '/vocoder/release'),
  vocoder: () => req<Vocoder>('GET', '/vocoder'),
  installVocoder: () => req<Vocoder>('POST', '/vocoder/install'),
  ambe: () => req<AmbeStatus>('GET', '/ambe'),
  saveAmbe: (s: AmbeSettings) => req<AmbeStatus>('PUT', '/ambe', s),
  /** Turns the node of this machine off (it is then only an AMBE server), or on again. */
  setAmbeOnly: (on: boolean) => req<AmbeStatus>('PUT', '/ambe/only', { on }),
  station: () => req<Station>('GET', '/station'),
  saveStation: (s: Station) => req<NodeJSON>('PUT', '/station', s),
  dialPlan: () => req<DialPlanInfo>('GET', '/dialplan'),
  saveDialPlan: (p: DialPlan) => req<DialPlanInfo>('PUT', '/dialplan', p),
  /** Makes `mode` the active one (and connects `t` when given); an empty mode makes the node idle. In Split `slot` is the radio slot (1 or 2) the mode goes on, and an empty mode idles only that slot. */
  select: (mode: string, t?: TargetBody | { slot: number }) => req<NodeJSON>('POST', '/select', { mode, ...(t ?? {}) }),
  connect: (t: TargetBody) => req<NodeJSON>('POST', '/connect', t),
  /** Drops every link, or only `slot` (1 or 2) of a mode that holds a talkgroup per slot. */
  disconnect: (slot?: number) => req<NodeJSON>('POST', '/disconnect', slot === 1 || slot === 2 ? { slot } : undefined),
  heard: (limit = 50) => req<Heard[]>('GET', `/heard?limit=${limit}`),
  radio: () => req<RadioLevels>('GET', '/radio'),
  setRadio: (p: { rxVolume?: number; txVolume?: number; rxBoost?: boolean }) => req<RadioLevels>('PUT', '/radio', p),
  radioAutoset: () => req<AutosetStatus>('GET', '/radio/autoset'),
  startAutoset: () => req<AutosetStatus>('POST', '/radio/autoset'),
  cancelAutoset: () => req<AutosetStatus>('DELETE', '/radio/autoset'),
  /** The D-Star test recorder (test only, to be removed before 1.8.0). */
  dstarRec: () => req<DStarRec>('GET', '/dstar/record'),
  dstarRecStart: () => req<DStarRec>('POST', '/dstar/record'),
  dstarRecStop: () => req<DStarRec>('POST', '/dstar/record/stop'),
  dstarRecDelete: () => req<DStarRec>('DELETE', '/dstar/record'),
  dstarRecDownload: () => downloadRecordings('dstar'),
  /** The voice recorder: the sound before and after the vocoder. */
  voiceRec: () => req<VoiceRec>('GET', '/voice/record'),
  voiceRecStart: () => req<VoiceRec>('POST', '/voice/record'),
  voiceRecStop: () => req<VoiceRec>('POST', '/voice/record/stop'),
  voiceRecDelete: () => req<VoiceRec>('DELETE', '/voice/record'),
  voiceRecDownload: () => downloadRecordings('voice'),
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
  /** Play sample: the Listen sample voice as a DMR call through the hat, at the leveler's target loudness and the Radio volume as saved. A refusal is 409 with the reason. */
  hatSample: () => req<HatLevel>('POST', '/radio/hat/sample'),
  hatSampleStop: () => req<HatLevel>('DELETE', '/radio/hat/sample'),
  /** The guided test of the hat's outgoing level: its state, Start (the node switches to the Parrot), Apply (saves the level) and End (Cancel or Done: the previous mode comes back). */
  radioInfo: () => req<RadioInfo>('GET', '/radio/info'),
  radioProgram: () => req<NodeJSON>('POST', '/radio/program'),
  k4h818: () => req<K4H818Info>('GET', '/radio/k4h818'),
  k4h818Read: () => req<K4H818Result>('POST', '/radio/k4h818/read'),
  /** The MMDVM modem (mmdvm preset); reset closes its serial port and opens it again. Admin. */
  modem: () => req<ModemInfo>('GET', '/radio/modem'),
  modemReset: () => req<ModemInfo>('POST', '/radio/modem/reset'),
  /** The receive tuner: the node restarts into a tuning mode, retunes the hat's receive offset while a handheld transmits. Admin. */
  rxTune: () => req<RXTune>('GET', '/radio/modem/rxtune'),
  rxTuneAction: (action: 'start' | 'save' | 'discard' | 'again', offsetHz?: number) => req<RXTune>('POST', '/radio/modem/rxtune', { action, ...(offsetHz !== undefined && { offsetHz }) }),
  /** The BrandMeister card (Homebrew connection). Admin. The mutations answer with the fresh state. */
  bm: () => req<BMState>('GET', '/bm'),
  bmAddStatic: (slot: number, group: number) => req<BMState>('POST', '/bm/static', { slot, group }),
  bmRemoveStatic: (slot: number, group: number) => req<BMState>('DELETE', `/bm/static/${slot}/${group}`),
  bmDropDynamic: (slot: number) => req<BMState>('POST', '/bm/drop-dynamic', { slot }),
  bmDropCallRoute: (slot: number) => req<BMState>('POST', '/bm/drop-call-route', { slot }),
  bmSetKey: (key: string) => req<BMState>('PUT', '/bm/key', { key }),
  tgif: (refresh = false) => req<TGIFState>('GET', refresh ? '/tgif?refresh=1' : '/tgif'),
  tgifAddStatic: (slot: number, group: number) => req<TGIFState>('POST', '/tgif/static', { slot, group }),
  tgifRemoveStatic: (slot: number, group: number) => req<TGIFState>('DELETE', `/tgif/static/${slot}/${group}`),
  bmClearKey: () => req<BMState>('DELETE', '/bm/key'),
  /** DMR+ static talkgroups. The node saves the list and logs in again, so the link drops for a moment. */
  dmrAddStatic: (mode: string, slot: number, group: number) => req<{ duplex: boolean; statics: DMRStatic[] }>('POST', `/modes/${encodeURIComponent(mode)}/statics`, { slot, group }),
  dmrRemoveStatic: (mode: string, slot: number, group: number) => req<{ duplex: boolean; statics: DMRStatic[] }>('DELETE', `/modes/${encodeURIComponent(mode)}/statics/${slot}/${group}`),
  /** DMR+ connections: the presets to start from, add one, rename it, remove it (its favorites go with it; its schedules are switched off). */
  connectionPresets: () => req<ConnectionPreset[]>('GET', '/connections/presets'),
  addConnection: (preset: string, name: string) => req<Connection>('POST', '/connections', { preset, name }),
  renameConnection: (id: string, name: string) => req<Connection>('PATCH', `/connections/${encodeURIComponent(id)}`, { name }),
  deleteConnection: (id: string) => req<void>('DELETE', `/connections/${encodeURIComponent(id)}`),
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
  ipsc3: () => req<{ servers: IPSC3Server[] }>('GET', '/ipsc3'),
  hostListsStatus: () => req<HostListsStatus>('GET', '/hostlists/status'),
  refreshHostLists: () => req<HostListsStatus>('POST', '/hostlists/refresh'),
  nodeService: () => req<NodeService>('GET', '/system/node-service'),
  restartNodeService: () => req<{ ok: boolean }>('POST', '/system/node-service/restart'),

  favorites: (mode = '') => req<Favorite[]>('GET', `/favorites${mode ? '?mode=' + q(mode) : ''}`),
  addFavorite: (f: { mode: string; target: string; label?: string; group?: string; slot?: number }) => req<Favorite>('POST', '/favorites', f),
  updateFavorite: (id: number, f: { target?: string; label?: string; group?: string; pinned?: boolean; slot?: number }) => req<Favorite>('PUT', `/favorites/${id}`, f),
  deleteFavorite: (id: number) => req<void>('DELETE', `/favorites/${id}`),
  reorder: (mode: string, ids: number[]) => req<void>('POST', '/favorites/reorder', { mode, ids }),
  /** The order of the Pinned row: the ids of every pinned favorite, of every mode. */
  reorderPinned: (ids: number[]) => req<void>('POST', '/favorites/pinned-order', { ids }),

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
  setStaticOrder: (mode: string, order: number[]) => req<Settings>('PUT', '/settings/static-order', { mode, order }),
  dismissListenMoved: () => req<Settings>('POST', '/settings/listen-moved/dismiss'),
  setTalkKeys: (k: { holdToTalk?: boolean; spaceHolds?: boolean }) => req<Settings>('PUT', '/settings/talk-keys', k),
  setModeOrder: (modeOrder: string[]) => req<Settings>('PUT', '/settings/mode-order', { modeOrder }),
  setAddedModes: (addedModes: string[]) => req<Settings>('PUT', '/settings/added-modes', { addedModes }),
  system: () => req<SystemInfo>('GET', '/system'),
  about: () => req<About>('GET', '/about'),
  updates: () => req<UpdateInfo>('GET', '/updates'),
  checkUpdates: () => req<UpdateInfo>('POST', '/updates/check'),
  applyUpdate: () => req<UpdateInfo>('POST', '/updates/apply'),
  updateLater: (version: string) => req<UpdatesBadge>('POST', '/updates/later', { version }),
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
  https: () => req<HttpsStatus>('GET', '/system/https'),
  setHttps: (enabled: boolean) => req<HttpsStatus>('PUT', '/system/https', { enabled }),
  wifi: () => req<WifiState>('GET', '/system/wifi'),
  wifiScan: () => req<WifiScan>('POST', '/system/wifi/scan'),
  wifiAdd: (ssid: string, password: string, hidden: boolean) => req<{ wifi: WifiState }>('POST', '/system/wifi/networks', { ssid, password, hidden }),
  wifiForget: (id: string) => req<WifiState>('DELETE', `/system/wifi/networks/${q(id)}`),
  wifiOrder: (order: string[]) => req<WifiState>('PUT', '/system/wifi/order', { order }),
  wifiHotspot: (enabled: boolean, delaySeconds = 0) => req<WifiState>('PUT', '/system/wifi/hotspot', { enabled, delaySeconds }),
  terminal: () => req<TerminalStatus>('GET', '/system/terminal'),
  setTerminal: (enabled: boolean) => req<TerminalStatus>('PUT', '/system/terminal', { enabled }),
  setPttSetting: (enabled: boolean) => req<{ enabled: boolean }>('PUT', '/audio/ptt', { enabled }),
  audioTicket: (signal?: AbortSignal) => req<{ ticket: string; expiresIn: number }>('POST', '/audio/ticket', undefined, { signal }),
  terminalTicket: (session?: string) => req<TerminalTicket>('POST', '/system/terminal/ticket', session ? { session } : undefined),
  terminalSessions: () => req<{ sessions: TerminalSessionInfo[] }>('GET', '/system/terminal/sessions'),
  endTerminalSession: (id: string) => req<{ ok: boolean }>('POST', `/system/terminal/sessions/${id}/end`),
  diagPlan: () => req<DiagPlan>('GET', '/system/diagnostics'),
  diagBundle: downloadDiagnostics,
  audit: (o: { before?: number; limit?: number; user?: string; action?: string } = {}) => req<AuditPage>('GET', `/audit?limit=${o.limit ?? 50}${o.before ? '&before=' + o.before : ''}${o.user ? '&user=' + q(o.user) : ''}${o.action ? '&action=' + q(o.action) : ''}`),

  nowcalling: () => req<NowCalling>('GET', '/nowcalling'),
  qsos: (f: QsoQuery = {}) => req<QsoPage>('GET', `/qso${qsoQuery(f)}`),
  qso: (id: number) => req<Qso>('GET', `/qso/${id}`),
  qsoDefaults: () => req<QsoDefaults>('GET', '/qso/defaults'),
  qsoLookup: (call: string) => req<QsoLookup>('GET', `/qso/lookup?call=${encodeURIComponent(call)}`),
  addQso: (b: QsoInput) => req<Qso>('POST', '/qso', b),
  updateQso: (id: number, b: QsoInput) => req<Qso>('PUT', `/qso/${id}`, b),
  endQso: (id: number) => req<Qso>('POST', `/qso/${id}/end`, {}),
  deleteQso: (id: number) => req<void>('DELETE', `/qso/${id}`),
  /** Downloads the export (it marks the QSOs exported unless mark is false). Resolves with the file and its count. */
  exportQso: async (f: QsoQuery, format: 'adif' | 'csv', mark = true): Promise<{ blob: Blob; name: string; count: number }> => {
    const res = await fetch(`/api/qso/export${qsoQuery({ ...f, ended: true }, { format, ...(mark ? {} : { mark: '0' }) })}`, { credentials: 'same-origin', headers: { 'X-nodespot': '1' } });
    if (res.status === 401) onUnauthorized();
    if (!res.ok) { let m = `${res.status} ${res.statusText}`; try { m = (await res.json()).error ?? m; } catch { /* not json */ } throw new ApiError(res.status, 'error', m); }
    const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? `nodespot-qso.${format === 'adif' ? 'adi' : 'csv'}`;
    return { blob: await res.blob(), name, count: Number(res.headers.get('X-QSO-Count') ?? 0) };
  },
  /** Uploads an ADIF file (multipart, field "file") into the log; duplicates are skipped. */
  importQso: async (file: File): Promise<QsoImportResult> => {
    const fd = new FormData();
    fd.append('file', file, file.name);
    const res = await fetch('/api/qso/import', { method: 'POST', body: fd, credentials: 'same-origin', headers: { 'X-nodespot': '1', Accept: 'application/json' } });
    if (res.status === 401) onUnauthorized();
    let j: any = null;
    try { j = await res.json(); } catch { /* not json */ }
    if (!res.ok || !j) throw new ApiError(res.status, j?.code ?? 'error', j?.error ?? `${res.status} ${res.statusText}`, j ?? undefined);
    return j as QsoImportResult;
  },
  userList: () => req<UserListStatus>('GET', '/dv/userlist'),
  setUserList: (enabled: boolean) => req<UserListStatus>('PUT', '/dv/userlist', { enabled }),
  downloadUserList: () => req<UserListStatus>('POST', '/dv/userlist/download', {}),
  hamdb: () => req<HamDBStatus>('GET', '/dv/hamdb'),
  setHamDB: (enabled: boolean) => req<HamDBStatus>('PUT', '/dv/hamdb', { enabled }),


  backupInfo: () => req<BackupInfo>('GET', '/backup/info'),
  backup: downloadBackup,
  restoreUpload,
  restoreApply: (id: string) => req<RestoreApplyResult>('POST', `/restore/${q(id)}/apply`, {}, { noAuthRedirect: true }),
  restoreCancel: (id: string) => req<void>('DELETE', `/restore/${q(id)}`, undefined, { noAuthRedirect: true }),
  restoreResult: () => req<RestoreResult>('GET', '/restore/result', undefined, { noAuthRedirect: true }),
};

/** True when a request failed without an HTTP answer (the server went away mid-request, e.g. while restarting). */
export const lostConnection = (e: unknown) => !(e instanceof ApiError);
