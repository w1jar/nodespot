// The "Split by timeslot" view option of the talkgroups list: a per-mode boolean kept in this browser (localStorage), on by default.
const KEY = 'nodespot-split-ts';

/** Parse the stored text into a mode -> boolean map; anything unusable gives an empty map (every mode on). */
export function parseSplitPrefs(raw: string | null | undefined): Record<string, boolean> {
  try {
    const v = JSON.parse(raw ?? '');
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {};
    const out: Record<string, boolean> = {};
    for (const [k, b] of Object.entries(v)) if (typeof b === 'boolean') out[k] = b;
    return out;
  } catch { return {}; }
}

export function loadSplitPrefs(): Record<string, boolean> {
  try { return parseSplitPrefs(localStorage.getItem(KEY)); } catch { return {}; }
}

export function saveSplitPrefs(p: Record<string, boolean>): void {
  try { localStorage.setItem(KEY, JSON.stringify(p)); } catch { /* ignore */ }
}
