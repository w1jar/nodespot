import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { dmrDuplex, dmrSlot, dmrStaticAvailable } from './dmr.ts';

describe('DMR+ static helpers', () => {
  it('shows for administrators on DMR+ only', () => {
    assert.equal(dmrStaticAvailable({ name: 'dmr' }, true), true);
    assert.equal(dmrStaticAvailable({ name: 'dmr' }, false), false);
    assert.equal(dmrStaticAvailable({ name: 'bm' }, true), false);
    assert.equal(dmrStaticAvailable(undefined, true), false);
  });
  it('keeps the slot on a duplex hat and uses TS2 otherwise', () => {
    assert.equal(dmrSlot(true, 1), 1);
    assert.equal(dmrSlot(true, 2), 2);
    assert.equal(dmrSlot(true, undefined), 2);
    assert.equal(dmrSlot(false, 1), 2);
    assert.equal(dmrDuplex({ staticsDuplex: true }), true);
    assert.equal(dmrDuplex(undefined), false);
  });
});
