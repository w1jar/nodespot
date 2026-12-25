import { test } from 'node:test';
import assert from 'node:assert/strict';
import { passwordError, signInError } from './signin.ts';

const HELPER = 'The node cannot check the password right now. Try again in a moment.';

test('sign-in errors', () => {
  assert.equal(signInError('bad_credentials', 'x', false), 'Wrong user name or password.');
  assert.equal(signInError('bad_credentials', 'x', true), 'Wrong user name or password. The user must be allowed to use sudo.');
  assert.equal(signInError('rate_limited', 'x', true), 'Too many tries. Wait a few minutes, then try again.');
  assert.equal(signInError('helper_unavailable', 'x', false), HELPER);
  assert.equal(signInError('network', 'Cannot reach the server', true), 'Cannot reach the server');
});

test('password errors keep the server message except for a missing helper', () => {
  assert.equal(passwordError('bad_request', 'too short'), 'too short');
  assert.equal(passwordError('helper_unavailable', 'x'), HELPER);
});
