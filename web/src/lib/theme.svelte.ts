export type Theme = 'light' | 'dark';
const KEY = 'nodespot-theme';
const store = (t: Theme) => { try { localStorage.setItem(KEY, t); } catch { /* ignore */ } };
// Dark is the default. A "system" from before 1.8.8, when the switch had three positions, becomes what it shows now.
function read(): Theme {
  try {
    const v = localStorage.getItem(KEY);
    if (v === 'system') { const t = matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'; store(t); return t; }
    if (v === 'light') return v;
  } catch { /* ignore */ }
  return 'dark';
}
export const theme = $state<{ value: Theme }>({ value: read() });
const other = (): Theme => (theme.value === 'dark' ? 'light' : 'dark');
export const themeLabel = (): string => `Theme: ${theme.value}. Switch to ${other()}.`;
function apply() { document.documentElement.classList.toggle('dark', theme.value === 'dark'); }
export function toggleTheme() { theme.value = other(); store(theme.value); apply(); }
export const initTheme = apply;
