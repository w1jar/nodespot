import { test } from 'node:test';
import assert from 'node:assert/strict';
import { isEncryptedBackup } from './backupfile.ts';

test('an encrypted backup is told by its first bytes', async () => {
  assert.equal(await isEncryptedBackup(new Blob(['NSBKENC1 and the rest'])), true);
  assert.equal(await isEncryptedBackup(new Blob(['NSBKENC'])), true);
  assert.equal(await isEncryptedBackup(new Blob([new Uint8Array([0x1f, 0x8b, 8, 0, 0, 0, 0, 0])])), false);
  assert.equal(await isEncryptedBackup(new Blob(['NSBKEN'])), false);
  assert.equal(await isEncryptedBackup(new Blob([])), false);
});

test('an unreadable file is not taken for encrypted', async () => {
  const gone = { slice: () => ({ text: () => Promise.reject(new Error('gone')) }) } as unknown as Blob;
  assert.equal(await isEncryptedBackup(gone), false);
});
