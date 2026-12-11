// Run with `npm test`.
import test from 'node:test';
import assert from 'node:assert/strict';
import { focusAfterRemove } from './focusafter';

test('focusAfterRemove: next row, previous when last, empty when none left', () => {
  assert.equal(focusAfterRemove(['a', 'b', 'c'], 'a'), 'b');
  assert.equal(focusAfterRemove(['a', 'b', 'c'], 'b'), 'c');
  assert.equal(focusAfterRemove(['a', 'b', 'c'], 'c'), 'b');
  assert.equal(focusAfterRemove(['a'], 'a'), '');
});
