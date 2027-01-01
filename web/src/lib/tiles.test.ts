// The tile list shared by the Dashboard, the Now calling bar and the Listen keeper. Run with `npm test`. Placeholder data only.
import test from 'node:test';
import assert from 'node:assert/strict';
import { bmWatched, busyOf, destStep, destText, dropsText, followSlot, heardKey, linkDrops, linkIsDown, listenable, listenTiles, localTxText, startSlot, tileModels, type TileActs } from './tiles.ts';
import type { ModeInfo, NodeJSON } from './types';

const acts = { unlinkSlot() {}, unlinkMode() {}, reconnectSlot() {}, followTalker: (() => undefined) as unknown as TileActs['followTalker'] } satisfies TileActs;
const inp = (node: object, modes: object[]) => ({ node: node as NodeJSON, modes: modes as ModeInfo[], favorites: [], bm: null, nowcalling: null });
const asl = { name: 'asl', title: 'AllStar' };

test('single tile: connected is listenable, not connected is not, no mode has none', () => {
  const on = tileModels(inp({ active: 'asl', mode: { state: 'connected', target: { id: '1999' } }, radio: {} }, [asl]), acts);
  assert.deepEqual(slotsOf(on), [0]);
  const off = tileModels(inp({ active: 'asl', mode: { state: 'idle' }, radio: {} }, [asl]), acts);
  assert.equal(off.length, 1);
  assert.deepEqual(slotsOf(off), []);
  assert.deepEqual(slotsOf(tileModels(inp({ active: '', radio: {} }, [asl]), acts)), []);
});

test('split timeslots: one tile per slot, an empty slot is not listenable', () => {
  const node = { split: true, radio: {}, slots: [{ slot: 1, active: 'asl', mode: { state: 'connected', target: { id: '1999' } } }, { slot: 2 }] };
  const tiles = tileModels(inp(node, [asl]), acts);
  assert.deepEqual(tiles.map((m) => m.slot), [1, 2]);
  assert.deepEqual(slotsOf(tiles), [1]);
});

test('listenable: needs a mode, not idle, not the other slot\'s tile', () => {
  assert.equal(listenable({ mode: 'bm' }), true);
  assert.equal(listenable({ mode: '' }), false);
  assert.equal(listenable({ mode: 'bm', idle: true }), false);
  assert.equal(listenable({ mode: 'bm', uses: 'BrandMeister uses TS2' }), false);
});

test('heardKey follows mode and target of the heard tile; null when it is gone', () => {
  const a = [{ slot: 1 as const, mode: 'bm', cur: '91', head: 'TG 91' }, { slot: 2 as const, mode: 'bm', cur: '9', head: 'TG 9' }];
  assert.equal(heardKey(a, 1), 'bm|91|');
  assert.notEqual(heardKey(a, 1), heardKey([{ ...a[0], cur: '92', head: 'TG 92' }], 1));
  assert.equal(heardKey(a, 0), null);
  assert.equal(heardKey(a, -1), null);
});

test('bmWatched only for a homebrew BrandMeister mode', () => {
  const bm = { name: 'bm', connection: 'homebrew' };
  assert.equal(bmWatched({ active: 'bm', radio: {} } as unknown as NodeJSON, [bm] as unknown as ModeInfo[]), true);
  assert.equal(bmWatched({ active: 'asl', radio: {} } as unknown as NodeJSON, [bm, asl] as unknown as ModeInfo[]), false);
  assert.equal(bmWatched(null, []), false);
});

const slotsOf = (m: ReturnType<typeof tileModels>) => listenTiles(m).filter(listenable).map((x) => x.slot);
const t = (slot: 0 | 1 | 2, o: object = {}) => ({ slot, mode: 'bm', ...o });

test('startSlot: the timeslot picked last if it is connected, else the one with a call, else the first connected one', () => {
  assert.equal(startSlot([t(1), t(2, { live: 'remote' })], 1), 1);
  assert.equal(startSlot([t(1), t(2, { live: 'remote' })], 0), 2);
  assert.equal(startSlot([t(1), t(2)], 0), 1);
  assert.equal(startSlot([t(1, { idle: true }), t(2)], 1), 2); // nothing to hear on the picked one
  assert.equal(startSlot([t(1, { idle: true }), t(2, { idle: true })], 2), 2);
  assert.equal(startSlot([t(0)], 2), 0); // a radio without timeslots
  assert.equal(startSlot([], 1), 0);
});

test('followSlot: Listen stays on its timeslot, and waits there while nothing is connected', () => {
  assert.deepEqual(followSlot([t(1), t(2, { live: 'remote' })], 1, 1), { only: 1, slot: 1 });
  assert.deepEqual(followSlot([t(1, { idle: true }), t(2, { live: 'remote' })], 1, 1), { only: 1, slot: -1 }); // never to the other one by itself
  assert.deepEqual(followSlot([t(1), t(2)], 2, 1), { only: 2, slot: 2 }); // picked in the bar
  assert.deepEqual(followSlot([t(1, { mode: '' }), t(2)], 1, 1), { only: 2, slot: 2 }); // one mode left: that one
  assert.deepEqual(followSlot([t(1), t(2, { uses: 'x' })], 2, -1), { only: 1, slot: 1 });
  assert.deepEqual(followSlot([t(0)], 2, 2), { only: 2, slot: 0 }); // the hat has no timeslots any more
  assert.deepEqual(followSlot([t(1), t(2)], 0, 0), { only: 1, slot: 1 });
  assert.deepEqual(followSlot([t(0, { mode: '' })], 0, 0), { only: 0, slot: -1 });
});

test('destStep: another mode, target or timeslot has moved; a call hang and a link that comes back have not', () => {
  const at = (last: Parameters<typeof destStep>[0], m: Parameters<typeof destStep>[1]) => destStep(last, m);
  const hang = (tg: number) => ({ hang: { tg, until: '' } });
  let s = at(null, t(1, { cur: '91' }));
  assert.deepEqual(s, { last: { slot: 1, mode: 'bm', to: '91', on: true }, moved: true, lost: false });
  assert.equal(at(s.last, t(1, { cur: '91' })).moved, false);
  assert.equal(at(s.last, t(1, { cur: '92' })).moved, true);
  assert.equal(at(s.last, t(2, { cur: '91' })).moved, true);
  assert.equal(at(s.last, t(1, { cur: '91', mode: 'tgif' })).moved, true);
  s = at(s.last, undefined); // the tile is gone for a moment
  s = at(s.last, t(1));
  assert.deepEqual([s.moved, s.lost], [false, true]); // disconnected: a transmission ends
  assert.equal(at(s.last, t(1)).lost, false);
  assert.equal(at(s.last, t(1, { cur: '91' })).moved, false);
  assert.equal(at(s.last, t(1, { cur: '3100' })).moved, true);
  // Statics only: a call on 3100 ends, its hang is answered, and the node tunes 3100 while the key is held.
  s = at(at(null, t(1)).last, t(1, hang(3100)));
  assert.equal(s.moved, false);
  assert.equal(at(s.last, t(1, { cur: '3100' })).moved, false);
  assert.equal(at(s.last, t(1, { cur: '91' })).moved, true);
});

test('destText: where the browser would talk', () => {
  assert.equal(destText({ cur: '93', head: 'TG 93' }, 0), '93');
  assert.equal(destText({ cur: '00123', head: 'US-Example' }, 0), 'US-Example');
  assert.equal(destText({ cur: '91', head: 'Static 3100', linkDown: true }, 0), '91'); // a key-up links it again
  assert.equal(destText({ head: 'Static 3100', hang: { tg: 3100, until: '1970-01-01T00:00:10Z' } }, 5000), '3100');
  assert.equal(destText({ head: 'Static 3100', hang: { tg: 3100, until: '1970-01-01T00:00:10Z' } }, 15000), '');
  assert.equal(destText({ head: 'Not connected' }, 0), '');
});

test('hang: passed through only while the tile is listening', () => {
  const hang = { tg: 3100, until: '2026-01-01T00:00:10Z' };
  const dmr = { name: 'dmr', title: 'DMR+', statics: [{ slot: 2, group: 3100 }] };
  const one = (mode: object) => tileModels(inp({ active: 'dmr', mode, radio: {} }, [dmr]), acts)[0];
  const on = one({ state: 'connected', hang });
  assert.equal(on.listening, true);
  assert.deepEqual(on.hang, hang);
  assert.equal('hang' in one({ state: 'connected' }), false);
  const linked = one({ state: 'connected', target: { id: '91' }, hang });
  assert.equal(linked.listening, false);
  assert.equal('hang' in linked, false);
});

test('rx: the talkgroup of the network talker on a tile with statics or a connected talkgroup', () => {
  const dmr = { name: 'dmr', title: 'DMR+', statics: [{ slot: 2, group: 3100 }] };
  const one = (mode: object) => tileModels(inp({ active: 'dmr', mode, radio: {} }, [dmr]), acts)[0];
  const talker = (target: string) => ({ since: '2026-01-01T00:00:00Z', target });
  assert.equal(one({ state: 'connected', talker: talker('91') }).rx, 91);
  assert.equal('rx' in one({ state: 'connected' }), false);
  assert.equal('rx' in one({ state: 'connected', talker: talker('abc') }), false);
  // A connected talkgroup says receiving too (the tile is marked tuned).
  const tuned = one({ state: 'connected', target: { id: '91' }, talker: talker('91') });
  assert.equal(tuned.rx, 91);
  assert.equal(tuned.tuned, true);
  assert.equal(one({ state: 'connected' }).tuned, false);
  assert.equal('rx' in one({ state: 'connected', talker: { ...talker('91'), via: 'rf' } }), false); // our own radio's call
});

test('the static order of the mode drives the statics title and list; unlisted ones follow by number', () => {
  const dmr = { name: 'dmr', title: 'DMR+', statics: [{ slot: 2, group: 3100 }, { slot: 2, group: 3125 }, { slot: 2, group: 3181 }] };
  const tile = (staticOrder?: Record<string, number[]>) => tileModels({ ...inp({ active: 'dmr', mode: { state: 'connected' }, radio: {} }, [dmr]), staticOrder }, acts)[0];
  assert.equal(tile().head, 'Static 3100 · 3125 · 3181');
  const t = tile({ dmr: [3181, 3100], bm: [3125] });
  assert.equal(t.head, 'Static 3181 · 3100 · 3125');
  assert.deepEqual(t.statics, [3181, 3100, 3125]);
});

test('IPSC3 link down: the tuned talkgroup is marked and Relink tunes it again on its slot', () => {
  const dmr = { name: 'dmr', title: 'IPSC3 US' };
  const calls: [string, string, number][] = [];
  const a = { ...acts, reconnectSlot(mode: string, t: { id: string }, slot: number) { calls.push([mode, t.id, slot]); } } satisfies TileActs;
  const node = (linkDown?: object[]) => ({ active: 'dmr', mode: { state: 'connected', target: { id: '3120', slot: 2 }, ...(linkDown ? { linkDown } : {}) }, radio: {} });
  const [up] = tileModels(inp(node(), [dmr]), a);
  assert.equal(up.linkDown, undefined);
  assert.equal(up.relink, undefined);
  const [down] = tileModels(inp(node([{ slot: 0, tg: 3120 }]), [dmr]), a);
  assert.equal(down.linkDown, true);
  assert.equal(down.cur, '3120', 'the tune is kept');
  down.relink?.();
  assert.deepEqual(calls, [['dmr', '3120', 2]]);
  // Another talkgroup's link is not this tile's.
  assert.equal(tileModels(inp(node([{ slot: 0, tg: 91 }]), [dmr]), a)[0].linkDown, undefined);
});

test('IPSC3 link down with a call channel: the tile is back on the static, names the timed-out talkgroup and keeps Relink and X', () => {
  const dmr = { name: 'dmr', title: 'IPSC3 US', statics: [{ slot: 2, group: 3100 }] };
  const unlinked: string[] = [];
  const a = { ...acts, unlinkMode() { unlinked.push('mode'); } } satisfies TileActs;
  const node = (linkDown?: object[]) => ({ active: 'dmr', mode: { state: 'connected', target: { id: '91' }, ...(linkDown ? { linkDown } : {}) }, radio: {} });
  const [up] = tileModels(inp(node(), [dmr]), a);
  assert.equal(up.head, '91');
  assert.equal(up.listening, false);
  const [down] = tileModels(inp(node([{ slot: 0, tg: 91 }]), [dmr]), a);
  assert.equal(down.head, 'Static 3100');
  assert.ok(down.fit, 'the head is the statics line');
  assert.equal(down.listening, true);
  assert.equal(down.linkDown, true);
  assert.equal(down.downLabel, 'TG 91');
  assert.equal(down.cur, '91', 'the tune is kept');
  assert.ok(down.relink);
  assert.equal(down.reconnect, undefined);
  assert.equal(down.unlink?.label, 'Disconnect TG 91');
  down.unlink?.fn();
  assert.deepEqual(unlinked, ['mode']);
  // Listen goes on: the heard tile's key does not change when the link times out.
  assert.equal(heardKey([up], 0), heardKey([down], 0));
  // Unlinked: the call channel, listening, no timed-out talkgroup.
  const [idle] = tileModels(inp({ active: 'dmr', mode: { state: 'connected' }, radio: {} }, [dmr]), a);
  assert.equal(idle.head, 'Static 3100');
  assert.equal(idle.listening, true);
  assert.equal(idle.linkDown, undefined);
  // The network's name goes after the number: the head shows 3100 by then.
  const named = { active: 'dmr', mode: { state: 'connected', target: { id: '91', name: 'WorldWide' }, linkDown: [{ slot: 0, tg: 91 }] }, radio: {} };
  assert.equal(tileModels(inp(named, [dmr]), a)[0].downLabel, 'TG 91 WorldWide');
});

test('IPSC3 link up: the tile counts down to the drop, and holds while a call keeps it', () => {
  const dmr = { name: 'dmr', title: 'IPSC3 US', statics: [{ slot: 2, group: 3100 }] };
  const node = (linkUp: object[]) => ({ active: 'dmr', mode: { state: 'connected', target: { id: '91', name: 'WorldWide' }, linkUp }, radio: {} });
  const until = '2026-12-21T12:01:12Z', now = Date.parse('2026-12-21T12:00:00Z');
  const [t] = tileModels(inp(node([{ slot: 2, tg: 91, until, seconds: 88 }]), [dmr]), acts);
  assert.equal(t.head, '91');
  assert.equal(t.linkDown, undefined);
  assert.deepEqual(t.drops, { until: Date.parse(until), seconds: 88 });
  assert.equal(dropsText(t.drops!, now), '1:12');
  assert.equal(dropsText(t.drops!, now + 71_500), '0:01');
  assert.equal(dropsText(t.drops!, now + 80_000), '0:00', 'never below zero');
  // Held by a call: the full window, no countdown.
  const [held] = tileModels(inp(node([{ slot: 2, tg: 91, seconds: 88 }]), [dmr]), acts);
  assert.deepEqual(held.drops, { seconds: 88 });
  assert.equal(dropsText(held.drops!, now), '1:28');
  // Another talkgroup, or another slot of a per-slot tile, is not this one.
  assert.equal(linkDrops({ linkUp: [{ slot: 2, tg: 3120, seconds: 88 }] }, '91'), undefined);
  assert.equal(linkDrops({ linkUp: [{ slot: 1, tg: 91, seconds: 88 }] }, '91', 2), undefined);
  assert.equal(tileModels(inp(node([]), [dmr]), acts)[0].drops, undefined);
});

test('linkIsDown: matches the talkgroup, and the slot of a per-slot tile', () => {
  const st = { linkDown: [{ slot: 1, tg: 3120 }] };
  assert.equal(linkIsDown(st, '3120'), true);
  assert.equal(linkIsDown(st, '3120', 1), true);
  assert.equal(linkIsDown(st, '3120', 2), false);
  assert.equal(linkIsDown(st, '91'), false);
  assert.equal(linkIsDown(undefined, '3120'), false);
  assert.equal(linkIsDown(st, undefined), false);
});

test('a listen-only D-Star reflector marks the tile listen only, only while connected', () => {
  const dstar = { name: 'dstar', title: 'D-Star' };
  const node = (state: string, receiveOnly?: boolean) => ({ active: 'dstar', mode: { state, target: { id: 'REF001 C' }, ...(receiveOnly ? { receiveOnly } : {}) }, radio: {} });
  assert.equal(tileModels(inp(node('connected', true), [dstar]), acts)[0].listenOnly, true);
  assert.equal(tileModels(inp(node('connected'), [dstar]), acts)[0].listenOnly, undefined);
  assert.equal(tileModels(inp(node('connecting', true), [dstar]), acts)[0].listenOnly, undefined);
  const split = { split: true, radio: {}, slots: [{ slot: 1, active: 'dstar', mode: { state: 'connected', target: { id: 'REF001 C' }, receiveOnly: true } }, { slot: 2 }] };
  assert.deepEqual(tileModels(inp(split, [dstar]), acts).map((m) => m.listenOnly), [true, undefined]);
});

test('local transmission: names where it goes, or says it went nowhere', () => {
  const line = (mode: object, radio: object = {}, info: object = { name: 'bm', title: 'BrandMeister', targetLabel: 'Talkgroup' }) => {
    const name = (info as { name: string }).name;
    const [m] = tileModels(inp({ active: name, mode, radio: { rxActive: true, ...radio } }, [info]), acts);
    return [!!m.notLinked, localTxText(m, (info as { title: string }).title)];
  };
  assert.deepEqual(line({ state: 'connected', target: { id: '3100' } }), [false, 'Radio · sending to TG 3100']);
  assert.deepEqual(line({ state: 'connected', target: { id: '1999' } }, {}, { name: 'allstar', title: 'ASL' }), [false, 'Radio · sending to 1999']);
  assert.deepEqual(line({ state: 'connected', target: { id: '2000', incoming: true } }, {}, { name: 'allstar', title: 'ASL' }), [false, 'Radio · sending to 2000']);
  assert.deepEqual(line({ state: 'ready' }, { rxNotLinked: true }), [true, 'Not linked, transmission was not sent']);
  assert.deepEqual(line({ state: 'ready' }, { kind: 'mmdvm', rxNotLinked: true }), [true, 'Not linked, transmission was not sent']); // a YSF hat
  // The Parrot links to nothing; a hat's radio chooses its own talkgroup.
  assert.deepEqual(line({ state: 'connected' }, {}, { name: 'echotest', title: 'Parrot' }), [false, 'Radio · sending to Parrot']);
  assert.deepEqual(line({ state: 'connected', target: { id: '3100' } }, { kind: 'mmdvm' }), [false, 'Radio · sending to BrandMeister']);
  // The flag means nothing once the transmission is over.
  assert.equal(tileModels(inp({ active: 'bm', mode: { state: 'ready' }, radio: { rxNotLinked: true } }, [{ name: 'bm', title: 'BrandMeister', targetLabel: 'Talkgroup' }]), acts)[0].notLinked, false);
});

test('who holds the tile for push-to-talk', () => {
  const c = { localTx: false } as Parameters<typeof busyOf>[0];
  assert.equal(busyOf(c, 'N0CALL'), null);
  assert.equal(busyOf({ ...c, localTx: true }, 'N0CALL'), 'N0CALL');
  assert.equal(busyOf({ ...c, talker: { via: 'web' } as never }, 'N0CALL'), 'Web');
  assert.equal(busyOf({ ...c, talker: { id: 1234567 } as never }, ''), 'ID 1234567');
  assert.equal(busyOf({ ...c, now: { call: 'N1CALL' } as never }, ''), 'N1CALL');
});

test('the AllStar tile says HD on a link with Opus, only while it is linked', () => {
  const hd = (c?: string, state = 'connected', opus?: string) => tileModels(inp({
    active: 'allstar', radio: {}, mode: { state, target: { id: '2000' }, link: { codec: c } },
  }, [{ name: 'allstar', title: 'ASL', settings: { values: opus ? { opus } : {} } }]), acts)[0].hd;
  assert.equal(hd('opus'), 'on');
  assert.equal(hd('ulaw'), undefined);
  assert.equal(hd('opus', 'connecting'), undefined);
  assert.equal(hd(), undefined);
  // HD connections off: the tile says so, linked or not; a link that is HD anyway (an incoming one) wins.
  assert.equal(hd('ulaw', 'connected', 'false'), 'off');
  assert.equal(hd(undefined, 'ready', 'false'), 'off');
  assert.equal(hd('opus', 'connected', 'false'), 'on');
  assert.equal(hd('ulaw', 'connected', 'true'), undefined);
});

test('HD off shows on the ASL tile only', () => {
  const models = tileModels(inp({ active: 'echolink', radio: {}, mode: { state: 'ready' } }, [{ name: 'echolink', title: 'EchoLink', settings: { values: { opus: 'false' } } }]), acts);
  assert.equal(models[0].hd, undefined);
});
