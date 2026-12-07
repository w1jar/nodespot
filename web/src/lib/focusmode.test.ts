import { test } from 'node:test';
import assert from 'node:assert/strict';
import { movesFocus } from './focusmode.ts';

test('movesFocus: navigation keys bring the ring back, Esc and others do not', () => {
  for (const k of ['Tab', 'ArrowDown', 'ArrowLeft', 'Home', 'End', 'PageDown']) assert.equal(movesFocus(k), true, k);
  for (const k of ['Escape', 'Enter', ' ', 'a', 'Shift', 'Control']) assert.equal(movesFocus(k), false, k);
});
