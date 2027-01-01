#!/usr/bin/env node
// Screenshots for docs/MANUAL.md, taken from the web UI's mock dev server (web/mock/plugin.ts).
//
//   node scripts/manual-screenshots.mjs          (or: make manual-screenshots)
//   node scripts/manual-screenshots.mjs https    (only the Secure page picture)
//   node scripts/manual-screenshots.mjs ptt      (only the push-to-talk pictures: listen-bar, listen-panel, listen-gains, ptt-https, ptt-tx, ptt-tile, ptt-phone, ptt-switch)
//   node scripts/manual-screenshots.mjs browser-mic (only the Browser mic card picture)
//   node scripts/manual-screenshots.mjs k4h818   (only the K4H818 pictures: radio-k4h818-interface, radio-k4h818-card)
//   node scripts/manual-screenshots.mjs beacon   (only the Beacon tuner picture: mode-beacon)
//   node scripts/manual-screenshots.mjs refused  (only the "node refused the link" Dashboard warning: dashboard-refused)
//   node scripts/manual-screenshots.mjs update   (only the update banner: update-banner)
//   node scripts/manual-screenshots.mjs parrot   (only the Parrot tile: mode-parrot)
//   node scripts/manual-screenshots.mjs hat      (only the MMDVM hat pictures: mmdvm-hat, mmdvm-modem, mmdvm-rxtune)
//   node scripts/manual-screenshots.mjs ber      (only the live BER on the tile: mmdvm-ber)
//   node scripts/manual-screenshots.mjs linkdown (only the IPSC3 tile: ipsc3-linkup, ipsc3-linkdown)
//   node scripts/manual-screenshots.mjs nextion  (only the Nextion display cards: display-card, nextion-pages)
//   node scripts/manual-screenshots.mjs ipsc3    (only the IPSC3 connection form: connection-ipsc3)
//   node scripts/manual-screenshots.mjs settings (only the Settings pages: settings-station to host-lists, backup, updates, diagnostics, README's settings-about)
//   node scripts/manual-screenshots.mjs map      (only the Now Calling map: map, map-timeslots)
//   node scripts/manual-screenshots.mjs dashboard (only the Dashboard: dashboard, dashboard-phone, README's brandmeister-timeslots-dark)
//   node scripts/manual-screenshots.mjs levels   (only the Dashboard's Radio levels: radio-levels, radio-levels-hat)
//   node scripts/manual-screenshots.mjs v180     (only the D-Star pictures: mode-dstar, mode-dstar-settings, dstar-picker, dstar-tile, dstar-hat, mmdvm-dstar, mode-dstar-hat-settings)
//   node scripts/manual-screenshots.mjs setup    (only the first start, sign-in and setup pages: first-start, login, setup-station, setup-restore)
//   node scripts/manual-screenshots.mjs vocoder  (only the missing vocoder: vocoder-missing, listen-vocoder-missing)
//   node scripts/manual-screenshots.mjs rest     (all that the other names leave out: run it beside them to be done sooner)
//   node scripts/manual-screenshots.mjs ambe     (only the Vocoders pages and the stick on the tile: vocoders, vocoders-timeslots, vocoders-server-only, tile-stick)
//   node scripts/manual-screenshots.mjs opus     (only the pictures about Opus: asl-hd, asl-opus, usb-no-radio)
//   node scripts/manual-screenshots.mjs notlinked (only the flashing tile, transmitting with nothing linked: not-linked)
//
// It starts and stops the mock servers itself (no real node needed; the mock shows only placeholder data such as
// N0CALL, node 2000 and *.example.net), signs in as the mock's Linux user in the dark theme and writes docs/images/manual/*.png
// (device scale factor 2, cropped to the card or element). When the UI changes, rerun this script, then
// "make manual" to rebuild the PDF. Needs Playwright with Chromium (found in node_modules or the global node root) and web/node_modules.
//
// The Raspberry Pi Imager pictures (imager-*.png) are supplied by the project owner; this script does not touch them.
import { spawn, spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, statSync } from 'node:fs';
import { createServer } from 'node:net';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { loadPlaywright } from './manual-playwright.mjs';
const { chromium } = loadPlaywright();

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const out = join(root, 'docs/images/manual');
mkdirSync(out, { recursive: true });

const freePort = () => new Promise((ok, no) => { const s = createServer(); s.listen(0, '127.0.0.1', () => { const p = s.address().port; s.close(() => ok(p)); }); s.on('error', no); });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

/** Start the Vite mock server with the given MOCK_* switches; returns { url, stop }. */
async function mock(env = {}) {
  const port = await freePort();
  const child = spawn(join(root, 'web/node_modules/.bin/vite'), ['--port', String(port), '--strictPort', '--host', '127.0.0.1'], {
    cwd: join(root, 'web'), env: { ...process.env, VITE_MOCK: '1', MOCK_LINUX: '1', __VITE_ADDITIONAL_SERVER_ALLOWED_HOSTS: 'hotspot.local', ...env }, detached: true, stdio: 'ignore',
  });
  const url = `http://127.0.0.1:${port}/`;
  for (let i = 0; i < 100; i++) { try { if ((await fetch(url)).ok) break; } catch { /* not up yet */ } await sleep(300); }
  return { url, stop: () => { try { process.kill(-child.pid, 'SIGTERM'); } catch { /* gone */ } } };
}

function optimize(file) {
  const q = spawnSync('pngquant', ['--force', '--skip-if-larger', '--quality=70-95', '--ext', '.png', file], { stdio: 'ignore' });
  if (!q.error) return;
  // No pngquant: reduce to a 256 color palette with Pillow if there is one (UI screenshots have few colors).
  spawnSync('python3', ['-c', 'import sys\nfrom PIL import Image\nf=sys.argv[1]\nim=Image.open(f).convert("RGB")\nim.quantize(256,method=Image.Quantize.MEDIANCUT,dither=Image.Dither.NONE).save(f,optimize=True)', file], { stdio: 'ignore' });
}

const made = [];
async function save(target, name) {
  const file = join(out, name + '.png');
  await target.screenshot({ path: file });
  optimize(file);
  made.push(`${name}.png (${Math.round(statSync(file).size / 1024)} KB)`);
}

/** Like save(), but into docs/images (the README's pictures). */
async function saveReadme(target, name) {
  const file = join(root, 'docs/images', name + '.png');
  await target.screenshot({ path: file });
  optimize(file);
  made.push(`../${name}.png (${Math.round(statSync(file).size / 1024)} KB)`);
}

/** Screenshot of the box around the page heading and the card below it (login and setup pages are centered in a tall page). */
async function saveCard(page, name) {
  const b = await page.evaluate(() => {
    const r = ['main h1', 'main .card'].map((q) => document.querySelector(q).getBoundingClientRect());
    const x = Math.min(...r.map((a) => a.left)) - 16, y = Math.min(...r.map((a) => a.top)) - 16;
    return { x: Math.max(0, x), y: Math.max(0, y), width: Math.max(...r.map((a) => a.right)) + 16 - Math.max(0, x), height: Math.max(...r.map((a) => a.bottom)) + 16 - Math.max(0, y) };
  });
  await save({ screenshot: (o) => page.screenshot({ ...o, clip: b }) }, name);
}

/** Screenshot of the box around several elements that follow each other on a page. */
async function saveSpan(page, selectors, name) {
  const b = await page.evaluate((qs) => {
    const r = qs.map((q) => document.querySelector(q).getBoundingClientRect());
    const x = Math.min(...r.map((a) => a.left)) - 12, y = Math.min(...r.map((a) => a.top)) - 12;
    return { x, y, width: Math.max(...r.map((a) => a.right)) + 12 - x, height: Math.max(...r.map((a) => a.bottom)) + 12 - y };
  }, selectors);
  await save({ screenshot: (o) => page.screenshot({ ...o, clip: b }) }, name);
}

/** The Settings pages of a node running ASL on a SHARI, and the README's Account and about. */
async function settingsPictures(page, main) {
  // Settings: the first page with the list of pages beside it, then single cards
  await go(page, main.url, '/settings/station/callsign');
  await save(page.locator('main'), 'settings-station');
  await go(page, main.url, '/settings/station/lookup');
  await page.waitForSelector('section[aria-label="radioid.net user list"] dl', { timeout: 15000 });
  await save(section(page, 'radioid.net user list'), 'userlist');
  await go(page, main.url, '/settings/radio/interface');
  await page.locator('select:has(option[value=other])').first().selectOption(''); // the automatic port, not saved (the mock's saved path is an odd one)
  await sleep(400);
  await save(section(page, 'Interface'), 'radio-interface');
  await page.click('button:has-text("Discard")'); // or the next pages show it as not saved
  await sleep(300);
  await go(page, main.url, '/settings/radio/channel');
  await save(section(page, 'Radio, Channel'), 'radio-channel');
  await go(page, main.url, '/settings/sound/levels');
  for (const [part, name] of [['Receive', 'audio-tuning-receive'], ['Transmit', 'audio-tuning-transmit']]) {
    const half = section(page, 'Sound chip').locator('div.space-y-2', { has: page.locator(`h3:text-is("${part}")`) });
    await half.evaluate((e) => { e.style.padding = '12px'; e.style.border = '0'; }); // a margin around the crop
    await save(half, name);
  }
  await go(page, main.url, '/settings/station/hostlists');
  await save(page.locator('main'), 'host-lists');

  // The mock reports a 2.0.0 install; show the manual's version, up to date (this page only).
  const asRelease = async (route) => {
    const r = await route.fetch();
    if (route.request().method() !== 'GET') return route.fulfill({ response: r });
    const j = await r.json();
    return route.fulfill({ response: r, json: { ...j, version: '1.9.10', updateAvailable: false, updateVersion: '' } });
  };
  await page.route('**/api/about', asRelease); await page.route('**/api/system', asRelease);
  await go(page, main.url, '/settings/system/account');
  await saveReadme(page.locator('main'), 'settings-about');
  await page.unroute('**/api/about'); await page.unroute('**/api/system');

  // Backup and restore, updates, diagnostics
  await go(page, main.url, '/settings/system/backup');
  await page.getByLabel('Encrypt the backup').check();
  await page.evaluate(() => document.activeElement?.blur());
  await save(section(page, 'Backup'), 'backup');
  // The mock reports a 2.0.0 install; show the manual's version as installed and up to date instead (this page only).
  await page.route('**/api/updates', async (route) => {
    const r = await route.fetch();
    if (route.request().method() !== 'GET') return route.fulfill({ response: r });
    const j = await r.json();
    return route.fulfill({ response: r, json: { ...j, installed: '1.9.10', candidate: '1.9.10', upgradable: false, notes: null, checked: new Date().toISOString() } });
  });
  await page.route('**/api/system', async (route) => {
    const r = await route.fetch();
    if (route.request().method() !== 'GET') return route.fulfill({ response: r });
    const j = await r.json();
    return route.fulfill({ response: r, json: { ...j, version: '1.9.10', updateAvailable: false, updateVersion: '' } });
  });
  await go(page, main.url, '/settings/system/updates');
  await save(page.locator('main'), 'updates');
  await page.unroute('**/api/updates'); await page.unroute('**/api/system');
  await go(page, main.url, '/settings/system/diagnostics');
  await save(page.locator('main'), 'diagnostics');
}

async function newPage(browser, base, width = 1280, height = 1500) {
  const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 2, colorScheme: 'dark', timezoneId: 'America/New_York', locale: 'en-US' }); // fixed zone: the QSO log shows local times
  await ctx.addInitScript(() => { try { localStorage.setItem('nodespot-theme', 'dark'); } catch { /* ignore */ } });
  const page = await ctx.newPage();
  await page.goto(base);
  return page;
}
async function login(page) {
  await page.locator('input').first().fill('nodespot');
  await page.fill('input[type=password]', 'raspberry1');
  await page.click('button:has-text("Sign in")');
  await page.waitForSelector('input[type=password]', { state: 'detached' });
  await sleep(800);
}
// Popups stay open across a hash change, so close any first (Escape), then go.
async function go(page, base, hash, wait = 1800) {
  for (let i = 0; i < 3 && await page.locator('dialog[open]').count(); i++) { await page.keyboard.press('Escape'); await sleep(250); }
  await page.goto(base + '#' + hash); await sleep(wait);
}
const section = (page, label) => page.locator(`section[aria-label="${label}"]`).first();

/** The MMDVM hat pictures (MOCK_HAT=1): the cards of the Channel page, the modem card, then the receive tuner: Start, confirm, wait for the
 *  mock search to finish (about 25 s), and its box with the chart and the suggestion. */
async function hatPictures(browser) {
  const sx = await mock({ MOCK_HAT: '1' }); servers.push(sx);
  const p = await newPage(browser, sx.url);
  await sleep(1200); await login(p);
  await go(p, sx.url, '/settings/radio/channel', 2500);
  await p.waitForSelector('[data-testid=rxtune-start]', { timeout: 15000 });
  await p.fill('#rt-mm-rx', '438.8000'); await p.fill('#rt-mm-tx', '438.8000'); await p.evaluate(() => document.activeElement?.blur());
  await saveSpan(p, ['section[aria-label="Frequency and power"]', 'section[aria-label="MMDVM mode"]', 'section[aria-label="ID and timing"]'], 'mmdvm-hat');
  await save(section(p, 'MMDVM modem'), 'mmdvm-modem');
  await p.click('[data-testid=rxtune-start]');
  await p.click('dialog[open] button:has-text("Start")');
  await p.waitForSelector('[data-testid=rxtune-save]', { timeout: 60000 });
  await sleep(600);
  await save(p.locator('[data-testid=rxtune]'), 'mmdvm-rxtune');
  await p.context().close();
}

/** The Dashboard, on a signed-in page that shows it. */
async function dashboardShot(page) {
  // The mock's ASL node hears a caller now and then; wait for one so this shot always shows the tile's single live call (TX).
  await page.waitForSelector('main :text-is("TX")', { timeout: 60000 }).catch(() => {});
  await page.setViewportSize({ width: 1280, height: 940 });
  await sleep(500);
  await save(page, 'dashboard');
}
/** The Dashboard on a phone; returns the page. */
async function phoneShot(browser, url) {
  const phone = await newPage(browser, url, 390, 900);
  await sleep(1200); await login(phone);
  await go(phone, url, '/');
  await save(phone, 'dashboard-phone');
  return phone;
}

const ONLY_DONE = new Error('done'); // thrown to stop after the one picture asked for on the command line
const browser = await chromium.launch();
const servers = [];
/** The README's Dashboard on a duplex hat; returns the page and its mock server. */
async function hatShot(browser) {
  const duplex = await mock({ MOCK_HAT: '1' }); servers.push(duplex);
  const page = await newPage(browser, duplex.url, 1280, 900);
  await sleep(1200); await login(page);
  await go(page, duplex.url, '/', 3500);
  const readme = join(root, 'docs/images/brandmeister-timeslots-dark.png');
  await page.screenshot({ path: readme });
  optimize(readme);
  made.push(`../brandmeister-timeslots-dark.png (${Math.round(statSync(readme).size / 1024)} KB)`);
  return { page, server: duplex };
}
try {
  // ---- Secure page (Settings, Network, Web page): the HTTPS card with the certificate's fingerprint (placeholder data from the mock).
  if (!process.argv[2] || process.argv[2] === 'https') {
    const sp = await mock(); servers.push(sp);
    const p = await newPage(browser, sp.url);
    await sleep(1200); await login(p);
    await go(p, sp.url, '/settings/network/web');
    await save(section(p, 'HTTPS'), 'https');
    await p.context().close();
    if (process.argv[2] === 'https') throw ONLY_DONE;
  }

  // ---- An IPSC3 connection's tile (MOCK_LINKDOWN): counting down to the link's drop (=up), and after it dropped (=1): the call channel with
  // the yellow "link dropped · Relink 91" line.
  if (!process.argv[2] || process.argv[2] === 'linkdown') {
    for (const [env, sel, name] of [['up', 'slot-link-drops', 'ipsc3-linkup'], ['1', 'slot-link-down', 'ipsc3-linkdown']]) {
      const sl = await mock({ MOCK_LINKDOWN: env }); servers.push(sl);
      const p = await newPage(browser, sl.url);
      await sleep(1200); await login(p);
      await go(p, sl.url, '/', 2500);
      await p.waitForSelector(`[data-testid=${sel}]`, { timeout: 15000 });
      await p.waitForFunction(() => !document.querySelector('[data-testid=slot-talker][data-live]'), null, { timeout: 40000 }); // between the mock's calls
      await sleep(300);
      await save(p.locator('[data-testid=slot-card]').first(), name);
      await p.context().close();
    }
    if (process.argv[2] === 'linkdown') throw ONLY_DONE;
  }

  // ---- The tile on an analog radio that transmits with nothing linked (MOCK_TALKER=local, then disconnected). The flash is frozen at its
  // bright start.
  if (!process.argv[2] || process.argv[2] === 'notlinked') {
    const sl = await mock({ MOCK_TALKER: 'local', MOCK_TUNED: '1' }); servers.push(sl);
    const p = await newPage(browser, sl.url, 1280, 940);
    await sleep(1200); await login(p);
    await go(p, sl.url, '/', 2000);
    await p.locator('[data-testid=slot-unlink]').first().click();
    await p.waitForSelector('.tile-nolink', { timeout: 15000 });
    await p.emulateMedia({ reducedMotion: 'reduce' });
    await sleep(600);
    await save(p.locator('.tile-nolink').first(), 'not-linked');
    await p.context().close();
    if (process.argv[2] === 'notlinked') throw ONLY_DONE;
  }

  // ---- The Radio levels sheet of the Dashboard: an analog radio, and BrandMeister on an MMDVM hat.
  if (!process.argv[2] || process.argv[2] === 'levels') {
    for (const [env, name] of [[{ MOCK_TUNED: '1' }, 'radio-levels'], [{ MOCK_HAT: '1' }, 'radio-levels-hat']]) {
      const sl = await mock(env); servers.push(sl);
      const p = await newPage(browser, sl.url, 1280, 1100);
      await sleep(1200); await login(p);
      await go(p, sl.url, '/', 2500);
      await p.click('[data-testid=radio-levels-open]');
      await p.waitForSelector('dialog[data-testid=radio-levels-sheet][open] input[type=range]', { timeout: 15000 });
      await p.evaluate(() => document.activeElement?.blur());
      await sleep(2500); // the live levels
      await save(p.locator('dialog[data-testid=radio-levels-sheet]'), name);
      await p.context().close();
    }
    if (process.argv[2] === 'levels') throw ONLY_DONE;
  }

  // ---- The Nextion display cards (MOCK_NEXTION, on a duplex hat for the TS1 boxes): the display itself, and its pages with a mode's page picked.
  if (!process.argv[2] || process.argv[2] === 'nextion') {
    const sn = await mock({ MOCK_NEXTION: '1', MOCK_HAT: '1' }); servers.push(sn);
    const p = await newPage(browser, sn.url);
    await sleep(1200); await login(p);
    await go(p, sn.url, '/settings/radio/display', 2500);
    await p.waitForSelector('[data-testid=nextion-pages-card] [data-testid=nx-mode-btn-dmr]', { timeout: 15000 });
    await save(p.locator('[data-testid=display-card]'), 'display-card');
    await p.click('[data-testid=nx-mode-btn-dmr]');
    await sleep(500);
    await save(p.locator('[data-testid=nextion-pages-card]'), 'nextion-pages');
    await p.context().close();
    if (process.argv[2] === 'nextion') throw ONLY_DONE;
  }

  // ---- The IPSC3 connection form, opened from the Add mode picker on an empty node (MOCK_EMPTY).
  if (!process.argv[2] || process.argv[2] === 'ipsc3') {
    const se = await mock({ MOCK_EMPTY: '1' }); servers.push(se);
    const p = await newPage(browser, se.url, 1280, 1100);
    await sleep(1200); await login(p);
    await go(p, se.url, '/', 2500);
    await p.click('[data-testid=slot-stop]'); // the mock node runs ASL
    await p.evaluate(() => window.scrollTo(0, 0));
    await p.waitForSelector('[data-testid=modes-empty]', { timeout: 15000 });
    await p.click('[data-testid=add-mode]');
    await p.waitForSelector('dialog[data-testid=add-mode-dialog][open]');
    await sleep(500);
    await p.click('[data-testid=add-mode-ipsc3]');
    await p.waitForSelector('[data-testid=add-connection-form] option', { state: 'attached', timeout: 15000 });
    await sleep(500);
    await save(p.locator('[data-testid=add-connection-form]'), 'connection-ipsc3');
    await p.context().close();
    if (process.argv[2] === 'ipsc3') throw ONLY_DONE;
  }

  // ---- The Now Calling map at an iPad's size (MOCK_MAP: a new made-up caller every 11 s), then on a two-slot hat with the TS1 | TS2 switch.
  if (!process.argv[2] || process.argv[2] === 'map') {
    await Promise.all([[{ MOCK_MAP: '1', MOCK_PTT: '1', MOCK_TALKER: 'remote' }, 'map'], [{ MOCK_MAP: '1', MOCK_HAT: '1', MOCK_TALKER: 'remote' }, 'map-timeslots']].map(async ([env, name]) => { // together: each waits over a minute
      const sv = await mock(env); servers.push(sv);
      const p = await newPage(browser, sv.url, 1180, 820);
      await sleep(1200); await login(p);
      await go(p, sv.url, '/map', 2500);
      if (name === 'map') await p.evaluate(() => fetch('/api/select', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-nodespot': '1' }, body: JSON.stringify({ mode: 'bm', target: '91' }) })); // DMR callers have a name
      if (name === 'map') await p.getByTestId('listen').click(); // Listen on: the bar at the bottom
      await p.mouse.move(590, 300); // off the button, so that it does not show as hovered
      await sleep(80000); // let some callers gather
      await p.waitForSelector('.callermap .pin.live', { state: 'detached', timeout: 60000 }); // the start of a call, not its end
      await p.waitForSelector('.callermap .pin.live', { state: 'attached', timeout: 60000 }); // a pin has no size of its own
      await sleep(3500); // the view has moved to its place
      await save(p, name);
      await p.context().close();
    }));
    if (process.argv[2] === 'map') throw ONLY_DONE;
  }

  // ---- The software vocoder is missing (MOCK_NOVOC=1).
  if (!process.argv[2] || process.argv[2] === 'vocoder') {
    // An analog radio on BrandMeister: the Dashboard's notice, down to the end of the tile.
    const an = await mock({ MOCK_NOVOC: '1', MOCK_TUNED: '1' }); servers.push(an);
    let page = await newPage(browser, an.url, 1280, 900);
    await sleep(1200); await login(page);
    await go(page, an.url, '/', 2000);
    await page.evaluate(() => fetch('/api/select', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-nodespot': '1' }, body: JSON.stringify({ mode: 'bm', target: '91' }) }));
    await page.waitForSelector('[data-testid=vocoder-missing]', { timeout: 15000 });
    await sleep(1500);
    {
      const top = await page.locator('[data-testid=vocoder-missing]').boundingBox();
      const box = await page.locator('[data-testid=slot-card]').first().boundingBox();
      const file = join(out, 'vocoder-missing.png');
      await page.screenshot({ path: file, clip: { x: box.x - 8, y: top.y - 8, width: box.width + 16, height: box.y + box.height - top.y + 16 } });
      optimize(file);
      made.push(`vocoder-missing.png (${Math.round(statSync(file).size / 1024)} KB)`);
    }
    await page.context().close();

    // On the duplex hat the header's Listen button shows a warning triangle; its note offers the install.
    const novoc = await mock({ MOCK_HAT: '1', MOCK_NOVOC: '1' }); servers.push(novoc);
    page = await newPage(browser, novoc.url, 1280, 900);
    await sleep(1200); await login(page);
    await go(page, novoc.url, '/', 3000);
    await page.locator('[data-testid=listen][data-status=novocoder]').click();
    const pop = await page.waitForSelector('[data-testid=listen-novoc]', { timeout: 10000 });
    await sleep(500);
    {
      const b = await pop.boundingBox();
      await save({ screenshot: (o) => page.screenshot({ ...o, clip: { x: b.x + b.width - 560, y: 0, width: 576, height: b.y + b.height + 12 } }) }, 'listen-vocoder-missing');
    }
    await page.context().close();
    if (process.argv[2] === 'vocoder') throw ONLY_DONE;
  }

  // ---- Settings, AMBE, Vocoders: a node with an analog radio, one with a duplex hat (a vocoder per timeslot), a computer that is only an AMBE
  // server; then the green stick on the tile (MOCK_CHIP). At the address hotspot.local, which the page shows for other nodes.
  if (!process.argv[2] || process.argv[2] === 'ambe') {
    const named = await chromium.launch({ args: ['--host-resolver-rules=MAP hotspot.local 127.0.0.1'] });
    for (const [env, name] of [[{ MOCK_AMBE: 'usb' }, 'vocoders'], [{ MOCK_AMBE: 'usb', MOCK_HAT: '1' }, 'vocoders-timeslots'], [{ MOCK_AMBE: 'usb', MOCK_AMBE_ONLY: '1' }, 'vocoders-server-only'], [{ MOCK_AMBE: 'usb', MOCK_CHIP: '1', MOCK_DSTAR: 'named', MOCK_TUNED: '1', MOCK_TALKER: 'remote' }, 'tile-stick']]) {
      const sv = await mock(env); servers.push(sv);
      const url = sv.url.replace('127.0.0.1', 'hotspot.local');
      const p = await newPage(named, url);
      await sleep(1200); await login(p);
      if (name === 'tile-stick') {
        await go(p, url, '/', 2500);
        await p.waitForSelector('[data-testid=slot-talker][data-live]', { timeout: 40000 });
        await sleep(600);
        await save(p.locator('[data-testid=slot-card]').first(), name);
      } else {
        await go(p, url, name === 'vocoders-server-only' ? '/' : '/settings/vocoders/vocoders', 2500);
        await save(p.locator('[data-testid=vocoder-choice]'), name);
      }
      await p.context().close();
    }
    await named.close();
    if (process.argv[2] === 'ambe') throw ONLY_DONE;
  }

  // ---- A new node: the first start of a ready-made card, the sign-in page, and "Set up your station" with its two tabs.
  if (!process.argv[2] || process.argv[2] === 'setup') {
    const sf = await mock({ MOCK_FIRSTRUN: '1' }); servers.push(sf);
    let p = await newPage(browser, sf.url, 1280, 900);
    // The system update, some way in, so that the bar has caught up with the number.
    await p.waitForFunction(() => /system/i.test(document.querySelector('main')?.innerText.split('Restart')[1] ?? '') && +(document.querySelector('main').innerText.match(/(\d+)%/)?.[1] ?? 0) >= 40, null, { timeout: 90000 });
    await sleep(700);
    await saveCard(p, 'first-start');
    await p.context().close();

    const ss = await mock({ MOCK_SETUP: '1', MOCK_STATION_SETUP: '1' }); servers.push(ss);
    p = await newPage(browser, ss.url, 1280, 700);
    await sleep(1800);
    await saveCard(p, 'login');
    await p.setViewportSize({ width: 1280, height: 1700 });
    await login(p);
    await sleep(1500);
    await save(p.locator('main').last(), 'setup-station');
    await p.click('button[role=tab]:has-text("Restore from a backup")');
    await sleep(500);
    await save(p.locator('main').last(), 'setup-restore');
    await p.context().close();
    if (process.argv[2] === 'setup') throw ONLY_DONE;
  }

  if (process.argv[2] === 'hat') { await hatPictures(browser); throw ONLY_DONE; }

  // ---- D-Star: the tuner linked to a made-up REF reflector (MOCK_DSTAR=1), the settings popup, a search in the reflector list, and the
  // tile with a call on an analog radio, linked to a reflector with a name (MOCK_DSTAR=named).
  if (!process.argv[2] || process.argv[2] === 'v180') {
    const sd = await mock({ MOCK_DSTAR: '1', MOCK_TUNED: '1' }); servers.push(sd);
    let p = await newPage(browser, sd.url);
    await sleep(1200); await login(p);
    await go(p, sd.url, '/?panel=dstar', 2500);
    await p.waitForSelector('dialog[data-testid=tuner][open]', { timeout: 15000 });
    await sleep(500);
    await save(p.locator('dialog[data-testid=tuner]'), 'mode-dstar');
    await p.locator('dialog[data-testid=tuner] input').first().fill('testland');
    await sleep(800);
    await save(p.locator('dialog[data-testid=tuner]'), 'dstar-picker');
    await go(p, sd.url, '/?mode=dstar');
    await save(p.locator('dialog[data-testid=mode-settings-dialog]'), 'mode-dstar-settings');
    await p.context().close();
    const st = await mock({ MOCK_DSTAR: 'named', MOCK_TUNED: '1', MOCK_TALKER: 'remote' }); servers.push(st);
    p = await newPage(browser, st.url);
    await sleep(1200); await login(p);
    await go(p, st.url, '/', 2500);
    await p.waitForSelector('[data-testid=slot-talker][data-live]', { timeout: 15000 });
    await sleep(600);
    await save(p.locator('[data-testid=slot-card]').first(), 'dstar-tile');
    await p.context().close();
    // On an MMDVM hat: the tile's line that the hat does not transmit D-Star.
    const sh = await mock({ MOCK_DSTAR: 'named', MOCK_HAT: '1', MOCK_TALKER: 'remote' }); servers.push(sh);
    p = await newPage(browser, sh.url);
    await sleep(1200); await login(p);
    await go(p, sh.url, '/', 2500);
    await p.waitForSelector('[data-testid=slot-not-on-hat]', { timeout: 15000 });
    await sleep(600);
    await save(p.locator('[data-testid=slot-card]').first(), 'dstar-hat');
    // The hat set to D-Star, and the D-Star settings with a hat fitted.
    await go(p, sh.url, '/settings/radio/channel', 2500);
    await p.check('[data-testid=mm-experimental]');
    await p.selectOption('section[aria-label="MMDVM mode"] select', 'dstar');
    await p.evaluate(() => document.activeElement?.blur()); await sleep(300);
    await save(section(p, 'MMDVM mode'), 'mmdvm-dstar');
    await p.fill('#rt-mm-rx', '438.8000'); await p.fill('#rt-mm-tx', '438.8000');
    await p.click('[data-testid=iface-save]'); await sleep(1500);
    await p.reload(); await sleep(1500);
    await go(p, sh.url, '/?mode=dstar', 1500);
    await p.evaluate(() => document.activeElement?.blur()); await sleep(300);
    await save(p.locator('dialog[data-testid=mode-settings-dialog]'), 'mode-dstar-hat-settings');
    await p.context().close();
    if (process.argv[2] === 'v180') throw ONLY_DONE;
  }

  // ---- Opus on ASL: HD on the tile, the setting, and the switch for a USB sound device with no radio (the uri interface without an SA818).
  if (!process.argv[2] || process.argv[2] === 'opus') {
    const so = await mock({ MOCK_TUNED: '1', MOCK_TALKER: 'remote' }); servers.push(so);
    const p = await newPage(browser, so.url);
    await sleep(1200); await login(p);
    await go(p, so.url, '/', 2500);
    await p.waitForSelector('[data-testid=slot-hd]', { timeout: 15000 });
    await p.waitForSelector('[data-testid=slot-talker][data-live]', { timeout: 40000 });
    await sleep(600);
    await save(p.locator('[data-testid=slot-card]').first(), 'asl-hd');
    await go(p, so.url, '/?mode=allstar');
    await p.locator('dialog[data-testid=mode-settings-dialog] summary:text-is("Advanced")').click();
    await sleep(500);
    await save(p.locator('dialog[data-testid=mode-settings-dialog] details', { has: p.locator('summary:text-is("Advanced")') }), 'asl-opus');
    await go(p, so.url, '/settings/radio/interface');
    await p.selectOption('select[id$="preset"]', 'uri');
    await sleep(500);
    await p.locator('button:text-is("Save")').filter({ visible: true }).first().click();
    await sleep(1200);
    await go(p, so.url, '/settings/sound/levels');
    await p.locator('[data-testid=audio-advanced] > summary').click();
    await p.locator('[data-testid=au-wide]').check();
    await sleep(500);
    await p.locator('[data-testid=au-filters]').evaluate((e) => { e.style.padding = '12px'; }); // a margin around the crop
    await save(p.locator('[data-testid=au-filters]'), 'usb-no-radio');
    await p.context().close();
    if (process.argv[2] === 'opus') throw ONLY_DONE;
  }

  // ---- Beacon set up (MOCK_BEACON): its tuner, with the room list's names and places.
  if (!process.argv[2] || process.argv[2] === 'beacon') {
    const sb = await mock({ MOCK_BEACON: '1' }); servers.push(sb);
    const p = await newPage(browser, sb.url);
    await sleep(1200); await login(p);
    await go(p, sb.url, '/?panel=beacon', 1500);
    await p.locator('dialog[data-testid=tuner] input').first().fill('rag'); // a name search: the matching rooms, with their places
    await sleep(800);
    await save(p.locator('dialog[data-testid=tuner]'), 'mode-beacon');
    await p.context().close();
    if (process.argv[2] === 'beacon') throw ONLY_DONE;
  }

  // ---- A node refused the link (MOCK_REFUSED): the Dashboard's warning banner.
  if (!process.argv[2] || process.argv[2] === 'refused') {
    const sr = await mock({ MOCK_REFUSED: '1', MOCK_TUNED: '1' }); servers.push(sr);
    const p = await newPage(browser, sr.url);
    await sleep(1200); await login(p);
    await go(p, sr.url, '/', 1500);
    await save(p.locator('[data-testid="alerts"]'), 'dashboard-refused');
    await p.context().close();
    if (process.argv[2] === 'refused') throw ONLY_DONE;
  }

  // ---- A new version is out (MOCK_UPDATE): the Dashboard's update banner. A narrow window, so the text stays readable in the manual.
  if (!process.argv[2] || process.argv[2] === 'update') {
    const su = await mock({ MOCK_UPDATE: '1.9.10', MOCK_TUNED: '1' }); servers.push(su);
    const p = await newPage(browser, su.url, 800);
    await sleep(1200); await login(p);
    await go(p, su.url, '/', 1500);
    await save(p.locator('[data-testid="update-banner"]'), 'update-banner');
    await p.context().close();
    if (process.argv[2] === 'update') throw ONLY_DONE;
  }

  // ---- Parrot: it has no tuner, its tile carries the Codec picker. Taken between the mock caller's calls (it talks on any active mode,
  // 8 s of every 30 s), so the talker row shows the last call, not a live one.
  if (!process.argv[2] || process.argv[2] === 'parrot') {
    const sq = await mock(); servers.push(sq);
    const p = await newPage(browser, sq.url, 1280, 940);
    await sleep(1200); await login(p);
    await go(p, sq.url, '/', 2000);
    await p.click('[data-testid=mode-chip][data-mode=echotest]');
    await p.waitForSelector('[data-testid=slot-card][data-mode=echotest] [data-testid=slot-echo-codec]', { timeout: 15000 });
    await p.waitForSelector('[data-testid=slot-talker]:not([data-live=true]) [data-testid=slot-last]', { timeout: 60000 });
    await sleep(600);
    await save(p.locator('[data-testid=slot-card]').first(), 'mode-parrot');
    await p.context().close();
    if (process.argv[2] === 'parrot') throw ONLY_DONE;
  }

  // ---- K4H818 (Experimental): the picker with a K4H818 board chosen and the module card, with made-up settings. Nothing is saved.
  if (!process.argv[2] || process.argv[2] === 'k4h818') {
    const sk = await mock(); servers.push(sk);
    const p = await newPage(browser, sk.url);
    await sleep(1200); await login(p);
    await go(p, sk.url, '/settings/radio/interface');
    await p.selectOption('select[id$="preset"]', 'k4h818-usb');
    await sleep(500);
    await save(section(p, 'Interface'), 'radio-k4h818-interface');
    await go(p, sk.url, '/settings/radio/channel'); // the board picked above is kept, not saved
    await p.waitForSelector('#k4-rx', { timeout: 15000 });
    await p.fill('#k4-rx', '446.100');
    await p.fill('#k4-rxtone', '100.0'); await p.evaluate(() => document.activeElement?.blur());
    await sleep(300);
    await save(section(p, 'K4H818'), 'radio-k4h818-card');
    await p.context().close();
    if (process.argv[2] === 'k4h818') throw ONLY_DONE;
  }

  // ---- Push-to-talk from the browser. Mock servers: MOCK_PTT=1 starts the switch on; MOCK_INSECURE=1 forces "PTT needs HTTPS".
  // A second Chromium with a fake microphone (no permission prompt), so that the talk button really keys. The bar is shot with its note or panel above it.
  if (!['settings', 'dashboard', 'rest'].includes(process.argv[2])) {
    const mic = await chromium.launch({ args: ['--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream'] });
    const pttPage = async (env, path = '/', phone = false) => {
      const sv = await mock(env); servers.push(sv);
      const ctx = await mic.newContext({ viewport: phone ? { width: 390, height: 844 } : { width: 1280, height: 940 }, ...(phone ? { isMobile: true, hasTouch: true } : {}), deviceScaleFactor: 2, colorScheme: 'dark', timezoneId: 'America/New_York', locale: 'en-US', permissions: ['microphone'] });
      await ctx.addInitScript(() => { try { localStorage.setItem('nodespot-theme', 'dark'); } catch { /* ignore */ } });
      const p = await ctx.newPage();
      await p.goto(sv.url);
      await sleep(1200); await login(p);
      await go(p, sv.url, path, 2500);
      return p;
    };
    // The mock's caller talks 8 s of every 30 s; shoot while the tile is quiet (nobody talks, so the key is free).
    const quiet = async (p) => { await p.waitForSelector('[data-testid=slot-talker]:not([data-live=true]) [data-testid=slot-last]', { timeout: 60000 }); await sleep(300); };
    const listenOn = async (p) => { await p.getByTestId('listen').click(); await p.waitForSelector('[data-testid=listen][data-status=on]', { timeout: 15000 }); await sleep(2500); };
    const bar = (p) => p.getByTestId('listen-bar');
    /** The bar's contents, without the empty ends on a wide screen. */
    const saveBar = async (p, name) => {
      // A moment with sound, so that the meter along the top edge shows.
      await p.waitForFunction(() => { const v = Number(document.querySelector('[data-testid=listen-meter]')?.getAttribute('aria-valuenow')); return v > 30 && v < 85; }, null, { timeout: 10000 }).catch(() => {});
      const b = await bar(p).boundingBox(), w = Math.min(b.width, 1100);
      await save({ screenshot: (o) => p.screenshot({ ...o, clip: { x: (b.width - w) / 2, y: b.y, width: w, height: b.height } }) }, name);
    };
    /** The bar with what stands above it (its note, or the audio panel). */
    const saveAbove = async (p, sel, name) => {
      const a = await p.locator(sel).boundingBox(), b = await bar(p).boundingBox(), x = Math.max(0, a.x);
      await save({ screenshot: (o) => p.screenshot({ ...o, clip: { x, y: a.y - 12, width: Math.min(b.width, a.x + a.width + 60) - x, height: b.y + b.height - a.y + 12 } }) }, name);
    };
    let p;
    if (process.argv[2] !== 'browser-mic') {
      p = await pttPage({ MOCK_PTT: '1', MOCK_INSECURE: '1' });
      await listenOn(p);
      await p.getByTestId('talk').click({ force: true }); // it is marked disabled, and says why on a press
      await p.waitForSelector('[data-testid=talk-note]', { timeout: 5000 });
      await sleep(300);
      await saveAbove(p, '[data-testid=talk-note]', 'ptt-https');
      await p.context().close();
      // The Listen bar on a computer: ready, with the audio panel open (Auto level on, then the two gains by hand), then talking, with the tile.
      p = await pttPage({ MOCK_PTT: '1' });
      await listenOn(p); await quiet(p);
      await p.waitForSelector('[data-testid=talk][data-state=ready]', { timeout: 15000 });
      await saveBar(p, 'listen-bar');
      await p.getByTestId('listen-more').click();
      await sleep(400);
      await saveAbove(p, '#listen-panel', 'listen-panel');
      await p.locator('#listen-panel').getByTestId('level-auto').click();
      await sleep(400);
      {
        const b = await p.locator('#listen-panel').locator('section').first().boundingBox();
        await save({ screenshot: (o) => p.screenshot({ ...o, clip: { x: b.x - 10, y: b.y - 6, width: b.width + 20, height: b.height + 12 } }) }, 'listen-gains');
      }
      await p.locator('#listen-panel').getByTestId('level-auto').click();
      await p.getByTestId('listen-panel-close').click();
      await quiet(p);
      await p.getByTestId('talk').click();
      await p.waitForSelector('[data-testid=web-tx]', { timeout: 15000 });
      await sleep(2500); // the meter and the countdown show
      await save(p.locator('[data-testid=slot-card]').first(), 'ptt-tile');
      await saveBar(p, 'ptt-tx');
      await p.getByTestId('talk').click();
      await p.context().close();
      // On a phone: the page with the bar at the bottom, ready to talk.
      p = await pttPage({ MOCK_PTT: '1' }, '/', true);
      await listenOn(p); await quiet(p);
      await p.waitForSelector('[data-testid=talk][data-state=ready]', { timeout: 15000 });
      await save(p, 'ptt-phone');
      await p.context().close();
      p = await pttPage({ MOCK_PTT: '1' }, '/settings/sound/mic');
      await save(section(p, 'Push-to-talk from the browser'), 'ptt-switch');
      await p.context().close();
    }
    // The Browser mic card (Settings, Sound, Browser mic and PTT) with a mic check result. The mock's check hears a quiet voice, so it says "Too quiet".
    if (!process.argv[2] || process.argv[2] === 'ptt' || process.argv[2] === 'browser-mic') {
      p = await pttPage({ MOCK_PTT: '1' }, '/settings/sound/mic');
      await p.click('[data-testid=mic-start]');
      await p.waitForSelector('[data-testid=mic-result]', { timeout: 15000 });
      await sleep(400);
      await save(section(p, 'Browser mic'), 'browser-mic');
      await p.context().close();
    }
    await mic.close();
    if (process.argv[2] === 'ptt' || process.argv[2] === 'browser-mic') throw ONLY_DONE;
  }

  // ---- Main mock: a node running ASL, untuned audio, a few favorites and a schedule.
  const main = await mock(); servers.push(main);
  let page = await newPage(browser, main.url);
  await sleep(1200);
  await page.setViewportSize({ width: 1280, height: 520 });
  await page.setViewportSize({ width: 1280, height: 1500 });
  await login(page);

  if (process.argv[2] === 'dashboard') { await Promise.all([go(page, main.url, '/').then(() => dashboardShot(page)), phoneShot(browser, main.url), hatShot(browser)]); throw ONLY_DONE; }
  if (process.argv[2] === 'settings') { await settingsPictures(page, main); throw ONLY_DONE; }

  // Dashboard
  await go(page, main.url, '/');
  await dashboardShot(page);
  await page.setViewportSize({ width: 1280, height: 1500 });
  {
    const b = await section(page, 'Last heard').evaluate((e) => { const r = e.getBoundingClientRect(); return { x: Math.max(0, r.left - 12), y: Math.max(0, r.top - 8), width: r.width + 24, height: r.height + 16 }; });
    await save({ screenshot: (o) => page.screenshot({ ...o, clip: b }) }, 'last-heard');
  }

  await settingsPictures(page, main);

  // The Dashboard's Modes popup (the "Edit modes" button at the end of the mode row), a mode's settings popup and the Dashboard's tuner
  // (#/?panel=<mode> opens it on that mode: the connect row and the favorites or talkgroup list)
  await go(page, main.url, '/');
  await page.click('[data-testid=modes-edit]');
  await page.waitForSelector('dialog[data-testid=modes-dialog][open]');
  await sleep(500);
  await save(page.locator('dialog[data-testid=modes-dialog]'), 'modes-popup');
  await page.keyboard.press('Escape');
  await sleep(300);
  await go(page, main.url, '/?mode=allstar');
  await save(page.locator('dialog[data-testid=mode-settings-dialog]'), 'mode-asl-settings');
  await go(page, main.url, '/?panel=allstar');
  await save(page.locator('dialog[data-testid=tuner]'), 'mode-asl');
  // The favorites with their dots (green connected, red call in progress, grey not connected): the rows around the dots.
  {
    const b = await page.evaluate(() => {
      const dots = [...document.querySelectorAll('dialog[data-testid=tuner] [data-testid=fav-dot]')];
      const rows = dots.map((d) => d.closest('li') ?? d.parentElement.parentElement.parentElement).map((e) => e.getBoundingClientRect());
      const x = Math.min(...rows.map((r) => r.left)) - 8, y = Math.min(...rows.map((r) => r.top)) - 8;
      return { x, y, width: Math.max(...rows.map((r) => r.right)) + 8 - x, height: Math.max(...rows.map((r) => r.bottom)) + 8 - y };
    });
    await save({ screenshot: (o) => page.screenshot({ ...o, clip: b }) }, 'favorite-dots');
  }

  for (const [mode, name] of [['echolink', 'echolink'], ['bm', 'brandmeister'], ['ysf', 'ysf'], ['p25', 'p25'], ['nxdn', 'nxdn'], ['m17', 'm17']]) {
    await go(page, main.url, `/?panel=${mode}`, 1500);
    await save(page.locator('dialog[data-testid=tuner]'), `mode-${name}`);
  }

  // Favorites dialog (from the tuner's ASL favorites)
  await go(page, main.url, '/?panel=allstar');
  await page.click('[data-testid=tuner] [data-testid=fav-add]');
  await sleep(600);
  await save(page.locator('dialog[open]').last(), 'favorite-dialog');
  await page.keyboard.press('Escape');

  // Schedules
  await go(page, main.url, '/schedules');
  await save(page.locator('main'), 'schedules');
  await page.click('button:has-text("Add schedule")');
  await sleep(600);
  await save(page.locator('dialog[open]').first(), 'schedule-dialog');
  await page.keyboard.press('Escape');

  // QSO log (demo QSOs from web/mock/qso.ts), its export dialog, then the running QSO window (last: it leaves a QSO in progress, which is discarded again).
  await go(page, main.url, '/qso');
  await save(page.locator('main'), 'qso-log');
  // Add dialog: a made-up call the mock lookup knows (hamdb.org answer N6LIVE), blur fills Name and Grid; closed without saving.
  await page.click('main button:has-text("Add")');
  await page.waitForSelector('dialog[open] #qcall');
  await sleep(500);
  await page.fill('dialog[open] #qcall', 'N6LIVE');
  await page.press('dialog[open] #qcall', 'Tab');
  await page.waitForFunction(() => document.querySelector('dialog[open] #qname')?.value && document.querySelector('dialog[open] #qgrid2')?.value, null, { timeout: 10000 });
  await page.selectOption('dialog[open] #qband', '70cm');
  await sleep(400);
  await save(page.locator('dialog[open]').last(), 'qso-add');
  await page.keyboard.press('Escape');
  await sleep(400);
  await page.click('main button:has-text("Export")');
  await sleep(800);
  await save(page.locator('dialog[open]').last(), 'qso-export');
  await page.keyboard.press('Escape');
  await sleep(300);
  // Import dialog: a made-up ADIF file with two QSOs and one record without a call; the result is shown.
  const adi = '<ADIF_VER:5>3.1.5 <PROGRAMID:4>demo <EOH>\n'
    + '<CALL:5>N4NEW <QSO_DATE:8>20261201 <TIME_ON:6>180000 <MODE:12>DIGITALVOICE <SUBMODE:3>DMR <BAND:4>70cm <EOR>\n'
    + '<CALL:6>N5TEST <QSO_DATE:8>20261202 <TIME_ON:6>190500 <MODE:2>FM <BAND:4>70cm <EOR>\n'
    + '<QSO_DATE:8>20261203 <TIME_ON:6>200000 <MODE:2>FM <EOR>\n';
  await page.click('main button:has-text("Import")');
  await page.waitForSelector('dialog[open] #qimpf');
  await page.setInputFiles('dialog[open] #qimpf', { name: 'my-log.adi', mimeType: 'text/plain', buffer: Buffer.from(adi) });
  await page.click('dialog[open] button:has-text("Import")');
  await page.waitForSelector('[data-testid=qso-import-result]');
  await sleep(500);
  await save(page.locator('dialog[open]').last(), 'qso-import');
  await page.click('dialog[open] button:has-text("Close")');
  await sleep(300);
  await go(page, main.url, '/');
  await page.locator('[data-testid=heard-log]').first().click();
  await page.waitForSelector('dialog[data-testid=qso-window]', { timeout: 15000 });
  await sleep(600);
  await page.fill('#wcall', 'N0CALL');
  await page.fill('#wname', 'Pat');
  await page.selectOption('#wband', '70cm');
  await page.fill('#wnotes', 'nice signal');
  await sleep(1200);
  await save(page.locator('dialog[data-testid=qso-window]'), 'qso-window');
  await page.click('dialog[data-testid=qso-window] button:has-text("Dismiss")');
  await sleep(400);
  await page.click('dialog[open] button:has-text("Discard")');
  await sleep(800);

  // README shots (docs/images, not the manual's folder): BrandMeister's settings popup (settings-about is in settingsPictures).
  // The README reuses the manual's dashboard, phone dashboard, schedules and updates shots directly.
  await go(page, main.url, '/?mode=bm');
  await saveReadme(page.locator('dialog[data-testid=mode-settings-dialog]'), 'brandmeister-settings');

  // A phone-size view of the dashboard (the mode row is a grid of three columns), its tuner (opened from the tile's Connect button) and the Modes popup
  const phone = await phoneShot(browser, main.url);
  await phone.click('[data-testid=slot-more]');
  await sleep(600);
  await save(phone, 'mode-switch-phone');
  await phone.keyboard.press('Escape');
  await sleep(400);
  await go(phone, main.url, '/');
  await phone.click('[data-testid=modes-edit]');
  await phone.waitForSelector('dialog[data-testid=modes-dialog][open]');
  await sleep(600);
  await save(phone, 'modes-phone');
  await phone.context().close();
  await page.context().close();

  // ---- A new node: the mode row is empty (MOCK_EMPTY=1 saves no added modes), so the Dashboard offers only "Add mode". The Add mode picker is shown too.
  {
    const empty = await mock({ MOCK_EMPTY: '1' }); servers.push(empty);
    const ep = await newPage(browser, empty.url, 1280, 700);
    await sleep(1200); await login(ep);
    await go(ep, empty.url, '/', 2500);
    // The mock node runs ASL, which a new node would not: stop it, so the running mode leaves the row too.
    await ep.click('[data-testid=slot-stop]');
    await ep.evaluate(() => window.scrollTo(0, 0));
    await ep.waitForSelector('[data-testid=modes-empty]', { timeout: 15000 });
    // The mock's talker calls for 8 s of every 30: wait for a quiet moment, or the tile shows a call timer next to "No mode".
    await ep.waitForSelector('[data-testid=slot-timer]', { state: 'detached', timeout: 35000 });
    await sleep(600);
    // Just the empty mode row and the tile below it.
    const eb = await ep.evaluate(() => {
      const a = document.querySelector('[data-testid=modes-empty]').getBoundingClientRect(), t = document.querySelector('[data-testid=slot-card]').getBoundingClientRect();
      return { x: 0, y: Math.max(0, a.top - 16), width: window.innerWidth, height: t.bottom + 16 - Math.max(0, a.top - 16) };
    });
    await save({ screenshot: (o) => ep.screenshot({ ...o, clip: eb }) }, 'modes-empty');
    await ep.click('[data-testid=add-mode]');
    await ep.waitForSelector('dialog[data-testid=add-mode-dialog][open]');
    await sleep(500);
    await save(ep.locator('dialog[data-testid=add-mode-dialog]'), 'modes-add');
    await ep.context().close();
  }

  // ---- SHARI PiHat: the guided serial port setup.
  const hat = await mock({ MOCK_PIHAT: '1' }); servers.push(hat);
  page = await newPage(browser, hat.url);
  await sleep(1200); await login(page);
  await go(page, hat.url, '/settings/radio/interface', 2500);
  await save(section(page, 'Interface'), 'pihat-serial-setup');
  await page.click('button:has-text("Prepare serial port")');
  await sleep(1500);
  await save(section(page, 'Interface'), 'pihat-serial-restart');
  await page.context().close();

  // ---- MMDVM hat: the dial plan cards. The page is given a placeholder dial plan (the card is
  // the real UI; only the data is made up).
  const mm = await mock({ MOCK_HAT: '1' }); servers.push(mm);
  page = await newPage(browser, mm.url);
  await sleep(1200); await login(page);
  let ysf = false; // the card of a YSF hat instead (Wires-X)
  await page.route('**/api/dialplan', async (route) => {
    if (route.request().method() !== 'GET') return route.fulfill({ status: 200, json: {} });
    const rows = [['bm', 'BrandMeister', 9001, 0], ['tgif', 'TGIF', 9002, 0], ['dmr', 'DMR+', 9003, 0], ['ysf', 'YSF', 9004, 5], ['nxdn', 'NXDN', 9005, 5], ['p25', 'P25', 9006, 5], ['m17', 'M17', 9007, 5], ['allstar', 'ASL', 9008, 6], ['echolink', 'EchoLink', 9009, 6], ['beacon', 'Beacon', 9010, 0], ['echotest', 'Parrot', 9999, 0]];
    return route.fulfill({ json: { plan: { switchIds: [1234568] }, modeSwitch: true, announce: true, unlinkTg: 4000, stationId: 1234567, dmr: !ysf, ysf, analog: false,
      modes: rows.map(([mode, title, code, digits]) => ({ mode, title, code, defaultCode: code, digits, prefix: 7 })) } });
  });
  await go(page, mm.url, '/settings/radio/dial-plan', 2500);
  await save(page.locator('[data-testid=dialplan-card]'), 'dialplan-card');
  ysf = true;
  await page.reload(); await sleep(2500);
  await save(page.locator('[data-testid=dialplan-card]'), 'wiresx-card');
  await page.context().close();

  await hatPictures(browser);

  // ---- Live BER on the tile (MOCK_HAT=1, MOCK_TALKER=local): your own radio keyed to the Parrot, BER and loss at the right.
  if (!process.argv[2] || process.argv[2] === 'ber' || process.argv[2] === 'rest') {
    const sb = await mock({ MOCK_HAT: '1', MOCK_TALKER: 'local' }); servers.push(sb);
    const p = await newPage(browser, sb.url, 1280, 940);
    await sleep(1200); await login(p);
    await go(p, sb.url, '/', 2000);
    await p.click('[data-testid=mode-chip][data-mode=echotest]');
    await p.waitForSelector('[data-testid=slot-card][data-mode=echotest] [data-testid=rf-quality]', { timeout: 15000 });
    await sleep(600);
    await save(p.locator('[data-testid=slot-card]').first(), 'mmdvm-ber');
    await p.context().close();
    if (process.argv[2] === 'ber') throw ONLY_DONE;
  }

  // ---- README shot: BrandMeister on a duplex MMDVM hat (MOCK_HAT=1: TG 91 static on TS1, TG 93 dynamic on TS2, favorites
  // TG 91-98, N1CALL talking), the Dashboard at the README's desktop size. Written to docs/images, not the manual's folder.
  const { page: duplexPage, server: duplex } = await hatShot(browser);
  page = duplexPage;

  // The Connect dialog on the same hat (opened from the tile's Connect button): TS1 / TS2 in the title bar, the list headed "TALKGROUPS · TS1".
  await page.locator('[data-testid=slot-more]').first().click();
  await page.waitForSelector('dialog[data-testid=tuner][open] [data-testid=slot-toggle]', { timeout: 15000 });
  const ts1 = page.locator('[data-testid=slot-toggle] button[data-slot="1"]');
  if ((await ts1.getAttribute('aria-pressed')) !== 'true') await ts1.click();
  await page.waitForSelector('[data-testid=target-list]', { timeout: 15000 });
  await sleep(1500);
  await save(page.locator('dialog[data-testid=tuner]'), 'tune-timeslots');
  await page.keyboard.press('Escape');
  await sleep(400);

  // ---- The same hat on the Levels page (Settings, Sound): the leveler (Target loudness, Play sample) and the hat's guided test at Listen, Talk
  // and Results. The mock's tune simulation answers the steps; its Talk step produces takes every few seconds.
  await go(page, duplex.url, '/settings/sound/levels', 2500);
  await save(page.locator('[data-testid=au-box-in]'), 'audio-hat-leveler');
  const gt = section(page, 'Guided test');
  await page.check('text=My volume is about half');
  await page.click('[data-testid=gt-start]');
  await sleep(1200);
  await page.click('[data-testid=gt-ref-sample]');
  await sleep(600);
  await page.click('button:has-text("Too quiet")');
  await sleep(4800); // the mock's sample plays for 4 s
  await save(gt, 'audio-hat-test-listen');
  await page.click('button:has-text("Comfortable")');
  await sleep(600);
  await page.click('[data-testid=gt-next]');
  await sleep(5500); // take 3 of 3 (the mock delivers a take every 2.5 s)
  await save(gt, 'audio-hat-test-talk');
  await page.waitForSelector('[data-testid=gt-results]', { timeout: 20000 });
  await sleep(600);
  await save(gt, 'audio-hat-test-results');
  // Advanced, Filters: the hat's Listen emphasis switch (shown for a hat only).
  await page.locator('[data-testid=audio-advanced] > summary').click();
  await sleep(500);
  await save(page.locator('[data-testid=au-hat-filters]'), 'listen-emphasis');
  await page.context().close();

  // ---- BrandMeister statics follow the login type: a simplex login (MOCK_HAT=1 plus one of these). MOCK_BM_MOVED: an API key is set
  // and the node moved the statics to the simplex slot (note on the list). MOCK_BM_WRONG: no key, TG 91 sits on TS1 (Not delivered).
  for (const [env, name] of [[{ MOCK_BM_MOVED: '1' }, 'bm-statics-moved'], [{ MOCK_BM_WRONG: '1' }, 'bm-statics-wrong']]) {
    const bm = await mock({ MOCK_HAT: '1', ...env }); servers.push(bm);
    page = await newPage(browser, bm.url, 1280, 900);
    await sleep(1200); await login(page);
    await go(page, bm.url, '/', 3500);
    await page.locator('[data-testid=slot-more]').first().click(); // the Connect dialog holds the Talkgroups list
    await page.waitForSelector('[data-testid=target-list]', { timeout: 15000 });
    await sleep(1500);
    // One list (slot-0 statics have no timeslot, so no TS1/TS2 switch), cut after the first rows: the note or the flagged row is on top.
    const box = await page.locator('[data-testid=target-list]').first().boundingBox();
    const file = join(out, name + '.png');
    await page.screenshot({ path: file, clip: { x: box.x, y: box.y, width: box.width, height: Math.min(box.height, 330) } });
    optimize(file);
    made.push(`${name}.png (${Math.round(statSync(file).size / 1024)} KB)`);
    await page.context().close();
  }
} catch (e) {
  if (e !== ONLY_DONE) throw e;
} finally {
  await browser.close();
  for (const s of servers) s.stop();
}

// The Raspberry Pi Imager pictures (imager-*.png) are supplied by the project owner and are not made here.
console.log('Wrote to docs/images/manual:\n  ' + made.join('\n  '));
