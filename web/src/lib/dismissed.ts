// Dismissed Dashboard notices, remembered in this browser (localStorage). A dismissal is stored per notice id together with a signature of
// what the notice said (its text, a level trend, an error): the notice stays hidden only while the signature is the same, so a changed
// condition (a different mode error, the mic level going from quiet to loud) shows it again.
const KEY = 'nodespot.notices.dismissed';
export type Dismissed = Record<string, string>;
type Store = Pick<Storage, 'getItem' | 'setItem'>;

function store(): Store | null { try { return typeof localStorage === 'undefined' ? null : localStorage; } catch { return null; } }

export function loadDismissed(s: Store | null = store()): Dismissed {
  try {
    const o = JSON.parse(s?.getItem(KEY) ?? '{}');
    if (!o || typeof o !== 'object' || Array.isArray(o)) return {};
    return Object.fromEntries(Object.entries(o).filter(([, v]) => typeof v === 'string')) as Dismissed;
  } catch { return {}; }
}
export function isDismissed(d: Dismissed, id: string, sig: string): boolean { return Object.hasOwn(d, id) && d[id] === sig; }
/** The map with notice `id` dismissed as it reads now (`sig`). */
export function withDismissed(d: Dismissed, id: string, sig: string): Dismissed { return { ...d, [id]: sig }; }
/** The map without notice `id` (its condition ended, so the next one shows). */
export function withoutDismissed(d: Dismissed, id: string): Dismissed { const { [id]: _drop, ...rest } = d; return rest; }
export function saveDismissed(d: Dismissed, s: Store | null = store()): void { try { s?.setItem(KEY, JSON.stringify(d)); } catch { /* storage may be blocked */ } }
