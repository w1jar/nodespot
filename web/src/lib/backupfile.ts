/** How every encrypted backup starts (internal/backupcrypt). */
const MAGIC = 'NSBKENC';

/** True when the picked file is an encrypted backup. A file that cannot be read counts as not: the server still asks. */
export async function isEncryptedBackup(file: Blob): Promise<boolean> {
  try { return (await file.slice(0, MAGIC.length).text()) === MAGIC; } catch { return false; }
}
