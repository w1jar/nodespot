import { test } from 'node:test';
import assert from 'node:assert/strict';
import { canUpdateNow, showUpdateBanner, updateMessage } from './updatebanner.ts';
import type { UpdateInfo, UpdatesBadge } from './types';

const badge: UpdatesBadge = { nodespot: true, nodespotVersion: '2.0.1', os: 0, security: 0, reboot: false, later: false };

test('the banner shows for a pending version that is not put off or installing', () => {
  assert.equal(showUpdateBanner(badge, null), true);
  assert.equal(showUpdateBanner({ ...badge, nodespot: false }, null), false);
  assert.equal(showUpdateBanner({ ...badge, nodespotVersion: '' }, null), false);
  assert.equal(showUpdateBanner({ ...badge, later: true }, null), false);
  assert.equal(showUpdateBanner(badge, { from: '2.0.0', target: '2.0.1' }), false);
  assert.equal(showUpdateBanner({ ...badge, nodespot: false, os: 4 }, null), false);
});

test('Update now asks only when the update can start', () => {
  const u: UpdateInfo = { available: true, reason: null, applyReason: null, channel: 'stable', installed: '2.0.0', candidate: '2.0.1', upgradable: true, job: 'idle', jobLog: '', notes: null, checked: null };
  assert.equal(canUpdateNow(u), true);
  assert.equal(canUpdateNow({ ...u, job: 'failed' }), true);
  assert.equal(canUpdateNow({ ...u, available: false }), false);
  assert.equal(canUpdateNow({ ...u, upgradable: false }), false);
  assert.equal(canUpdateNow({ ...u, applyReason: 'helper not running' }), false);
  assert.equal(canUpdateNow({ ...u, job: 'running' }), false);
  assert.match(updateMessage('2.0.1'), /^Update to 2\.0\.1\? .*call in progress is cut off/);
});
