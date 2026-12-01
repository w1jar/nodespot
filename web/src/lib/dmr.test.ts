import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { dmrKeepLabel, dmrKeepText, dmrRowGroup, dmrSides, dmrSlot, dmrStaticAvailable, dmrStaticText, isDmrStatic, parseDmrGroup, sortedStatics } from './dmr.ts';

const duplex = { staticsDuplex: true, statics: [{ slot: 1, group: 11 }, { slot: 2, group: 21 }] };
const simplex = { staticsDuplex: false, statics: [{ slot: 2, group: 11 }] };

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
  });
  it('tells a static on its own slot', () => {
    assert.equal(isDmrStatic(duplex, 1, 11), true);
    assert.equal(isDmrStatic(duplex, 2, 11), false);
    assert.equal(isDmrStatic(duplex, 2, 21), true);
    assert.equal(isDmrStatic(simplex, 1, 11), true); // any slot on simplex
    assert.equal(isDmrStatic(simplex, undefined, 12), false);
    assert.equal(isDmrStatic(undefined, 2, 11), false);
  });
  it('labels the toggle, naming the slot only on a duplex hat', () => {
    assert.equal(dmrKeepLabel(true, 1, 91, false), 'Make TG 91 static on TS1');
    assert.equal(dmrKeepLabel(true, 2, 91, true), 'Remove static TG 91 from TS2');
    assert.equal(dmrKeepLabel(false, 2, 91, false), 'Make TG 91 static');
    assert.equal(dmrKeepLabel(false, 2, 91, true), 'Remove static TG 91');
    assert.equal(dmrKeepText(true), 'Static');
    assert.equal(dmrKeepText(false), 'Dynamic');
  });
  it('finds the group of a linked target', () => {
    assert.equal(dmrRowGroup({ id: '91' }), 91);
    assert.equal(dmrRowGroup({ id: '91', private: true }), 0);
    assert.equal(dmrRowGroup({ id: '91', incoming: true }), 0);
    assert.equal(dmrRowGroup({ id: 'abc' }), 0);
    assert.equal(dmrRowGroup({ id: '16777216' }), 0);
    assert.equal(dmrRowGroup(undefined), 0);
  });
  it('parses the add box', () => {
    assert.deepEqual(parseDmrGroup(' 91 '), { group: 91, error: '' });
    assert.equal(parseDmrGroup('').error, 'Enter a talkgroup number.');
    assert.equal(parseDmrGroup('9x').error, 'A talkgroup is a whole number.');
    assert.equal(parseDmrGroup('0').group, 0);
    assert.equal(parseDmrGroup('16777216').error, 'A talkgroup is 1 to 16777215.');
    assert.equal(parseDmrGroup(5 as unknown).group, 5);
    assert.doesNotThrow(() => parseDmrGroup(null));
  });
  it('sorts and words the statics', () => {
    assert.deepEqual(sortedStatics([{ slot: 2, group: 5 }, { slot: 1, group: 9 }, { slot: 1, group: 2 }]).map((s) => `${s.slot}:${s.group}`), ['1:2', '1:9', '2:5']);
    assert.deepEqual(sortedStatics(undefined), []);
    assert.equal(dmrStaticText(true, { slot: 1, group: 91 }), 'TG 91 · TS1');
    assert.equal(dmrStaticText(false, { slot: 2, group: 91 }), 'TG 91');
  });
  it('splits the statics into the sides of the card', () => {
    const d = dmrSides(duplex);
    assert.deepEqual(d.map((x) => `${x.label}:${x.statics.map((s) => s.group)}`), ['TS1:11', 'TS2:21']);
    const s = dmrSides({ staticsDuplex: false, statics: [{ slot: 1, group: 91 }, { slot: 2, group: 5 }] });
    assert.equal(s.length, 1);
    assert.equal(s[0].label, '');
    assert.equal(s[0].slot, 2);
    assert.deepEqual(s[0].statics.map((x) => x.group), [5, 91]);
    assert.deepEqual(dmrSides(undefined).map((x) => x.statics.length), [0]);
  });
});
