import { test } from 'node:test';
import assert from 'node:assert/strict';
import { moveItem, targetIndex, shifts, keyTarget, sameOrder, moveAnnouncement, replaceInPlace, type Box } from './reorder.ts';

// A phone's Pinned row: two columns, 100x40 boxes with a 10 px gap, five items (the last one alone).
const grid: Box[] = [0, 1, 2, 3, 4].map((i) => ({ x: (i % 2) * 110, y: Math.floor(i / 2) * 50, w: 100, h: 40 }));
// A desktop row that wraps: three boxes of different widths on the first line, one on the second.
const wrap: Box[] = [{ x: 0, y: 0, w: 80, h: 40 }, { x: 90, y: 0, w: 120, h: 40 }, { x: 220, y: 0, w: 60, h: 40 }, { x: 0, y: 50, w: 100, h: 40 }];
// A column of rows.
const col: Box[] = [0, 1, 2].map((i) => ({ x: 0, y: i * 40, w: 300, h: 36 }));

test('moveItem moves one item and leaves the input alone', () => {
  const a = [1, 2, 3, 4];
  assert.deepEqual(moveItem(a, 0, 2), [2, 3, 1, 4]);
  assert.deepEqual(moveItem(a, 3, 1), [1, 4, 2, 3]);
  assert.deepEqual(moveItem(a, 2, 2), [1, 2, 3, 4]);
  assert.deepEqual(moveItem(a, -1, 2), [1, 2, 3, 4]);
  assert.deepEqual(moveItem(a, 1, 9), [1, 2, 3, 4]);
  assert.deepEqual(a, [1, 2, 3, 4]);
});

test('targetIndex picks the box under the pointer', () => {
  assert.equal(targetIndex({ x: 50, y: 20 }, grid), 0);
  assert.equal(targetIndex({ x: 150, y: 20 }, grid), 1);
  assert.equal(targetIndex({ x: 150, y: 70 }, grid), 3);
  assert.equal(targetIndex({ x: 50, y: 120 }, grid), 4);
  assert.equal(targetIndex({ x: 100, y: 100 }, col), 2);
  assert.equal(targetIndex({ x: 250, y: 20 }, wrap), 2);
  assert.equal(targetIndex({ x: 10, y: 70 }, wrap), 3);
});

test('targetIndex takes the nearest box for a point in a gap or outside the list', () => {
  assert.equal(targetIndex({ x: 105, y: 20 }, grid), 0); // in the gap, exactly between: the nearer centre is not decided by the gap, the first wins a tie
  assert.equal(targetIndex({ x: 108, y: 20 }, grid), 1);
  assert.equal(targetIndex({ x: 50, y: 500 }, grid), 4); // far past the end
  assert.equal(targetIndex({ x: -50, y: -50 }, grid), 0);
  assert.equal(targetIndex({ x: 120, y: 140 }, grid), 4); // beside the last item, under the empty cell
  assert.equal(targetIndex({ x: 0, y: 0 }, []), -1);
});

test('shifts: items between the dragged one and its target move one place towards it', () => {
  // Drag item 0 to index 3 of the grid: items 1, 2, 3 move into the boxes of 0, 1, 2.
  const s = shifts(grid, 0, 3);
  assert.deepEqual(s[0], { dx: 0, dy: 0 });
  assert.deepEqual(s[1], { dx: -110, dy: 0 });
  assert.deepEqual(s[2], { dx: 110, dy: -50 });
  assert.deepEqual(s[3], { dx: -110, dy: 0 });
  assert.deepEqual(s[4], { dx: 0, dy: 0 });
  // Backwards: drag item 3 to index 1: items 1 and 2 move up a place; item 3 stays (it follows the pointer).
  const b = shifts(grid, 3, 1);
  assert.deepEqual(b[1], { dx: -110, dy: 50 });
  assert.deepEqual(b[2], { dx: 110, dy: 0 });
  assert.deepEqual(b[3], { dx: 0, dy: 0 });
  assert.deepEqual(b[0], { dx: 0, dy: 0 });
  // No move: nothing shifts.
  assert.ok(shifts(col, 1, 1).every((x) => x.dx === 0 && x.dy === 0));
});

test('shifts agree with moveItem', () => {
  // The box each item ends in after the shifts is the box of its index in the moved list.
  for (let from = 0; from < wrap.length; from++) for (let to = 0; to < wrap.length; to++) {
    const moved = moveItem([0, 1, 2, 3], from, to), s = shifts(wrap, from, to);
    moved.forEach((item, pos) => {
      if (item === from) return;
      assert.deepEqual({ x: wrap[item].x + s[item].dx, y: wrap[item].y + s[item].dy }, { x: wrap[pos].x, y: wrap[pos].y });
    });
  }
});

test('keyTarget: arrows move one place, stop at the ends, ignore other keys', () => {
  assert.equal(keyTarget('ArrowUp', 2, 4), 1);
  assert.equal(keyTarget('ArrowLeft', 2, 4), 1);
  assert.equal(keyTarget('ArrowDown', 2, 4), 3);
  assert.equal(keyTarget('ArrowRight', 2, 4), 3);
  assert.equal(keyTarget('ArrowUp', 0, 4), null);
  assert.equal(keyTarget('ArrowLeft', 0, 4), null);
  assert.equal(keyTarget('ArrowDown', 3, 4), null);
  assert.equal(keyTarget('ArrowRight', 3, 4), null);
  assert.equal(keyTarget('Enter', 1, 4), null);
});

test('sameOrder and the announcement', () => {
  assert.ok(sameOrder([1, 2, 3], [1, 2, 3]));
  assert.ok(!sameOrder([1, 2, 3], [1, 3, 2]));
  assert.ok(!sameOrder([1, 2], [1, 2, 3]));
  assert.equal(moveAnnouncement('Main hub', 1, 5), 'Main hub, position 2 of 5');
});

test('replaceInPlace puts the new sequence into the positions of the subset', () => {
  assert.deepEqual(replaceInPlace([1, 2, 3, 4, 5], [2, 4, 5], [5, 2, 4]), [1, 5, 3, 2, 4]);
  assert.deepEqual(replaceInPlace([1, 2, 3], [1, 2, 3], [3, 1, 2]), [3, 1, 2]);
  assert.deepEqual(replaceInPlace([1, 2, 3], [], []), [1, 2, 3]);
  assert.deepEqual(replaceInPlace([7, 8], [8], [8]), [7, 8]);
});
