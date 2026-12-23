import { test } from 'node:test';
import assert from 'node:assert/strict';
import { clickOutside, initOutsideClick } from './outsideclick.ts';

const on: Record<string, (e: unknown) => void> = {};
initOutsideClick({ addEventListener: (type: string, f: (e: unknown) => void) => { on[type] = f; } } as unknown as Document);

const backdrop = { name: 'backdrop' } as unknown as Node, text = { name: 'text' } as unknown as Node;
const outside = (t: Node) => t === backdrop;
/** Press on one element, release on another; the browser sends the click to the element around both. */
function mouse(from: Node, to: Node): boolean {
  on.pointerdown({ target: from }); on.pointerup({ target: to });
  return clickOutside({ target: from === to ? from : backdrop, detail: 1 }, outside);
}

test('clickOutside: a click on the backdrop closes', () => assert.equal(mouse(backdrop, backdrop), true));
test('clickOutside: a click in the popup does not', () => assert.equal(mouse(text, text), false));
test('clickOutside: pressed in the popup, released on the backdrop', () => assert.equal(mouse(text, backdrop), false));
test('clickOutside: pressed on the backdrop, released in the popup', () => assert.equal(mouse(backdrop, text), false));
test('clickOutside: a drag does not affect the next click', () => { mouse(text, backdrop); assert.equal(mouse(backdrop, backdrop), true); });
test('clickOutside: a key click (detail 0) ignores the last press', () => {
  mouse(text, text);
  assert.equal(clickOutside({ target: backdrop, detail: 0 }, outside), true);
  assert.equal(clickOutside({ target: text, detail: 0 }, outside), false);
});
