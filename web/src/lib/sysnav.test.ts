import { test } from 'node:test';
import assert from 'node:assert/strict';
import { movedPath, MOVED, OLD_IDS, isSettingsPath, settingsRoute, clampLines, auditSummary } from './sysnav.ts';

test('movedPath redirects every legacy route', () => {
  assert.equal(movedPath('/updates'), '/settings/system/updates');
  assert.equal(movedPath('/tune'), '/settings/sound/levels');
  assert.equal(movedPath('/digital'), '/');
  assert.equal(movedPath('/backup'), '/settings/system/backup');
  assert.equal(movedPath('/system'), '/settings/system/overview');
  assert.equal(movedPath('/system/'), '/settings/system/overview');
  assert.equal(movedPath('/settings/station/audio-tuning'), '/settings/sound/levels');
  assert.equal(movedPath('/settings/station/audio-tuning/'), '/settings/sound/levels');
});

test('movedPath maps each old System section to its tab', () => {
  assert.equal(movedPath('/system/updates'), '/settings/system/updates');
  assert.equal(movedPath('/system/wifi'), '/settings/network/wifi');
  assert.equal(movedPath('/system/logs'), '/settings/system/services');
  assert.equal(movedPath('/system/diagnostics'), '/settings/system/diagnostics');
  assert.equal(movedPath('/system/audit'), '/settings/system/services');
  assert.equal(movedPath('/system/nope'), '/settings/system/overview');
});

test('movedPath maps every flat settings id of the first Settings layout', () => {
  assert.equal(Object.keys(OLD_IDS).length, 19);
  assert.equal(movedPath('/settings/audio-levels'), '/settings/sound/levels');
  for (const id of ['dv-engine', 'dv-identity', 'dv-bridge', 'dv-audio']) assert.equal(movedPath('/settings/' + id), '/');
  assert.equal(movedPath('/settings/dv-user-list'), '/settings/station/lookup');
  assert.equal(movedPath('/settings/web-port'), '/settings/network/web');
  assert.equal(movedPath('/settings/backup/'), '/settings/system/backup');
  assert.equal(movedPath('/settings/audit'), '/settings/system/services');
});

test('movedPath maps the two rows of tabs to the sidebar pages', () => {
  const want: Record<string, string> = {
    'station/station': 'station/callsign', 'station/radio': 'radio/interface', 'station/audio': 'sound/levels', 'station/display': 'radio/display',
    'system/network': 'network/connection', 'system/wifi': 'network/wifi', 'system/web-port': 'network/web', 'system/https': 'network/web', 'system/node': 'system/services',
    'maintenance': 'system/backup', 'maintenance/backup': 'system/backup', 'maintenance/logs': 'system/services', 'maintenance/audit': 'system/services', 'maintenance/diagnostics': 'system/diagnostics',
    'about': 'system/account', 'account': 'system/account',
  };
  for (const [from, to] of Object.entries(want)) assert.equal(movedPath('/settings/' + from), '/settings/' + to);
});

test('movedPath leaves current routes alone', () => {
  for (const p of ['/', '/settings', '/settings/network', '/settings/network/wifi', '/settings/system/account', '/settings/system', '/settings/system/updates', '/schedules', '/systematic']) assert.equal(movedPath(p), null);
});

test('every redirect target is a settings route', () => {
  for (const to of Object.values(MOVED)) assert.equal(isSettingsPath(to) || to === '/', true, to);
});

test('isSettingsPath', () => {
  assert.equal(isSettingsPath('/settings'), true);
  assert.equal(isSettingsPath('/settings/system/logs'), true);
  assert.equal(isSettingsPath('/settingsx'), false);
  assert.equal(isSettingsPath('/system'), false);
});

const G = [
  { id: 'allstarlink', tabs: ['asterisk', 'audio-levels', 'node-list'] },
  { id: 'extra', tabs: [] },
  { id: 'system', tabs: ['overview', 'updates'] },
  { id: 'about', tabs: [] },
  { id: 'account', tabs: [] },
];

test('settingsRoute: group and tab', () => {
  assert.deepEqual(settingsRoute('/settings/system/updates', G, 'system'), { group: 'system', tab: 'updates' });
  assert.deepEqual(settingsRoute('/settings/system/', G, 'system'), { group: 'system', tab: 'overview' });
  assert.deepEqual(settingsRoute('/settings/allstarlink', G, 'system'), { group: 'allstarlink', tab: 'asterisk' });
  assert.deepEqual(settingsRoute('/settings/allstarlink/audio-levels', G, 'system'), { group: 'allstarlink', tab: 'audio-levels' });
  assert.deepEqual(settingsRoute('/settings/extra', G, 'system'), { group: 'extra', tab: null });
});

test('settingsRoute: an unknown tab shows the first tab, a tab on a single page is ignored', () => {
  assert.deepEqual(settingsRoute('/settings/system/nope', G, 'system'), { group: 'system', tab: 'overview' });
  assert.deepEqual(settingsRoute('/settings/extra/users', G, 'system'), { group: 'extra', tab: null });
});

test('settingsRoute: default landing and unknown groups', () => {
  assert.deepEqual(settingsRoute('/settings', G, 'system'), { group: 'system', tab: 'overview' });
  assert.deepEqual(settingsRoute('/settings/', G, 'system'), { group: 'system', tab: 'overview' });
  assert.deepEqual(settingsRoute('/settings/nope', G, 'system'), { group: 'system', tab: 'overview' });
  assert.deepEqual(settingsRoute('/settings/a/b/c', G, 'system'), { group: 'system', tab: 'overview' });
  assert.equal(settingsRoute('/dv', G, 'system'), null);
});

test('clampLines', () => {
  assert.equal(clampLines(5), 50);
  assert.equal(clampLines(99999), 1000);
  assert.equal(clampLines(200.7), 200);
  assert.equal(clampLines(NaN), 200);
});

test('auditSummary', () => {
  assert.equal(auditSummary(''), '');
  assert.equal(auditSummary('{"from":"node2001","to":"node2002"}'), 'from: node2001, to: node2002');
  assert.equal(auditSummary('{}'), '');
  assert.equal(auditSummary('plain'), 'plain');
});

test('the old Modes and Connections pages redirect to the Dashboard (the router keeps the query: ?mode=<mode> opens that mode\'s settings popup)', () => {
  assert.equal(movedPath('/modes'), '/');
  assert.equal(movedPath('/modes/'), '/');
  assert.equal(movedPath('/connections'), '/');
  assert.equal(movedPath('/connections/'), '/');
  assert.equal(movedPath('/'), null);
});

test('the Settings -> Modes pages redirect to the Dashboard, the caller lookup to Station', () => {
  assert.equal(movedPath('/settings/modes'), '/');
  assert.equal(movedPath('/settings/modes/'), '/');
  assert.equal(movedPath('/settings/modes/ysf'), '/?mode=ysf');
  assert.equal(movedPath('/settings/modes/echotest'), '/?mode=echotest');
  assert.equal(movedPath('/settings/modes/lookup'), '/settings/station/lookup');
  assert.equal(movedPath('/settings/modesx'), null);
});
