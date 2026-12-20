import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { ipsc3Items, ipsc3Label, ipsc3Note, ipsc3Server, ipsc3Statics, ipsc3Tag, ipsc3TagOf, masterHost } from './ipsc3.ts';
import type { IPSC3Server } from './types.ts';

const vk: IPSC3Server = {
  id: 'ipsc3-vkdmr', name: 'VKDMR', hosts: ['ipsc3.vkdmr.com', '44.136.160.146'],
  talkgroups: [
    { tg: 1, name: 'World Wide', slot: 1, campTimeout: 90 },
    { tg: 5, name: 'News Broadcast', slot: 1, campTimeout: 300 },
    { tg: 505, name: 'VKDMR Call Channel', slot: 2, static: true, campTimeout: 90 },
    { tg: 530, name: 'NZ Call Channel', slot: 1, listenOnly: true },
  ],
};
const bare: IPSC3Server = { id: 'ipsc3-zl', name: 'ZL', hosts: ['zl.ipsc3.net'] };

describe('IPSC3 server of a master address', () => {
  it('strips the port and matches any host or address, any case', () => {
    assert.equal(masterHost(' IPSC3.VKDMR.com:55555 '), 'ipsc3.vkdmr.com');
    assert.equal(masterHost('44.136.160.146'), '44.136.160.146');
    assert.equal(masterHost('[::1]:55555'), '::1');
    assert.equal(masterHost('host.example.'), 'host.example');
    assert.equal(masterHost(undefined), '');
    assert.equal(ipsc3Server([bare, vk], 'ipsc3.vkdmr.com:55555')?.id, 'ipsc3-vkdmr');
    assert.equal(ipsc3Server([bare, vk], '44.136.160.146')?.id, 'ipsc3-vkdmr');
    assert.equal(ipsc3Server([bare, vk], 'ZL.ipsc3.net')?.id, 'ipsc3-zl');
    assert.equal(ipsc3Server([bare, vk], 'master.brandmeister.network'), undefined);
    assert.equal(ipsc3Server([bare, vk], ''), undefined);
    assert.equal(ipsc3Server([bare, vk], undefined), undefined);
    // The Server setting: DMR+ IPSC2 never is one, IPSC3 is one also when the node does not know the master.
    assert.equal(ipsc3Server([bare, vk], 'ipsc3.vkdmr.com', 'ipsc2'), undefined);
    assert.equal(ipsc3Server([bare, vk], 'ipsc3.vkdmr.com', 'ipsc3')?.id, 'ipsc3-vkdmr');
    assert.deepEqual(ipsc3Server([bare, vk], 'new.example:55555', 'ipsc3'), { id: '', name: 'new.example', hosts: ['new.example'], talkgroups: [] });
    assert.equal(ipsc3Server([bare, vk], 'new.example', ''), undefined);
  });
});

describe('IPSC3 talkgroups in the tuner', () => {
  it('items carry the tag as detail; the label shows it', () => {
    const items = ipsc3Items(vk);
    assert.deepEqual(items.map((i) => i.value), ['1', '5', '505', '530']);
    assert.equal(items[0].detail, undefined);
    assert.equal(ipsc3Label(items[2]), '505 VKDMR Call Channel (call channel)');
    assert.equal(ipsc3Label(items[3]), '530 NZ Call Channel (listen only)');
    assert.equal(ipsc3Label(items[0]), '1 World Wide');
    assert.deepEqual(ipsc3Items(undefined), []);
    assert.deepEqual(ipsc3Items(bare), []);
  });
  it('tags', () => {
    assert.equal(ipsc3Tag({ static: true, listenOnly: true }), 'call channel, listen only');
    assert.equal(ipsc3Tag({}), '');
    assert.equal(ipsc3TagOf(vk, '505'), 'call channel');
    assert.equal(ipsc3TagOf(vk, 530), 'listen only');
    assert.equal(ipsc3TagOf(vk, '1'), '');
    assert.equal(ipsc3TagOf(vk, 'abc'), '');
    assert.equal(ipsc3TagOf(undefined, '505'), '');
  });
  it('the call channel is the only static, on its slot on a duplex hat, else TS2', () => {
    assert.deepEqual(ipsc3Statics(vk, true), [{ slot: 2, tg: 505, kind: 'static' }]);
    assert.deepEqual(ipsc3Statics({ ...vk, talkgroups: [{ tg: 9, static: true, slot: 1 }] }, true), [{ slot: 1, tg: 9, kind: 'static' }]);
    assert.deepEqual(ipsc3Statics({ ...vk, talkgroups: [{ tg: 9, static: true, slot: 1 }] }, false), [{ slot: 2, tg: 9, kind: 'static' }]);
    assert.deepEqual(ipsc3Statics(bare, true), []);
  });
  it('the note names the call channel and the idle time', () => {
    assert.equal(ipsc3Note(vk), 'IPSC3: the call channel TG 505 is static on the server; another talkgroup links when you tune it or key up on it, and drops after 90 to 300 s idle.');
    assert.equal(ipsc3Note({ ...vk, talkgroups: [{ tg: 505, static: true }, { tg: 1, campTimeout: 90 }, { tg: 2, campTimeout: 90 }] }), 'IPSC3: the call channel TG 505 is static on the server; another talkgroup links when you tune it or key up on it, and drops after 90 s idle.');
    assert.equal(ipsc3Note(bare), 'IPSC3: a talkgroup links when you tune it or key up on it, and drops after a while with no voice.');
    assert.equal(ipsc3Note(undefined), '');
  });
});
