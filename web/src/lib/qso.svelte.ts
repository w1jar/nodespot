// The QSOs in progress. They live on the node, so every browser shows the same ones: fetched on load, on focus and every
// 30 s, and after each change made here. One QSO is worked at a time: its window (QsoWindow) is open until End or Dismiss,
// and opens again after a reload.
import { ApiError, api } from './api';
import { app } from './store.svelte';
import { toast, toastError } from './toast.svelte';
import { newestOpen, qsoFromCaller } from './qso';
import type { Caller } from './nowcalling';
import type { Qso, QsoDefaults, QsoInput } from './types';

export const qsoState = $state<{ open: Qso[]; defaults: QsoDefaults | null; /** The QSO whose window is open (null: none). */ windowId: number | null; /** A bump when a QSO changed, so the log page reloads. */ rev: number; dup: { input: QsoInput; existingId: number } | null }>(
  { open: [], defaults: null, windowId: null, rev: 0, dup: null });

let autoShown = false;
export async function refreshOpenQsos(): Promise<void> {
  if (!app.user) { qsoState.open = []; qsoState.windowId = null; return; }
  try { qsoState.open = (await api.qsos({ open: true, limit: 50 })).items; } catch { return; /* keep the last list */ }
  // After a (re)load the window of the QSO in progress comes back; with several open (older data) the newest.
  if (!autoShown) { autoShown = true; qsoState.windowId = newestOpen(qsoState.open)?.id ?? null; }
}
/** Opens the window of the QSO in progress (the newest when several are). False when none is open. */
export function showOpenQso(): boolean {
  const q = newestOpen(qsoState.open);
  if (q) qsoState.windowId = q.id;
  return !!q;
}
export async function loadQsoDefaults(): Promise<QsoDefaults | null> {
  try { qsoState.defaults = await api.qsoDefaults(); } catch { /* the form still works without */ }
  return qsoState.defaults;
}
const changed = () => { qsoState.rev++; };

/** Starts a QSO from a caller (the Log QSO button). A QSO with the same call and start time asks first (qsoState.dup). */
export async function startQso(c: Caller): Promise<void> {
  if (alreadyOpen()) return;
  const d = qsoState.defaults ?? (await loadQsoDefaults());
  await startFrom(qsoFromCaller(c, d));
}
/** One QSO at a time: while one is in progress its window opens instead of a new QSO. */
function alreadyOpen(): boolean {
  if (!showOpenQso()) return false;
  toast('A QSO is in progress. End it or dismiss it first.', 'info');
  return true;
}
export async function startFrom(input: QsoInput): Promise<Qso | null> {
  if (!input.force && alreadyOpen()) return null;
  try {
    const q = await api.addQso(input);
    qsoState.open = [...qsoState.open.filter((x) => x.id !== q.id), q]; qsoState.windowId = q.id; changed();
    return q;
  } catch (e) {
    if (e instanceof ApiError && e.code === 'duplicate_qso') qsoState.dup = { input, existingId: Number(e.body?.existingId) };
    else toastError(e);
    return null;
  }
}
/** The warning's answers: open the QSO that is logged already, or log another one on purpose. */
export async function openExisting(): Promise<void> {
  const d = qsoState.dup; qsoState.dup = null;
  if (!d) return;
  try {
    const got = await api.qso(d.existingId);
    if (!got.timeOff) { qsoState.open = [...qsoState.open.filter((x) => x.id !== got.id), got]; qsoState.windowId = got.id; }
    else toast(`This QSO is logged already (${got.call || 'no call'}). Find it on the QSO log page.`, 'info');
  } catch (e) { toastError(e); }
}
export async function logAnyway(): Promise<void> {
  const d = qsoState.dup; qsoState.dup = null;
  if (d) await startFrom({ ...d.input, force: true });
}

/** Saves the edited fields of an open QSO (autosave). */
export async function saveOpen(q: Omit<Qso, 'grid'> & { grid?: string }): Promise<Qso | null> {
  const { id, createdAt: _c, updatedAt: _u, exportedAt: _e, ...body } = q;
  try {
    const got = await api.updateQso(id, { ...body, force: true });
    qsoState.open = qsoState.open.map((x) => (x.id === id ? got : x)); changed();
    return got;
  } catch (e) { toastError(e); return null; }
}
/** Ends a QSO (TIME_OFF = now). The call is needed first; the server says so when it is missing. */
export async function endQso(id: number): Promise<boolean> {
  try {
    await api.endQso(id);
    qsoState.open = qsoState.open.filter((x) => x.id !== id); if (qsoState.windowId === id) qsoState.windowId = null; changed();
    toast('QSO logged');
    return true;
  } catch (e) { toastError(e); return false; }
}
export async function discardQso(id: number): Promise<void> {
  try { await api.deleteQso(id); } catch (e) { if (!(e instanceof ApiError && e.status === 404)) { toastError(e); return; } }
  qsoState.open = qsoState.open.filter((x) => x.id !== id); if (qsoState.windowId === id) qsoState.windowId = null; changed();
}

let timer: ReturnType<typeof setInterval> | undefined;
/** Keeps the list of open QSOs fresh while a user is logged in; call once. */
export function watchOpenQsos(): void {
  if (timer) return;
  const tick = () => { if (!document.hidden) void refreshOpenQsos(); };
  timer = setInterval(tick, 30000);
  addEventListener('focus', tick); document.addEventListener('visibilitychange', tick);
}
