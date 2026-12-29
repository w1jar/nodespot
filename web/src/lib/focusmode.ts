// The focus ring after a mouse click: browsers show it on the clicked element as soon as any key is pressed (Esc included).
// While the last input was the pointer, html gets the "mouse" class and app.css hides the ring on buttons, links and tabs.
// A key that moves focus (Tab, arrows, Home, End, Page Up/Down) brings it back. Text fields always keep their ring.

const FOCUS_KEYS = new Set(['Tab', 'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown']);

/** The key moves focus, so the keyboard ring should show. */
export const movesFocus = (key: string): boolean => FOCUS_KEYS.has(key);

/** Track pointer versus keyboard focus on the root element. */
export function initFocusMode(doc: Document = document): void {
  const root = doc.documentElement;
  doc.addEventListener('pointerdown', () => root.classList.add('mouse'), true);
  doc.addEventListener('keydown', (e) => { if (movesFocus(e.key)) root.classList.remove('mouse'); }, true);
}

/** The click came from a mouse or a tap (a click made with Enter or Space has detail 0). */
export const pointerClick = (e: { detail: number }): boolean => e.detail > 0;

/** For a panel of controls beside push-to-talk, which ignores Space while a slider, a list or a switch has the focus: after a pointer use the
 *  control lets go of it; a keyboard user keeps it. A slider lets go when the drag ends, a list when a choice is made (not while it is open).
 *  Use it as an attachment on the panel. Returns the cleanup. */
export function releasePointerFocus(panel: HTMLElement): () => void {
  const doc = panel.ownerDocument;
  // In a timeout: after the control's own events. Still the focus, and still a pointer (a key that moves focus takes the class away).
  const drop = (el: Element) => setTimeout(() => { if (doc.activeElement === el && doc.documentElement.classList.contains('mouse')) (el as HTMLElement).blur(); });
  const change = (e: Event) => { drop(e.target as Element); };
  const up = (e: Event) => { if ((e.target as HTMLInputElement).type === 'range') drop(e.target as Element); };
  const click = (e: MouseEvent) => {
    const t = e.target as Element, el = t.closest('button, a, input[type=checkbox]') ?? t.closest('label')?.control;
    if (el && pointerClick(e)) drop(el);
  };
  panel.addEventListener('change', change);
  panel.addEventListener('pointerup', up);
  panel.addEventListener('pointercancel', up);
  panel.addEventListener('click', click);
  return () => {
    panel.removeEventListener('change', change);
    panel.removeEventListener('pointerup', up);
    panel.removeEventListener('pointercancel', up);
    panel.removeEventListener('click', click);
  };
}

/** After a mouse click or a tap, the button lets go of focus, so a later Space or Enter does not press it again (the Listen, Auto Listen and
 *  Enable PTT toggles: Space is push-to-talk). A button pressed from the keyboard keeps focus. */
export function releaseAfterPointer(e: MouseEvent): void {
  if (pointerClick(e)) (e.currentTarget as HTMLElement | null)?.blur();
}
