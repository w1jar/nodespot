// One tab listens at a time: a tab that starts Listen announces it on a BroadcastChannel and
// every other tab that is listening stops.
export interface TabChannel { postMessage(m: unknown): void; onmessage: ((e: { data: unknown }) => void) | null }

export const TAB_CHANNEL = 'nodespot-listen';

/** Wires `ch`: a message from another tab (a different id) stops this tab when `listening()`. Returns the announce function. */
export function oneListener(ch: TabChannel | null, id: string, listening: () => boolean, stop: () => void): () => void {
  if (!ch) return () => {};
  ch.onmessage = (e) => {
    const d = e.data as { id?: unknown } | null;
    if (d && typeof d.id === 'string' && d.id !== id && listening()) stop();
  };
  return () => ch.postMessage({ id });
}

/** The real channel, or null where there is no BroadcastChannel (SSR, tests, old browsers). */
export function openTabChannel(): TabChannel | null {
  try { return typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(TAB_CHANNEL) as unknown as TabChannel; } catch { return null; }
}
