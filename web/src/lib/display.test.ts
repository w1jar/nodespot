import { test } from 'node:test';
import assert from 'node:assert/strict';
import { nextionLayoutOf, displayForm, displayError, nextionError, nextionConfig, nextionStatusLine, displayConfig, displayDirty, withDisplay, keepNextionMap, withNextionPages, relayoutPages, isL3, nextionLayoutLabel, nextionTS1Shown, withoutTS1Clash, nextionPagesForm, nextionPagesError, nextionPagesConfig, nextionPagesDirty, DEFAULT_NEXTION_PAGES, defaultNextionPages, NEXTION_MAP_MODES, i2cStatus, displayStatusLine, i2cPrepareText } from './display.ts';
import type { DisplayStatus, I2CDeviceCheck, Station } from './types.ts';

const chk = (o: Partial<I2CDeviceCheck> = {}): I2CDeviceCheck => ({
  model: 'Raspberry Pi 4', pi: true, device: '/dev/i2c-1', exists: true, nodeAccess: true, configEnabled: true,
  address: '0x3c', found: true, rebootNeeded: false, ...o,
});
const status = (o: Partial<DisplayStatus> = {}): DisplayStatus => ({
  enabled: true, found: true, controller: 'ssd1306', bus: 1, address: '0x3c', testing: false, ...o,
});

test('defaults round-trip to nothing saved', () => {
  const f = displayForm(undefined);
  assert.deepEqual(f, { type: 'oled', nextion: { port: '', baud: 9600, brightness: 50, idleBrightness: 20, hangSeconds: 20, clock: true }, enabled: false, controller: 'ssd1306', bus: 1, address: '0x3c', rotate180: false, brightness: 'medium', invert: false, idleMinutes: 0, idleAction: 'dim' });
  assert.equal(displayError(f), '');
  assert.equal(displayConfig(f), undefined);
  assert.equal(displayConfig(displayForm({ controller: 'SSD1306', bus: 1, address: '0x3c', brightness: 'medium' })), undefined);
});

test('settings round-trip and only differences are saved', () => {
  const c = { enabled: true, controller: 'sh1106', bus: 0, address: '0x3d', rotate180: true, brightness: 'high', invert: true, idleMinutes: 15, idleAction: 'blank' };
  assert.deepEqual(displayConfig(displayForm(c)), c);
  assert.deepEqual(displayConfig({ ...displayForm(undefined), enabled: true }), { enabled: true });
  // Unknown or odd saved values show as the defaults rather than breaking the form.
  const f = displayForm({ controller: 'x', address: '0x20', brightness: '??', idleAction: 'zzz' });
  assert.equal(f.controller, 'ssd1306'); assert.equal(f.address, '0x3c'); assert.equal(f.brightness, 'medium'); assert.equal(f.idleAction, 'dim');
  // Case and spaces are tolerated.
  assert.equal(displayForm({ controller: ' SH1106 ', address: '0X3D' }).address, '0x3d');
});

test('validation', () => {
  const ok = displayForm(undefined);
  assert.equal(displayError({ ...ok, bus: '' }) !== '', true);
  assert.equal(displayError({ ...ok, bus: 32 }) !== '', true);
  assert.equal(displayError({ ...ok, bus: -1 }) !== '', true);
  assert.equal(displayError({ ...ok, bus: 1.5 }) !== '', true);
  assert.equal(displayError({ ...ok, bus: 0 }), '');
  assert.equal(displayError({ ...ok, address: '0x3e' }) !== '', true);
  assert.equal(displayError({ ...ok, controller: 'ssd1309' }) !== '', true);
  assert.equal(displayError({ ...ok, idleMinutes: 1441 }) !== '', true);
  assert.equal(displayError({ ...ok, idleMinutes: -1 }) !== '', true);
  assert.equal(displayError({ ...ok, idleMinutes: '' }), '');
  assert.equal(displayError({ ...ok, idleMinutes: 1440 }), '');
});

test('dirty compares what would be saved', () => {
  assert.equal(displayDirty(undefined, displayForm(undefined)), false);
  assert.equal(displayDirty({ bus: 1, controller: 'ssd1306' }, displayForm(undefined)), false);
  assert.equal(displayDirty(undefined, { ...displayForm(undefined), invert: true }), true);
  assert.equal(displayDirty({ enabled: true }, { ...displayForm(undefined), enabled: false }), true);
});

test('withDisplay keeps the rest of the station', () => {
  const st: Station = { callsign: 'N0CALL', radio: {}, id: {}, advanced: {}, display: { enabled: true } };
  assert.deepEqual(withDisplay(st, { invert: true }).display, { invert: true });
  assert.equal('display' in withDisplay(st, undefined), false);
  assert.equal(withDisplay(st, undefined).callsign, 'N0CALL');
  assert.equal(st.display?.enabled, true);
});

test('the I2C bus in words', () => {
  assert.equal(i2cStatus(null).tone, 'muted');
  assert.equal(i2cStatus(chk({ pi: false })).tone, 'muted');
  const off = i2cStatus(chk({ exists: false, configEnabled: false }));
  assert.match(off.text, /I2C is off/); assert.match(off.text, /Prepare I2C/); assert.equal(off.tone, 'warn');
  assert.match(i2cStatus(chk({ exists: false })).text, /Reboot/);
  assert.equal(i2cStatus(chk({ nodeAccess: false, group: 'root' })).tone, 'bad');
  assert.match(i2cStatus(chk({ found: false })).text, /nothing answers at 0x3c/);
  const good = i2cStatus(chk());
  assert.equal(good.text, 'Found at 0x3c on /dev/i2c-1.'); assert.equal(good.tone, 'ok');
});

test('the status line', () => {
  assert.equal(displayStatusLine(null, null).text, 'Loading…');
  assert.match(displayStatusLine(status({ enabled: false, found: false }), chk()).text, /^Off\./);
  assert.equal(displayStatusLine(status({ enabled: false, found: false }), chk()).tone, 'muted');
  assert.equal(displayStatusLine(status({ enabled: false, found: false }), chk({ exists: false, configEnabled: false })).tone, 'warn');
  const f = displayStatusLine(status({ controller: 'sh1106', address: '0x3d', testing: true }), chk());
  assert.equal(f.text, 'Found at 0x3d on bus 1 (SH1106). Showing the test pattern.'); assert.equal(f.tone, 'ok');
  const gone = displayStatusLine(status({ found: false, error: 'no such file or directory' }), chk({ exists: false, configEnabled: false }));
  assert.match(gone.text, /I2C is off/);
  const nack = displayStatusLine(status({ found: false, error: 'remote I/O error' }), chk({ found: false }));
  assert.match(nack.text, /Not found at 0x3c on bus 1 \(remote I\/O error\)/); assert.match(nack.text, /every 30 seconds/);
  assert.match(displayStatusLine(status({ found: false }), null).text, /^Not found at 0x3c/);
});

test('prepare text', () => {
  assert.equal(i2cPrepareText({ model: '', changes: [], rebootNeeded: false }), 'I2C was already prepared.');
  assert.equal(i2cPrepareText({ model: '', changes: ['a', 'b'], rebootNeeded: true }), 'I2C prepared (2 changes). Reboot the Pi to finish.');
  assert.equal(i2cPrepareText({ model: '', changes: ['a'], rebootNeeded: false }), 'I2C prepared (1 change).');
});

test('nextion settings round-trip, only differences are saved', () => {
  assert.equal(displayConfig(displayForm({ type: 'oled', nextion: {} })), undefined);
  const c = { enabled: true, type: 'nextion', nextion: { port: '/dev/ttyUSB0', baud: 115200, brightness: 80, idleBrightness: 0, hangSeconds: 30, clock: false } };
  assert.deepEqual(displayConfig(displayForm(c)), c);
  assert.deepEqual(displayConfig({ ...displayForm(undefined), type: 'nextion', nextion: { ...displayForm(undefined).nextion, port: 'modem' } }), { type: 'nextion', nextion: { port: 'modem' } });
  // The OLED settings are kept while the Nextion is chosen, and the other way around.
  const both = { type: 'nextion', invert: true, nextion: { port: 'modem' } };
  assert.deepEqual(displayConfig(displayForm(both)), both);
  assert.equal(displayForm({ nextion: { baud: 1234 } }).nextion.baud, 9600);
  // the layout belongs to the pages card: the form neither holds nor saves it
  assert.equal(displayConfig(displayForm({ nextion: { layout: 'l3' } })), undefined);
  assert.equal(nextionConfig(displayForm(undefined).nextion), undefined);
});

test('nextion validation', () => {
  const f = (o: object, enabled = true) => ({ ...displayForm(undefined), type: 'nextion', enabled, nextion: { ...displayForm(undefined).nextion, ...o } });
  assert.equal(displayError(f({ port: '/dev/ttyAMA0' })), '');
  assert.equal(displayError(f({ port: 'modem' })), '');
  assert.notEqual(displayError(f({ port: '' })), '');
  assert.equal(displayError(f({ port: '' }, false)), '');
  assert.notEqual(displayError(f({ port: '/tmp/x' })), '');
  assert.notEqual(displayError(f({ port: 'COM1' })), '');
  assert.notEqual(displayError(f({ port: 'modem', baud: 1234 })), '');
  assert.notEqual(displayError(f({ port: 'modem', brightness: 101 })), '');
  assert.notEqual(displayError(f({ port: 'modem', idleBrightness: -1 })), '');
  assert.equal(displayError(f({ port: 'modem', brightness: 0, idleBrightness: '' })), '');
  for (const v of [0, 601, 2.5]) assert.notEqual(displayError(f({ port: 'modem', hangSeconds: v })), '');
  for (const v of ['', 1, 600]) assert.equal(displayError(f({ port: 'modem', hangSeconds: v })), '');
  assert.equal(nextionConfig({ ...displayForm(undefined).nextion, hangSeconds: 20 }), undefined);
  assert.deepEqual(nextionConfig({ ...displayForm(undefined).nextion, hangSeconds: 30 }), { hangSeconds: 30 });
  // The OLED fields are not checked while the Nextion is chosen.
  assert.equal(nextionError({ ...f({ port: 'modem' }), bus: 99 }), '');
});

test('nextion status line', () => {
  const s = (o: Partial<DisplayStatus> = {}): DisplayStatus => ({ type: 'nextion', enabled: true, found: true, testing: false, port: '/dev/ttyUSB0', baud: 9600, layout: 'standard', ...o });
  assert.equal(displayStatusLine(s({ enabled: false }), null).tone, 'muted');
  const ok = displayStatusLine(s(), null);
  assert.equal(ok.tone, 'ok');
  assert.match(ok.text, /\/dev\/ttyUSB0 at 9600 baud/);
  assert.match(ok.text, /layout G4KLX\./);
  assert.match(nextionStatusLine(s({ layout: 'l3hs', baud: 115200 })).text, /layout ON7LDS L3 HS\./);
  assert.equal(nextionLayoutLabel('zz'), 'zz');
  assert.match(displayStatusLine(s({ port: 'modem' }), null).text, /hat's port/);
  const bad = nextionStatusLine(s({ found: false, error: 'open failed', nextion: { port: '/dev/ttyUSB0', modem: false, exists: false, hatPresent: false, problem: 'There is no such serial port.' } }));
  assert.equal(bad.tone, 'warn');
  assert.match(bad.text, /no such serial port/);
});

test('the default Nextion pages pass the check and save as nothing', () => {
  const f = nextionPagesForm(undefined);
  assert.equal(nextionPagesError(f), '');
  assert.equal(nextionPagesConfig(f), undefined);
  assert.equal(nextionPagesDirty(undefined, f), false);
  assert.deepEqual(NEXTION_MAP_MODES.map((m) => m.key), Object.keys(DEFAULT_NEXTION_PAGES));
  assert.deepEqual(DEFAULT_NEXTION_PAGES.allstar, { page: 'ASL', caller: 't0', dest: 't1' });
});

test('Nextion pages: saved rows replace the default whole', () => {
  const f = nextionPagesForm({ allstar: { page: 'YSF', caller: 't0' } });
  assert.equal(f.allstar.dest, '');
  assert.equal(f.dmr.caller1, 't0');
  assert.deepEqual(nextionPagesConfig(f), { allstar: { page: 'YSF', caller: 't0' } });
  assert.equal(nextionPagesDirty(undefined, f), true);
  assert.equal(nextionPagesDirty({ allstar: { page: 'YSF', caller: 't0' } }, f), false);
});

test('Nextion pages: each rule', () => {
  const bad = (mut: (f: ReturnType<typeof nextionPagesForm>) => void) => { const f = nextionPagesForm(undefined); mut(f); return nextionPagesError(f); };
  assert.match(bad((f) => { f.m17.page = ''; }), /M17: the page is missing/);
  assert.match(bad((f) => { f.m17.page = 'a-b'; }), /page/);
  assert.match(bad((f) => { f.m17.page = 'x'.repeat(30); }), /page/);
  assert.match(bad((f) => { f.p25.caller = ''; }), /P25: the caller line box is missing/);
  assert.match(bad((f) => { f.p25.dest = '1t'; }), /destination box/);
  assert.match(bad((f) => { f.p25.dest = 'a b'; }), /destination box/);
  assert.match(bad((f) => { f.p25.name = 'n'.repeat(30); }), /name box/);
  assert.match(bad((f) => { f.allstar.dest = 't0'; }), /AllStar: the box t0 is both the caller line and the destination box/);
  assert.match(bad((f) => { f.nxdn.caller1 = 't5'; }), /only DMR has the TS1/);
  assert.match(bad((f) => { f.nxdn.city1 = 't5'; }), /only DMR has the TS1/);
  assert.equal(bad((f) => { f.ysf.alias = 't5'; f.allstar.alias = 't3'; }), ''); // the talker alias goes on any mode's page
  assert.match(bad((f) => { f.ysf.alias = 't0'; }), /YSF: the box t0 is both/);
  assert.match(bad((f) => { f.p25.countryCode = 't 2'; }), /country code box/);
  assert.match(bad((f) => { f.dmr.caller1 = ''; f.dmr.dest1 = ''; f.dmr.alias1 = 't8'; }), /need a TS1 caller line/);
  assert.match(bad((f) => { f.dmr.caller1 = ''; }), /need a TS1 caller line/);
  assert.match(bad((f) => { f.dmr.caller1 = ''; f.dmr.dest1 = ''; f.dmr.tgName1 = 't10'; }), /need a TS1 caller line/);
  assert.match(bad((f) => { f.dmr.dest1 = 't0'; }), /both the ts1 caller line and the ts1 destination/);
  assert.equal(bad((f) => { f.dmr.caller1 = ''; f.dmr.dest1 = ''; }), '');
  assert.equal(bad((f) => { f.ysf.name = 't9'; f.ysf.mode = 't_x1'; }), '');
});

test('Nextion pages: the L2 and L3 layouts have more DMR and NXDN boxes', () => {
  assert.deepEqual(defaultNextionPages('l2').dmr, { ...DEFAULT_NEXTION_PAGES.dmr, alias: 't9', alias1: 't8' });
  const l3 = defaultNextionPages('l3');
  assert.equal(l3.dmr.countryCode, 't202');
  assert.equal(l3.dmr.first1, 't19');
  assert.equal(l3.dmr.tgName1, 't10');
  assert.deepEqual(l3.nxdn, { page: 'NXDN', caller: 't0', dest: 't1', callsign: 't18', name: 't19' });
  assert.equal(DEFAULT_NEXTION_PAGES.dmr.alias, undefined);
  for (const l of ['standard', 'l2', 'l3']) {
    const f = nextionPagesForm(undefined, l);
    assert.equal(nextionPagesError(f), '', l);
    assert.equal(nextionPagesConfig(f, l), undefined, l);
  }
  // the L3 defaults saved with the standard layout are a row of their own
  assert.deepEqual(Object.keys(nextionPagesConfig(nextionPagesForm(undefined, 'l3'), 'standard') ?? {}), ['dmr', 'nxdn']);
  const f = nextionPagesForm(undefined, 'l3');
  f.dmr.city = '';
  assert.equal(nextionPagesDirty(undefined, f, 'l3'), true);
  assert.equal(nextionPagesConfig(f, 'l3')?.dmr.city, undefined);
  assert.equal(nextionPagesConfig(f, 'l3')?.dmr.state, 't16');
});

test('Nextion pages: empty optional boxes are left out, reset gives no pages', () => {
  const f = nextionPagesForm({ m17: { page: 'YSF', caller: 't0', mode: 't1' } });
  f.m17.name = '  ';
  assert.deepEqual(nextionPagesConfig(f), { m17: { page: 'YSF', caller: 't0', mode: 't1' } });
  assert.equal(nextionPagesConfig(nextionPagesForm(undefined)), undefined);
});

test('Nextion pages: L3 HS is L3, N5NZZ has its own boxes', () => {
  assert.deepEqual(defaultNextionPages('l3hs'), defaultNextionPages('l3'));
  const n = defaultNextionPages('n5nzz');
  assert.deepEqual(n.dmr, { page: 'DMR', caller: 't2', dest: 't3', alias: 't9', first: 't14', city: 't15', state: 't16', country: 't17', countryCode: 't202', tgName: 't11',
    caller1: 't0', dest1: 't1', alias1: 't8', first1: 't19', city1: 't20', state1: 't21', country1: 't22', countryCode1: 't200', tgName1: 't10' });
  for (const [k, page] of Object.entries({ dstar: 'DStar', ysf: 'YSF', p25: 'P25', nxdn: 'NXDN', m17: 'M17' })) {
    assert.deepEqual(n[k], { page, caller: 't0', dest: 't1', first: 't2', city: 't3', state: 't4', country: 't5' }, k);
  }
  for (const k of ['allstar', 'echolink', 'other']) assert.deepEqual(n[k], defaultNextionPages('l3')[k], k);
  for (const l of ['standard', 'l2', 'l3', 'l3hs', 'n5nzz']) {
    const f = nextionPagesForm(undefined, l);
    assert.equal(nextionPagesError(f), '', l);
    assert.equal(nextionPagesConfig(f, l), undefined, l);
  }
  assert.deepEqual(['standard', 'l2', 'l3', 'l3hs', 'n5nzz', undefined].filter(isL3), ['l3', 'l3hs', 'n5nzz']);
});

test('changing the layout moves the default rows and keeps the edited ones', () => {
  const f = nextionPagesForm(undefined, 'standard');
  f.nxdn.dest = 't7';
  const out = relayoutPages(f, 'standard', 'l3');
  assert.deepEqual(out.dmr, nextionPagesForm(undefined, 'l3').dmr);
  assert.deepEqual(out.nxdn, f.nxdn);
  assert.equal(f.dmr.alias, ''); // the given form is not changed
  assert.deepEqual(Object.keys(nextionPagesConfig(out, 'l3') ?? {}), ['nxdn']);
  assert.deepEqual(relayoutPages(out, 'l3', 'standard'), f);
});

test('withNextionPages sets and removes the layout and pages and keeps the rest', () => {
  const st: Station = { callsign: 'N0CALL', radio: {}, id: {}, advanced: {}, display: { enabled: true, type: 'nextion', nextion: { port: 'modem', layout: 'l2', pages: { m17: { page: 'YSF', caller: 't0' } } } } };
  assert.deepEqual(withNextionPages(st, { dstar: { page: 'DStar', caller: 't1' } }, 'l3').display, { enabled: true, type: 'nextion', nextion: { port: 'modem', layout: 'l3', pages: { dstar: { page: 'DStar', caller: 't1' } } } });
  assert.deepEqual(withNextionPages(st, undefined, 'standard').display, { enabled: true, type: 'nextion', nextion: { port: 'modem' } });
  const only: Station = { ...st, display: { nextion: { layout: 'l3', pages: { m17: { page: 'YSF', caller: 't0' } } } } };
  assert.equal(withNextionPages(only, undefined, '').display, undefined);
  assert.deepEqual(withNextionPages({ ...st, display: undefined }, undefined, 'l3').display, { nextion: { layout: 'l3' } });
});

test('saving the Display card keeps the saved Nextion layout and pages', () => {
  const pages = { allstar: { page: 'ASL', caller: 't2', dest: 't3' } };
  const fresh: Station = { callsign: 'N0CALL', radio: {}, id: {}, advanced: {}, display: { type: 'nextion', nextion: { port: 'modem', layout: 'l3hs', pages } } };
  const f = { ...displayForm(fresh.display), enabled: true };
  const out = withDisplay(fresh, keepNextionMap(displayConfig(f), fresh.display)).display;
  assert.deepEqual(out?.nextion, { port: 'modem', layout: 'l3hs', pages });
  assert.equal(out?.enabled, true);
  // the form alone drops them, so the carry is what keeps them; nothing saved means nothing added
  assert.equal(displayConfig(f)?.nextion?.pages, undefined);
  assert.equal(displayConfig(f)?.nextion?.layout, undefined);
  assert.equal(keepNextionMap(undefined, undefined), undefined);
  assert.deepEqual(keepNextionMap(undefined, { nextion: { pages } }), { nextion: { pages } });
  assert.deepEqual(keepNextionMap(undefined, { nextion: { layout: 'l2' } }), { nextion: { layout: 'l2' } });
});

test('nextionLayoutOf reads a saved layout as the node does', () => {
  assert.equal(nextionLayoutOf(' L3HS '), 'l3hs');
  assert.equal(nextionLayoutOf('N5NZZ'), 'n5nzz');
  assert.equal(nextionLayoutOf(undefined), 'standard');
  assert.equal(nextionLayoutOf('zz'), 'standard');
});

test('Nextion pages: the TS1 boxes show only for a duplex hat', () => {
  const st = (preset: string, mmdvm?: object) => ({ radio: { preset, mmdvm } }) as unknown as Parameters<typeof nextionTS1Shown>[0];
  const board = (duplexCapable: boolean) => ({ connected: true, board: 'MMDVM_HS', duplexCapable });
  assert.equal(nextionTS1Shown(st('mmdvm', { duplex: true }), null), true);
  assert.equal(nextionTS1Shown(st('mmdvm', { duplex: true, split: true }), null), true);
  assert.equal(nextionTS1Shown(st('mmdvm', { duplex: false }), board(true)), false);
  assert.equal(nextionTS1Shown(st('mmdvm'), board(false)), false); // nothing saved: the board decides
  assert.equal(nextionTS1Shown(st('mmdvm'), board(true)), true);
  assert.equal(nextionTS1Shown(st('shari'), null), false); // no hat
});

test('Nextion pages: hidden TS1 boxes are kept until a shown box takes one', () => {
  const f = nextionPagesForm(undefined, 'l3');
  assert.equal(withoutTS1Clash(f), f);
  f.dmr.city = 't30';
  assert.equal(withoutTS1Clash(f).dmr.caller1, 't0');
  f.dmr.caller = 't0'; // TS1's caller line, not on the page
  assert.notEqual(nextionPagesError(f), '');
  const out = withoutTS1Clash(f);
  assert.equal(nextionPagesError(out), '');
  assert.deepEqual(nextionPagesConfig(out, 'l3')?.dmr, { page: 'DMR', caller: 't0', callsign: 't13', first: 't14', city: 't30', state: 't16', country: 't17', countryCode: 't202', dest: 't3', tgName: 't11', alias: 't9' });
  assert.equal(f.dmr.caller1, 't0'); // the given form is not changed
  // two shown boxes that clash are still an error
  f.dmr.dest = 't0';
  assert.match(nextionPagesError(withoutTS1Clash(f)), /both the caller line and the destination/);
});
