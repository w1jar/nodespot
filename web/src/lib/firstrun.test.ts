import { test } from 'node:test';
import assert from 'node:assert/strict';
import { afterPoll, clampPercent, currentStep, statusLine, stepMarks, type PollState } from './firstrun.ts';
import type { FirstRun } from './types.ts';

const run = (f: Partial<FirstRun>): FirstRun => ({ state: 'running', step: 'starting', ...f });

test('current step and marks', () => {
  assert.equal(currentStep(run({})), 0);
  assert.equal(currentStep(run({ step: 'network' })), 0);
  assert.equal(currentStep(run({ step: 'nodespot' })), 1);
  assert.equal(currentStep(run({ step: 'system', state: 'failed' })), 2);
  assert.equal(currentStep(run({ step: 'system', state: 'restarting' })), 3);
  assert.deepEqual(stepMarks(run({ step: 'nodespot' })).map((s) => s.mark), ['done', 'current', 'waiting', 'waiting']);
});

test('status line', () => {
  assert.equal(statusLine(run({})), 'Getting ready');
  assert.equal(statusLine(run({ step: 'network' })), 'Connecting to the network');
  assert.equal(statusLine(run({ step: 'nodespot' })), 'Checking for a nodespot update');
  assert.equal(statusLine(run({ step: 'nodespot', phase: 'install' })), 'Installing the nodespot update');
  assert.equal(statusLine(run({ step: 'system', phase: 'download', packages: 96 })), 'Downloading 96 system updates');
  assert.equal(statusLine(run({ step: 'system', phase: 'install', packages: 1 })), 'Installing 1 system update');
  assert.equal(statusLine(run({ step: 'system', phase: 'install' })), 'Installing system updates');
  assert.equal(statusLine(run({ state: 'offline', step: 'network' })), 'No internet connection');
  assert.equal(statusLine(run({ state: 'restarting', step: 'system' })), 'Restarting the Pi');
});

test('percent is clamped', () => {
  assert.equal(clampPercent(undefined), null);
  assert.equal(clampPercent(Number.NaN), null);
  assert.equal(clampPercent(-3), 0);
  assert.equal(clampPercent(41.6), 42);
  assert.equal(clampPercent(250), 100);
});

test('poll results', () => {
  const start: PollState = { firstRun: run({ step: 'system' }), reconnecting: false, over: false };
  const lost = afterPoll(start, null);
  assert.deepEqual(lost, { ...start, reconnecting: true });
  assert.equal(afterPoll(start, {} as never).over, false);
  const next = afterPoll(lost, { needed: true, linuxLogin: true, firstRun: run({ state: 'restarting', step: 'system' }) });
  assert.equal(next.reconnecting, false);
  assert.equal(next.firstRun.state, 'restarting');
  assert.equal(afterPoll(next, { needed: true, linuxLogin: true }).over, true);
});
