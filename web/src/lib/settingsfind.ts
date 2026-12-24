// Finds a setting on the open settings page by its name, opens the details it is in, scrolls to it and marks it for a moment.
const norm = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim().toLowerCase();

function locate(root: Element, label: string): HTMLElement | null {
  const want = norm(label);
  const els = [...root.querySelectorAll<HTMLElement>('[data-find], .label, .set-switch > span, h2, h3, h4, legend, summary')].filter((e) => !e.closest('[hidden]'));
  const text = (e: HTMLElement) => norm(e.dataset.find ?? e.textContent);
  const el = els.find((e) => text(e) === want) ?? els.find((e) => text(e).startsWith(want));
  if (!el) return null;
  const row = el.closest<HTMLElement>('.set-row, .set-switch');
  return row ?? (el.matches('h2, h3, legend, summary') ? el.closest<HTMLElement>('.card, fieldset, details') : null) ?? el;
}

/** Waits for the page to load; `done(false)` when the setting is not there. Returns a function that stops looking. */
export function findSetting(root: Element, label: string, done: (found: boolean) => void): () => void {
  const until = Date.now() + 5000;
  let t = 0;
  const look = () => {
    const el = locate(root, label);
    if (!el) { if (Date.now() > until) done(false); else t = window.setTimeout(look, 100); return; }
    for (let d = el.closest('details'); d; d = d.parentElement?.closest('details') ?? null) d.open = true;
    el.scrollIntoView({ block: 'center' });
    el.classList.add('set-found');
    window.setTimeout(() => el.classList.remove('set-found'), 3000);
    done(true);
  };
  look();
  return () => clearTimeout(t);
}
