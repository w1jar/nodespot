// Country flag URLs, cached across component mounts so a remounted <Flag> shows its flag at once instead of blanking while the SVG loads.
// flag-icons has no plain "ac" (Ascension Island); its file is named sh-ac, under Saint Helena.
export const flagAlias: Record<string, string> = { ac: 'sh-ac' };

export type FlagLoaders = Record<string, () => Promise<string>>;

/** The file name stem (glob key suffix without the directory) for a country code, or '' for none. */
export function flagKeySuffix(cc: string): string {
  const code = cc.trim().toLowerCase();
  return code ? `/${flagAlias[code] ?? code}.svg` : '';
}

const cache = new Map<string, string>();
const pending = new Map<string, Promise<string | undefined>>();

const norm = (cc: string) => cc.trim().toLowerCase();

/** The resolved URL when this code has been loaded before, else undefined. Synchronous. */
export function cachedFlag(cc: string): string | undefined {
  return cache.get(norm(cc));
}

/** Resolve the flag URL for a code, once: later and concurrent calls share the load. Undefined for an unknown code or a failed load. */
export function loadFlag(cc: string, loaders: FlagLoaders): Promise<string | undefined> {
  const code = norm(cc);
  if (!code) return Promise.resolve(undefined);
  const hit = cache.get(code);
  if (hit !== undefined) return Promise.resolve(hit);
  const running = pending.get(code);
  if (running) return running;
  const suffix = flagKeySuffix(code);
  const load = Object.entries(loaders).find(([k]) => k.endsWith(suffix))?.[1];
  if (!load) return Promise.resolve(undefined);
  const p = load().then(
    (u) => { cache.set(code, u); return u; },
    () => undefined,
  ).finally(() => { pending.delete(code); });
  pending.set(code, p);
  return p;
}

/** Forget everything (tests). */
export function clearFlagCache(): void {
  cache.clear();
  pending.clear();
}
