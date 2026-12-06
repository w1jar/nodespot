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
