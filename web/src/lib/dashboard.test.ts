import test from 'node:test';
import assert from 'node:assert/strict';
import { cardTimer, connectionHref, scheduleBrief, statusOpen, switchOptions } from './dashboard.ts';
import type { ModeInfo, NowCall, SchedulesSnapshot } from './types';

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
