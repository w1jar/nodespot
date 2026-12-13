import { test } from 'node:test';
import assert from 'node:assert/strict';
import { movesFocus, pointerClick } from './focusmode.ts';

test('movesFocus: navigation keys bring the ring back, Esc and others do not', () => {
  for (const k of ['Tab', 'ArrowDown', 'ArrowLeft', 'Home', 'End', 'PageDown']) assert.equal(movesFocus(k), true, k);
  for (const k of ['Escape', 'Enter', ' ', 'a', 'Shift', 'Control']) assert.equal(movesFocus(k), false, k);
});

test('pointerClick: a mouse click or tap, not Enter or Space', () => {
  assert.equal(pointerClick({ detail: 1 }), true);
  assert.equal(pointerClick({ detail: 2 }), true);
  assert.equal(pointerClick({ detail: 0 }), false);
});
