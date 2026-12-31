import test from 'node:test';
import assert from 'node:assert/strict';
import { BG_DOT, BG_TALK_DOT, favStatusDot, chipAction, chipTx, chipBackground, firstBackground, chipLabel, chipTargets, modeChipClass, modeChipState, chipIdle, IDLE_DOT, cardTimer, pinLinked, pinOn, pinOnTx, slotView, pinTx, pinDotLinked, pinDotTx, favDot, backgroundPinTiles, connectionHref, mergeShownOrder, settingsModeParam, idShort, schedShort, scheduleBrief, regAlertText, refusedAlertText, statusGlyphs, statusOpen, stripPins, switchOptions, tileTitle, tileTone, toneText, shownPins, mergePinOrder, SETUP_TEXT } from './dashboard.ts';
import type { PinTile } from './dashboard.ts';
import type { BMState, Favorite, ModeInfo, NodeJSON, NowCall, NowCalling, SchedulesSnapshot } from './types';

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
  const o = switchOptions(modes, ['allstar', 'bm'], 'bm');
  assert.deepEqual(o.lines.map((l) => l.m.name), ['allstar', 'bm']);
  assert.deepEqual(o.lines.map((l) => l.current), [false, true]);
  // Split: a mode running on the other slot stays listed (even if not added) and is marked.
  const s = switchOptions(modes, ['allstar', 'bm'], 'bm', 'ysf');
  assert.equal(s.lines.find((l) => l.m.name === 'ysf')?.other, true);
  assert.equal(s.lines.find((l) => l.m.name === 'bm')?.other, false);
  assert.deepEqual(switchOptions(modes, [], '').lines, [], 'an empty row');
});

test('card timer and settings link', () => {
  const start = '2026-12-06T10:00:00Z', at = Date.parse(start);
  assert.equal(cardTimer({ active: true, start } as NowCall, at + 75_000), '01:15');
  assert.equal(cardTimer({ active: false, start, end: start } as NowCall, at + 75_000), '');
  assert.equal(cardTimer(null, at), '');
  assert.equal(connectionHref('dmr:k3x9a2'), '#/?mode=dmr%3Ak3x9a2');
});

test('station ID glyph word', () => {
  const now = Date.parse('2026-12-06T10:00:00Z');
  assert.equal(idShort(undefined, now).text, '');
  assert.equal(idShort({ enabled: false } as NodeJSON['id'], now).text, 'ID off');
  assert.deepEqual(idShort({ enabled: true, owed: true, why: 'after a call' } as NodeJSON['id'], now), { text: 'ID due', owed: true, long: 'Station ID due (after a call)' });
  assert.equal(idShort({ enabled: true } as NodeJSON['id'], now).text, 'ID on');
  assert.equal(idShort({ enabled: true, last: '2026-12-06T09:57:00Z' } as NodeJSON['id'], now).text, 'ID 3 min');
  const hat = (o: object) => idShort({ kind: 'cw-hat', ...o } as NodeJSON['id'], now);
  assert.deepEqual(hat({ enabled: false }), { text: 'ID off', owed: false, long: 'CW ID on the hat: off' });
  assert.equal(hat({ enabled: true }).long, 'CW ID on the hat: on');
  assert.deepEqual(hat({ enabled: true, owed: true }), { text: 'ID due', owed: true, long: 'CW ID on the hat: on, ID due' });
  assert.equal(hat({ enabled: true, last: '2026-12-06T09:57:00Z' }).long, 'CW ID on the hat: on, sent 3 min ago');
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
  assert.deepEqual(g.map((x) => [x.key, x.text, x.tone]), [['radio', 'Analog', 'ok'], ['ptt', 'PTT', 'muted'], ['cos', 'COS', 'muted'], ['id', 'ID off', 'muted']]);
  const on = statusGlyphs(node({ ptt: true, cos: true, kind: 'mmdvm', modem: 'not responding' } as Partial<NodeJSON['radio']>), { text: 'Schedules paused', tone: 'warn' }, 0);
  assert.deepEqual(on.map((x) => x.tone), ['danger', 'danger', 'ok', 'muted', 'warn']);
  assert.equal(on[0].label, 'MMDVM hat not responding');
  assert.equal(on.at(-1)?.text, 'Paused');
  const hat = (modem?: string) => statusGlyphs(node({ kind: 'mmdvm', modem } as Partial<NodeJSON['radio']>), { text: '', tone: 'muted' }, 0)[0];
  assert.deepEqual([hat('starting').tone, hat('starting').label], ['warn', 'MMDVM hat starting']);
  assert.deepEqual([hat(undefined).tone, hat(undefined).label], ['warn', 'MMDVM hat starting']);
  assert.deepEqual([hat('not found').tone, hat('not found').label], ['danger', 'MMDVM hat not found']);
  assert.deepEqual([hat('not responding').tone, hat('not responding').label], ['danger', 'MMDVM hat not responding']);
  assert.deepEqual([hat('ready').tone, hat('ready').label], ['ok', 'MMDVM hat ready']);
  assert.equal(hat('ready').text, 'MMDVM');
  const analog = (r: object) => statusGlyphs(node(r as Partial<NodeJSON['radio']>), { text: '', tone: 'muted' }, 0)[0];
  for (const r of [{ preset: 'shari-pihat', sa818: true }, { preset: 'k4h818-usb', sa818: false }]) assert.deepEqual([analog(r).text, analog(r).label], ['Analog', 'Radio board ready']);
  assert.deepEqual([analog({ preset: 'uri', sa818: false }).text, analog({ preset: 'uri', sa818: false }).label], ['Analog', 'USB radio interface ready']); // the radio behind it is not seen
  assert.equal(statusGlyphs(node({ present: false }), { text: '', tone: 'muted' }, 0)[0].text, 'No radio');
});

test('tile tone', () => {
  assert.equal(tileTone({ mode: '', linked: false }), 'off');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: true, live: 'remote' }), 'tx');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: true, live: 'local' }), 'rx');
  assert.equal(tileTone({ mode: 'bm', state: 'connected', linked: false, live: 'local', notLinked: true }), 'nolink');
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

test('pinLinked/pinTx: a background mode tuned to the pin lights it, and a call on it pulses it', () => {
  const p = (mode: string, target: string, slot?: number) => ({ mode, target, slot }) as Pick<Favorite, 'mode' | 'target' | 'slot'>;
  const node = { background: [{ mode: 'bm', state: 'connected', target: { id: '93' }, talker: { callsign: 'N1CALL', since: '' } }, { mode: 'ysf', state: 'connected', target: { id: 'US-TEST' } }] } as Pick<NodeJSON, 'background'>;
  const src = [{ mode: 'allstar', slot: 0, cur: '1999', tx: false }, ...backgroundPinTiles(node, [])];
  assert.equal(pinLinked(p('bm', '93'), src), true);
  assert.equal(pinTx(p('bm', '93'), src), true);
  assert.equal(pinLinked(p('bm', '91'), src), false);
  assert.equal(pinLinked(p('ysf', 'US-TEST'), src), true);
  assert.equal(pinTx(p('ysf', 'US-TEST'), src), false);
  assert.equal(pinLinked(p('allstar', '1999'), src), true);
  assert.equal(pinTx(p('allstar', '1999'), [{ mode: 'allstar', slot: 0, cur: '1999', tx: true }]), true);
  const duplex = backgroundPinTiles({ background: [{ mode: 'bm', state: 'connected', slots: [{ slot: 1, state: 'ready' }, { slot: 2, state: 'connected', target: { id: '91' }, talker: { callsign: 'N1CALL', since: '' } }] }] } as Pick<NodeJSON, 'background'>, [{ name: 'bm', slots: [1, 2] } as ModeInfo]);
  assert.equal(pinLinked(p('bm', '91', 2), duplex), true);
  assert.equal(pinTx(p('bm', '91', 2), duplex), true);
  assert.equal(pinLinked(p('bm', '91', 1), duplex), false);
});

test('pinOn: the outline is for the mode on the radio, not for one in the background', () => {
  const p = (mode: string, target: string, slot?: number) => ({ mode, target, slot }) as Pick<Favorite, 'mode' | 'target' | 'slot'>;
  const node = { background: [{ mode: 'bm', state: 'connected', target: { id: '93' } }] } as Pick<NodeJSON, 'background'>;
  const src = [{ mode: 'allstar', slot: 0, cur: '1999' }, ...backgroundPinTiles(node, [])];
  assert.equal(pinOn(p('allstar', '1999'), src), true);
  assert.equal(pinOn(p('allstar', '2000'), src), false);
  assert.equal(pinOn(p('bm', '93'), src), false);
  assert.equal(pinDotLinked(p('bm', '93'), src), true, 'its dot stays green');
  // Both slots of a background mode; the same mode on the radio's two slots.
  const info = { name: 'bm', slots: [1, 2] } as ModeInfo;
  const behind = backgroundPinTiles({ background: [{ mode: 'bm', state: 'connected', slots: [{ slot: 1, state: 'ready' }, { slot: 2, state: 'connected', target: { id: '91' } }] }] } as Pick<NodeJSON, 'background'>, [info]);
  assert.equal(pinOn(p('bm', '91', 2), behind), false);
  const front = [{ mode: 'bm', slot: 1, cur: '91', info }, { mode: 'bm', slot: 2, cur: '93', info }];
  assert.equal(pinOn(p('bm', '91', 1), front), true);
  assert.equal(pinOn(p('bm', '93', 2), front), true);
  assert.equal(pinOn(p('bm', '91', 2), front), false);
});

test('pinOnTx: the red outline is for a call on the mode on the radio, also to a static', () => {
  const p = (mode: string, target: string) => ({ mode, target }) as Pick<Favorite, 'mode' | 'target' | 'slot'>;
  const front = (o: Partial<PinTile>): PinTile[] => [{ mode: 'bm', slot: 0, cur: '93', statics: [91], ...o }];
  assert.equal(pinOnTx(p('bm', '93'), front({})), false);
  assert.equal(pinOnTx(p('bm', '93'), front({ tx: true, liveTg: '93' })), true);
  assert.equal(pinOnTx(p('bm', '93'), front({ tx: true, liveTg: '91' })), false);
  assert.equal(pinOnTx(p('bm', '91'), front({ tx: true, liveTg: '91' })), true, 'a static');
  // A call on a mode in the background pulses its dot only.
  const node = { background: [{ mode: 'bm', state: 'connected', target: { id: '93' }, talker: { callsign: 'N1CALL', since: '' } }] } as Pick<NodeJSON, 'background'>;
  assert.equal(pinOnTx(p('bm', '93'), backgroundPinTiles(node, [])), false);
  assert.equal(pinDotTx(p('bm', '93'), backgroundPinTiles(node, [])), true);
});

test('slotView: on the map a call on the timeslot not shown outlines no pin; its dot, from the tiles as they are, is red', () => {
  const p = (target: string, slot: number) => ({ mode: 'bm', target, slot }) as Pick<Favorite, 'mode' | 'target' | 'slot'>;
  const info = { slots: [1, 2] } as ModeInfo;
  const tiles: PinTile[] = [{ mode: 'bm', slot: 1, cur: '91', info, tx: true, liveTg: '91' }, { mode: 'bm', slot: 2, cur: '93', info, tx: true, liveTg: '93' }];
  for (const [view, one, two] of [[0, true, true], [1, true, false], [2, false, true]] as const) {
    const v = slotView(tiles, view);
    assert.equal(pinOnTx(p('91', 1), v), one);
    assert.equal(pinOnTx(p('93', 2), v), two);
    assert.equal(pinDotTx(p('93', 2), v), two);
    assert.equal(pinDotTx(p('91', 1), tiles) && pinDotTx(p('93', 2), tiles), true);
    assert.equal(pinOn(p('91', 1), v) && pinOn(p('93', 2), v), true, 'both stay linked');
  }
  // One tile without timeslots, and a mode in the background, are as they were.
  assert.equal(pinOnTx(p('91', 1), slotView([{ mode: 'bm', slot: 0, cur: '91', tx: true }], 2)), true);
  assert.equal(pinDotTx(p('91', 1), slotView([{ mode: 'bm', slot: 1, cur: '91', tx: true, background: true }], 2)), true);
});

test('pinDotLinked/pinDotTx: BrandMeister in the background lights its statics, and a call to one pulses that one only', () => {
  const p = (target: string) => ({ mode: 'bm', target }) as Pick<Favorite, 'mode' | 'target' | 'slot'>;
  const bm = { subscriptions: [{ slot: 0, talkgroup: 3100, kind: 'static' }, { slot: 0, talkgroup: 91, kind: 'static' }] } as Pick<BMState, 'subscriptions'>;
  const info = [{ name: 'bm', connection: 'homebrew' } as ModeInfo];
  const node = (tg?: string) => ({ background: [{ mode: 'bm', state: 'connected', ...(tg ? { talker: { callsign: 'N1CALL', since: '', target: tg } } : {}) }] }) as Pick<NodeJSON, 'background'>;
  const idle = backgroundPinTiles(node(), info, bm);
  assert.equal(pinDotLinked(p('3100'), idle), true);
  assert.equal(pinDotTx(p('3100'), idle), false);
  assert.equal(pinDotLinked(p('93'), idle), false);
  const call = backgroundPinTiles(node('3100'), info, bm);
  assert.equal(pinDotTx(p('3100'), call), true);
  assert.equal(pinDotTx(p('91'), call), false);
  assert.equal(pinDotLinked(p('3100'), backgroundPinTiles(node(), info, null)), false); // the statics not read yet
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

test('chipTargets: nothing to reconnect after a disconnect on purpose, though last stays', () => {
  const m = cm({ last: { id: 'A' }, unlinked: true });
  assert.deepEqual(chipTargets(m), []);
  assert.deepEqual(chipAction(m, { split: false, running: false }), { kind: 'switch', targets: [] });
  assert.equal(chipLabel('YSF', m, { running: false }), 'Switch to YSF');
  const two = { slots: [1, 2], last: { id: '92', slot: 2 }, lastSlots: [{ id: '91', slot: 1 }, { id: '92', slot: 2 }] };
  assert.deepEqual(chipTargets(cm({ ...two, unlinked: true })), []);
  assert.deepEqual(chipTargets(cm({ ...two, offSlots: [2] })).map((t) => t.id), ['91']);
});

test('chipAction: setup link, nothing when running, switch at once, ask a slot in Split', () => {
  assert.deepEqual(chipAction(cm({ configured: false }), { split: false, running: false }), { kind: 'setup', href: '#/?mode=ysf' });
  assert.deepEqual(chipAction(cm({ configured: false }), { split: true, running: true }), { kind: 'setup', href: '#/?mode=ysf' });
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

test('settingsModeParam reads the mode of #/?mode=<mode> (what the old #/connections?mode=<mode> becomes)', () => {
  assert.equal(settingsModeParam('mode=ysf'), 'ysf');
  assert.equal(settingsModeParam('mode=dmr%3Ak3x9a2'), 'dmr:k3x9a2');
  assert.equal(settingsModeParam('panel=bm&mode=p25'), 'p25');
  assert.equal(settingsModeParam('panel=bm'), '');
  assert.equal(settingsModeParam(''), '');
});

test('mergeShownOrder: the hidden modes keep their places, the shown ones fill the rest in the new order', () => {
  assert.deepEqual(mergeShownOrder(['a', 'b', 'c', 'd'], ['d', 'c', 'a']), ['d', 'b', 'c', 'a']);
  assert.deepEqual(mergeShownOrder(['a', 'b', 'c'], ['c', 'b', 'a']), ['c', 'b', 'a']);
  assert.deepEqual(mergeShownOrder(['a', 'b', 'c'], []), ['a', 'b', 'c']);
  assert.deepEqual(mergeShownOrder(['a', 'b', 'c'], ['b', 'x']), ['a', 'b', 'c']);
});

test('pins of modes outside the row are hidden, and re-ordering keeps their places', () => {
  const pins = [{ id: 1, mode: 'asl' }, { id: 2, mode: 'bm' }, { id: 3, mode: 'asl' }, { id: 4, mode: 'm17' }];
  assert.deepEqual(shownPins(pins, ['bm', 'm17']).map((p) => p.id), [2, 4]);
  assert.deepEqual(shownPins(pins, []).map((p) => p.id), []);
  assert.deepEqual(shownPins(pins, ['asl', 'bm', 'm17']).map((p) => p.id), [1, 2, 3, 4]); // added again: the same positions
  assert.deepEqual(mergePinOrder([1, 2, 3, 4], [4, 2]), [1, 4, 3, 2]);
});

test('tile state words and the set-up label', () => {
  assert.equal(toneText('linked', 'echotest'), 'Ready');
  assert.equal(toneText('linked', 'bm'), 'Linked');
  assert.equal(toneText('idle', 'echotest'), 'Idle');
  assert.equal(toneText('tx', 'dstar'), 'Call'); // not transmitted
  assert.equal(toneText('tx', 'dstar', true), 'TX'); // on an analog radio
  assert.equal(toneText('tx', 'bm'), 'TX');
  assert.equal(SETUP_TEXT, 'Set up');
});

test('firstBackground: the first background mode of the row, never the stopped one, the parrot or a mode taken off the row', () => {
  const node = { background: [{ mode: 'ysf', state: 'connected' }, { mode: 'nedecn', state: 'connected' }, { mode: 'echotest', state: 'connected' }, { mode: 'tgif', state: 'connected' }] };
  const row = ['asl', 'echolink', 'bm', 'nedecn', 'ysf', 'echotest'];
  assert.equal(firstBackground(row, node, 'echotest'), 'nedecn');
  assert.equal(firstBackground(['ysf', 'nedecn', 'echotest'], node, 'echotest'), 'ysf');
  assert.equal(firstBackground(row, node, 'nedecn'), 'ysf');
  assert.equal(firstBackground(['asl', 'echotest'], node, 'echotest'), '', 'tgif runs but is not in the row');
  assert.equal(firstBackground(row, { background: [{ mode: 'echotest', state: 'connected' }] }, 'bm'), '');
  assert.equal(firstBackground(row, {}, 'bm'), '');
  assert.equal(firstBackground(row, null, 'bm'), '');
});

test('chipBackground: on while it runs in the background, talking during a call, never for the active mode', () => {
  const bg = { ...m('bm'), background: true } as ModeInfo;
  assert.equal(chipBackground(m('bm'), false), '');
  assert.equal(chipBackground(bg, false), 'on');
  assert.equal(chipLabel('BrandMeister', bg, { running: false }), 'BrandMeister: running in the background. Switch to BrandMeister');
  // The node status, pushed live, decides over the mode list.
  const live = { background: [{ mode: 'bm', state: 'connected', talker: { callsign: 'N0CALL', since: '' } }] };
  assert.equal(chipBackground(bg, true, live), '');
  assert.match(chipLabel('BrandMeister', bg, { running: false, node: live }), /running in the background, call in progress/);
  assert.equal(chipBackground(m('bm'), false, live), 'talking');
  assert.equal(chipBackground(bg, false, { background: [{ mode: 'bm', state: 'connected' }] }), 'on');
  assert.equal(chipBackground(bg, false, { background: [] }), '');
  assert.equal(chipBackground(m('tgif'), false, live), '');
});

test('modeChipClass: a background chip keeps the idle border during a call; the dot pulses red', () => {
  assert.ok(!modeChipClass(false).includes('border-danger'));
  assert.ok(modeChipClass(false).includes('border-transparent'));
  assert.ok(modeChipClass(true).includes('border-accent'));
  assert.ok(BG_TALK_DOT.includes('bg-danger') && BG_TALK_DOT.includes('animate-pulse'));
  assert.equal(BG_DOT, 'bg-ok');
});

test('chipTx: a running mode shows a network call of its own (Now calling or its talkers), not the radio keyed for another mode', () => {
  const radio = (ptt: boolean) => ({ radio: { present: true, ptt, cos: false } }) as Pick<NodeJSON, 'radio' | 'mode'>;
  const call = { current: { callsign: 'N0CALL', kind: 'allstar', active: true } } as unknown as NowCalling;
  assert.equal(chipTx(m('allstar'), true, false, radio(false), call), true);
  // Just after a switch the current call may still be the previous mode's, or ended: not this chip's.
  assert.equal(chipTx(m('ysf'), true, false, radio(false), call), false);
  assert.equal(chipTx(m('allstar'), true, false, radio(false), { current: { callsign: 'N0CALL', kind: 'allstar', active: false } } as unknown as NowCalling), false);
  assert.equal(chipTx(m('allstar'), true, false, { radio: { present: true, ptt: false, cos: true, rxActive: true } } as Pick<NodeJSON, 'radio' | 'mode'>, call), false);
  assert.equal(chipTx(m('bm'), true, false, { ...radio(false), mode: { state: 'connected', talker: { callsign: 'N1CALL', since: '' } } } as Pick<NodeJSON, 'radio' | 'mode'>), true);
  const bm = m('bm');
  // The hat still sends the previous mode's call after a switch: PTT alone does not light the chip.
  assert.equal(chipTx(bm, true, false, radio(true)), false);
  assert.equal(chipTx(bm, true, false, radio(false)), false);
  assert.equal(chipTx(bm, false, false, radio(true)), false);
  // Split: the live Now calling calls, one per timeslot; the mode list's stale status is ignored.
  const two = { current: null, recent: [], calls: [{ kind: 'bm', slot: 1, active: true }, { kind: 'dmr:k3x9a2', slot: 2, active: true }] } as unknown as NowCalling;
  assert.equal(chipTx(bm, true, true, radio(false), two), true);
  assert.equal(chipTx(m('dmr:k3x9a2'), true, true, radio(false), two), true);
  assert.equal(chipTx(m('ysf'), true, true, radio(false), two), false);
  assert.equal(chipTx(bm, true, true, radio(false), { current: { kind: 'bm', slot: 1, active: true, via: 'rf' } } as unknown as NowCalling), false);
  assert.equal(chipTx({ ...bm, status: { state: 'connected', talker: { callsign: 'N0CALL', since: '' } } } as ModeInfo, true, true, radio(false), null), false);
  assert.equal(chipTx(bm, true, true, radio(true)), false);
});

test('favStatusDot: grey when not connected, green when connected, red while a call is in progress', () => {
  assert.deepEqual(favStatusDot(false, false), { cls: 'bg-muted/50', label: 'Not connected' });
  assert.deepEqual(favStatusDot(true, false), { cls: BG_DOT, label: 'Connected' });
  assert.deepEqual(favStatusDot(true, true), { cls: BG_TALK_DOT, label: 'Call in progress' });
  assert.deepEqual(favStatusDot(false, true), { cls: 'bg-muted/50', label: 'Not connected' }); // a call counts only when connected
});

test('ASL registration alert only after a failed attempt', () => {
  const reg = (o: object) => ({ registered: false, ready: false, dnsOk: true, ...o });
  assert.equal(regAlertText({ active: 'allstar', registration: reg({}) }), '');
  assert.equal(regAlertText({ active: 'allstar', registration: reg({ lastError: '  ' }) }), '');
  assert.equal(regAlertText({ active: 'allstar', registration: reg({ lastError: 'HTTP 401' }) }), 'ASL registration: HTTP 401');
  assert.equal(regAlertText({ active: 'allstar', registration: reg({ registered: true, lastError: 'old' }) }), '');
  assert.equal(regAlertText({ active: 'bm', registration: reg({ lastError: 'HTTP 401' }) }), '');
  assert.equal(regAlertText(null), '');
});

test('refused-link alert shows until the 10 minute window ends', () => {
  const reg = Date.parse('2026-12-12T10:00:00Z');
  const ro = (o: object = {}) => ({ refusedOut: { node: '1999', cause: 'cause code 0', at: '2026-12-12T10:02:00Z', registered: '2026-12-12T10:00:00Z', until: '2026-12-12T10:10:00Z', ...o } });
  assert.equal(refusedAlertText({}, reg), '');
  assert.equal(refusedAlertText(null, reg), '');
  assert.equal(refusedAlertText(undefined, reg), '');
  assert.equal(refusedAlertText(ro(), reg + 10 * 60000), '');
  assert.equal(refusedAlertText(ro({ until: 'junk' }), reg), '');
  const want = 'ASL: node 1999 refused the link (cause code 0). This node registered with AllStarLink at 10:00, and other nodes may refuse it for up to ~10 min until their node lists update. Try again after 10:10.';
  assert.equal(refusedAlertText(ro(), reg + 2 * 60000), want);
  assert.equal(refusedAlertText(ro(), reg + 9 * 60000), want, 'the text does not change while it shows, so hiding it sticks');
  assert.equal(refusedAlertText(ro({ cause: '' }), reg + 2 * 60000), want.replace(' (cause code 0)', ''));
});

test('tile title: the AllStar tile shows the station node number', () => {
  const modes = [
    { name: 'allstar', title: 'ASL', configured: true, settings: { values: { node: '1999' } } },
    { name: 'bm', title: 'BrandMeister', configured: true, settings: { values: { node: '1998' } } },
  ] as unknown as ModeInfo[];
  assert.equal(tileTitle('allstar', modes), 'ASL 1999');
  assert.equal(tileTitle('bm', modes), 'BrandMeister');
  assert.equal(tileTitle('allstar', [{ name: 'allstar', title: 'ASL', configured: false }] as unknown as ModeInfo[]), 'ASL');
});

test('pinDotLinked/pinDotTx: a static of the tile counts for the dot only', () => {
  const p = (target: string) => ({ mode: 'bm', target, slot: undefined }) as Pick<Favorite, 'mode' | 'target' | 'slot'>;
  const tile = (o: Partial<PinTile> = {}): PinTile[] => [{ mode: 'bm', slot: 0, cur: undefined, statics: [91], tx: false, ...o }];
  assert.equal(pinDotLinked(p('91'), tile()), true);
  assert.equal(pinDotTx(p('91'), tile()), false, 'green with no call');
  assert.equal(pinDotTx(p('91'), tile({ tx: true, liveTg: '91' })), true, 'red while a call to that TG plays');
  assert.equal(pinDotTx(p('91'), tile({ tx: true, liveTg: '262' })), false, 'green while another TG plays');
  assert.equal(pinDotTx(p('91'), tile({ tx: true })), false, 'unknown call TG: statics not lit');
  assert.equal(pinLinked(p('91'), tile()), false, 'the highlight is not set by a static');
  assert.equal(pinDotLinked(p('262'), tile()), false, 'neither tuned nor static: grey');
  assert.equal(pinDotLinked(p('91'), [{ mode: 'bm', slot: 1, statics: [91], info: { slots: [1, 2] } }, { mode: 'bm', slot: 2, statics: [], info: { slots: [1, 2] } }]), false, 'no slot is TS2; the static is on TS1');
  assert.equal(pinDotLinked({ mode: 'bm', target: '91', slot: 1 }, [{ mode: 'bm', slot: 1, statics: [91], info: { slots: [1, 2] } }, { mode: 'bm', slot: 2, statics: [], info: { slots: [1, 2] } }]), true);
  assert.equal(pinDotLinked({ mode: 'bm', target: '91', slot: 2 }, [{ mode: 'bm', slot: 1, statics: [91], info: { slots: [1, 2] } }, { mode: 'bm', slot: 2, statics: [], info: { slots: [1, 2] } }]), false, 'static on the other slot');
});

test('favDot: tuned or static of the tile', () => {
  const f = (target: string) => ({ mode: 'bm', target });
  assert.deepEqual(favDot(f('91'), { statics: [91] }), { linked: true, tx: false, hang: false });
  assert.deepEqual(favDot(f('91'), { statics: [91], tx: true, liveTg: '91' }), { linked: true, tx: true, hang: false });
  assert.deepEqual(favDot(f('91'), { statics: [91], tx: true, liveTg: '93' }), { linked: true, tx: false, hang: false });
  // A call to the static does not light the tuned talkgroup; a call to it does, and so does one with no talkgroup known.
  assert.deepEqual(favDot(f('93'), { cur: '93', statics: [91], tx: true, liveTg: '91' }), { linked: true, tx: false, hang: false });
  assert.deepEqual(favDot(f('93'), { cur: '93', statics: [91], tx: true, liveTg: '93' }), { linked: true, tx: true, hang: false });
  assert.deepEqual(favDot(f('93'), { cur: '93', tx: true }), { linked: true, tx: true, hang: false });
  assert.deepEqual(favDot(f('262'), { cur: '93', statics: [91], tx: true, liveTg: '262' }), { linked: false, tx: false, hang: false });
});

test('pinTx: the tuned pin pulses only for a call to it (or one with no talkgroup known)', () => {
  const p = (target: string) => ({ mode: 'bm', target, slot: 0 });
  const tile = (liveTg?: string) => [{ mode: 'bm', slot: 0, cur: '93', tx: true, statics: [91], liveTg }];
  assert.equal(pinTx(p('93'), tile('91')), false);
  assert.equal(pinTx(p('93'), tile('93')), true);
  assert.equal(pinTx(p('93'), tile()), true);
  assert.equal(pinDotTx(p('91'), tile('91')), true);
});

test('favDot: a static of the slot is connected, red only for its own call', () => {
  const f = { mode: 'dmr', target: '91' };
  assert.deepEqual(favDot(f, { cur: '262', statics: [91], tx: true, liveTg: '91' }), { linked: true, tx: true, hang: false });
  assert.deepEqual(favDot(f, { cur: '262', statics: [91], tx: true, liveTg: '262' }), { linked: true, tx: false, hang: false });
  assert.deepEqual(favDot(f, { cur: '91', statics: [], tx: true, liveTg: '91' }), { linked: true, tx: true, hang: false });
  assert.deepEqual(favDot(f, { cur: '262', statics: [], tx: true, liveTg: '262' }), { linked: false, tx: false, hang: false });
});

test('chipIdle: on and connected with nothing tuned and no statics is idle (pale green dot)', () => {
  assert.equal(IDLE_DOT, 'bg-ok/25');
  const up = (o: object = {}) => ({ mode: { state: 'connected', ...o }, background: undefined }) as unknown as NodeJSON;
  const run = { running: true, split: false };
  assert.equal(chipIdle(cm(), { ...run, node: up() }), true);
  assert.equal(chipIdle(cm(), { ...run, node: up({ state: 'ready' }) }), true);
  assert.equal(chipIdle(cm(), { ...run, node: up({ state: 'idle' }) }), false);
  assert.equal(chipIdle(cm(), { ...run, node: up({ target: { id: 'x' } }) }), false);
  assert.equal(chipIdle(cm(), { ...run, node: up({ slots: [{ slot: 1, state: 'ready' }, { slot: 2, state: 'connected', target: { id: '91' } }] }) }), false);
  assert.equal(chipIdle(cm(), { ...run, node: { mode: { state: 'connecting' } } as unknown as NodeJSON }), false);
  assert.equal(chipIdle(cm({ name: 'echotest' }), { ...run, node: up() }), false);
  assert.equal(chipIdle(cm({ configured: false }), { ...run, node: up() }), false);
  // statics: DMR+ has them in the mode list, BrandMeister Homebrew in /api/bm (unknown until loaded), TGIF with a token
  assert.equal(chipIdle(cm({ name: 'dmr' }), { ...run, node: up() }), true);
  assert.equal(chipIdle(cm({ name: 'dmr', statics: [{ slot: 2, group: 91 }] } as Partial<ModeInfo>), { ...run, node: up() }), false);
  const hb = cm({ name: 'bm', connection: 'homebrew' } as Partial<ModeInfo>);
  assert.equal(chipIdle(hb, { ...run, node: up(), bm: null }), false);
  assert.equal(chipIdle(hb, { ...run, node: up(), bm: { subscriptions: [] } }), true);
  assert.equal(chipIdle(hb, { ...run, node: up(), bm: { subscriptions: [{ kind: 'static', slot: 2, talkgroup: 91 }] } as never }), false);
  assert.equal(chipIdle(cm({ name: 'tgif' }), { ...run, node: up(), tgif: null }), false);
  assert.equal(chipIdle(cm({ name: 'tgif' }), { ...run, node: up(), tgif: { tokenSet: false, known: false, statics: [] } }), true);
  // Split: the mode's own status; a background mode: its entry in node.background
  assert.equal(chipIdle(cm({ status: { state: 'connected' } as ModeInfo['status'] }), { running: true, split: true, node: up() }), true);
  const bgNode = { mode: { state: 'connected' }, background: [{ mode: 'ysf', state: 'connected' }] } as unknown as NodeJSON;
  assert.equal(chipIdle(cm(), { running: false, split: false, node: bgNode }), true);
  assert.equal(chipIdle(cm(), { running: false, split: false, node: { background: [{ mode: 'ysf', state: 'connected', target: { id: 'r' } }] } as unknown as NodeJSON }), false);
  assert.equal(chipIdle(cm(), { running: false, split: false, node: up() }), false);
});

test('favDot: hang is set for the favorite of the hang talkgroup while it runs', () => {
  const f = (target: string) => ({ mode: 'dmr', target });
  const hang = { tg: 91, until: '2026-01-01T00:00:10Z' }, t0 = Date.parse(hang.until);
  assert.equal(favDot(f('91'), { statics: [91], hang, nowMs: t0 - 5000 }).hang, true);
  assert.equal(favDot(f('93'), { statics: [91, 93], hang, nowMs: t0 - 5000 }).hang, false);
  assert.equal(favDot(f('91'), { statics: [91], hang, nowMs: t0 }).hang, false);
  assert.equal(favDot(f('91'), { statics: [91], tx: true, liveTg: '91', hang, nowMs: t0 - 5000 }).hang, false);
  assert.equal(favDot(f('91'), { statics: [91] }).hang, false);
});
