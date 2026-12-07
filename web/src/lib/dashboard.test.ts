import test from 'node:test';
import assert from 'node:assert/strict';
import { chipAction, chipLabel, chipTargets, modeChipState, cardTimer, pinLinked, connectionHref, dialPress, dialable, filterItems, idShort, schedShort, scheduleBrief, statusGlyphs, statusOpen, stripPins, switchOptions, tileTone, tunerGroups } from './dashboard.ts';
import type { ListRow } from './tglist.ts';
import type { Favorite, ModeInfo, NodeJSON, NowCall, SchedulesSnapshot } from './types';

const snap = (o: Partial<SchedulesSnapshot> = {}): SchedulesSnapshot => ({
  enabled: true, pausedReason: '', pausedAt: null, resumeAt: null, manualAction: null as unknown as SchedulesSnapshot['manualAction'], lastCancel: null,
  timezone: 'UTC', now: '2026-12-06T10:00:00Z', schedules: [], active: [], upcoming: [], ...o,
});
const sched = { id: 1, name: 'Club net', mode: 'bm', target: '91', days: [0], start: '19:00', end: '20:30', action: 'connect' } as unknown as SchedulesSnapshot['schedules'][number];

test('schedule summary of the status line', () => {
  assert.deepEqual(scheduleBrief(null), { text: '', tone: 'muted' });
  assert.deepEqual(scheduleBrief(snap()), { text: '', tone: 'muted' });
  assert.deepEqual(scheduleBrief(snap({ schedules: [sched], active: [{ id: 1, start: '2026-12-06T19:00:00Z', end: '2026-12-06T20:30:00Z' }] })), { text: 'Running: Club net until 20:30', tone: 'ok' });
  assert.deepEqual(scheduleBrief(snap({ schedules: [sched], enabled: false })), { text: 'Schedules paused', tone: 'warn' });
  const next = { at: '2026-12-07T07:00:00Z' } as unknown as SchedulesSnapshot['upcoming'][number];
  assert.deepEqual(scheduleBrief(snap({ schedules: [sched], upcoming: [next] })), { text: 'Next 07:00', tone: 'muted' });
  assert.equal(scheduleBrief(snap({ schedules: [sched] })).text, 'No schedule upcoming');
});

test('the status line opens by itself when something needs a look', () => {
  assert.equal(statusOpen({}), false);
  assert.equal(statusOpen({ nodeDown: true }), true);
  assert.equal(statusOpen({ snap: snap({ schedules: [sched] }) }), false);
  assert.equal(statusOpen({ snap: snap({ schedules: [sched], enabled: false }) }), true);
  assert.equal(statusOpen({ snap: snap({ schedules: [sched], active: [{ id: 1, start: '', end: '' }] }) }), true);
  // No schedules at all: paused means nothing.
  assert.equal(statusOpen({ snap: snap({ enabled: false }) }), false);
});

const m = (name: string): ModeInfo => ({ name, title: name, configured: true } as unknown as ModeInfo);

test('mode switch choices follow the mode row', () => {
  const modes = [m('ysf'), m('allstar'), m('bm'), m('m17')];
  const o = switchOptions(modes, ['m17', 'ysf'], 'bm');
  assert.deepEqual(o.lines.map((l) => l.m.name), ['allstar', 'bm']);
  assert.equal(o.hidden, 2);
  assert.deepEqual(o.lines.map((l) => l.current), [false, true]);
  // Split: a hidden mode running on the other slot stays listed and is marked.
  const s = switchOptions(modes, ['ysf'], 'bm', 'ysf');
  assert.equal(s.hidden, 0);
  assert.equal(s.lines.find((l) => l.m.name === 'ysf')?.other, true);
  assert.equal(s.lines.find((l) => l.m.name === 'bm')?.other, false);
});

test('card timer and settings link', () => {
  const start = '2026-12-06T10:00:00Z', at = Date.parse(start);
  assert.equal(cardTimer({ active: true, start } as NowCall, at + 75_000), '01:15');
  assert.equal(cardTimer({ active: false, start, end: start } as NowCall, at + 75_000), '');
  assert.equal(cardTimer(null, at), '');
  assert.equal(connectionHref('dmr:k3x9a2'), '#/connections?mode=dmr%3Ak3x9a2');
});

test('station ID glyph word', () => {
  const now = Date.parse('2026-12-06T10:00:00Z');
  assert.equal(idShort(undefined, now).text, '');
  assert.equal(idShort({ enabled: false } as NodeJSON['id'], now).text, 'ID off');
  assert.deepEqual(idShort({ enabled: true, owed: true, why: 'after a call' } as NodeJSON['id'], now), { text: 'ID due', owed: true, long: 'Station ID due (after a call)' });
  assert.equal(idShort({ enabled: true } as NodeJSON['id'], now).text, 'ID on');
  assert.equal(idShort({ enabled: true, last: '2026-12-06T09:57:00Z' } as NodeJSON['id'], now).text, 'ID 3 min');
});

test('schedule glyph word', () => {
  assert.equal(schedShort('Running: Club net until 20:30'), 'till 20:30');
  assert.equal(schedShort('Schedules paused'), 'Paused');
  assert.equal(schedShort('Next 07:00'), '07:00');
  assert.equal(schedShort('No schedule upcoming'), '');
  assert.equal(schedShort(''), '');
});

test('status glyphs are quiet unless something is on', () => {
  const node = (radio: Partial<NodeJSON['radio']>) => ({ radio: { present: true, ptt: false, cos: false, ...radio }, id: { enabled: false } }) as unknown as NodeJSON;
  const g = statusGlyphs(node({}), { text: '', tone: 'muted' }, 0);
  assert.deepEqual(g.map((x) => [x.key, x.text, x.tone]), [['radio', 'Radio', 'ok'], ['ptt', 'PTT', 'muted'], ['cos', 'COS', 'muted'], ['id', 'ID off', 'muted']]);
  const on = statusGlyphs(node({ ptt: true, cos: true, kind: 'mmdvm', modem: 'not responding' } as Partial<NodeJSON['radio']>), { text: 'Schedules paused', tone: 'warn' }, 0);
  assert.deepEqual(on.map((x) => x.tone), ['danger', 'danger', 'ok', 'muted', 'warn']);
  assert.equal(on[0].label, 'MMDVM hat not responding');
  assert.equal(on.at(-1)?.text, 'Paused');
  assert.equal(statusGlyphs(node({ present: false }), { text: '', tone: 'muted' }, 0)[0].text, 'No radio');
});

test('tile tone', () => {
  assert.equal(tileTone({ mode: '', linked: false }), 'off');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: true, live: 'remote' }), 'tx');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: true, live: 'local' }), 'rx');
  assert.equal(tileTone({ mode: 'bm', state: 'error', linked: false }), 'error');
  assert.equal(tileTone({ mode: 'bm', state: 'connecting', linked: true }), 'busy');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: true }), 'linked');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: false }), 'idle');
});

test('strip pins leave out the tile mode and blocked modes', () => {
  const f = (id: number, mode: string) => ({ id, mode, target: 'x', pinned: true }) as Favorite;
  const pins = [f(1, 'allstar'), f(2, 'bm'), f(3, 'ysf')];
  assert.deepEqual(stripPins(pins, 'bm').map((p) => p.id), [1, 3]);
  assert.deepEqual(stripPins(pins, 'bm', ['ysf']).map((p) => p.id), [1]);
});

test('tuner groups', () => {
  const r = (key: string, o: Partial<ListRow>) => ({ key, slot: 2, apiSlot: 2, target: key, tg: 0, kind: 'dynamic', ...o }) as ListRow;
  const rows = [r('91', { kind: 'static', slot: 1 }), r('92', { fav: { id: 1 } as Favorite }), r('93', {}), r('94', { draft: true }), r('95', { slot: 1, fav: { id: 2 } as Favorite })];
  const all = tunerGroups(rows);
  assert.deepEqual([all.always, all.favorites, all.other].map((g) => g.map((x) => x.key)), [['91'], ['92', '95'], ['93']]);
  const ts1 = tunerGroups(rows, 1);
  assert.deepEqual([ts1.always, ts1.favorites, ts1.other].map((g) => g.map((x) => x.key)), [['91'], ['95'], []]);
  const ts2 = tunerGroups(rows, 2);
  assert.deepEqual([ts2.always, ts2.favorites, ts2.other].map((g) => g.map((x) => x.key)), [[], ['92'], ['93']]);
});

test('dial pad keys', () => {
  assert.equal(dialPress('', '3'), '3');
  assert.equal(dialPress('310', '0'), '3100');
  assert.equal(dialPress('3100', 'back'), '310');
  assert.equal(dialPress('3100', 'clear'), '');
  assert.equal(dialPress('abc', '1'), '1');
  assert.equal(dialPress('123456789', '1'), '123456789');
  assert.equal(dialPress('12', 'x'), '12');
});

test('which modes get the dial pad', () => {
  assert.equal(dialable(undefined), false);
  assert.equal(dialable({ name: 'bm', targetLabel: 'Talkgroup' }), true);
  assert.equal(dialable({ name: 'allstar', targetLabel: 'Node' }), true);
  assert.equal(dialable({ name: 'ysf', targetLabel: 'Reflector' }), false);
  assert.equal(dialable({ name: 'm17', targetLabel: 'Reflector' }), false);
  assert.equal(dialable({ name: 'echotest', targetLabel: '' }), false);
  assert.equal(dialable({ name: 'p25', targetLabel: 'Talkgroup' }), true);
});

test('list filter', () => {
  const items = [{ value: 'YSF-TEST', name: 'Test reflector' }, { value: 'YSF-DEMO', name: 'Demo reflector' }, { value: 'US-WolfDen', name: 'Wolf den', detail: 'US' }];
  assert.deepEqual(filterItems(items, '').total, 3);
  assert.deepEqual(filterItems(items, 'reflector').shown.map((x) => x.value), ['YSF-TEST', 'YSF-DEMO']);
  assert.deepEqual(filterItems(items, 'demo ysf').shown.map((x) => x.value), ['YSF-DEMO']);
  assert.deepEqual(filterItems(items, 'reflector', 1), { shown: [items[0]], total: 2 });
});

test('pinLinked: the pin of a linked tile', () => {
  const pin = (mode: string, target: string, slot?: number) => ({ mode, target, slot });
  const ysfInfo = { slots: [] as number[] }, dmr = { slots: [1, 2] };
  // A single tile.
  assert.equal(pinLinked(pin('allstar', '1000'), [{ mode: 'allstar', slot: 0, cur: '1000' }]), true);
  assert.equal(pinLinked(pin('allstar', '2000'), [{ mode: 'allstar', slot: 0, cur: '1000' }]), false);
  // Duplex: each slot.
  const duplex = [{ mode: 'bm', slot: 1, cur: '91', info: dmr }, { mode: 'bm', slot: 2, cur: '93', info: dmr }];
  assert.equal(pinLinked(pin('bm', '91', 1), duplex), true);
  assert.equal(pinLinked(pin('bm', '93', 2), duplex), true);
  assert.equal(pinLinked(pin('bm', '93'), duplex), true, 'no slot is TS2');
  assert.equal(pinLinked(pin('bm', '91', 2), duplex), false, 'TG 91 is linked on TS1 only');
  assert.equal(pinLinked(pin('bm', '93', 1), duplex), false);
  // Split: one mode per slot, the slot of the pin plays no part.
  const split = [{ mode: 'bm', slot: 1, cur: '91', info: dmr }, { mode: 'ysf', slot: 2, cur: 'DEMO', info: ysfInfo }];
  assert.equal(pinLinked(pin('bm', '91', 2), split), true);
  assert.equal(pinLinked(pin('ysf', 'DEMO'), split), true);
  assert.equal(pinLinked(pin('ysf', '91'), split), false);
  assert.equal(pinLinked(pin('p25', '91'), split), false, 'a mode with no tile');
  // M17 matches the target by its module.
  assert.equal(pinLinked(pin('m17', 'M17-ABC C'), [{ mode: 'm17', slot: 0, cur: 'M17-ABC' }]), true);
  assert.equal(pinLinked(pin('m17', 'M17-ABC C'), [{ mode: 'm17', slot: 0, cur: 'M17-XYZ' }]), false);
  // Nothing linked.
  assert.equal(pinLinked(pin('bm', '91', 1), [{ mode: 'bm', slot: 1, info: dmr }, { mode: 'bm', slot: 2, info: dmr }]), false);
  assert.equal(pinLinked(pin('bm', '91'), []), false);
});

// ---- The Dashboard's mode chips.

const cm = (o: Partial<ModeInfo> = {}): ModeInfo => ({ name: 'ysf', title: 'YSF', configured: true, active: false, ...o }) as ModeInfo;

test('chipTargets: the last target, or each slot\'s own on a mode with two slots', () => {
  assert.deepEqual(chipTargets(undefined), []);
  assert.deepEqual(chipTargets(cm()), []);
  assert.deepEqual(chipTargets(cm({ last: { id: 'US-KCWide' } })), [{ id: 'US-KCWide' }]);
  const two = { slots: [1, 2], last: { id: '92', slot: 2 }, lastSlots: [{ id: '91', slot: 1 }, { id: '92', slot: 2 }] };
  assert.deepEqual(chipTargets(cm(two)).map((t) => t.id), ['91', '92']);
  assert.deepEqual(chipTargets(cm({ slots: [1, 2], last: { id: '92', slot: 2 } })).map((t) => t.id), ['92']);
});

test('chipAction: setup link, nothing when running, switch at once, ask a slot in Split', () => {
  assert.deepEqual(chipAction(cm({ configured: false }), { split: false, running: false }), { kind: 'setup', href: '#/connections?mode=ysf' });
  assert.deepEqual(chipAction(cm({ configured: false }), { split: true, running: true }), { kind: 'setup', href: '#/connections?mode=ysf' });
  assert.deepEqual(chipAction(cm(), { split: false, running: true }), { kind: 'none' });
  assert.deepEqual(chipAction(cm(), { split: true, running: true }), { kind: 'none' });
  assert.deepEqual(chipAction(cm(), { split: false, running: false }), { kind: 'switch', targets: [] });
  assert.deepEqual(chipAction(cm({ last: { id: 'A' } }), { split: false, running: false }), { kind: 'switch', targets: [{ id: 'A' }] });
  assert.deepEqual(chipAction(cm({ last: { id: 'A' } }), { split: true, running: false }), { kind: 'ask', targets: [{ id: 'A' }] });
});

test('chipLabel: names the switch and the target it reconnects', () => {
  assert.equal(chipLabel('YSF', cm(), { running: false }), 'Switch to YSF');
  assert.equal(chipLabel('YSF', cm({ last: { id: '12345', name: 'US-KCWide' } }), { running: false }), 'Switch to YSF and reconnect US-KCWide');
  assert.equal(chipLabel('YSF', cm({ last: { id: '12345' } }), { running: false }), 'Switch to YSF and reconnect 12345');
  assert.equal(chipLabel('BrandMeister', cm({ slots: [1, 2], lastSlots: [{ id: '91', slot: 1 }, { id: '92', slot: 2 }] }), { running: false }), 'Switch to BrandMeister and reconnect 91 and 92');
  assert.equal(chipLabel('YSF', cm(), { running: true }), 'YSF is running');
  assert.equal(chipLabel('YSF', cm(), { running: true, slot: 1 }), 'YSF · TS1 is running');
  assert.equal(chipLabel('YSF', cm({ configured: false }), { running: false }), 'Set up YSF');
});

test('modeChipState: the active mode shows its link state, in Split the mode on a slot', () => {
  const node = { active: 'ysf', mode: { state: 'connected' } } as unknown as NodeJSON;
  assert.equal(modeChipState(cm(), false, node).tone, 'ok');
  assert.equal(modeChipState(cm({ name: 'p25' }), false, node).tone, 'off');
  assert.equal(modeChipState(cm({ configured: false }), false, node).tone, 'unset');
  assert.equal(modeChipState(cm({ active: true, status: { state: 'error' } as ModeInfo['status'] }), true, node).tone, 'err');
});
