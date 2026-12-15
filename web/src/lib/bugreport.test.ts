import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bugReportFor, bugReportUrl, radioReportText } from './util.ts';

const q = (u: string) => Object.fromEntries(new URL(u).searchParams);

test('bugReportUrl: template and only the fields given', () => {
  assert.deepEqual(q(bugReportUrl({ version: '1.7.5', os: '' })), { template: 'bug_report.yml', version: '1.7.5' });
});

test('radioReportText: hat, preset with chip, radioless, preset not found', () => {
  assert.equal(radioReportText(undefined), '');
  assert.equal(radioReportText({ present: false, kind: 'mmdvm', hatMode: 'dmr', duplex: true, modem: 'ready' }), 'MMDVM hat, DMR duplex');
  assert.equal(radioReportText({ present: false, kind: 'mmdvm', hatMode: 'dmr', modem: 'not found' }), 'MMDVM hat, DMR simplex, modem not found');
  assert.equal(radioReportText({ present: false, kind: 'mmdvm', hatMode: 'ysf' }), 'MMDVM hat, YSF');
  assert.equal(radioReportText({ present: true, preset: 'shari-usb', chip: 'CM108B', usbId: '0d8c:0012' }), 'SHARI USB (CM108B 0d8c:0012)');
  assert.equal(radioReportText({ present: true, preset: '' }), 'USB radio interface');
  assert.equal(radioReportText({ present: false, preset: 'none' }), 'None (radioless)');
  assert.equal(radioReportText({ present: false, preset: '' }), 'None (radioless)');
  assert.equal(radioReportText({ present: false, preset: 'sa818' }), 'SA818 board, not found');
});

test('bugReportFor: board model first, kind of computer without one; version falls back to the page', () => {
  const about = { version: '1.7.5', platform: { model: 'Raspberry Pi 4 Model B Rev 1.5', hardware: 'Raspberry Pi 4', distro: 'Debian GNU/Linux 12 (bookworm)' } };
  assert.deepEqual(q(bugReportFor(about, { present: true, preset: 'uri' })), {
    template: 'bug_report.yml', version: '1.7.5', hardware: 'Raspberry Pi 4 Model B Rev 1.5', radio: 'USB radio interface', os: 'Debian GNU/Linux 12 (bookworm)',
  });
  assert.equal(q(bugReportFor({ platform: { model: '', hardware: 'PC (amd64)' } }, undefined)).hardware, 'PC (amd64)');
  assert.deepEqual(q(bugReportFor(null, undefined, '1.7.4')), { template: 'bug_report.yml', version: '1.7.4' });
});
