// Fails the build if a script was inlined as a data: URL. The page's
// Content-Security-Policy (script-src from default-src 'self') blocks those,
// as it did for the push-to-talk capture worklet.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const dir = new URL('../dist/assets/', import.meta.url).pathname;
const bad = readdirSync(dir)
  .filter((f) => f.endsWith('.js'))
  .filter((f) => readFileSync(join(dir, f), 'utf8').includes('data:text/javascript'));
if (bad.length) {
  console.error('Inlined data: script URL (blocked by CSP) in: ' + bad.join(', '));
  process.exit(1);
}
const worklet = readdirSync(dir).some((f) => f.startsWith('pttworklet-') && f.endsWith('.js'));
if (!worklet) {
  console.error('pttworklet is not a separate file in dist/assets');
  process.exit(1);
}
console.log('check-no-inline-js: ok');
