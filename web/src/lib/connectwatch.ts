// What became of a connect: the node takes it at once and links a moment later (or not), and its status says which. Pure, tested in
// connectwatch.test.ts; connect.svelte.ts turns it into the message on the page.
import type { ModeStatus, NodeJSON } from './types';
import { rowIsTarget } from './tglist.ts';

/** What was asked for. radioSlot: Split, the timeslot the mode runs on; slot: the talkgroup slot of a mode that holds one per slot. */
export interface Want { mode: string; target: string; radioSlot?: number; slot?: number }
export type Fate = { kind: 'old' | 'wait' | 'connected' | 'gone' } | { kind: 'failed'; why: string };
type Node = Pick<NodeJSON, 'active' | 'mode' | 'slots'> | null | undefined;

/** The status of the mode where it was asked to run; undefined when it does not run there. */
export function statusOf(node: Node, w: Want): ModeStatus | undefined {
  if (!w.radioSlot) return node?.active === w.mode ? node.mode : undefined;
  const s = node?.slots?.find((x) => x.slot === w.radioSlot);
  return s?.active === w.mode ? s.mode : undefined;
}

/** The connect as the node took it: it can write the target differently, and put a talkgroup on its own slot (IPSC3). */
export function taken(node: Node, w: Want): Pick<Want, 'target' | 'slot'> {
  const st = statusOf(node, w), t = st?.target;
  const slot = w.slot && t?.slot && rowIsTarget(w.target, t.id) ? t.slot : w.slot;
  return { slot, target: (slot ? st?.slots?.find((x) => x.slot === slot) ?? st : st)?.target?.id ?? w.target };
}

/** What the node's status says of the connect `w`. `since` is the one in the node's answer to it: an older status, still on its way, is "old" and says nothing. "gone": something else was picked meanwhile, or it was disconnected. */
export function fateOf(node: Node, w: Want, since = ''): Fate {
  const st = statusOf(node, w);
  if (!st) return { kind: 'gone' };
  if (since && st.since && Date.parse(st.since) < Date.parse(since)) return { kind: 'old' };
  const part = w.slot ? st.slots?.find((x) => x.slot === w.slot) : undefined;
  const target = (part ?? st).target, state = (part ?? st).state;
  // A node that hangs up at once leaves no target, only the error.
  if (!target) return st.error ? { kind: 'failed', why: reason(st.error) } : { kind: st.state === 'starting' ? 'wait' : 'gone' };
  if (!rowIsTarget(w.target, target.id, true)) return { kind: 'gone' };
  if (state === 'connected') return { kind: 'connected' };
  return state === 'error' ? { kind: 'failed', why: reason(st.error ?? '') } : { kind: 'wait' };
}

/** The node's error without what the message says already ("link to 2000: iax2: call rejected ..."). */
export function reason(err: string): string {
  return err.replace(/^(link to|call) .*?: /, '').replace(/^iax2: /, '').trim();
}
