// Clicks that close a popup. A press inside a popup and a release outside it (selecting text, a drag) still ends in a click event, and its target is the
// element around both: the dialog itself (which is how a click on the backdrop looks) or the page. So a popup closes only when the pointer went down
// and came up outside it.

type Mark = EventTarget | null;
let down: Mark = null, up: Mark = null;

/** Remember where the pointer last went down and came up. */
export function initOutsideClick(doc: Pick<Document, 'addEventListener'> = document): void {
  doc.addEventListener('pointerdown', (e) => { down = e.target; up = null; }, true);
  doc.addEventListener('pointerup', (e) => { up = e.target; }, true);
}

/** The whole click, press and release, was outside: `outside` says so for each element. A click made with a key (detail 0) has only its target. */
export function clickOutside(e: Pick<MouseEvent, 'target' | 'detail'>, outside: (t: Node) => boolean): boolean {
  const at = e.detail > 0 ? [e.target, down, up] : [e.target];
  return at.every((t) => !t || outside(t as Node));
}
