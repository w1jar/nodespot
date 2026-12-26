import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { fitCount } from './fitstatics.ts';
import { staticsHead, staticsParts, staticsFit, rowSlotName, staticsAnalogWarning, ANALOG_STATICS_WARNING, emptyListText, lockLabel, mergeRows, orderTgs, modeStatics, pluralLabel, rowBadge, slotLine, staticsText, staticsList, hasStatics, staticsKnown, tgifLockOff, rowsSlotted, rowAction, linkedRows, canReconnect, splitBySlot, compactBadge, targetParts, hangText, monitorText, tileState, orderFavorites } from './tglist.ts';
import type { Favorite, Target } from './types.ts';

const fav = (id: number, target: string, slot?: number, label = target): Favorite => ({ id, mode: 'bm', target, label, group: '', position: id, pinned: false, pinPosition: 0, info: null, ...(slot ? { slot } : {}) });
const tg = (id: string): Target => ({ id });
const keys = (rows: { slot: number; target: string }[]) => rows.map((r) => `${r.slot}:${r.target}`);

describe('static order', () => {
  it('orderTgs puts the listed ones first in list order, the rest by number, skipping duplicates', () => {
    assert.deepEqual(orderTgs([91, 93, 94, 93, 92], [94, 99, 91]), [94, 91, 92, 93]);
    assert.deepEqual(orderTgs([93, 91], undefined), [91, 93]);
  });
  it('mergeRows orders the statics of a slot by it, then marks them movable when a slot lists two', () => {
    const st = [{ slot: 1, tg: 91, kind: 'static' as const }, { slot: 1, tg: 93, kind: 'static' as const }, { slot: 1, tg: 95, kind: 'static' as const }, { slot: 2, tg: 92, kind: 'static' as const }];
    const rows = mergeRows([fav(1, '93', 1)], st, { slotted: true, singleSlot: 2, staticOrder: [95, 92, 93] });
    assert.deepEqual(keys(rows), ['1:95', '1:93', '1:91', '2:92']);
    assert.equal(rows[1].fav?.id, 1); // a favorite that is also a static keeps the static's place
    assert.equal(rows[1].movable, undefined);
  });
  it('mergeRows without an order sorts by number', () => {
    const rows = mergeRows([], [{ slot: 2, tg: 93, kind: 'static' }, { slot: 2, tg: 91, kind: 'static' }], { slotted: false, singleSlot: 2 });
    assert.deepEqual(keys(rows), ['0:91', '0:93']);
  });
});
describe('mergeRows with tgOrder', () => {
  const st = (slot: number, tg: number) => ({ slot, tg, kind: 'static' as const });
  const o = (staticOrder?: number[]) => ({ slotted: true, singleSlot: 2, tgOrder: true, staticOrder });
  it('puts a favorite above a static when the order lists it so', () => {
    const rows = mergeRows([fav(1, '94', 2)], [st(2, 93)], o([94, 93]));
    assert.deepEqual(keys(rows), ['2:94', '2:93']);
    assert.deepEqual(rows.map((r) => !!r.tgMovable), [true, true]);
    assert.ok(rows.every((r) => r.movable === undefined));
  });
  it('keeps unlisted rows in the default order after the listed ones', () => {
    const rows = mergeRows([fav(1, '96', 2), fav(2, '95', 2)], [st(2, 93), st(2, 91)], o([95]));
    assert.deepEqual(keys(rows), ['2:95', '2:91', '2:93', '2:96']);
  });
  it('puts a linked or draft extra last and not movable', () => {
    const rows = mergeRows([fav(1, '94', 2)], [st(2, 93)], o([94, 93]), [{ target: '99', slot: 2 }, { target: '98', slot: 2, draft: true }]);
    assert.deepEqual(keys(rows), ['2:94', '2:93', '2:99', '2:98']);
    assert.deepEqual(rows.map((r) => !!r.tgMovable), [true, true, false, false]);
  });
  it('needs two orderable rows in a slot to make them movable', () => {
    const rows = mergeRows([fav(1, '94', 1)], [st(2, 93), st(2, 91)], o());
    assert.deepEqual(keys(rows), ['1:94', '2:91', '2:93']);
    assert.deepEqual(rows.map((r) => !!r.tgMovable), [false, true, true]);
  });
});
describe('mergeRows', () => {
  it('marks only the favorites that are rows of their own as movable', () => {
    const rows = mergeRows([fav(1, '94', 1), fav(2, '92', 2), fav(3, '91', 1)], [{ slot: 1, tg: 91, kind: 'static' }], { slotted: true, singleSlot: 2 }, [{ target: '99', slot: 1 }]);
    assert.deepEqual(rows.map((r) => !!r.movable), [false, true, true, false]);
    assert.equal(rows[0].fav?.id, 3);
  });
  const statics = [{ slot: 2, tg: 93, kind: 'static' as const }, { slot: 1, tg: 91, kind: 'static' as const }];
  it('puts statics first by slot then talkgroup, then the other favorites in order', () => {
    const favs = [fav(1, '94', 1), fav(2, '92', 2), fav(3, '91', 1)];
    const rows = mergeRows(favs, statics, { slotted: true, singleSlot: 2 });
    assert.deepEqual(keys(rows), ['1:91', '2:93', '1:94', '2:92']);
    assert.equal(rows[0].fav?.id, 3); // the favorite 91 on TS1 is the static row, no duplicate
    assert.deepEqual(rows.map((r) => r.kind), ['static', 'static', 'dynamic', 'dynamic']);
  });
  it('keeps the same talkgroup on two slots apart', () => {
    const rows = mergeRows([fav(1, '91', 1), fav(2, '91', 2)], [], { slotted: true, singleSlot: 2 });
    assert.deepEqual(keys(rows), ['1:91', '2:91']);
  });
  it('shows no slot on a mode without slots and merges by talkgroup', () => {
    const rows = mergeRows([fav(1, '93'), fav(2, '94')], [{ slot: 2, tg: 93, kind: 'static' }], { slotted: false, singleSlot: 2 });
    assert.deepEqual(keys(rows), ['0:93', '0:94']);
    assert.equal(rows[0].apiSlot, 2);
    assert.equal(rows[1].apiSlot, 2);
    assert.equal(rows[0].fav?.id, 1);
  });
  it('adds the linked and typed targets last, once', () => {
    const rows = mergeRows([fav(1, '92', 2)], [{ slot: 2, tg: 93, kind: 'static' }], { slotted: true, singleSlot: 2 }, [{ target: '92', slot: 2 }, { target: '95', slot: 2, name: 'Test' }, { target: '96', slot: 1, draft: true }]);
    assert.deepEqual(keys(rows), ['2:93', '2:92', '2:95', '1:96']);
    assert.equal(rows[3].draft, true);
    assert.equal(rows[2].name, 'Test');
  });
  it('keeps a node favorite with a name and no number', () => {
    const rows = mergeRows([fav(1, 'N0CALL-1', undefined, 'Home')], [], { slotted: false, singleSlot: 2 });
    assert.equal(rows[0].tg, 0);
    assert.equal(rows[0].fav?.label, 'Home');
  });
});

describe('list words', () => {
  it('pluralizes the target label', () => {
    assert.equal(pluralLabel('Talkgroup'), 'Talkgroups');
    assert.equal(pluralLabel('Reflector'), 'Reflectors');
    assert.equal(pluralLabel('Node'), 'Nodes');
    assert.equal(pluralLabel('Entry'), 'Entries');
    assert.equal(pluralLabel(undefined), 'Targets');
  });
  it('words the empty list', () => {
    assert.equal(emptyListText('Talkgroup', true), 'No talkgroups yet. Type one above, then star or lock it.');
    assert.equal(emptyListText('Reflector', false), 'No reflectors yet. Type one above, then star it.');
  });
  it('labels the lock', () => {
    assert.equal(lockLabel(true, 1, 91, false), 'Make TG 91 static on TS1');
    assert.equal(lockLabel(true, 2, 91, true), 'Remove static TG 91 from TS2');
    assert.equal(lockLabel(true, 0, 91, true), 'Remove static TG 91 from the simplex slot');
    assert.equal(rowSlotName(1), 'TS1');
    assert.equal(rowSlotName(0), 'Simplex');
    assert.equal(lockLabel(false, 2, 91, false), 'Make TG 91 static');
    assert.equal(lockLabel(false, 2, 91, true), 'Remove static TG 91');
  });
});

describe('rowBadge', () => {
  it('words the BrandMeister and DMR+ states', () => {
    const o = { statics: true, linked: false, bm: true };
    assert.equal(rowBadge('static', o), 'Static');
    // BrandMeister: a linked or unlinked non-static talkgroup has no badge (no Auto-static, no countdown), like TGIF's.
    assert.equal(rowBadge('dynamic', o), '');
    assert.equal(rowBadge('dynamic', { ...o, linked: true, detail: 'TG 92 · TS2' }), '');
    assert.equal(rowBadge('dynamic', { ...o, linked: true, detail: 'TG 92 (dynamic, may have dropped; key up)' }), '');
    // DMR+ keeps Dynamic.
    assert.equal(rowBadge('dynamic', { ...o, bm: false }), 'Dynamic');
  });
  it('calls a TGIF talkgroup Linked, never Dynamic (TGIF keeps it until changed or 4000)', () => {
    const o = { statics: true, linked: false, bm: false, tgif: true };
    assert.equal(rowBadge('dynamic', o), 'Linked');
    assert.equal(rowBadge('dynamic', { ...o, linked: true }), 'Linked');
    assert.equal(rowBadge('static', o), 'Static');
  });
  it('reads Linked in a TGIF slot line', () => {
    assert.equal(slotLine({ slot: 2, statics: [93], tuned: tg('92'), state: 'connected', tgif: true }).text, 'TS2 · TG 92 Linked · Static 93');
    assert.equal(slotLine({ slot: 2, statics: [92], tuned: tg('92'), state: 'connected', tgif: true }).text, 'TS2 · TG 92 Static');
  });
  it('gives a mode without statics a badge only on the linked row', () => {
    const o = { statics: false, linked: false, bm: false };
    assert.equal(rowBadge('dynamic', o), '');
    assert.equal(rowBadge('dynamic', { ...o, linked: true, state: 'connected' }), 'Connected');
    assert.equal(rowBadge('dynamic', { ...o, linked: true, state: 'connecting' }), 'Connecting');
  });
  it('calls a listen-only D-Star reflector Listen only once it is connected', () => {
    const o = { statics: false, linked: true, bm: false, receiveOnly: true };
    assert.equal(rowBadge('dynamic', { ...o, state: 'connected' }), 'Listen only');
    assert.equal(rowBadge('dynamic', { ...o, state: 'connecting' }), 'Connecting');
    assert.equal(rowBadge('dynamic', { ...o, linked: false, state: 'connected' }), '');
  });
});

describe('statics of a mode', () => {
  it('knows which modes have them', () => {
    assert.equal(hasStatics({ name: 'dmr' }), true);
    assert.equal(hasStatics({ name: 'dmr:k3x9a2' }), true);
    assert.equal(hasStatics({ name: 'bm', connection: 'homebrew' }), true);
    assert.equal(hasStatics({ name: 'bm', connection: 'rewind' }), false);
    assert.equal(hasStatics({ name: 'tgif' }), false);
    assert.equal(staticsKnown({ name: 'bm', connection: 'homebrew' }, null), false);
    assert.equal(staticsKnown({ name: 'bm', connection: 'homebrew' }, { subscriptions: [] }), true);
    assert.equal(staticsKnown({ name: 'dmr' }, null), true);
    assert.equal(rowsSlotted({ name: 'dmr', staticsDuplex: true }), true);
    assert.equal(rowsSlotted({ name: 'dmr' }), false);
    assert.equal(rowsSlotted({ name: 'tgif', slots: [1, 2] }), true);
  });
  it('reads DMR+ from the mode list and BrandMeister from its profile', () => {
    assert.deepEqual(modeStatics({ name: 'dmr', staticsDuplex: false, statics: [{ slot: 1, group: 91 }] }, null), [{ slot: 2, tg: 91, kind: 'static' }]);
    const bm = { subscriptions: [{ slot: 1, talkgroup: 91, kind: 'static' as const }, { slot: 2, talkgroup: 92, kind: 'dynamic' as const }, { slot: 2, talkgroup: 5, kind: 'autostatic' as const }] };
    // An auto-static entry is BrandMeister's last-used talkgroup: not listed as a static.
    assert.deepEqual(modeStatics({ name: 'bm', connection: 'homebrew' }, bm), [{ slot: 1, tg: 91, kind: 'static' }]);
    assert.deepEqual(modeStatics({ name: 'bm', connection: 'rewind' }, bm), []);
    assert.deepEqual(modeStatics({ name: 'bm', connection: 'homebrew' }, null), []);
  });
});

describe('slotLine', () => {
  const up = 'connected' as const;
  it('fits the statics title to n talkgroups', () => {
    const fit = staticsFit(slotLine({ slot: 1, statics: [3125, 3181, 3100, 3127, 3129], state: up }))!;
    assert.deepEqual(fit, { lead: 'TS1 · ', tgs: [3125, 3181, 3100, 3127, 3129] });
    assert.equal(staticsHead(fit, 4), 'TS1 · 3125 · 3181 · 3100 · 3127 +1');
    assert.equal(staticsHead(fit, 2), 'TS1 · 3125 · 3181 +3');
    assert.equal(staticsHead(fit, 0), 'TS1 · 3125 +4');
    assert.deepEqual(staticsParts(fit, 2), { lead: 'TS1 · ', tgs: [3125, 3181], more: 3 });
    assert.deepEqual(staticsParts(fit, 0), { lead: 'TS1 · ', tgs: [3125], more: 4 });
    assert.deepEqual(staticsParts(fit, 9), { lead: 'TS1 · ', tgs: [3125, 3181, 3100, 3127, 3129], more: 0 });
    const w = (px: number) => (t: string) => t.length * 10 <= px;
    assert.equal(fitCount(fit, w(1000)), 4);
    assert.equal(fitCount(fit, w(240)), 2);
    assert.equal(fitCount(fit, w(10)), 1);
    assert.equal(staticsFit(slotLine({ slot: 1, statics: [91], tuned: tg('92'), state: up })), undefined);
  });
  it('lists the statics without the word, truncated', () => {
    assert.equal(staticsList([91, 93]), '91 · 93');
    assert.equal(staticsList([91, 93, 94, 95, 96]), '91 · 93 · 94 · 95 +1');
    assert.equal(staticsList([91, 93, 94], 2), '91 · 93 +1');
    assert.equal(staticsList([]), '');
  });
  it('words the statics, truncated', () => {
    assert.equal(staticsText([91]), 'Static 91');
    assert.equal(staticsText([91, 93]), 'Static 91 · 93');
    assert.equal(staticsText([91, 93, 94, 95]), 'Static 91 · 93 · 94 · 95');
    assert.equal(staticsText([3125, 3181, 3100, 3127, 3129]), 'Static 3125 · 3181 · 3100 · 3127 +1');
    assert.equal(staticsText([3125, 3181, 3100, 3127], 2), 'Static 3125 · 3181 +2');
    assert.equal(staticsText([]), '');
  });
  it('a slot with statics and nothing tuned listens, with no Reconnect', () => {
    const l = slotLine({ slot: 1, statics: [91], state: 'ready', last: tg('91') });
    assert.equal(l.text, 'TS1 · Static 91');
    assert.equal(l.kind, 'statics');
    assert.equal(l.listening, true);
    assert.equal(l.reconnect, undefined);
    assert.equal(l.disconnect, undefined);
    assert.equal(slotLine({ slot: 1, statics: [91, 93, 94, 95, 96], state: up }).text, 'TS1 · Static 91 · 93 · 94 · 95 +1');
  });
  it('offers Reconnect for a dynamic last talkgroup beside statics', () => {
    const l = slotLine({ slot: 2, statics: [93], state: up, last: tg('92') });
    assert.equal(l.text, 'TS2 · Static 93');
    assert.deepEqual(l.reconnect, tg('92'));
  });
  it('a tuned dynamic talkgroup reads Dynamic, beside the statics, and Disconnect names it', () => {
    const l = slotLine({ slot: 2, statics: [93], tuned: tg('92'), state: up });
    assert.equal(l.text, 'TS2 · TG 92 Dynamic · Static 93');
    assert.equal(l.disconnect, 'Disconnect TG 92');
    assert.equal(l.listening, false);
    assert.equal(l.tunedStatic, false);
    assert.equal(slotLine({ slot: 2, statics: [], tuned: tg('92'), state: up }).text, 'TS2 · TG 92 Dynamic');
  });
  it('a tuned static reads Static, and can still be disconnected', () => {
    const l = slotLine({ slot: 2, statics: [93, 94], tuned: tg('93'), state: up });
    assert.equal(l.text, 'TS2 · TG 93 Static · Static 94');
    assert.equal(l.tunedStatic, true);
    assert.equal(l.disconnect, 'Disconnect TG 93');
  });
  it('is Not connected only without statics or when the mode is not logged in', () => {
    assert.equal(slotLine({ slot: 1, statics: [], state: 'ready' }).text, 'Not connected · TS1');
    assert.equal(slotLine({ slot: 1, statics: [91], state: 'starting' }).text, 'Not connected · TS1');
    assert.equal(slotLine({ slot: 1, statics: [91], state: 'starting' }).kind, 'idle');
    assert.deepEqual(slotLine({ slot: 1, statics: [], state: 'ready', last: tg('92') }).reconnect, tg('92'));
    assert.equal(slotLine({ slot: 1, statics: [92], state: 'starting', last: tg('92') }).reconnect, undefined);
  });
  it('words the single line of a mode with no slots', () => {
    assert.equal(slotLine({ slot: 0, statics: [91], state: up }).text, 'Static 91');
    assert.equal(slotLine({ slot: 0, statics: [91], tuned: tg('92'), state: up }).text, 'TG 92 Dynamic · Static 91');
    assert.equal(slotLine({ slot: 0, statics: [], state: 'ready' }).text, 'Not connected');
  });
});

describe('rowAction', () => {
  it('connects an unlinked row and disconnects a linked dynamic one', () => {
    assert.equal(rowAction({ kind: 'dynamic', linked: false }), 'connect');
    assert.equal(rowAction({ kind: 'dynamic', linked: true }), 'disconnect');
  });
  it('connects and disconnects a static row the same way as a dynamic one', () => {
    assert.equal(rowAction({ kind: 'static', linked: false }), 'connect');
    assert.equal(rowAction({ kind: 'static', linked: true }), 'disconnect');
  });
  it('connects an unlinked dynamic row and disconnects a linked one', () => {
    assert.equal(rowAction({ kind: 'dynamic', linked: false }), 'connect');
    assert.equal(rowAction({ kind: 'dynamic', linked: true }), 'disconnect');
  });
});

describe('slotless targets on a slotted list', () => {
  const stat = [{ slot: 1, tg: 91, kind: 'static' as const }];
  it('attaches a slotless favorite to the static row of the talkgroup on any slot', () => {
    const rows = mergeRows([fav(1, '91')], stat, { slotted: true, singleSlot: 2 });
    assert.deepEqual(keys(rows), ['1:91']);
    assert.equal(rows[0].fav?.id, 1);
  });
  it('puts a slotless favorite without a static on the default slot', () => {
    assert.deepEqual(keys(mergeRows([fav(1, '92')], stat, { slotted: true, singleSlot: 2 })), ['1:91', '2:92']);
  });
  it('merges a slotless linked target into the static row', () => {
    assert.deepEqual(keys(mergeRows([], stat, { slotted: true, singleSlot: 2 }, [{ target: '91' }])), ['1:91']);
  });
  it('treats an M17 module row as the linked reflector', () => {
    const rows = mergeRows([fav(1, 'M17-123 B')], [], { slotted: false, singleSlot: 0, m17: true }, [{ target: 'M17-123' }]);
    assert.deepEqual(keys(rows), ['0:M17-123 B']);
  });
  it('without m17 an id with no module stays a separate row', () => {
    assert.equal(mergeRows([fav(1, 'M17-123 B')], [], { slotted: false, singleSlot: 0 }, [{ target: 'M17-123' }]).length, 2);
  });
});

describe('linkedRows', () => {
  it('marks one row for a slotless link: the static row first, else the default slot', () => {
    const rows = mergeRows([fav(1, '91', 2)], [{ slot: 1, tg: 91, kind: 'static' }], { slotted: true, singleSlot: 2 });
    assert.deepEqual(keys(rows), ['1:91', '2:91']);
    assert.deepEqual([...linkedRows(rows, [{ id: '91' }], { slotted: true }).keys()].map((r) => r.key), ['1:91']);
    const dyn = mergeRows([fav(1, '92', 1), fav(2, '92', 2)], [], { slotted: true, singleSlot: 2 });
    assert.deepEqual([...linkedRows(dyn, [{ id: '92' }], { slotted: true }).keys()].map((r) => r.key), ['2:92']);
  });
  it('uses the slot of a link that has one', () => {
    const rows = mergeRows([fav(1, '92', 1), fav(2, '92', 2)], [], { slotted: true, singleSlot: 2 });
    assert.deepEqual([...linkedRows(rows, [{ id: '92', slot: 1 }], { slotted: true }).keys()].map((r) => r.key), ['1:92']);
  });
  it('marks one row for an M17 reflector with modules', () => {
    const rows = mergeRows([fav(1, 'M17-123 B'), fav(2, 'M17-123 C')], [], { slotted: false, singleSlot: 0 });
    assert.equal(linkedRows(rows, [{ id: 'M17-123' }], { slotted: false, m17: true }).size, 1);
    assert.equal(linkedRows(rows, [{ id: 'M17-123' }], { slotted: false }).size, 0);
  });
});

describe('slot line of a connected BrandMeister talkgroup', () => {
  const up = 'connected' as const;
  it('offers Disconnect for a tuned talkgroup, static or not', () => {
    const a = slotLine({ slot: 0, statics: [91], tuned: tg('5'), state: up });
    assert.equal(a.disconnect, 'Disconnect TG 5');
    assert.equal(a.tunedStatic, false);
    assert.equal(slotLine({ slot: 0, statics: [91], tuned: tg('91'), state: up }).disconnect, 'Disconnect TG 91');
  });
  it('offers Reconnect for a non-static last talkgroup', () => {
    assert.deepEqual(slotLine({ slot: 0, statics: [91], state: up, last: tg('5') }).reconnect, tg('5'));
    assert.equal(slotLine({ slot: 0, statics: [5], state: up, last: tg('5') }).reconnect, undefined);
  });
});

describe('canReconnect', () => {
  const st = [{ slot: 1, tg: 91, kind: 'static' as const }];
  it('refuses a talkgroup that is static, active or not', () => {
    assert.equal(canReconnect(tg('91'), st), false);
    assert.equal(canReconnect(tg('91'), st, 1), false);
  });
  it('offers other talkgroups, a static of another slot, and anything when statics are unknown', () => {
    assert.equal(canReconnect(tg('92'), st), true);
    assert.equal(canReconnect(tg('91'), st, 2), true);
    assert.equal(canReconnect(tg('91'), []), true);
    assert.equal(canReconnect(undefined, st), false);
  });
});

describe('splitBySlot', () => {
  it('puts each row in the table of its slot and keeps the order', () => {
    const rows = mergeRows([fav(1, '94', 1), fav(2, '92', 2), fav(3, '95', 1)], [{ slot: 2, tg: 93, kind: 'static' }], { slotted: true, singleSlot: 2 });
    const { ts1, ts2 } = splitBySlot(rows);
    assert.deepEqual(keys(ts1), ['1:94', '1:95']);
    assert.deepEqual(keys(ts2), ['2:93', '2:92']);
  });
  it('gives an empty table when a slot has no rows', () => {
    const { ts1, ts2 } = splitBySlot(mergeRows([fav(1, '92', 2)], [], { slotted: true, singleSlot: 2 }));
    assert.equal(ts1.length, 0);
    assert.equal(ts2.length, 1);
  });
});

describe('staticsAnalogWarning', () => {
  const dmrInfo = (n: number) => ({ name: 'dmr', connection: undefined, statics: Array.from({ length: n }, (_, i) => ({ slot: 2, group: 91 + i })), staticsDuplex: false });
  it('warns on an analog radio with two or more DMR+ statics', () => {
    assert.equal(staticsAnalogWarning(dmrInfo(2), null, true), ANALOG_STATICS_WARNING);
    assert.equal(staticsAnalogWarning(dmrInfo(3), null, true), ANALOG_STATICS_WARNING);
  });
  it('is silent with one static, none, or on a hat', () => {
    assert.equal(staticsAnalogWarning(dmrInfo(1), null, true), '');
    assert.equal(staticsAnalogWarning(dmrInfo(0), null, true), '');
    assert.equal(staticsAnalogWarning(dmrInfo(2), null, false), '');
  });
  it('counts the BrandMeister profile statics, and ignores modes with none', () => {
    const bm = { name: 'bm', connection: 'homebrew' };
    const subs = { subscriptions: [{ slot: 2, talkgroup: 91, kind: 'static' }, { slot: 2, talkgroup: 92, kind: 'autostatic' }, { slot: 2, talkgroup: 93, kind: 'dynamic' }] } as never;
    assert.equal(staticsAnalogWarning(bm, subs, true), '');
    const two = { subscriptions: [{ slot: 2, talkgroup: 91, kind: 'static' }, { slot: 1, talkgroup: 92, kind: 'static' }] } as never;
    assert.equal(staticsAnalogWarning(bm, two, true), ANALOG_STATICS_WARNING);
    assert.equal(staticsAnalogWarning(bm, null, true), '');
    assert.equal(staticsAnalogWarning({ name: 'tgif' }, subs, true), '');
  });
});

describe('compactBadge and targetParts', () => {
  it('shortens the badge', () => {
    assert.equal(compactBadge('Dynamic, may have dropped'), 'Dynamic · may have dropped');
    assert.equal(compactBadge('Dynamic'), 'Dynamic');
  });
  it('splits a connected talkgroup into the number, the name and the countdown (no Static, Dynamic or other statics)', () => {
    const t = { id: '91' };
    const line = slotLine({ slot: 0, statics: [93], tuned: t, state: 'connected' });
    assert.deepEqual(targetParts(t, { line, bm: true, detail: 'TG 91 · hang 14 min', label: 'Worldwide' }), { head: '91', name: 'Worldwide', badge: 'hang 14 min', others: '' });
    assert.deepEqual(targetParts(t, { line, bm: true, detail: 'TG 91' }), { head: '91', name: '', badge: '', others: '' });
    // A connected static counts down too.
    assert.equal(targetParts({ id: '93' }, { line: slotLine({ slot: 0, statics: [93], tuned: { id: '93' }, state: 'connected' }), bm: true, detail: 'TG 93 · hang 3 min' }).badge, 'hang 3 min');
  });
  it('reads the countdown of a node before 1.7.3 ("tuned N min")', () => {
    const t = { id: '91' };
    const dyn = slotLine({ slot: 0, statics: [], tuned: t, state: 'connected' });
    assert.equal(targetParts(t, { line: dyn, bm: true, detail: 'TG 91 · tuned 3 min' }).badge, 'hang 3 min');
  });
  it('keeps the "may have dropped" warning of DMR+ and TGIF', () => {
    const t = { id: '91' };
    const dyn = slotLine({ slot: 0, statics: [], tuned: t, state: 'connected' });
    assert.equal(targetParts(t, { line: dyn, detail: 'TG 91 (dynamic, may have dropped)' }).badge, 'may have dropped');
    assert.equal(targetParts(t, { line: dyn, detail: 'TG 91 (dynamic, may have dropped) · hang 2 min' }).badge, 'may have dropped · hang 2 min');
    assert.equal(targetParts(t, { line: dyn, detail: 'TG 91' }).badge, '');
  });
  it('keeps the id of other modes and never repeats it as the name', () => {
    assert.deepEqual(targetParts({ id: 'US-KCWide', name: '32453' }, {}), { head: 'US-KCWide', name: '32453', badge: '', others: '' });
    assert.equal(targetParts({ id: 'YSF-TEST', name: 'YSF-TEST' }, { label: 'YSF-TEST' }).name, '');
    assert.equal(targetParts({ id: '5', incoming: true, name: 'N0CALL' }, {}).head, 'Incoming from node 5 (N0CALL)');
  });
});

describe('TGIF statics', () => {
  const info = { name: 'tgif' };
  const st = { tokenSet: true, known: true, loggedIn: true, supportsTs1: true, supportsTs2: true, statics: [{ slot: 2, talkgroup: 31665 }, { slot: 1, talkgroup: 91 }] };
  it('is unchanged without a token', () => {
    const no = { ...st, tokenSet: false };
    assert.equal(hasStatics(info), false);
    assert.equal(hasStatics(info, no), false);
    assert.equal(staticsKnown(info, null, no), false);
    assert.deepEqual(modeStatics(info, null, no), []);
  });
  it('lists the statics once read', () => {
    assert.equal(hasStatics(info, st), true);
    assert.equal(staticsKnown(info, null, st), true);
    assert.equal(staticsKnown(info, null, { ...st, known: false }), false);
    assert.deepEqual(modeStatics(info, null, st).map((s) => `${s.slot}:${s.tg}`), ['2:31665', '1:91']);
  });
  it('explains why a lock is off', () => {
    assert.match(tgifLockOff(null, 2, 91, false), /token/);
    assert.match(tgifLockOff({ ...st, tokenSet: false }, 2, 91, false), /token/);
    assert.match(tgifLockOff({ ...st, loggedIn: false }, 2, 91, false), /logged in/);
    assert.match(tgifLockOff(st, 2, 4000, false), /cannot/);
    assert.equal(tgifLockOff(st, 2, 4000, true), '');
    assert.match(tgifLockOff({ ...st, supportsTs1: false }, 1, 91, false), /TS1/);
    assert.equal(tgifLockOff(st, 2, 31665, false), '');
  });
});

describe('slotLine in pieces (the tuner status row)', () => {
  it('splits the tuned talkgroup, its state and the other statics', () => {
    const ln = slotLine({ slot: 0, statics: [91, 93], tuned: { id: '92' }, state: 'connected' });
    assert.equal(ln.text, 'TG 92 Dynamic · Static 91 · 93');
    assert.deepEqual([ln.head, ln.badge, ln.others], ['TG 92', 'Dynamic', [91, 93]]);
  });
  it('a tuned static is not repeated among the others', () => {
    const ln = slotLine({ slot: 2, statics: [91, 93], tuned: { id: '91' }, state: 'connected' });
    assert.deepEqual([ln.head, ln.badge, ln.others], ['TG 91', 'Static', [93]]);
  });
  it('statics only: no head, every static listed; idle: none', () => {
    const only = slotLine({ slot: 0, statics: [91], state: 'connected' });
    assert.equal(only.head, undefined);
    assert.deepEqual(only.others, [91]);
    assert.deepEqual(slotLine({ slot: 0, statics: [], state: 'ready' }).others, []);
  });
});

describe('hangText', () => {
  const until = '2026-01-01T00:00:10Z', t0 = Date.parse(until);
  it('counts the seconds left, rounded up', () => {
    assert.equal(hangText({ tg: 3100, until }, t0 - 7000), 'TG 3100 · hang 7 s');
    assert.equal(hangText({ tg: 3100, until }, t0 - 6100), 'TG 3100 · hang 7 s');
    assert.equal(hangText({ tg: 3100, until }, t0 - 1), 'TG 3100 · hang 1 s');
  });
  it('is empty when over, missing or unparseable', () => {
    assert.equal(hangText({ tg: 3100, until }, t0), '');
    assert.equal(hangText({ tg: 3100, until }, t0 + 5000), '');
    assert.equal(hangText(undefined, t0), '');
    assert.equal(hangText({ tg: 3100, until: 'soon' }, t0), '');
  });
});

describe('tileState', () => {
  const until = '2026-01-01T00:00:10Z', t0 = Date.parse(until);
  it('names the receiving talkgroup on a slot with nothing connected, even during a hang', () => {
    assert.deepEqual(tileState({ rx: 91 }, t0), { tg: 91, text: 'receiving', accent: false });
    assert.deepEqual(tileState({ rx: 91, hang: { tg: 3100, until } }, t0 - 5000), { tg: 91, text: 'receiving', accent: false });
  });
  it('says receiving on a connected slot without naming another talkgroup', () => {
    assert.deepEqual(tileState({ rx: 91, tuned: true, badge: 'hang 14 min' }, t0), { text: 'receiving', accent: false });
  });
  it('shows the running call hang', () => {
    assert.deepEqual(tileState({ hang: { tg: 91, until } }, t0 - 7000), { tg: 91, text: 'hang 7 s', accent: false });
    assert.deepEqual(tileState({ hang: { tg: 91, until } }, t0 - 6100), { tg: 91, text: 'hang 7 s', accent: false });
  });
  it('shows the connect countdown in the accent color', () => {
    assert.deepEqual(tileState({ tuned: true, badge: 'hang 15 min' }, t0), { text: 'hang 15 min', accent: true });
  });
  it('says nothing while the statics wait for a call', () => {
    assert.equal(tileState({}, t0), null);
    assert.equal(tileState({ hang: { tg: 91, until } }, t0), null);
    assert.equal(tileState({ tuned: true }, t0), null);
  });
});

describe('orderFavorites', () => {
  const fav = (id: number, mode: string, target: string) => ({ id, mode, target }) as unknown as Favorite;
  it('orders a mode\'s favorite talkgroups by its talkgroup order and leaves other modes alone', () => {
    const l = [fav(1, 'dmr', '759'), fav(2, 'asl', '2000'), fav(3, 'dmr', '8801'), fav(4, 'dmr', '91')];
    assert.deepEqual(orderFavorites(l, { dmr: [8801, 759] }).map((f) => f.id), [3, 2, 1, 4]);
    assert.deepEqual(orderFavorites(l, {}).map((f) => f.id), [1, 2, 3, 4]);
  });
});

it('monitorText: all connected, some, none', () => {
  const m = (node: string, state: string, error?: string) => ({ node, state, error }) as Parameters<typeof monitorText>[0][number];
  assert.equal(monitorText([m('2000', 'connected'), m('2001', 'connected')]).text, 'Monitoring');
  assert.deepEqual(monitorText([m('2000', 'connected'), m('2001', 'error', 'rejected')]), { text: 'Monitoring · 2001 not connected', title: '2001: rejected' });
  assert.equal(monitorText([m('2000', 'connecting')]).text, '2000 connecting');
  assert.equal(hangText({ tg: 2000, until: '2026-01-01T00:00:07Z' }, Date.parse('2026-01-01T00:00:00Z'), 'Node'), 'Node 2000 · hang 7 s');
});
