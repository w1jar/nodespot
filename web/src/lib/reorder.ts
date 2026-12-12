// The pure logic of drag-to-reorder lists (favorites of a mode, the Pinned row). The Reorder component measures the items and feeds
// this module; nothing here touches the DOM.

/** A box in the list's own coordinates (the offset of an item inside its container). */
export interface Box { x: number; y: number; w: number; h: number }

/** A copy of `list` with the item at `from` moved to index `to` (the others shift by one). Out-of-range indexes return an unchanged copy. */
export function moveItem<T>(list: readonly T[], from: number, to: number): T[] {
  const out = list.slice();
  if (from < 0 || from >= out.length || to < 0 || to >= out.length || from === to) return out;
  const [x] = out.splice(from, 1);
  out.splice(to, 0, x);
  return out;
}

/** The distance from a point to a box: 0 inside it. */
function distance(p: { x: number; y: number }, b: Box): number {
  const dx = Math.max(b.x - p.x, 0, p.x - (b.x + b.w)), dy = Math.max(b.y - p.y, 0, p.y - (b.y + b.h));
  return Math.hypot(dx, dy);
}

/**
 * The index a dragged item goes to when the pointer is at `p`: the item whose box holds the point, else the nearest box (a point in a
 * gap, or past the last item, still picks one). Works for a column, a wrapping row and a grid because it only looks at boxes. Boxes
 * are those of the list before the drag; -1 for an empty list.
 */
export function targetIndex(p: { x: number; y: number }, boxes: readonly Box[]): number {
  let best = -1, bestD = Infinity, bestC = Infinity;
  boxes.forEach((b, i) => {
    const d = distance(p, b), c = Math.hypot(p.x - (b.x + b.w / 2), p.y - (b.y + b.h / 2));
    if (d < bestD || (d === bestD && c < bestC)) { best = i; bestD = d; bestC = c; }
  });
  return best;
}

/**
 * Where each item sits while item `from` is dragged over index `to`: an item between the two moves into the box of its neighbour
 * (one place towards `from`), every other item stays. Returns the offset to translate each item by, in the order of `boxes`; the
 * dragged item itself gets {0, 0} (it follows the pointer).
 */
export function shifts(boxes: readonly Box[], from: number, to: number): { dx: number; dy: number }[] {
  return boxes.map((b, i) => {
    let j = i;
    if (i !== from) {
      if (from < to && i > from && i <= to) j = i - 1;
      else if (from > to && i >= to && i < from) j = i + 1;
    }
    return { dx: boxes[j].x - b.x, dy: boxes[j].y - b.y };
  });
}

/** The index a key moves the item at `i` of `n` to: ArrowUp and ArrowLeft one earlier, ArrowDown and ArrowRight one later; null for another key or at the end. */
export function keyTarget(key: string, i: number, n: number): number | null {
  const j = key === 'ArrowUp' || key === 'ArrowLeft' ? i - 1 : key === 'ArrowDown' || key === 'ArrowRight' ? i + 1 : i;
  return j === i || j < 0 || j >= n ? null : j;
}

/** True when two lists of ids are the same in the same order. */
export const sameOrder = (a: readonly number[], b: readonly number[]): boolean => a.length === b.length && a.every((x, i) => x === b[i]);

/** The screen reader text after an item moved: "Main hub, position 2 of 5". */
export const moveAnnouncement = (name: string, index: number, n: number): string => `${name}, position ${index + 1} of ${n}`;

/**
 * The full id order after a subset was re-ordered: the ids of `oldSub` (a subset of `all`) keep their positions in `all` as a set, and
 * `newSub` (the same ids in their new sequence) fills those positions in order. Ids outside the subset stay where they are.
 */
export function replaceInPlace(all: readonly number[], oldSub: readonly number[], newSub: readonly number[]): number[] {
  const inSub = new Set(oldSub);
  let k = 0;
  return all.map((id) => (inSub.has(id) && k < newSub.length ? newSub[k++] : id));
}
