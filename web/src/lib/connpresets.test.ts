import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { masterLabel, pickPreset, presetsOfKind, takenMasters } from './connpresets.ts';
import type { ConnectionPreset } from './types.ts';

const presets: ConnectionPreset[] = [
  { id: 'freestar', kind: 'freestar', name: 'FreeSTAR' },
  { id: 'ipsc2', kind: 'dmrplus', name: 'DMR+ IPSC2' },
  { id: 'ipsc3-vkdmr', kind: 'ipsc3', name: 'VKDMR' },
  { id: 'ipsc3-uk', kind: 'ipsc3', name: 'IPSC3 UK' },
  { id: 'ipsc3-freedmr-uk', kind: 'ipsc3', name: 'FreeDMR-UK IPSC3' },
  { id: 'custom', kind: 'dmrplus', name: 'Custom' },
];

describe('connection presets', () => {
  it('splits them by entry', () => {
    assert.deepEqual(presetsOfKind(presets, 'dmrplus').map((p) => p.id), ['ipsc2', 'custom']);
    assert.deepEqual(presetsOfKind(presets, 'freestar').map((p) => p.id), ['freestar']);
    assert.deepEqual(presetsOfKind(presets, 'ipsc3').map((p) => p.id), ['ipsc3-vkdmr', 'ipsc3-uk', 'ipsc3-freedmr-uk']);
    assert.equal(presetsOfKind([{ id: 'custom', name: 'Custom' }], 'dmrplus').length, 1);
  });
  it('knows the servers that have a connection', () => {
    const t = takenMasters([{}, { conn: { name: 'UK net', master: 'ipsc3-uk' } }, { conn: { name: 'Mine' } }, { conn: { name: 'UK 2', master: 'ipsc3-uk' } }]);
    assert.deepEqual([...t], [['ipsc3-uk', 'UK net']]);
  });
  it('starts on a server that is free', () => {
    const ipsc3 = presetsOfKind(presets, 'ipsc3');
    const taken = new Map([['ipsc3-vkdmr', 'VK']]);
    assert.equal(pickPreset(ipsc3, taken, 'custom'), 'ipsc3-uk');
    assert.equal(pickPreset(ipsc3, taken, 'ipsc3-freedmr-uk'), 'ipsc3-freedmr-uk');
    assert.equal(pickPreset(ipsc3, taken, 'ipsc3-vkdmr'), 'ipsc3-uk');
    assert.equal(pickPreset(ipsc3, new Map(ipsc3.map((p) => [p.id, 'x'])), 'ipsc3-uk'), '');
  });
  it('names the server without IPSC3', () => {
    assert.equal(masterLabel({ name: 'FreeDMR-UK IPSC3' }), 'FreeDMR-UK');
    assert.equal(masterLabel({ name: 'IPSC3 UK' }), 'IPSC3 UK');
  });
});
