import { test } from 'node:test';
import assert from 'node:assert/strict';
import { pageTitle, shortHost } from './title.ts';

test('pageTitle shows the callsign and the short host on every page', () => {
  assert.equal(pageTitle('N0CALL', 'node1', 'Settings'), 'N0CALL · node1');
  assert.equal(pageTitle('n0call', 'node1.example.net', 'Modes'), 'N0CALL · node1');
  assert.equal(pageTitle('N0CALL', 'node1'), 'N0CALL · node1');
});

test('pageTitle without a callsign shows just the host', () => {
  assert.equal(pageTitle('', 'node1', 'Modes'), 'node1');
  assert.equal(pageTitle(undefined, 'node1.example.net'), 'node1');
});

test('pageTitle without a host falls back to the page name', () => {
  assert.equal(pageTitle('N0CALL', '', 'Settings'), 'N0CALL · Settings');
  assert.equal(pageTitle('N0CALL', undefined, 'Modes'), 'N0CALL · Modes');
  assert.equal(pageTitle('N0CALL', null, ''), 'N0CALL');
  assert.equal(pageTitle('N0CALL'), 'N0CALL');
  assert.equal(pageTitle('  ', '  ', 'Modes'), 'nodespot · Modes');
  assert.equal(pageTitle(null), 'nodespot');
});

test('shortHost keeps what is before the first dot', () => {
  assert.equal(shortHost(' node1.example.net '), 'node1');
  assert.equal(shortHost(undefined), '');
});
