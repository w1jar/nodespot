import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  addressForOthers, addSoftware, addStick, channels, chipOn, choiceError, choiceKeys, choiceOf, fitPorts, isF, formatServer, kindOf, moveChoice, nextName, nextPort, NONE, otherDevices, parseServer, pick, pickSlot, portText,
  quickSetUp, removeRow, SAME, sameAddress, sameKeys, sameSettings, savedKeys, SERVER, settingsError, shortServer, shownStation, slotValue, SOFTWARE, statusOf, statusOfAll, statusText, stickKind, stickOptions, toRow, toSettings, undo,
  vocodersNeeded, withChannels,
} from './ambe.ts';
import type { AmbeDevice, AmbeEncoder, AmbeEncoderStatus, StationAdvanced } from './types';
import type { EncoderRow } from './ambe';

const sw = (name: string, port: number): AmbeEncoder => ({ name, type: 'software', port });
const stick = (name: string, port: number, extra: Partial<AmbeEncoder> = {}): AmbeEncoder => ({ name, type: 'stick', port, device: '/dev/ttyUSB0', ...extra });
const devices: AmbeDevice[] = [{ path: '/dev/ttyAMA0', name: 'Built in', stick: false }, { path: '/dev/ttyUSB0', name: 'Demo stick', stick: true }];

test('next free port and name; a stick with three channels takes three ports', () => {
  assert.equal(nextPort([]), 2460);
  assert.equal(nextPort([sw('a', 2460), stick('b', 2461, { more: [2462, 2463] })]), 2464);
  assert.equal(nextName([sw('Vocoder 1', 2460), sw('Vocoder 3', 2461)], 'software'), 'Vocoder 2');
  assert.equal(nextName([sw('Vocoder 1', 2460)], 'stick'), 'Stick 1');
});

test('settings keep only what the type uses; the comparison ignores empty values', () => {
  const s = toSettings(10, [{ ...sw(' a ', 2460), device: '/dev/ttyUSB0', baud: 460800, more: [2470] }, stick('s', 2461, { baud: 0, more: [], ownName: false })]);
  assert.deepEqual(s.encoders, [{ name: 'a', type: 'software', port: 2460 }, { name: 's', type: 'stick', port: 2461, device: '/dev/ttyUSB0' }]);
  assert.ok(sameSettings(s, { idle: 10, encoders: [toRow(sw('a', 2460)), stick('s', 2461)] }));
  assert.ok(!sameSettings(s, { ...s, idle: 11 }));
  assert.deepEqual(channels([sw('a', 2470), stick('s', 2460, { more: [2461, 2463] })]), [2470, 2460, 2461, 2463]);
});

test('an AMBE3000F is reported as an AMBE3000R unless its row says otherwise', () => {
  const f = [{ name: 's', channel: 1, chip: 'AMBE3000F V121' }, { name: 'r', channel: 1, chip: 'AMBE3000R V120' }] as AmbeEncoderStatus[];
  assert.deepEqual([stick('s', 2460), stick('r', 2461), stick('s', 2460, { type: 'software' })].map((e) => isF(toRow(e), f)), [true, false, false]);
  assert.equal(isF(toRow(stick('s', 2460)), []), false);
  assert.equal(isF(toRow(stick('s', 2460, { ownName: true })), []), true); // not plugged in: it can still be turned back on
  const own = { idle: 10, encoders: [stick('s', 2460, { ownName: true })] };
  assert.equal(toSettings(10, own.encoders).encoders[0]!.ownName, true);
  assert.ok(!sameSettings(own, { idle: 10, encoders: [stick('s', 2460)] }));
});

test('the channels of a stick get free ports, and keep them while they can', () => {
  const more = (l: AmbeEncoder[]) => l.map((e) => e.more), three = (e: AmbeEncoder) => (e.device ? 3 : 1), s = stick('s', 2460);
  assert.deepEqual(more(fitPorts([sw('a', 2461), s], undefined, three)), [undefined, [2462, 2463]]);
  assert.deepEqual(more(fitPorts([stick('s', 65535), sw('a', 65534)], undefined, three)), [[65533, 65532], undefined]);
  assert.deepEqual(more(fitPorts([{ ...s, more: [2470, 2480] }], undefined, three)), [[2470, 2480]]);
  assert.deepEqual(more(fitPorts([{ ...s, more: [2461, 2462] }], undefined, () => 1)), [undefined]);
  assert.deepEqual(more(fitPorts([{ ...s, more: [2461, 2462] }, sw('a', 2462)])), [[2461, 2463], undefined]);
  const moved = stick('s', 2500, { more: [2461, 2462] });
  assert.deepEqual(more(fitPorts([moved])), [[2461, 2462]]);
  assert.deepEqual(more(fitPorts([moved, sw('a', 2501)], moved)), [[2502, 2503], undefined]);
  assert.deepEqual([[2460], [2460, 2461], [2460, 2461, 2462], [2460, 2463, 2464]].map(portText), ['2460', '2460 and 2461', '2460 to 2462', '2460, 2463 and 2464']);
});

test('channels found in a stick while the list is being edited', () => {
  const saved = [stick('S', 2460)], rows = [{ ...toRow(saved[0]!), name: 'renamed' }, toRow(sw('new', 2461), false)];
  assert.equal(withChannels(rows, saved), rows);
  const found = [stick('S', 2460, { more: [2461, 2462] })], got = withChannels(rows, found);
  assert.deepEqual(got.map((r) => [r.name, r.key, r.more]), [['renamed', rows[0]!.key, [2462, 2463]], ['new', rows[1]!.key, undefined]]);
  assert.equal(withChannels(got, found), got);
  // Another serial port is another stick.
  const other = [{ ...rows[0]!, device: '/dev/ttyUSB9' }];
  assert.equal(withChannels(other, found), other);
});

test('status lines are matched by the saved name, one per channel', () => {
  const st = (name: string, channel: number, more: Partial<AmbeEncoderStatus> = {}) => ({ name, channel, channels: 3, ready: true, problem: '', client: '', inUse: false, refused: false, ...more }) as AmbeEncoderStatus;
  const row = { ...toRow(stick('S', 2460)), name: 'renamed' };
  assert.deepEqual(statusOf(row, [st('S', 2), st('x', 1), st('S', 1)]).map((s) => s.channel), [1, 2]);
  assert.deepEqual(statusOf(toRow(stick('S', 2460), false), [st('S', 1)]), []);
  assert.equal(statusText(st('S', 1)).text, 'Ready');
  assert.equal(statusText(st('S', 1, { inUse: true, client: '127.0.0.1:4000' })).text, 'In use');
  assert.equal(statusText(st('S', 1, { inUse: true, client: '192.0.2.5:4000' })).text, 'In use by 192.0.2.5');
  assert.deepEqual(statusText(st('S', 1, { ready: false, problem: 'no stick' })), { text: 'no stick', tone: 'warn' });
});

test('server address: parse and format', () => {
  assert.deepEqual(parseServer('192.0.2.10:2462'), { host: '192.0.2.10', port: '2462' });
  assert.deepEqual(parseServer('ambe.example.org'), { host: 'ambe.example.org', port: '' });
  assert.deepEqual(parseServer('[2001:db8::1]:2460'), { host: '2001:db8::1', port: '2460' });
  assert.deepEqual(parseServer('2001:db8::1'), { host: '2001:db8::1', port: '' });
  assert.equal(formatServer('ambe.example.org', ''), 'ambe.example.org:2460');
  assert.equal(formatServer('2001:db8::1', '2462'), '[2001:db8::1]:2462');
  assert.deepEqual([shortServer('hotspot01', 2460), shortServer('hotspot01', '2462'), shortServer('2001:db8::1', 2461)], ['hotspot01', 'hotspot01:2462', '[2001:db8::1]:2461']);
});


// Two software vocoders and a stick with a port per channel, as the rows of the list.
const rows3 = () => [toRow(sw('A', 2460)), toRow(sw('B', 2461)), toRow(stick('S', 2470, { more: [2471, 2472] }))];

test('the choice: this computer, another server, the same one; what is saved comes back', () => {
  const rows = rows3(), [a, b, s] = rows as [typeof rows[0], typeof rows[0], typeof rows[0]];
  const cases: [StationAdvanced, string, string][] = [
    [{}, slotValue(a!), slotValue(b!)],
    [{ ambeLocal: 2461 }, slotValue(b!), slotValue(a!)],
    [{ ambeLocal: 2461, vocoder2: 'same' }, slotValue(b!), SAME],
    [{ vocoder2: 'same' }, slotValue(a!), SAME],
    [{ ambeLocal: 2471, vocoder2: 'local', ambeLocal2: 2472 }, slotValue(s!, 1), slotValue(s!, 2)],
    [{ vocoder2: 'server', ambeServer: '192.0.2.10:2462' }, slotValue(a!), SERVER],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460' }, SERVER, SAME],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', ambePort2: 2461 }, SERVER, SERVER],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', vocoder2: 'local', ambeLocal2: 2460 }, SERVER, slotValue(a!)],
    // Two servers, and none for the node or for one timeslot.
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', ambeServer2: '192.0.2.11:2460' }, SERVER, SERVER],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', ambeServer2: '[2001:db8::5]:2462' }, SERVER, SERVER],
    [{ vocoder: 'none' }, NONE, NONE],
    [{ vocoder2: 'none' }, slotValue(a!), NONE],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', vocoder2: 'none' }, SERVER, NONE],
    [{ vocoder: 'none', vocoder2: 'local', ambeLocal2: 2460 }, NONE, slotValue(a!)],
    [{ vocoder: 'none', vocoder2: 'server', ambeServer: '192.0.2.10:2460' }, NONE, SERVER],
  ];
  for (const [adv, one, two] of cases) {
    const c = choiceOf(adv, rows);
    assert.deepEqual([c.one, c.two], [one, two], JSON.stringify(adv));
    assert.deepEqual(choiceKeys(c, rows), adv, JSON.stringify(adv));
    assert.equal(choiceError(c, rows, true), '', JSON.stringify(adv));
  }
  // Old settings: "usb" is this computer, and a server without a port has the usual one.
  assert.deepEqual(choiceKeys(choiceOf({ vocoder: 'usb', ambeDevice: '/dev/ttyUSB0' }, rows), rows), {});
  assert.deepEqual(choiceKeys(choiceOf({ vocoder: 'server', ambeServer: '192.0.2.10' }, rows), rows), { vocoder: 'server', ambeServer: '192.0.2.10:2460' });
  // One vocoder: both timeslots share it, and nothing needs saying.
  assert.deepEqual([choiceOf({}, [a!]).two, choiceKeys(choiceOf({}, [a!]), [a!])], [SAME, {}]);
  assert.deepEqual([choiceOf({}, []).one, choiceKeys(choiceOf({}, []), [])], ['', {}]);
});

test('the addresses of AMBE servers are checked only where they are used', () => {
  const rows = rows3(), c = choiceOf({}, rows), srv = { ...c, one: SERVER, two: SAME }, two = { ...srv, two: SERVER, server: 'hotspot01' };
  assert.match(choiceError(srv, rows, true), /address.*timeslot 1/);
  assert.match(choiceError(srv, rows, false), /address of the AMBE server\./);
  assert.match(choiceError({ ...srv, server: 'a b' }, rows, true), /spaces/);
  assert.equal(choiceError({ ...srv, server: '192.0.2.10', server2: 'a b' }, rows, true), '');
  assert.match(choiceError({ ...srv, server: '192.0.2.10:70000' }, rows, false), /^The port must/);
  assert.match(choiceError(two, rows, true), /address.*timeslot 2/);
  assert.equal(choiceError(two, rows, false), '');
  assert.match(choiceError({ ...two, server2: 'hotspot02:x' }, rows, true), /port for timeslot 2/);
  for (const same of ['hotspot01', 'Hotspot01:2460']) assert.match(choiceError({ ...two, server2: same }, rows, true), /same address/);
  assert.equal(choiceError({ ...two, server2: 'hotspot01:2461' }, rows, true), '');
  for (const [server2, same] of [['hotspot01', true], [' HOTSPOT01:2460 ', true], ['hotspot01:2461', false], ['hotspot02', false], ['', false]] as const) assert.equal(sameAddress({ ...two, server2 }), same, server2);
  assert.equal(sameAddress({ ...two, two: SAME, server2: 'hotspot01' }), false); // not in use
  assert.equal(sameAddress({ ...two, server: '', server2: '' }), false);
  // Another port of the same server is saved as older versions know it.
  assert.deepEqual(choiceKeys({ ...two, server2: 'hotspot01:2461' }, rows), { vocoder: 'server', ambeServer: 'hotspot01:2460', ambePort2: 2461 });
  assert.deepEqual(choiceKeys({ ...two, server2: ' hotspot02 ' }, rows), { vocoder: 'server', ambeServer: 'hotspot01:2460', ambeServer2: 'hotspot02:2460' });
  // Set through the API: the same place twice is one vocoder.
  assert.equal(choiceOf({ vocoder: 'server', ambeServer: 'hotspot01', ambeServer2: 'hotspot01:2460' }, rows).two, SAME);
  assert.equal(choiceOf({ vocoder2: 'server', ambeServer2: 'hotspot02:2462' }, rows).server2, 'hotspot02:2462');
});

test('a saved port that is gone is a change once another vocoder is chosen', () => {
  const rows = rows3(), a: StationAdvanced = { ambeLocal: 2499 };
  assert.deepEqual(savedKeys(a, rows), a);
  assert.ok(!sameKeys(savedKeys(a, rows), choiceKeys({ ...choiceOf(a, rows), one: slotValue(rows[0]!) }, rows)));
  assert.ok(sameKeys({ ambeLocal: 1, vocoder2: 'same' }, { vocoder2: 'same', ambeLocal: 1 }));
});

test('what keeps the settings from being saved', () => {
  const rows = rows3();
  assert.equal(settingsError(10, rows), '');
  assert.match(settingsError(0, []), /idle/);
  for (const port of [80, 65536, NaN]) assert.match(settingsError(10, [toRow(sw('a', port))]), /port/);
  // The choice names a port that is not there: nothing is picked in its place.
  const gone = choiceOf({ ambeLocal: 2499 }, rows);
  assert.deepEqual([gone.one, choiceError(gone, [], false)], ['', '']);
  assert.match(choiceError(gone, rows, false), /this node/);
  assert.match(choiceError(gone, rows, true), /timeslot 1/);
});

// The page: a new computer with two software vocoders, a stick plugged in.
const USB = '/dev/ttyUSB0', KIND = stickKind(USB);
const fresh = (a: StationAdvanced = {}, list = [sw('Vocoder 1', 2460), sw('Vocoder 2', 2461)]) => { const rows = list.map((e) => toRow(e)); return { rows, choice: choiceOf(a, rows) }; };
const seen = (p: { rows: EncoderRow[]; choice: ReturnType<typeof choiceOf> }) => [kindOf(p.rows, p.choice.one), kindOf(p.rows, p.choice.two)];
const saves = (p: { rows: EncoderRow[]; choice: ReturnType<typeof choiceOf> }) => [p.rows.map((r) => `${r.type} ${r.port}`).join(), choiceKeys(p.choice, p.rows)];

test('sticks: those in the list and those plugged in, not the ports the node needs', () => {
  const status = [{ name: 'Stick 1', channel: 1, chip: 'AMBE3000R' }] as AmbeEncoderStatus[], mine = [toRow(stick('Stick 1', 2460))];
  assert.deepEqual(stickOptions([], devices, {}, []).map((s) => [s.kind, s.label, s.here, !!s.row]), [[KIND, 'USB stick', true, false]]);
  assert.deepEqual(stickOptions([], devices, { [USB]: 'the MMDVM modem' }, []), []);
  assert.deepEqual(stickOptions(mine, devices, {}, status).map((s) => [s.label, !!s.row]), [['USB stick, AMBE3000R', true]]);
  assert.deepEqual(stickOptions(mine, [], {}, []).map((s) => s.here), [false]);
  assert.equal(stickOptions(mine, devices, {}, [{ ...status[0]!, chip: 'AMBE3000F V121.E100.XXXX.C110.G514' }])[0]!.label, 'USB stick, AMBE3000F'); // without its long version
  const two = [...devices, { path: '/dev/serial/by-id/usb-FTDI_X-if00-port0', name: 'usb-FTDI_X-if00-port0 (ttyUSB1)', stick: true }];
  assert.deepEqual(stickOptions(mine, two, {}, status).map((s) => s.label), ['USB stick ttyUSB0, AMBE3000R', 'USB stick ttyUSB1']);
  // The order does not change with the list, and one that is not there comes last.
  const gone = toRow(stick('Stick 2', 2461, { device: '/dev/serial/by-id/usb-DVSI_DVstick-33_DEMO0002-if00-port0' }));
  assert.deepEqual(stickOptions([gone, toRow(stick('Stick 3', 2462, { device: two[2]!.path }))], two, {}, []).map((s) => s.label), ['USB stick ttyUSB0', 'USB stick ttyUSB1', 'USB stick DVSI DVstick-33 DEMO0002']);
  assert.deepEqual(otherDevices(mine, devices, {}).map((d) => d.path), ['/dev/ttyAMA0']);
  assert.deepEqual(otherDevices(mine, devices, { '/dev/ttyAMA0': 'the MMDVM modem' }), []);
});

test('a node with one timeslot chooses: a stick gets the usual port, and going back undoes it', () => {
  const p = fresh(), s = pick(p, KIND);
  assert.deepEqual([seen(p)[0], seen(s)[0]], [SOFTWARE, KIND]);
  assert.deepEqual(saves(s), ['software 2462,software 2461,stick 2460', { ambeLocal: 2460 }]);
  assert.deepEqual(saves(pick(s, SOFTWARE)), ['software 2460,software 2461', {}]);
  assert.deepEqual(saves(pick(s, NONE)), ['software 2460,software 2461', { vocoder: 'none' }]);
  const srv = pick(s, SERVER);
  assert.deepEqual(saves({ ...srv, choice: { ...srv.choice, server: 'hotspot01' } }), ['software 2460,software 2461', { vocoder: 'server', ambeServer: 'hotspot01:2460' }]);
  // A stick that is saved already stays when the node uses something else: other nodes may use it.
  const saved = fresh({ ambeLocal: 2460 }, [sw('Vocoder 1', 2461), stick('Stick 1', 2460)]);
  assert.deepEqual(saves(pick(saved, SOFTWARE)), ['software 2461,stick 2460', {}]);
  // A computer without any.
  assert.deepEqual([seen(fresh({}, [])), saves(pick(fresh({}, []), SOFTWARE))], [['', SAME], ['software 2460', {}]]);
  assert.deepEqual(undo(addStick(p.rows, USB, true)).map((r) => r.port), [2460, 2461]);
  assert.deepEqual(addStick([toRow(stick('a', 2460, { device: '/dev/x', more: [2461] }))], USB).map((r) => r.port), [2460, 2462]);
});

test('two timeslots: each one has its own choice', () => {
  const p = fresh(), only = [sw('V', 2470)];
  assert.deepEqual(seen(p), [SOFTWARE, SOFTWARE]);
  // Timeslot 2 keeps its software when timeslot 1 takes the stick, which then is only for timeslot 1.
  const s = pickSlot(p, 1, KIND), n = pickSlot(s, 2, NONE);
  assert.deepEqual([seen(s), seen(n), saves(n)[1]], [[KIND, SOFTWARE], [KIND, NONE], { ambeLocal: 2460, vocoder2: 'none' }]);
  // The stick for timeslot 2 only.
  const two = pickSlot(pickSlot(p, 2, KIND), 1, NONE);
  assert.deepEqual([seen(two), saves(two)[1]], [[NONE, KIND], { vocoder: 'none', vocoder2: 'local', ambeLocal2: 2460 }]);
  assert.deepEqual([seen(pickSlot(two, 2, NONE)), saves(pickSlot(two, 2, NONE))], [[NONE, NONE], ['software 2460,software 2461', { vocoder: 'none' }]]);
  // Both want the one stick: they share it. Timeslot 2 keeps it when timeslot 1 takes something else.
  const share = pickSlot(pickSlot(p, 2, KIND), 1, KIND);
  assert.deepEqual([seen(share), seen(pickSlot(s, 2, SAME)), saves(share)[1]], [[KIND, SAME], [KIND, SAME], { ambeLocal: 2460, vocoder2: 'same' }]);
  assert.deepEqual([seen(pickSlot(share, 1, SOFTWARE)), seen(pickSlot(share, 1, NONE)), seen(pickSlot(share, 1, SERVER))], [[SOFTWARE, KIND], [NONE, KIND], [SERVER, KIND]]);
  // A stick with three channels has one for each.
  const three = pickSlot(pickSlot(fresh({}, [sw('V', 2470), stick('S', 2460, { more: [2461, 2462] })]), 1, KIND), 2, KIND);
  assert.deepEqual([seen(three), saves(three)[1]], [[KIND, KIND], { ambeLocal: 2461, vocoder2: 'local', ambeLocal2: 2460 }]);
  // One software vocoder becomes two, and none becomes one for each.
  assert.deepEqual(seen(fresh({}, only)), [SOFTWARE, SAME]);
  assert.deepEqual(saves(pickSlot(fresh({}, only), 2, SOFTWARE)), ['software 2470,software 2460', {}]);
  assert.deepEqual(seen(pickSlot(fresh({}, []), 1, SOFTWARE)), [SOFTWARE, SOFTWARE]);
  assert.deepEqual(seen(pickSlot(fresh({}, []), 1, NONE)), [NONE, NONE]);
  // AMBE servers: one for each, or shared, and it stays with timeslot 2.
  const srv = pickSlot(p, 1, SERVER), own = pickSlot(srv, 2, SERVER), shared = pickSlot(srv, 2, SAME);
  assert.deepEqual([seen(srv), seen(own), seen(shared)], [[SERVER, SOFTWARE], [SERVER, SERVER], [SERVER, SAME]]);
  const moved = pickSlot({ ...shared, choice: { ...shared.choice, server: 'hotspot01' } }, 1, NONE);
  assert.deepEqual([seen(moved), saves(moved)[1]], [[NONE, SERVER], { vocoder: 'none', vocoder2: 'server', ambeServer: 'hotspot01:2460' }]);
  // A saved channel of the other timeslot is not touched.
  const ch = pickSlot(fresh({ ambeLocal: 2462 }, [sw('V', 2470), stick('S', 2460, { more: [2461, 2462] })]), 2, NONE);
  assert.deepEqual(saves(ch)[1], { ambeLocal: 2462, vocoder2: 'none' });
});

test('a vocoder that is removed', () => {
  const p = fresh(), [a, b] = p.rows;
  assert.deepEqual(seen(removeRow(p, b!.key)), [SOFTWARE, SAME]);
  assert.deepEqual(seen(removeRow(p, a!.key)), ['', SOFTWARE]);
  const again = fresh();
  assert.deepEqual(moveChoice(p.choice, p.rows, again.rows), again.choice);
  assert.deepEqual(addSoftware(p.rows).map((r) => r.name), ['Vocoder 1', 'Vocoder 2', 'Vocoder 3']);
});

test('the one status of several vocoders is the worst', () => {
  const st = (name: string, x: Partial<AmbeEncoderStatus>) => ({ name, channel: 1, ready: true, ...x }) as AmbeEncoderStatus, { rows } = fresh();
  const of = (...x: Partial<AmbeEncoderStatus>[]) => statusOfAll(rows, x.map((y, i) => st(`Vocoder ${i + 1}`, y)))?.text;
  assert.deepEqual([of(), of({}, {}), of({}, { inUse: true, client: '127.0.0.1:4' }), of({ inUse: true, client: '127.0.0.1:4' }, { ready: false, problem: 'gone' })], [undefined, 'Ready', 'In use', 'gone']);
});

test('the address for other nodes: a vocoder this node leaves free, a stick first', () => {
  const at = (p: ReturnType<typeof fresh>, both: boolean, installed = true) => addressForOthers(p.rows, p.choice, both, installed, 'hotspot01');
  assert.deepEqual([at(fresh(), false), at(fresh(), true), at(fresh(), false, false)], ['hotspot01:2461', 'hotspot01', '']);
  const s = [sw('Vocoder 1', 2461), sw('Vocoder 2', 2462), stick('Stick 1', 2460)];
  assert.deepEqual([at(fresh({}, s), true), at(fresh({ ambeLocal: 2460 }, s), false), at(fresh({ ambeLocal: 2460 }, s), false, false)], ['hotspot01', 'hotspot01:2461', 'hotspot01']);
});

test('"Never suggest installing a vocoder" of old versions shows as None while there is none', () => {
  const { rows } = fresh(), old: StationAdvanced = { noVocoder: true };
  assert.deepEqual([shownStation(old, rows, false), shownStation(old, rows, true), shownStation(old, rows, undefined)], [{ vocoder: 'none' }, old, old]);
  assert.deepEqual(choiceKeys(choiceOf(old, rows), rows), {});
});

test('the quick set-up saves the list and what the timeslots use', () => {
  assert.deepEqual([vocodersNeeded(undefined), vocodersNeeded({ twoSlots: true })], [1, 2]);
  const quick = (a: StationAdvanced, l: AmbeEncoder[], two: boolean) => { const q = quickSetUp(a, l, two); return [q.encoders.map((r) => r.name).join(), q.keys]; };
  assert.deepEqual(quick({}, [], false), ['Vocoder 1', {}]);
  assert.deepEqual(quick({ noVocoder: true }, [], true), ['Vocoder 1,Vocoder 2', {}]);
  assert.deepEqual(quick({ vocoder: 'none' }, [sw('A', 2470)], false), ['A', {}]);
  // A second one for a node that shares its only one; the first choice stays.
  assert.deepEqual(quick({}, [sw('A', 2470)], true), ['A,Vocoder 1', {}]);
  assert.deepEqual(quick({}, [stick('S', 2460)], true), ['S,Vocoder 1', {}]);
  assert.deepEqual(quick({ vocoder2: 'same' }, [sw('A', 2470)], true), ['A', { }]);
  // None for one timeslot stays.
  assert.deepEqual(quick({ vocoder: 'none', vocoder2: 'local', ambeLocal2: 2470 }, [sw('A', 2470)], true), ['A', { vocoder: 'none', vocoder2: 'local', ambeLocal2: 2470 }]);
  assert.deepEqual(quick({ vocoder2: 'none' }, [sw('A', 2470)], true), ['A', { vocoder2: 'none' }]);
  // The vocoder that was chosen is gone.
  assert.deepEqual(quick({ ambeLocal: 2499 }, [sw('A', 2470)], false), ['A', {}]);
  // An AMBE server stays chosen, and the list as it is.
  const srv: StationAdvanced = { vocoder: 'server', ambeServer: '192.0.2.10:2460' };
  assert.deepEqual(quick(srv, [sw('Vocoder 1', 2460)], true), ['Vocoder 1', srv]);
});

test('the chip sign is on the tile whose timeslot has a call on a chip', () => {
  assert.deepEqual([chipOn(undefined, 0), chipOn({}, 1), chipOn({ chipOn: [2] }, 1), chipOn({ chipOn: [2] }, 2), chipOn({ chipOn: [2] }, 0), chipOn({ chipOn: [0] }, 1)], [false, false, false, true, true, true]);
});
