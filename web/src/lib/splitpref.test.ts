import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { parseSplitPrefs, loadSplitPrefs, saveSplitPrefs } from './splitpref.ts';

describe('split preference', () => {
  it('parses a stored map and ignores junk', () => {
    assert.deepEqual(parseSplitPrefs('{"bm":false,"dmr":true,"x":1}'), { bm: false, dmr: true });
    assert.deepEqual(parseSplitPrefs('nope'), {});
    assert.deepEqual(parseSplitPrefs('[true]'), {});
    assert.deepEqual(parseSplitPrefs(null), {});
  });
  it('survives a missing localStorage', () => {
    assert.deepEqual(loadSplitPrefs(), {});
    saveSplitPrefs({ bm: false });
  });
});
