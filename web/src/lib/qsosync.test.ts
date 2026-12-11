import test from 'node:test';
import assert from 'node:assert/strict';
import { canConnect, foundNodes, hostAddresses, codeLeft, countsText, groupCode, normalizeCode, secondsLeft, sumCounts } from './qsosync.ts';

const z = { added: 0, updated: 0, merged: 0, deleted: 0, skipped: 0 };

test('normalizeCode: upper case, spaces, dashes and dots removed', () => {
  assert.equal(normalizeCode(' abcd-efgh ijkl.mnop\tqrst\n'), 'ABCDEFGHIJKLMNOPQRST');
  assert.equal(normalizeCode(''), '');
});
test('groupCode: groups of 4, no trailing space, works on typed input', () => {
  assert.equal(groupCode('ABCDEFGHIJKLMNOPQRST'), 'ABCD EFGH IJKL MNOP QRST');
  assert.equal(groupCode('abcd-efg'), 'ABCD EFG');
  assert.equal(groupCode('ABCDEFGH'), 'ABCD EFGH');
  assert.equal(groupCode(''), '');
});
test('sumCounts: skipped ones are not changes', () => {
  assert.equal(sumCounts({ added: 2, updated: 3, merged: 1, deleted: 4, skipped: 9 }), 10);
  assert.equal(sumCounts(undefined), 0);
  assert.equal(sumCounts(z), 0);
});
test('countsText: received is pulled, sent is pushed', () => {
  assert.equal(countsText({ pulled: { ...z, added: 3 }, pushed: { ...z, updated: 1 } }), '3 received, 1 sent');
  assert.equal(countsText(undefined), '0 received, 0 sent');
});
test('codeLeft and secondsLeft', () => {
  const now = Date.parse('2026-12-11T10:00:00Z');
  assert.equal(codeLeft('2026-12-11T10:09:41Z', now), '9:41');
  assert.equal(codeLeft('2026-12-11T10:00:05Z', now), '0:05');
  assert.equal(codeLeft('2026-12-11T09:59:00Z', now), 'expired');
  assert.equal(secondsLeft('2026-12-11T09:59:00Z', now), 0);
});
test('canConnect needs an address and a plausible code', () => {
  assert.equal(canConnect('https://192.0.2.10:8443', 'abcd efgh ijkl'), true);
  assert.equal(canConnect('  ', 'ABCDEFGHIJKL'), false);
  assert.equal(canConnect('192.0.2.10', 'ABC'), false);
});

test('foundNodes: drops blank and repeated addresses, keeps order', () => {
  const a = { name: 'node-b', url: 'https://192.0.2.11:8443', encrypted: true };
  const b = { name: 'node-b', url: 'http://192.0.2.11:8080', encrypted: false };
  assert.deepEqual(foundNodes([a, { ...a, name: 'dup' }, { name: 'x', url: ' ', encrypted: false }, b]), [a, b]);
  assert.deepEqual(foundNodes(undefined), []);
});
test('hostAddresses: trimmed, no blanks, no repeats', () => {
  assert.deepEqual(hostAddresses([' https://192.0.2.10:8443 ', '', 'https://192.0.2.10:8443', 'http://192.0.2.10:8080']), ['https://192.0.2.10:8443', 'http://192.0.2.10:8080']);
  assert.deepEqual(hostAddresses(undefined), []);
});
