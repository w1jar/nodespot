// Resolves Playwright for the manual scripts: first from the repository (node_modules), then from the global node
// root (`npm root -g`), so a plain `make manual` works without NODE_PATH.
import { createRequire } from 'node:module';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';

export function loadPlaywright() {
  const local = createRequire(import.meta.url);
  try { return local('playwright'); } catch { /* try the global root */ }
  try {
    const g = execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim();
    return createRequire(join(g, 'noop.js'))('playwright');
  } catch {
    console.error('Playwright is not available (not in node_modules and not in the global node root).');
    process.exit(1);
  }
}
