// The unsaved edits of a settings page: what changed since the page loaded, and how to put only those changes on the values
// saved now (another page may have saved meanwhile).

type Obj = Record<string, unknown>;
const isObj = (v: unknown): v is Obj => !!v && typeof v === 'object' && !Array.isArray(v);
/** An empty box is an unset value, whatever the input made of it. */
const empty = (v: unknown) => v === undefined || v === null || v === '';
const same = (a: unknown, b: unknown): boolean => (empty(a) && empty(b)) || a === b || (typeof a === 'object' && typeof b === 'object' && JSON.stringify(a) === JSON.stringify(b));
const keysOf = (a: Obj, b: Obj) => [...new Set([...Object.keys(a), ...Object.keys(b)])];
const nested = (a: unknown, b: unknown) => (isObj(a) || empty(a)) && (isObj(b) || empty(b)) && !(empty(a) && empty(b));

/** The dotted paths that differ, such as "radio.squelch". */
export function changedPaths(base: unknown, draft: unknown, prefix = ''): string[] {
  const a = (isObj(base) ? base : {}) as Obj, b = (isObj(draft) ? draft : {}) as Obj;
  return keysOf(a, b).flatMap((k) => nested(a[k], b[k]) ? changedPaths(a[k], b[k], prefix + k + '.') : same(a[k], b[k]) ? [] : [prefix + k]);
}

/** `fresh` with the changes from `base` to `draft` applied; everything the user did not touch comes from `fresh`. */
export function mergeDraft<T>(base: T, draft: T, fresh: T): T {
  const a = (isObj(base) ? base : {}) as Obj, b = (isObj(draft) ? draft : {}) as Obj;
  const out: Obj = { ...(isObj(fresh) ? fresh : {}) };
  for (const k of keysOf(a, b)) {
    if (nested(a[k], b[k])) { if (changedPaths(a[k], b[k]).length) out[k] = mergeDraft(a[k], b[k], out[k]); }
    else if (!same(a[k], b[k])) out[k] = b[k];
  }
  return out as T;
}

/** The names of the changed settings, each once, in the order of `labels`; the first label whose path matches or contains the change wins. */
export function changedNames(paths: readonly string[], labels: readonly (readonly [string, string])[]): string[] {
  const hit = new Set(paths.map((p) => labels.find(([k]) => p === k || p.startsWith(k + '.'))?.[1] ?? 'Other settings'));
  return [...new Set([...labels.map((l) => l[1]), 'Other settings'])].filter((n) => hit.has(n));
}
