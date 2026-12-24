import { test } from 'node:test';
import assert from 'node:assert/strict';
import { changedNames, changedPaths, mergeDraft } from './draft.ts';

type S = { callsign: string; radio: { squelch?: number | null; tone?: string; filter?: Record<string, boolean> } };
const base: S = { callsign: 'N0CALL', radio: { squelch: 4, tone: '100.0' } };

test('changedPaths names nested changes; an emptied unset box is no change', () => {
  assert.deepEqual(changedPaths(base, structuredClone(base)), []);
  assert.deepEqual(changedPaths(base, { ...base, radio: { squelch: 5, tone: '100.0' } }), ['radio.squelch']);
  assert.deepEqual(changedPaths({ a: undefined }, { a: '' }), []);
  assert.deepEqual(changedPaths({ a: null }, {}), []);
  assert.deepEqual(changedPaths({ radio: {} }, { radio: { filter: { lowPass: false } } }), ['radio.filter.lowPass']);
  assert.deepEqual(changedPaths({ l: [1, 2] }, { l: [1, 3] }), ['l']);
});

test('mergeDraft writes only what the user changed over what is saved now', () => {
  const fresh: S = { callsign: 'W1ABC', radio: { squelch: 4, tone: '88.5' } };
  assert.deepEqual(mergeDraft(base, { ...base, radio: { squelch: 6, tone: '100.0' } }, fresh), { callsign: 'W1ABC', radio: { squelch: 6, tone: '88.5' } });
  assert.deepEqual(mergeDraft(base, base, fresh), fresh);
  assert.deepEqual(fresh, { callsign: 'W1ABC', radio: { squelch: 4, tone: '88.5' } }, 'fresh is not changed');
});

test('mergeDraft keeps an emptied value empty and a new object', () => {
  assert.equal(mergeDraft(base, { ...base, radio: { squelch: null, tone: '100.0' } }, base).radio.squelch, null);
  assert.deepEqual(mergeDraft(base, { ...base, radio: { ...base.radio, filter: { lowPass: false } } }, base).radio.filter, { lowPass: false });
});

test('changedNames lists each setting once, in page order', () => {
  const L = [['radio.frequencyMHz', 'Frequency'], ['radio.filter', 'Filters'], ['radio.tone', 'Tone']] as const;
  assert.deepEqual(changedNames(['radio.tone', 'radio.filter.lowPass', 'radio.filter.highPass'], L), ['Filters', 'Tone']);
  assert.deepEqual(changedNames(['radio.x'], L), ['Other settings']);
  assert.deepEqual(changedNames([], L), []);
});
