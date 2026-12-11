// QSO sync card helpers (docs/QSO_SYNC.md). Pure functions, tested in qsosync.test.ts.
import type { QsoSyncFound, SyncCounts } from './types';

/** What the user typed or pasted -> the bare code: upper case, no spaces, dashes or other separators. */
export const normalizeCode = (s: string) => s.toUpperCase().replace(/[^A-Z0-9]/g, '');

/** "ABCDEFGHIJKLMNOPQRST" -> "ABCD EFGH IJKL MNOP QRST". */
export const groupCode = (s: string) => normalizeCode(s).replace(/(.{4})(?=.)/g, '$1 ');

/** Everything that changed in one direction: added + updated + merged + deleted (skipped ones did not change). */
export const sumCounts = (c: SyncCounts | undefined) => (c ? c.added + c.updated + c.merged + c.deleted : 0);

/** "3 received, 1 sent". */
export const countsText = (last: { pushed: SyncCounts; pulled: SyncCounts } | undefined) =>
  `${sumCounts(last?.pulled)} received, ${sumCounts(last?.pushed)} sent`;

/** Seconds left until `at` (never negative). */
export const secondsLeft = (at: string, nowMs: number) => Math.max(0, Math.floor((Date.parse(at) - nowMs) / 1000));

/** "9:41" for the pairing code's countdown; "expired" at zero. */
export function codeLeft(at: string, nowMs: number): string {
  const s = secondsLeft(at, nowMs);
  return s === 0 ? 'expired' : `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

/** The address field can be empty or hold only spaces: nothing to connect to. */
export const canConnect = (url: string, code: string) => url.trim() !== '' && normalizeCode(code).length >= 8;

/** Found nodes as shown in the list: entries without an address dropped, each address once (the first one wins, so https stays first). */
export function foundNodes(nodes: QsoSyncFound[] | undefined): QsoSyncFound[] {
  const seen = new Set<string>();
  return (nodes ?? []).filter((n) => { const u = n.url.trim(); if (!u || seen.has(u)) return false; seen.add(u); return true; });
}

/** The addresses to show under the pairing code: no blanks, none twice. */
export const hostAddresses = (a: string[] | undefined): string[] => [...new Set((a ?? []).map((x) => x.trim()).filter(Boolean))];
