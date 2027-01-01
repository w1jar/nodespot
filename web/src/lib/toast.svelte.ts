import { OTHER_SLOT_TEXT, isOtherSlot } from './hatsplit';
/** busy: something is going on; it stays until changeToast or dismiss. */
export interface Toast { id: number; kind: 'ok' | 'error' | 'info' | 'busy'; text: string }
let seq = 0;
export const toasts = $state<{ list: Toast[] }>({ list: [] });
const timers = new Map<number, ReturnType<typeof setTimeout>>();
const TOAST_MS = 4500;
/** Shows a message and returns its id. ms: how long (0: until it is changed or dismissed). */
export function toast(text: string, kind: Toast['kind'] = 'ok', ms = TOAST_MS): number {
  const id = ++seq;
  changeToast(id, text, kind, ms);
  return id;
}
/** Changes a message in place, and how long it shows from now. One that has gone is shown again. */
export function changeToast(id: number, text: string, kind: Toast['kind'] = 'ok', ms = TOAST_MS) {
  const t = toasts.list.find((x) => x.id === id);
  if (t) { t.text = text; t.kind = kind; } else toasts.list.push({ id, kind, text });
  clearTimeout(timers.get(id));
  timers.delete(id);
  if (ms) timers.set(id, setTimeout(() => dismiss(id), kind === 'error' ? ms + 2500 : ms));
}
export function dismiss(id: number) { clearTimeout(timers.get(id)); timers.delete(id); toasts.list = toasts.list.filter((t) => t.id !== id); }
export const toastError = (e: unknown) => { toast(isOtherSlot(e) ? OTHER_SLOT_TEXT : e instanceof Error ? e.message : String(e), 'error'); };
